package brave

import (
	"bytes"
	"os"
	"path/filepath"
	"regexp"
)

var buildRe = regexp.MustCompile(`(?m)^const BUILD = (\d+);`)

// LoadedWorker reads from a profile's script cache which extension script Brave last loaded
// there (read-only). The files on disk do not tell: Brave keeps the old script until the
// extension is reloaded. build: number in the loaded script, empty = nothing found; same: script
// equals script.
func LoadedWorker(dataDir, dir string, script []byte) (build string, same bool) {
	files, _ := filepath.Glob(filepath.Join(dataDir, dir, "Service Worker", "ScriptCache", "*_0"))
	var newest int64
	for _, f := range files {
		b, err := os.ReadFile(f)
		if err != nil {
			continue
		}
		m := buildRe.FindSubmatch(b)
		fi, err := os.Stat(f)
		if m == nil || err != nil || fi.ModTime().UnixNano() < newest {
			continue
		}
		newest = fi.ModTime().UnixNano()
		build, same = string(m[1]), bytes.Contains(b, script)
	}
	return build, same
}
