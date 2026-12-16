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
		if got, err := nameIn(b); err != nil || got != c.want {
			t.Errorf("%s: %s statt %s", c.name, got, c.want)
		}
	}
}

// Acceptance 4: sias kill must find the daemon under the new name too.
func TestIsDaemonBothNames(t *testing.T) {
	for cl, want := range map[string]bool{
		"/home/u/Projects/sias/bin/sias\x00run\x00":                                     true,
		"/home/u/.local/lib/reading-helper/reading-helper\x00run\x00":                   true,
		"/home/u/.local/lib/reading-helper/reading-helper\x00drive\x00jonas\x00":        true,
		"/home/u/.local/lib/reading-helper/reading-helper\x00status\x00":                false,
		"/home/u/.local/lib/reading-helper/reading-helper\x00chrome-extension://x/\x00": false,
		"/usr/bin/other\x00run\x00":                                                     false,
		"/home/u/.local/lib/page-saver/page-saver\x00run\x00":                           true, // own name
		"/home/u/.local/lib/page-saver/other\x00run\x00":                                false,
		"/opt/lib/page-saver/page-saver\x00run\x00":                                     false,
	} {
		if got := isDaemon([]byte(cl)); got != want {
			t.Errorf("isDaemon(%q) = %v, erwartet %v", cl, got, want)
		}
	}
}

// Free installation names (roadmap step 2): own name, the developer's layout, two markers.
func TestNameFree(t *testing.T) {
	b := t.TempDir()
	mk := func(n string, marker bool) {
		_ = os.MkdirAll(filepath.Join(b, n), 0o700)
		if marker {
			_ = os.WriteFile(filepath.Join(b, n, MarkerFor(n)), []byte(`{"old_program":"x"}`), 0o600)
		}
	}
	mk(OldName, false)
	mk("other-app", false)
	mk("page-saver", true)
	if n, err := nameIn(b); err != nil || n != "page-saver" {
		t.Fatalf("own name: %q %v", n, err)
	}
	mk(NewName, true)
	if _, err := nameIn(b); err == nil {
		t.Fatal("two markers must be an error")
	}
	// Dir must refuse instead of creating a folder.
	t.Setenv("XDG_STATE_HOME", b)
	if _, err := Dir(); err == nil {
		t.Fatal("Dir with two markers")
	}
	if Name() != OldName || Moved() {
		t.Fatal("unclear name must not count as moved")
	}
	// The developer's layout: reading-helper with the marker (JSON content) and an old sias folder.
	_ = os.Remove(filepath.Join(b, "page-saver", MarkerFor("page-saver")))
	if n, err := Resolve(); err != nil || n != NewName || !Moved() {
		t.Fatalf("developer layout: %q %v", n, err)
	}
	if d, err := Dir(); err != nil || d != filepath.Join(b, NewName) {
		t.Fatalf("Dir: %q %v", d, err)
	}
}

func TestCheckNameSlug(t *testing.T) {
	for _, n := range []string{"page-saver", "tab-notes2", "abc"} {
		if err := CheckName(n); err != nil {
			t.Errorf("%s: %v", n, err)
		}
	}
	for _, n := range []string{"sias", "reading-helper", "my-sias", "ab", "-abc", "Page", "a b", "äbc", ""} {
		if CheckName(n) == nil {
			t.Errorf("%q accepted", n)
		}
	}
	for in, want := range map[string]string{"Reading Helper": "reading-helper", "Page Saver!": "page-saver",
		"  Tab  Notes ": "tab-notes", "Lesezeichen Plus": "lesezeichen-plus", "Übersetzer": "uebersetzer"} {
		if got := Slug(in); got != want {
			t.Errorf("Slug(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestMarkerFor(t *testing.T) {
	if MarkerFor(NewName) != ".installiert" {
		t.Error("older installations must keep their marker")
	}
	a, b := MarkerFor("page-saver"), MarkerFor("tab-notes")
	if a == b || a == Marker || len(a) != 11 || a[0] != '.' || MarkerFor("page-saver") != a {
		t.Errorf("markers %q %q", a, b)
	}
	// The fixed marker in a folder with another name does not count.
	base := t.TempDir()
	_ = os.MkdirAll(filepath.Join(base, "page-saver"), 0o700)
	_ = os.WriteFile(filepath.Join(base, "page-saver", Marker), nil, 0o600)
	if n, _ := nameIn(base); n != OldName {
		t.Errorf("fixed marker under own name counted: %s", n)
	}
}
