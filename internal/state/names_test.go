package state

import (
	"os"
	"path/filepath"
	"testing"
)

func TestNameIn(t *testing.T) {
	for _, c := range []struct {
		name    string
		old, nw bool
		marker  bool
		want    string
	}{
		{"keiner", false, false, false, OldName},
		{"nur alt", true, false, false, OldName},
		{"neu ohne Marker (angelegt, nicht umgezogen)", true, true, false, OldName},
		{"nur neu", false, true, true, NewName},
		{"beide, Umzug fertig", true, true, true, NewName},
	} {
		b := t.TempDir()
		if c.old {
			_ = os.MkdirAll(filepath.Join(b, OldName), 0o700)
		}
		if c.nw {
			_ = os.MkdirAll(filepath.Join(b, NewName), 0o700)
		}
		if c.marker {
			_ = os.WriteFile(filepath.Join(b, NewName, Marker), nil, 0o600)
		}
		if got := nameIn(b); got != c.want {
			t.Errorf("%s: %s statt %s", c.name, got, c.want)
		}
	}
}

// Abnahme 4: sias kill muss den Daemon auch unter dem neuen Namen finden.
func TestIsDaemonBothNames(t *testing.T) {
	for cl, want := range map[string]bool{
		"/home/u/Projects/sias/bin/sias\x00run\x00":                                     true,
		"/home/u/.local/lib/reading-helper/reading-helper\x00run\x00":                   true,
		"/home/u/.local/lib/reading-helper/reading-helper\x00drive\x00jonas\x00":        true,
		"/home/u/.local/lib/reading-helper/reading-helper\x00status\x00":                false,
		"/home/u/.local/lib/reading-helper/reading-helper\x00chrome-extension://x/\x00": false,
		"/usr/bin/other\x00run\x00":                                                     false,
	} {
		if got := isDaemon([]byte(cl)); got != want {
			t.Errorf("isDaemon(%q) = %v, erwartet %v", cl, got, want)
		}
	}
}
