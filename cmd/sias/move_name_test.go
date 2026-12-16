package main

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"sias/internal/state"
)

// A fresh installation moved under its own name leaves neither "sias" nor "reading-helper" in the
// files it writes (roadmap step 2). Runs entirely in a test folder; systemctl is never called.
func TestMoveOwnName(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	for k, v := range map[string]string{"XDG_STATE_HOME": ".local/state", "XDG_DATA_HOME": ".local/share",
		"XDG_CONFIG_HOME": ".config", "XDG_CACHE_HOME": ".cache", "SIAS_BRAVE_DATA": "brave"} {
		t.Setenv(k, filepath.Join(home, v))
	}
	t.Setenv("SIAS_CONFIG", filepath.Join(home, ".config", "none.toml"))
	pers, _ := filepath.Abs("../../personas")
	t.Setenv("SIAS_PERSONAS", pers)
	_ = os.MkdirAll(filepath.Join(home, "brave"), 0o700)
	_ = os.WriteFile(filepath.Join(home, "brave", "Local State"), []byte("{}"), 0o600)

	noSias := func(step string) {
		t.Helper()
		if _, err := os.Stat(filepath.Join(home, ".local", "state", state.OldName)); err == nil {
			t.Fatalf("after %s: state folder %q exists", step, state.OldName)
		}
	}
	// The steps as a new user takes them: list, identity, own extension name, install.
	steps := setupSteps() // reading commands create the state folder ("sias")
	for _, s := range steps {
		if s.ID == "identity" {
			if err := s.run(); err != nil {
				t.Fatal(err)
			}
		}
	}
	noSias("identity")
	_ = setupSteps()
	noSias("listing")
	if err := setupName([]string{"Page Saver"}, true); err != nil {
		t.Fatal(err)
	}
	noSias("name")
	if n, moved, _ := state.Status(); n != "page-saver" || moved {
		t.Fatalf("pending: %q %v", n, moved)
	}
	name, err := moveName("")
	if err != nil || name != "page-saver" {
		t.Fatalf("moveName: %q %v", name, err)
	}
	if _, err := moveName("reading-helper"); err == nil {
		t.Fatal("reading-helper accepted for a new installation")
	}
	p, err := planMove(name)
	if err != nil {
		t.Fatal(err)
	}
	r := &moveReport{}
	if err := applyMove(p, r, func(...any) {}); err != nil {
		t.Fatal(err)
	}
	if n, moved, err := state.Status(); err != nil || n != "page-saver" || !moved {
		t.Fatalf("after the move: %q %v %v", n, moved, err)
	}
	noSias("move")
	if _, err := os.Stat(filepath.Join(home, ".local", "state", name, state.PendingFor(name))); err == nil {
		t.Error("pending file left after the move")
	}
	if _, err := moveName("other-name"); err == nil {
		t.Fatal("renaming an installation accepted")
	}
	// No file name and no text file may carry the public names (the program itself and the
	// marker, which records the old program path, excepted).
	prog := filepath.Join(home, ".local", "lib", name, name)
	_ = filepath.Walk(home, func(path string, fi os.FileInfo, err error) error {
		if err != nil || path == prog {
			return nil
		}
		rel, _ := filepath.Rel(home, path)
		if fi.Name() == state.Marker {
			t.Errorf("fixed marker %s", rel)
		}
		for _, bad := range []string{"sias", "reading-helper", "reading helper", "reading.helper"} {
			if strings.Contains(strings.ToLower(rel), bad) {
				t.Errorf("path %s contains %q", rel, bad)
			}
			// Open: the extension's code mentions sias in comments, one error text and one
			// variable name (extension/*.js, *.html); changing it means a new build
			// (OPEN-SOURCE.md 1.2). Its file names are checked above.
			if !fi.IsDir() && fi.Name() != state.MarkerFor(name) && filepath.Base(filepath.Dir(path)) != "extension" {
				b, _ := os.ReadFile(path)
				if bytes.Contains(bytes.ToLower(b), []byte(bad)) {
					t.Errorf("file %s contains %q", rel, bad)
				}
			}
		}
		return nil
	})
}
