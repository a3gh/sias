package brave

import (
	"encoding/json"
	"os"
	"path/filepath"
	"sort"
	"time"
)

// ExtDiag explains why an extension is (not) usable in a profile. Read-only; built for the self
// test after 16.12.2026, when the new extension was missing and the plain "missing" gave no clue
// whether Brave had not saved yet, the extension sat in another profile or the old one was still
// registered.
type ExtDiag struct {
	Registered bool      // id is in extensions.settings of the profile
	Disabled   bool      // registered, but with disable_reasons
	Elsewhere  []string  // display names (or folders) of other profiles where id is registered
	Orphans    []string  // unpacked extensions in the profile whose folder no longer exists (paths)
	Saved      time.Time // when Brave last wrote the profile's Preferences (zero if unreadable)
}

// DiagnoseExtension inspects profile dir and all other profiles in profs for extension id.
func DiagnoseExtension(dataDir, dir, id string, profs []Profile) ExtDiag {
	var d ExtDiag
	pf := filepath.Join(dataDir, dir, "Preferences")
	if fi, err := os.Stat(pf); err == nil {
		d.Saved = fi.ModTime()
	}
	if p, err := readPrefs(pf); err == nil {
		ext, _ := get(p, "extensions.settings").(map[string]any)
		if _, ok := ext[id].(map[string]any); ok {
			d.Registered = true
			d.Disabled = !HasExtension(dataDir, dir, id)
		}
		for eid, v := range ext {
			e, _ := v.(map[string]any)
			if eid == id || !unpacked(e) {
				continue
			}
			path, _ := e["path"].(string)
			if path == "" || !filepath.IsAbs(path) {
				continue
			}
			if _, err := os.Stat(path); os.IsNotExist(err) {
				d.Orphans = append(d.Orphans, path)
			}
		}
		sort.Strings(d.Orphans)
	}
	for _, o := range profs {
		if o.Dir == dir || !ExtensionInstalled(dataDir, o.Dir, id) {
			continue
		}
		name := o.Name
		if name == "" {
			name = o.Dir
		}
		d.Elsewhere = append(d.Elsewhere, name)
	}
	sort.Strings(d.Elsewhere)
	return d
}

// unpacked: loaded via "Load unpacked" (location 4 = UNPACKED, 8 = COMMAND_LINE).
func unpacked(e map[string]any) bool {
	loc, _ := e["location"].(json.Number)
	return loc.String() == "4" || loc.String() == "8"
}
