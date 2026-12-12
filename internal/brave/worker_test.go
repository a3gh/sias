package brave

import (
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestLoadedWorker(t *testing.T) {
	dd := t.TempDir()
	if b, _ := LoadedWorker(dd, "Profile 1", nil); b != "" {
		t.Fatalf("leeres Profil: Build %q", b)
	}
	d := filepath.Join(dd, "Profile 1", "Service Worker", "ScriptCache")
	if err := os.MkdirAll(d, 0o700); err != nil {
		t.Fatal(err)
	}
	write := func(name, body string, age time.Duration) {
		f := filepath.Join(d, name)
		if err := os.WriteFile(f, []byte("kopf\x00"+body+"\x00ende"), 0o600); err != nil {
			t.Fatal(err)
		}
		at := time.Now().Add(-age)
		if err := os.Chtimes(f, at, at); err != nil {
			t.Fatal(err)
		}
	}
	old, cur := "\nconst BUILD = 35; // x\nalt();\n", "\nconst BUILD = 36; // x\nneu();\n"
	write("a_0", old, time.Hour)
	write("z_0", "fremdes Skript", 0)
	if b, same := LoadedWorker(dd, "Profile 1", []byte(cur)); b != "35" || same {
		t.Fatalf("altes Skript: %q %v", b, same)
	}
	write("b_0", cur, 0)
	if b, same := LoadedWorker(dd, "Profile 1", []byte(cur)); b != "36" || !same {
		t.Fatalf("neues Skript: %q %v", b, same)
	}
}
