// Package brave findet die installierte Brave-Binary und liest Profilinformationen (nur lesend).
package brave

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"
)

var kandidaten = []string{"brave-browser", "brave", "brave-browser-stable"}

// Binary liefert den Pfad zur installierten Brave-Binary.
func Binary() (string, error) {
	if p := os.Getenv("SIAS_BRAVE"); p != "" {
		return p, nil
	}
	for _, k := range kandidaten {
		if p, err := exec.LookPath(k); err == nil {
			return p, nil
		}
	}
	return "", errors.New("Brave nicht gefunden (SIAS_BRAVE setzen)")
}

// Version liefert z. B. "Brave Browser 158.1.100.59".
func Version(bin string) (string, error) {
	out, err := exec.Command(bin, "--version").Output()
	if err != nil {
		return "", err
	}
	return strings.TrimSpace(string(out)), nil
}

// UserDataDir ist das Brave-Datenverzeichnis des Nutzers.
func UserDataDir() (string, error) {
	if d := os.Getenv("SIAS_BRAVE_DATA"); d != "" {
		return d, nil
	}
	return standardDataDir()
}

// standardDataDir: Datenverzeichnis, das Brave ohne --user-data-dir nutzt. Einzige Stelle mit dem
// Pfad; ein anderer Chromium-Browser bräuchte nur hier (und bei kandidaten) einen eigenen Wert.
func standardDataDir() (string, error) {
	cfg, err := os.UserConfigDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(cfg, "BraveSoftware", "Brave-Browser"), nil
}

// DefaultProfile: Profilordner, den Brave (wie jeder Chromium-Browser) zuerst anlegt.
const DefaultProfile = "Default"

// RealProfile: Ordner deines echten Profils – eingestellt (sias profiles echt, state.EchtesProfil)
// oder DefaultProfile.
func RealProfile(wish string) string {
	if wish != "" {
		return wish
	}
	return DefaultProfile
}

// Profile beschreibt ein Brave-Profil aus "Local State".
type Profile struct {
	Dir  string // Ordnername, z. B. "Default" oder "Profile 3"
	Name string // Anzeigename
}

// Profiles liest die Profilliste und das zuletzt genutzte Profil.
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

// Running meldet, ob Brave des Nutzers läuft (Prozess mit der Binary, ohne sias-eigene Instanzen).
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

// RunningFor meldet, ob ein Brave-Hauptprozess mit diesem Datenverzeichnis läuft.
func RunningFor(dataDir string) bool { return len(MainPIDs(dataDir)) > 0 }

// MainPIDs liefert die Brave-Hauptprozesse (keine Renderer/Helfer) für ein Datenverzeichnis.
// Prozesse ohne --user-data-dir nutzen das Standardverzeichnis des Nutzers.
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

// parseCmdline wertet /proc/<pid>/cmdline aus. Chromium überschreibt den Prozesstitel und
// fasst dabei alle Argumente zu EINEM durch Leerzeichen getrennten String zusammen;
// beide Formen werden unterstützt.
func parseCmdline(raw []byte) (exe, userDataDir string, child, ok bool) {
	parts := strings.Split(strings.TrimRight(string(raw), "\x00"), "\x00")
	if len(parts) == 0 || parts[0] == "" {
		return "", "", false, false
	}
	if len(parts) > 1 {
		// Normale Form: exakt getrennte Argumente.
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
		// Umgeschriebener Prozesstitel: alles in einem String.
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

// stripTrailingURLs entfernt angehängte Positionsargumente (URLs), die im umgeschriebenen
// Prozesstitel nicht vom letzten Flag-Wert zu trennen sind.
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
