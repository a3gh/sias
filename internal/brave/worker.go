package brave

import (
	"bytes"
	"os"
	"path/filepath"
	"regexp"
)

var buildRe = regexp.MustCompile(`(?m)^const BUILD = (\d+);`)

// LoadedWorker liest aus dem Skript-Speicher eines Profils, welches Skript der Erweiterung Brave
// dort zuletzt geladen hat (nur lesend). Die Dateien auf der Platte sagen das nicht: Brave behält
// das alte Skript, bis die Erweiterung neu geladen wird. build: Nummer im geladenen Skript, leer
// = nichts gefunden; same: Skript gleicht script.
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
