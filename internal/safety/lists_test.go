package safety

import (
	"os"
	"path/filepath"
	"testing"

	"sias/internal/persona"
)

func TestCheckPersonasAndFormats(t *testing.T) {
	dir := t.TempDir()
	list := "# Kommentar\n0.0.0.0 bad.example\n||evil.example^\n*.wild.example\nreddit.com\ncom\n"
	if err := os.WriteFile(filepath.Join(dir, "x.txt"), []byte(list), 0o600); err != nil {
		t.Fatal(err)
	}
	p, err := persona.Load("../../testdata/personas/test.toml")
	if err != nil {
		t.Fatal(err)
	}
	hits, hosts, entries, err := CheckPersonas([]*persona.Persona{p}, dir)
	if err != nil {
		t.Fatal(err)
	}
	if entries != 4 { // „com“ allein wird nicht übernommen
		t.Errorf("%d Einträge", entries)
	}
	if hosts < 40 {
		t.Errorf("nur %d Hosts geprüft", hosts)
	}
	if len(hits) == 0 {
		t.Fatal("reddit.com nicht gefunden")
	}
	for _, h := range hits {
		if h.Eintrag != "reddit.com" {
			t.Errorf("falscher Treffer %+v", h)
		}
	}
	m, _ := loadCached(dir)
	for _, h := range []string{"bad.example", "evil.example", "wild.example"} {
		if !m[h] {
			t.Errorf("%s fehlt", h)
		}
	}
	// Filter: gesperrte Startseiten fallen aus der Positivliste.
	f, err := New(p, dir)
	if err != nil {
		t.Fatal(err)
	}
	if f.CheckURL("https://www.reddit.com/r/WebGames/") == nil {
		t.Error("gesperrter Host erlaubt")
	}
}
