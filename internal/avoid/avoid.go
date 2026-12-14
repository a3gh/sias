// Package avoid remembers hosts the noise should avoid for a while, across sessions: pages
// with a captcha or block page ("blocked by network security", spec 7.4). A human who was
// blocked does not try again every few minutes. Only hosts of the noise personas are stored,
// never anything from your history.
package avoid

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"time"
)

// For: how long a host is avoided.
const For = 24 * time.Hour

func path(dir string) string { return filepath.Join(dir, "gemieden.json") }

// Load returns the hosts still avoided at time now (host → until).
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

// Add avoids host from now for For.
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
