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

// BrowserDir ist das Elternverzeichnis aller sias-eigenen Browser-Datenverzeichnisse (S1).
func BrowserDir() (string, error) {
	d, err := Dir()
	if err != nil {
		return "", err
	}
	b := filepath.Join(d, "browser")
	return b, os.MkdirAll(b, 0o700)
}

// Kill schaltet sias dauerhaft aus und beendet alles, was sias gestartet hat.
// Rückgabe: Anzahl beendeter Prozesse.
func Kill() (int, error) {
	s, err := Load()
	if err != nil {
		// Auch mit defekter Zustandsdatei muss Kill funktionieren.
		s = State{}
	}
	s.Enabled = false
	s.PausedUntil = time.Time{}
	if err := Save(s); err != nil {
		return 0, err
	}

	// Daemon stoppen (falls installiert). systemd beendet die ganze cgroup.
	// Beide Namen: Kill muss auch mitten im Umzug alles treffen.
	_ = exec.Command("systemctl", "--user", "stop", OldName+".service").Run()
	_ = exec.Command("systemctl", "--user", "stop", NewName+".service").Run()

	// Alle Prozesse, deren Kommandozeile auf ein sias-eigenes Browser-Verzeichnis zeigt
	// (S1-Testinstanzen), sowie laufende sias-Daemons beenden.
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

// isDaemon erkennt "sias run" (Daemon) und "sias drive" (Test-Sitzung), aber nicht andere sias-Aufrufe.
func isDaemon(cmdline []byte) bool {
	parts := bytes.Split(bytes.TrimRight(cmdline, "\x00"), []byte{0})
	if len(parts) < 2 {
		return false
	}
	cmd := string(parts[1])
	base := filepath.Base(string(parts[0]))
	return (base == OldName || base == NewName) && (cmd == "run" || cmd == "drive")
}
