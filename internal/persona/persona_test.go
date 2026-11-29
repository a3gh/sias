package persona

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestRepoPersonasValid(t *testing.T) {
	ps, err := LoadDir(filepath.Join("..", "..", "personas"))
	if err != nil {
		t.Fatal(err)
	}
	if len(ps) != 9 {
		t.Fatalf("%d Personas, erwartet 9", len(ps))
	}
	for _, e := range ValidateSet(ps) {
		t.Error(e)
	}
	for _, p := range ps {
		for _, e := range p.Validate() {
			t.Errorf("%s: %v", p.Persona.ID, e)
		}
	}
}

func TestThemenfilterAhmad(t *testing.T) {
	p, err := Load(filepath.Join("..", "..", "personas", "ahmad.toml"))
	if err != nil {
		t.Fatal(err)
	}
	if p.ThemenfilterAktiv() {
		t.Fatal("Ahmad: Themenfilter muss aus sein (F-X1d)")
	}
	q, _ := Load(filepath.Join("..", "..", "personas", "jonas.toml"))
	if !q.ThemenfilterAktiv() {
		t.Fatal("Standard muss Themenfilter an sein")
	}
}

func TestValidateErrors(t *testing.T) {
	dir := t.TempDir()
	f := filepath.Join(dir, "x.toml")
	os.WriteFile(f, []byte(`
[persona]
id = "x"
profil = "X"
sprachen = { de = 0.5, fr = 0.2 }
accept_language = "de"
[entdeckung]
stammseiten = 0.5
neu_im_thema = 0.1
abdriften = 0.1
max_tiefe = 0
[[bereich]]
name = "a"
art = "hobby"
gewicht = 0.4
seiten = ["https://example.com"]
`), 0o600)
	p, err := Load(f)
	if err != nil {
		t.Fatal(err)
	}
	errs := p.Validate()
	joined := ""
	for _, e := range errs {
		joined += e.Error() + "\n"
	}
	for _, want := range []string{"fr", "sprachen summiert", "entdeckung", "max_tiefe", "ungültige art", "ungültige seite", "Gewichte"} {
		if !strings.Contains(joined, want) {
			t.Errorf("Fehler zu %q fehlt in:\n%s", want, joined)
		}
	}
}

func TestUnknownFieldRejected(t *testing.T) {
	dir := t.TempDir()
	f := filepath.Join(dir, "y.toml")
	os.WriteFile(f, []byte("[persona]\nid = \"y\"\ntippfehler = 1\n"), 0o600)
	if _, err := Load(f); err == nil || !strings.Contains(err.Error(), "unbekannte Felder") {
		t.Fatalf("unbekanntes Feld nicht erkannt: %v", err)
	}
}
