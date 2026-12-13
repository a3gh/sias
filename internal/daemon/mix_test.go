package daemon

import (
	"math/rand/v2"
	"os"
	"path/filepath"
	"testing"

	"sias/internal/bridge"
)

func TestPickPersona(t *testing.T) {
	dd := t.TempDir()
	t.Setenv("SIAS_BRAVE_DATA", dd)
	write := func(rel, s string) {
		p := filepath.Join(dd, rel)
		if err := os.MkdirAll(filepath.Dir(p), 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(s), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	write("Local State", `{"profile":{"info_cache":{"Default":{"name":"Personal"},
		"Profile 1":{"name":"Freizeit"},"Profile 2":{"name":"Projekte"},"Profile 3":{"name":"Privat"}}}}`)
	ext := `{"extensions":{"settings":{"` + bridge.ExtensionID + `":{"location":4}}}}`
	write("Profile 1/Preferences", ext)
	write("Profile 2/Preferences", `{}`) // Erweiterung fehlt
	write("Profile 3/Preferences", ext)

	skipped := map[string]bool{}
	rng := rand.New(rand.NewPCG(1, 2))
	counts := map[string]int{}
	for i := 0; i < 300; i++ {
		p, dir, err := PickPersona(rng, "../../testdata/personas", map[string]float64{"test": 1, "zweitprofil": 5, "erwachsen": 5, "arabisch": 5},
			func(id string, err error) { skipped[id] = true })
		if err != nil {
			t.Fatal(err)
		}
		if dir != "Profile 1" {
			t.Fatalf("%s in %s", p.Persona.ID, dir)
		}
		counts[p.Persona.ID]++
	}
	if counts["test"] != 300 {
		t.Fatalf("Wahl %v", counts)
	}
	// zweitprofil: Erweiterung fehlt; erwachsen: Erwachsenen-Anteil; arabisch: kein Profil.
	for _, id := range []string{"zweitprofil", "erwachsen", "arabisch"} {
		if !skipped[id] {
			t.Errorf("%s nicht ausgeschlossen", id)
		}
	}
	if _, _, err := PickPersona(rng, "../../testdata/personas", map[string]float64{"zweitprofil": 1}, func(string, error) {}); err == nil {
		t.Error("Mischung ohne geeignete Persona ohne Fehler")
	}
}
