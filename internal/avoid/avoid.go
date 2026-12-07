// Package avoid merkt Hosts, die das Rauschen eine Weile meiden soll, über Sitzungen hinweg:
// Seiten mit Captcha oder Sperrseite („blocked by network security“, Pflichtenheft 7.4). Ein
// Mensch, der geblockt wurde, versucht es nicht alle paar Minuten wieder. Gespeichert werden
// nur Hosts der Rausch-Personas, nie etwas aus deinem Verlauf.
package avoid

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"time"
)

// For: so lange wird ein Host gemieden.
const For = 24 * time.Hour

func path(dir string) string { return filepath.Join(dir, "gemieden.json") }

// Load liefert die Hosts, die zur Zeit now noch gemieden werden (Host → bis).
func Load(dir string, now time.Time) (map[string]time.Time, error) {
	m := map[string]time.Time{}
	b, err := os.ReadFile(path(dir))
	if errors.Is(err, os.ErrNotExist) {
		return m, nil
	}
	if err != nil {
		return m, err
	}
	if err := json.Unmarshal(b, &m); err != nil {
		return map[string]time.Time{}, err
	}
	for h, until := range m {
		if !until.After(now) {
			delete(m, h)
		}
	}
	return m, nil
}

// Add meidet host ab now für For.
func Add(dir, host string, now time.Time) error {
	m, err := Load(dir, now)
	if err != nil {
		m = map[string]time.Time{}
	}
	m[strings.ToLower(host)] = now.Add(For)
	b, err := json.Marshal(m)
	if err != nil {
		return err
	}
	tmp := path(dir) + ".tmp"
	if err := os.WriteFile(tmp, b, 0o600); err != nil {
		return err
	}
	return os.Rename(tmp, path(dir))
}
