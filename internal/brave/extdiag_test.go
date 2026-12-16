package brave

import (
	"os"
	"path/filepath"
	"reflect"
	"testing"
)

func TestDiagnoseExtension(t *testing.T) {
	dd := t.TempDir()
	live := t.TempDir()
	gone := filepath.Join(dd, "deleted", "extension")
	write := func(dir, prefs string) {
		_ = os.MkdirAll(filepath.Join(dd, dir), 0o700)
		if err := os.WriteFile(filepath.Join(dd, dir, "Preferences"), []byte(prefs), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	// Profile 1: only the old extension from a deleted folder plus a live unpacked one.
	write("Profile 1", `{"extensions":{"settings":{
		"old":{"location":4,"path":"`+gone+`"},
		"dev":{"location":4,"path":"`+live+`"},
		"store":{"location":1,"path":"store/1.0"}}}}`)
	// Default: the new extension, loaded in the wrong profile.
	write("Default", `{"extensions":{"settings":{"new":{"location":4,"path":"`+live+`"}}}}`)
	// Profile 3: the new extension, switched off.
	write("Profile 3", `{"extensions":{"settings":{"new":{"location":4,"disable_reasons":[1]}}}}`)
	profs := []Profile{{"Default", "Privat"}, {"Profile 1", "Freizeit"}, {"Profile 3", ""}}

	d := DiagnoseExtension(dd, "Profile 1", "new", profs)
	if d.Registered || d.Disabled {
		t.Errorf("registriert/aus: %+v", d)
	}
	if !reflect.DeepEqual(d.Elsewhere, []string{"Privat", "Profile 3"}) {
		t.Errorf("anderswo: %v", d.Elsewhere)
	}
	if !reflect.DeepEqual(d.Orphans, []string{gone}) {
		t.Errorf("verwaist: %v", d.Orphans)
	}
	if d.Saved.IsZero() {
		t.Error("Speicherzeit fehlt")
	}

	d = DiagnoseExtension(dd, "Profile 3", "new", profs)
	if !d.Registered || !d.Disabled {
		t.Errorf("Profile 3: %+v", d)
	}
	if d := DiagnoseExtension(dd, "Profile 9", "new", profs); !d.Saved.IsZero() || d.Registered {
		t.Errorf("fehlendes Profil: %+v", d)
	}
}
