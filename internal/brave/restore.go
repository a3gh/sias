package brave

import (
	"errors"
	"path/filepath"
)

// RestoreUserProfile sorgt dafür, dass Brave beim nächsten Start dein Profil öffnet und keine
// Rausch-Fenster wiederherstellt (Pflichtenheft 3.3): In „Local State“ wird last_used auf ein
// Nutzerprofil gesetzt, und die Rausch-Profile fallen aus last_active_profiles. Das geht nur bei
// beendetem Brave – ein laufendes Brave überschreibt die Datei beim Beenden.
// noise: Ordnernamen der Rausch-Profile. Rückgabe: true, wenn etwas geändert wurde.
func RestoreUserProfile(dataDir string, noise []string) (bool, error) {
	if RunningFor(dataDir) {
		return false, errors.New("Brave läuft")
	}
	changed := false
	err := patchJSON(filepath.Join(dataDir, "Local State"), func(m map[string]any) error {
		changed = fixProfileState(obj(m, "profile"), noise)
		if !changed {
			return errUnchanged
		}
		return nil
	})
	if errors.Is(err, errUnchanged) {
		return false, nil
	}
	return changed, err
}

var errUnchanged = errors.New("unverändert")

// fixProfileState ändert den Abschnitt "profile" von Local State.
func fixProfileState(p map[string]any, noise []string) bool {
	isNoise := map[string]bool{}
	for _, n := range noise {
		isNoise[n] = true
	}
	var active []any
	removed := false
	if lo, ok := p["last_active_profiles"].([]any); ok {
		for _, x := range lo {
			if s, _ := x.(string); isNoise[s] {
				removed = true
				continue
			}
			active = append(active, x)
		}
	}
	last, _ := p["last_used"].(string)
	if !isNoise[last] && last != "" && !removed {
		return false
	}
	user := last
	if isNoise[user] || user == "" {
		user = ""
		for _, x := range active {
			if s, _ := x.(string); s != "" {
				user = s
				break
			}
		}
		if user == "" {
			ic, _ := p["info_cache"].(map[string]any)
			if _, ok := ic[DefaultProfile]; ok || ic == nil {
				user = DefaultProfile
			} else {
				for dir := range ic {
					if !isNoise[dir] && (user == "" || dir < user) {
						user = dir
					}
				}
			}
		}
	}
	if user == "" {
		return false
	}
	p["last_used"] = user
	if _, ok := p["last_active_profiles"]; ok || removed {
		if len(active) == 0 {
			active = []any{user}
		}
		p["last_active_profiles"] = active
	}
	return true
}
