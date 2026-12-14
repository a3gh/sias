package identity

import (
	"os"
	"path/filepath"
	"testing"
)

// The key that stood in extension/manifest.json gives the ID Brave shows for the extension.
func TestDefaultIDFromKey(t *testing.T) {
	id, err := IDFromKey(Default.Key)
	if err != nil {
		t.Fatal(err)
	}
	if id != "encejepfeoefekmmfcnpcaejjlhemdnb" {
		t.Fatalf("ID %s", id)
	}
	if err := Default.Check(); err != nil {
		t.Fatal(err)
	}
}

func TestGenerate(t *testing.T) {
	seen := map[string]bool{}
	for i := 0; i < 3; i++ {
		id, err := Generate()
		if err != nil {
			t.Fatal(err)
		}
		if seen[id.ExtensionID] || id.ExtensionID == Default.ExtensionID || len(id.ExtensionID) != 32 {
			t.Fatalf("ID %q", id.ExtensionID)
		}
		seen[id.ExtensionID] = true
	}
}

func TestCheck(t *testing.T) {
	for _, mod := range []func(*Identity){
		func(i *Identity) { i.ExtensionID = "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa" },
		func(i *Identity) { i.HostName = "Com.x" },
		func(i *Identity) { i.HostName = ".x" },
		func(i *Identity) { i.HostName = "a..b" },
		func(i *Identity) { i.Name = "" },
		func(i *Identity) { i.Name = "<b>" },
		func(i *Identity) { i.Key = "!!" },
	} {
		id := Default
		mod(&id)
		if id.Check() == nil {
			t.Errorf("angenommen: %+v", id)
		}
	}
}

func TestSaveLoad(t *testing.T) {
	t.Setenv("XDG_STATE_HOME", t.TempDir())
	if id, exists, err := Load(); err != nil || exists || id != Default {
		t.Fatalf("ohne Datei: %v %v %v", id, exists, err)
	}
	id, err := Generate()
	if err != nil {
		t.Fatal(err)
	}
	if err := Save(id); err != nil {
		t.Fatal(err)
	}
	got, exists, err := Load()
	if err != nil || !exists || got != id {
		t.Fatalf("gelesen: %v %v %v", got, exists, err)
	}
	if err := Save(Default); err == nil {
		t.Fatal("bestehende Identität überschrieben")
	}
	f, _ := File()
	os.WriteFile(f, []byte(`{"key":"x"}`), 0o600)
	if got, _, err := Load(); err == nil || got != Default {
		t.Fatalf("defekte Datei: %v %v", got, err)
	}
	if filepath.Base(f) != "identity.json" {
		t.Fatal(f)
	}
}
