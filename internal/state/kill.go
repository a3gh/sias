package state

import (
	"bytes"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"syscall"
	"time"
)

// BrowserDir is the parent directory of all of sias's own browser data directories (S1).
func BrowserDir() (string, error) {
	d, err := Dir()
	if err != nil {
		return "", err
	}
	b := filepath.Join(d, "browser")
	return b, os.MkdirAll(b, 0o700)
}

// Kill switches sias off permanently and ends everything sias started.
// Returns the number of ended processes.
func Kill() (int, error) {
	s, err := Load()
	if err != nil {
		// Kill must work even with a broken state file.
		s = State{}
	}
	s.Enabled = false
	s.PausedUntil = time.Time{}
	if err := Save(s); err != nil {
		return 0, err
	}

	// Stop the daemon (if installed). systemd ends the whole cgroup.
	// All names: Kill must hit everything even in the middle of the move or with an unclear name.
	units := []string{OldName, NewName}
	if n, err := Resolve(); err == nil && n != OldName && n != NewName {
		units = append(units, n)
	}
	for _, u := range units {
		_ = exec.Command("systemctl", "--user", "stop", u+".service").Run()
	}

	// End all processes whose command line points to one of sias's own browser directories
	// (S1 test instances), as well as running sias daemons.
	d, err := BrowserDir()
	if err != nil {
		return 0, err
	}
	return killMatching([]byte(d), os.Getpid())
}

func killMatching(needle []byte, self int) (int, error) {
	entries, err := os.ReadDir("/proc")
	if err != nil {
		return 0, err
	}
	var pids []int
	for _, e := range entries {
		pid, err := strconv.Atoi(e.Name())
		if err != nil || pid == self {
			continue
		}
		cmd, err := os.ReadFile(filepath.Join("/proc", e.Name(), "cmdline"))
		if err != nil {
			continue
		}
		if bytes.Contains(cmd, needle) || isDaemon(cmd) {
			pids = append(pids, pid)
		}
	}
	for _, pid := range pids {
		_ = syscall.Kill(pid, syscall.SIGTERM)
	}
	if len(pids) > 0 {
		time.Sleep(1500 * time.Millisecond)
		for _, pid := range pids {
			if syscall.Kill(pid, 0) == nil {
				_ = syscall.Kill(pid, syscall.SIGKILL)
			}
		}
	}
	return len(pids), nil
}

// isDaemon detects "sias run" (daemon) and "sias drive" (test session), but not other sias calls.
func isDaemon(cmdline []byte) bool {
	parts := bytes.Split(bytes.TrimRight(cmdline, "\x00"), []byte{0})
	if len(parts) < 2 {
		return false
	}
	cmd := string(parts[1])
	return IsOwnProgram(string(parts[0])) && (cmd == "run" || cmd == "drive")
}

// IsOwnProgram: is path a sias program – named sias or reading-helper, the name of this
// installation, or installed as …/.local/lib/<n>/<n> (any installation name)?
func IsOwnProgram(path string) bool {
	base := filepath.Base(path)
	if base == OldName || base == NewName || base == Name() {
		return true
	}
	dir := filepath.Dir(path)
	return filepath.Base(dir) == base && filepath.Base(filepath.Dir(dir)) == "lib" &&
		filepath.Base(filepath.Dir(filepath.Dir(dir))) == ".local"
}
