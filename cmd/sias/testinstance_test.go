package main

import (
	"bytes"
	"os"
	"path/filepath"
	"testing"

	"sias/extension"
	"sias/internal/identity"
)

// The test instance's copy must carry this installation's identity, also when it is taken from
// the working tree's extension/ (which carries the default identity).
func TestSyncTestExtensionIdentity(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("XDG_STATE_HOME", filepath.Join(home, ".local", "state"))
	t.Setenv("XDG_DATA_HOME", filepath.Join(home, ".local", "share"))
	t.Setenv("XDG_CONFIG_HOME", filepath.Join(home, ".config"))
	t.Setenv("XDG_RUNTIME_DIR", t.TempDir())
	identity.Forget()
	defer identity.Forget()
	id, err := identity.Generate()
	if err != nil {
		t.Fatal(err)
	}
	if err := identity.Save(id); err != nil {
		t.Fatal(err)
	}

	for _, fromTree := range []bool{false, true} {
		wd := t.TempDir()
		if fromTree {
			raw, _, err := extension.Raw()
			if err != nil {
				t.Fatal(err)
			}
			_ = os.MkdirAll(filepath.Join(wd, "extension"), 0o700)
			for n, b := range raw {
				if err := os.WriteFile(filepath.Join(wd, "extension", n), b, 0o600); err != nil {
					t.Fatal(err)
				}
			}
		}
		t.Chdir(wd)
		dd := filepath.Join(t.TempDir(), "test-brave")
		if err := syncTestExtension(dd); err != nil {
			t.Fatal(err)
		}
		for _, f := range []string{"manifest.json", "background.js", "park.html"} {
			b, err := os.ReadFile(filepath.Join(testExtDir(dd), f))
			if err != nil {
				t.Fatal(err)
			}
			if bytes.Contains(b, []byte(identity.Default.Name)) || bytes.Contains(b, []byte(identity.Default.HostName)) {
				t.Errorf("Arbeitsbaum %v: %s trägt noch die Standard-Identität", fromTree, f)
			}
		}
		m, _ := os.ReadFile(filepath.Join(testExtDir(dd), "manifest.json"))
		if !bytes.Contains(m, []byte(id.Key)) {
			t.Errorf("Arbeitsbaum %v: Schlüssel der Installation fehlt", fromTree)
		}
	}
}
