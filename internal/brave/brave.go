// Package brave finds the installed Brave binary and reads profile information (read-only).
package brave

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"sias/internal/config"
	"sort"
	"strconv"
	"strings"
)

var candidates = []string{"brave-browser", "brave", "brave-browser-stable"}

// Binary returns the path to the installed Brave binary: browser.binary from the
// configuration ($SIAS_BRAVE, config.toml), otherwise the first candidate in PATH.
func Binary() (string, error) {
	cfg, _ := config.Load() // broken file: defaults and environment, see config.Load
	if p := cfg.Browser.Binary; p != "" {
		return p, nil
	}
	for _, k := range candidates {
		if p, err := exec.LookPath(k); err == nil {
			return p, nil
		}
	}
	return "", errors.New("Brave nicht gefunden (sias config set browser.binary <Pfad>)")
}

// Version returns e.g. "Brave Browser 158.1.100.59".
func Version(bin string) (string, error) {
	out, err := exec.Command(bin, "--version").Output()
	if err != nil {
		return "", err
	}
	return strings.TrimSpace(string(out)), nil
}

// UserDataDir is the user's Brave data directory: browser.data_dir from the configuration
// ($SIAS_BRAVE_DATA, config.toml), otherwise Brave's standard folder.
func UserDataDir() (string, error) {
	cfg, _ := config.Load() // broken file: defaults and environment, see config.Load
	if d := cfg.Browser.DataDir; d != "" {
		return d, nil
	}
	return standardDataDir()
}

// standardDataDir: data directory Brave uses without --user-data-dir. The only place with the
// path; another Chromium browser would only need its own value here (and in kandidaten).
func standardDataDir() (string, error) {
	cfg, err := os.UserConfigDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(cfg, "BraveSoftware", "Brave-Browser"), nil
}

// DefaultProfile: profile folder Brave (like every Chromium browser) creates first.
const DefaultProfile = "Default"

// RealProfile: folder of your real profile – configured (browser.real_profile, set by
// sias profiles real) or DefaultProfile.
func RealProfile(wish string) string {
	if wish != "" {
		return wish
	}
	return DefaultProfile
}

// Profile describes a Brave profile from "Local State".
type Profile struct {
	Dir  string // folder name, e.g. "Default" or "Profile 3"
	Name string // display name
}

// Profiles reads the profile list and the last used profile.
func Profiles(dataDir string) ([]Profile, string, error) {
	b, err := os.ReadFile(filepath.Join(dataDir, "Local State"))
	if err != nil {
		return nil, "", err
	}
	var ls struct {
		Profile struct {
			InfoCache map[string]struct {
				Name string `json:"name"`
			} `json:"info_cache"`
			LastUsed string `json:"last_used"`
		} `json:"profile"`
	}
	if err := json.Unmarshal(b, &ls); err != nil {
		return nil, "", fmt.Errorf("Local State: %w", err)
	}
	var ps []Profile
	for dir, info := range ls.Profile.InfoCache {
		ps = append(ps, Profile{Dir: dir, Name: info.Name})
	}
	sort.Slice(ps, func(i, j int) bool { return ps[i].Dir < ps[j].Dir })
	return ps, ls.Profile.LastUsed, nil
}

// Running reports whether the user's Brave is running (process with the binary, without sias's
// own instances).
func Running(exclude string) bool {
	entries, _ := os.ReadDir("/proc")
	for _, e := range entries {
		cmd, err := os.ReadFile(filepath.Join("/proc", e.Name(), "cmdline"))
		if err != nil {
			continue
		}
		s := string(cmd)
		if strings.Contains(s, "brave") && !strings.Contains(s, "--type=") &&
			(exclude == "" || !strings.Contains(s, exclude)) {
			first := strings.SplitN(s, "\x00", 2)[0]
			if strings.Contains(filepath.Base(first), "brave") {
				return true
			}
		}
	}
	return false
}

// RunningFor reports whether a Brave main process with this data directory is running.
func RunningFor(dataDir string) bool { return len(MainPIDs(dataDir)) > 0 }

// MainPIDs returns the Brave main processes (no renderers/helpers) for a data directory.
// Processes without --user-data-dir use the user's default directory.
func MainPIDs(dataDir string) []int {
	var pids []int
	def, _ := standardDataDir()
	want := filepath.Clean(dataDir)
	entries, _ := os.ReadDir("/proc")
	for _, e := range entries {
		raw, err := os.ReadFile(filepath.Join("/proc", e.Name(), "cmdline"))
		if err != nil {
			continue
		}
		exe, dir, child, ok := parseCmdline(raw)
		if !ok {
			continue
		}
		if dir == "" {
			dir = def
		}
		_ = exe
		if !child && filepath.Clean(dir) == want {
			if pid, err := strconv.Atoi(e.Name()); err == nil {
				pids = append(pids, pid)
			}
		}
	}
	return pids
}

var uddRe = regexp.MustCompile(`--user-data-dir=(.+?)(?: --|$)`)

// parseCmdline parses /proc/<pid>/cmdline. Chromium overwrites the process title and joins all
// arguments into ONE space-separated string; both forms are supported.
func parseCmdline(raw []byte) (exe, userDataDir string, child, ok bool) {
	parts := strings.Split(strings.TrimRight(string(raw), "\x00"), "\x00")
	if len(parts) == 0 || parts[0] == "" {
		return "", "", false, false
	}
	if len(parts) > 1 {
		// Normal form: exactly separated arguments.
		exe = parts[0]
		for _, a := range parts[1:] {
			if strings.HasPrefix(a, "--type=") {
				child = true
			}
			if v, found := strings.CutPrefix(a, "--user-data-dir="); found {
				userDataDir = v
			}
		}
	} else {
		// Rewritten process title: everything in one string.
		s := parts[0]
		exe = s
		if i := strings.Index(s, " --"); i >= 0 {
			exe = s[:i]
		}
		child = strings.Contains(s, " --type=")
		if m := uddRe.FindStringSubmatch(s); m != nil {
			userDataDir = stripTrailingURLs(m[1])
		}
	}
	if !strings.Contains(filepath.Base(exe), "brave") {
		return "", "", false, false
	}
	return exe, userDataDir, child, true
}

// stripTrailingURLs removes appended positional arguments (URLs) that cannot be told apart
// from the last flag value in the rewritten process title.
func stripTrailingURLs(v string) string {
	for {
		i := strings.LastIndex(v, " ")
		if i < 0 {
			return v
		}
		last := v[i+1:]
		if strings.Contains(last, "://") || strings.HasPrefix(last, "about:") || strings.HasPrefix(last, "brave:") || strings.HasPrefix(last, "chrome:") {
			v = v[:i]
			continue
		}
		return v
	}
}
