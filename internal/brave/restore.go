package brave

import (
	"errors"
	"path/filepath"
)

// RestoreUserProfile makes Brave open your profile at the next start and restore no noise
// windows (spec 3.3): in "Local State" last_used is set to a user profile, and the noise
// profiles are dropped from last_active_profiles. This only works while Brave is not running –
// a running Brave overwrites the file when it exits.
// noise: folder names of the noise profiles. Returns true if something changed.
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

// fixProfileState changes the "profile" section of Local State.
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
