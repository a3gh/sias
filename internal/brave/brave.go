// Package brave findet die installierte Brave-Binary und liest Profilinformationen (nur lesend).
package brave

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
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
	cfg, err := os.UserConfigDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(cfg, "BraveSoftware", "Brave-Browser"), nil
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
