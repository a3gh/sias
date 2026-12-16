package persona

import (
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"sias/internal/compat"
	"strings"
	"testing"
)

// The test personas under testdata/personas are valid themselves and consistent as a set; the
// tests of the other packages build on them instead of on personas/.
func TestTestdataPersonasValid(t *testing.T) {
	t.Setenv("XDG_STATE_HOME", t.TempDir())
	ps, err := LoadDir(filepath.Join("..", "..", "testdata", "personas"))
	if err != nil {
		t.Fatal(err)
	}
	if len(ps) != 5 {
		t.Fatalf("%d Test-Personas, erwartet 5", len(ps))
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

func TestRepoPersonasValid(t *testing.T) {
	t.Setenv("XDG_STATE_HOME", t.TempDir()) // no generated base persona of the user
	dir := filepath.Join("..", "..", "personas")
	if _, err := os.Stat(dir); os.IsNotExist(err) {
		t.Skip("kein personas/ im Baum (öffentliches Repo: nur testdata/personas)")
	}
	ps, err := LoadDir(dir)
	if err != nil {
		t.Fatal(err)
	}
	if len(ps) == 0 {
		t.Fatal("personas/ ist leer")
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

func TestTopicFilterAhmad(t *testing.T) {
	p, err := Load(filepath.Join("..", "..", "testdata", "personas", "ohne-themenfilter.toml"))
	if err != nil {
		t.Fatal(err)
	}
	if p.TopicFilterActive() {
		t.Fatal("Themenfilter muss aus sein (F-X1d)")
	}
	q, _ := Load(filepath.Join("..", "..", "testdata", "personas", "test.toml"))
	if !q.TopicFilterActive() {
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
	for _, want := range []string{"fr", "languages summiert", "discovery", "max_depth", "ungültiges kind", "ungültige seite", "Gewichte"} {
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

// Old (German) and new keys load the same; cookies accepts both spellings.
func TestOldAndNewKeys(t *testing.T) {
	dir := t.TempDir()
	old := "[persona]\nid = \"a\"\nprofil = \"X\"\ncookies = \"akzeptieren\"\n[[bereich]]\nname = \"b\"\ngewicht = 1.0\nseiten = [\"example.com\"]\n"
	neu := "[persona]\nid = \"a\"\nprofile = \"X\"\ncookies = \"accept\"\n[[area]]\nname = \"b\"\nweight = 1.0\npages = [\"example.com\"]\n"
	var got []*Persona
	for i, src := range []string{old, neu} {
		f := filepath.Join(dir, fmt.Sprintf("p%d.toml", i))
		os.WriteFile(f, []byte(src), 0o600)
		p, err := Load(f)
		if err != nil {
			t.Fatal(err)
		}
		p.File = ""
		got = append(got, p)
	}
	if !reflect.DeepEqual(got[0], got[1]) {
		t.Fatalf("alt %+v\nneu %+v", got[0], got[1])
	}
	if got[1].Persona.Cookies != "akzeptieren" || got[1].Persona.Profile != "X" || got[1].Areas[0].Weight != 1 {
		t.Fatalf("falsch gelesen: %+v", got[1])
	}
}

// The files in the repository use the current (English) keys only.
func TestRepoFilesUseNewKeys(t *testing.T) {
	files, _ := filepath.Glob(filepath.Join("..", "..", "personas", "*.toml"))
	more, _ := filepath.Glob(filepath.Join("..", "..", "testdata", "personas", "*.toml"))
	files = append(files, more...)
	if len(more) < 5 {
		t.Fatalf("nur %d Dateien gefunden", len(files))
	}
	for _, f := range files {
		b, err := os.ReadFile(f)
		if err != nil {
			t.Fatal(err)
		}
		old, err := compat.TOMLUsesAliases(string(b), &Persona{})
		if err != nil || old {
			t.Errorf("%s: alte Schlüssel (%v)", filepath.Base(f), err)
		}
	}
}

func TestBraveLanguages(t *testing.T) {
	for in, want := range map[string]string{
		"de-DE,de;q=0.9,en;q=0.8":          "de-DE,de,en",
		"ar,en-US;q=0.9,en;q=0.8,de;q=0.7": "ar,en-US,en,de",
	} {
		p := &Persona{Persona: Meta{AcceptLanguage: in}}
		if got := p.BraveLanguages(); got != want {
			t.Errorf("%s → %s, erwartet %s", in, got, want)
		}
	}
}
