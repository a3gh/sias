package basis

import (
	"os"
	"path/filepath"
	"reflect"
	"sias/internal/compat"
	"strings"
	"testing"
	"time"

	"sias/internal/persona"
	"sias/internal/safety"
)

func catalog(t *testing.T) *Catalog {
	t.Helper()
	k, err := LoadCatalog()
	if err != nil {
		t.Fatal(err)
	}
	return k
}

// Every domain belongs to exactly one category, otherwise classification would depend on order.
func TestCatalogUnique(t *testing.T) {
	k := catalog(t)
	if len(k.Categories) < 12 {
		t.Fatalf("nur %d Kategorien", len(k.Categories))
	}
	owner := map[string]string{}
	names := map[string]bool{}
	for _, c := range k.Categories {
		if names[c.Name] {
			t.Errorf("Kategorie %q doppelt", c.Name)
		}
		names[c.Name] = true
		if c.Name == "abschweifung" {
			t.Error("„abschweifung“ ist für die feste Abschweifung reserviert")
		}
		hosts := map[string]bool{}
		for _, s := range append(append([]string(nil), c.Pages...), c.DetectDomains...) {
			hosts[bareHost(s)] = true
		}
		for h := range hosts {
			if o, ok := owner[h]; ok {
				t.Errorf("Domain %s in %s und %s", h, o, c.Name)
			}
			owner[h] = c.Name
			if k.isNeutral(h) {
				t.Errorf("Domain %s (%s) ist zugleich neutral", h, c.Name)
			}
		}
		if len(c.Pages) < 6 || len(c.DetectWords) < 8 || len(c.Topics) == 0 || len(c.Searches["de"]) == 0 {
			t.Errorf("Kategorie %q zu dünn", c.Name)
		}
		for _, w := range c.DetectWords {
			if w != strings.ToLower(w) {
				t.Errorf("%s: Wort %q nicht klein geschrieben", c.Name, w)
			}
		}
	}
}

// All catalogue pages must be valid as a persona and pass the safety filter; the catalogue
// contains no adult platforms.
func TestCatalogSafe(t *testing.T) {
	k := catalog(t)
	p := CatalogPersona(k)
	if errs := p.Validate(); len(errs) > 0 {
		t.Fatal(errs)
	}
	f, err := safety.New(p, "")
	if err != nil {
		t.Fatal(err)
	}
	for _, b := range p.Areas {
		for _, s := range b.Pages {
			if err := f.CheckURL("https://" + s); err != nil {
				t.Errorf("%s: Seite %s: %v", b.Name, s, err)
			}
		}
	}
}

func TestClassify(t *testing.T) {
	k := catalog(t)
	name := func(i int) string {
		switch i {
		case ignored:
			return "ignorieren"
		case other:
			return "sonstige"
		}
		return k.Categories[i].Name
	}
	cases := []struct{ host, title, want string }{
		{"www.kicker.de", "irgendwas", "sport"},
		{"m.kicker.de", "", "sport"},
		{"wiki.archlinux.org", "PipeWire - ArchWiki", "linux-opensource"},
		{"www.youtube.com", "Sauerteig Brot backen für Anfänger - YouTube", "kochen"},
		{"www.youtube.com", "Lustiges Video", "sonstige"},
		{"search.brave.com", "bundesliga tabelle - Brave Search", "sport"},
		{"de.wikipedia.org", "Schwarzes Loch – Wikipedia", "sonstige"},
		{"blog.example.org", "Mein neuer ThinkPad im Test: Akku und Display", "technik-hardware"},
		{"example.org", "Golang: context mit Timeout", "softwareentwicklung"},
		{"localhost", "Dev Server", "ignorieren"},
		{"192.168.1.1", "Router", "ignorieren"},
		{"intranet", "Start", "ignorieren"},
	}
	for _, c := range cases {
		if got := name(k.Classify(c.host, c.title)); got != c.want {
			t.Errorf("Classify(%q, %q) = %s, erwartet %s", c.host, c.title, got, c.want)
		}
	}
}

// history creates a synthetic history with its own domains that are not in the catalogue.
func history(c *Counter) {
	day := time.Date(2026, 11, 1, 10, 0, 0, 0, time.Local)
	for d := range 40 {
		t := day.AddDate(0, 0, d)
		for r := range 5 { // a reload counts only once
			c.Add(t.Add(time.Duration(r)*time.Minute), "https://forum.meine-privatseite.example/thread/1", "Debian Kernel Update hängt")
		}
		c.Add(t, "https://www.kicker.de/bundesliga/tabelle", "Tabelle")
		c.Add(t, "https://search.brave.com/search?q=etf+sparplan", "etf sparplan - Brave Search")
		c.Add(t, "https://www.geheim-hobby.example/", "Startseite")
		if d%2 == 0 {
			c.Add(t, "https://www.chefkoch.de/rezepte/1", "Rezept")
			c.Add(t, "https://www.google.de/search?q=wetter", "wetter - Google Suche")
		}
		c.Add(t, "file:///home/x/a.html", "lokal")
		c.Add(t, "chrome-extension://abc/x.html", "Erweiterung")
	}
}

func TestReadInterests(t *testing.T) {
	k := catalog(t)
	c := NewCounter(k)
	history(c)
	in := c.Result()
	// 40 days × (privat-forum, kicker, brave-suche, geheim-hobby) + 20 × (chefkoch, google)
	if in.Units != 40*4+20*2 {
		t.Errorf("Einheiten = %d", in.Units)
	}
	for name := range in.Shares {
		found := false
		for _, kc := range k.Categories {
			found = found || kc.Name == name
		}
		if !found {
			t.Errorf("Anteil für %q – kein Katalogschlüssel", name)
		}
	}
	if in.Shares["linux-opensource"] == 0 || in.Shares["sport"] == 0 || in.Shares["finanzen"] == 0 || in.Shares["kochen"] == 0 {
		t.Errorf("Anteile %v", in.Shares)
	}
	if in.SearchEngines["search.brave.com"] != 40 || in.SearchEngines["www.google.com"] != 20 {
		t.Errorf("Suchmaschinen %v", in.SearchEngines)
	}
}

func TestBuild(t *testing.T) {
	k := catalog(t)
	c := NewCounter(k)
	history(c)
	in := c.Result()
	p, err := Build(k, in, "de-DE,de,en-US,en")
	if err != nil {
		t.Fatal(err)
	}
	if errs := p.Validate(); len(errs) > 0 {
		t.Fatal(errs)
	}
	if p.Persona.ID != ID || p.Persona.Adult != 0 {
		t.Errorf("Meta %+v", p.Persona)
	}
	if p.Persona.AcceptLanguage != "de-DE,de;q=0.9,en-US;q=0.8,en;q=0.7" {
		t.Errorf("AcceptLanguage %q", p.Persona.AcceptLanguage)
	}
	if !reflect.DeepEqual(p.Persona.Languages, map[string]float64{"de": 0.7, "en": 0.3}) {
		t.Errorf("Sprachen %v", p.Persona.Languages)
	}
	if !reflect.DeepEqual(p.Persona.SearchEngines, map[string]float64{"search.brave.com": 0.67, "www.google.com": 0.33}) {
		t.Errorf("Suchmaschinen %v", p.Persona.SearchEngines)
	}
	// No domain from the history in the pages.
	for _, b := range p.Areas {
		for _, s := range b.Pages {
			if strings.Contains(s, ".example") {
				t.Errorf("Verlaufs-Domain %s in %s", s, b.Name)
			}
		}
	}
	if last := p.Areas[len(p.Areas)-1]; last.Kind != "abschweifung" {
		t.Errorf("letzter Bereich %q", last.Name)
	}
	// Determinism: same input, same persona.
	p2, _ := Build(k, in, "de-DE,de,en-US,en")
	if !reflect.DeepEqual(p, p2) {
		t.Error("Build nicht deterministisch")
	}

	// Write and read back through the shared loader.
	state := t.TempDir()
	t.Setenv("XDG_STATE_HOME", state)
	path, err := persona.GeneratedFile()
	if err != nil {
		t.Fatal(err)
	}
	if err := Write(p, path, in); err != nil {
		t.Fatal(err)
	}
	if fi, _ := os.Stat(path); fi.Mode().Perm() != 0o600 {
		t.Errorf("Rechte %v", fi.Mode().Perm())
	}
	if b, _ := os.ReadFile(path); true {
		if old, err := compat.TOMLUsesAliases(string(b), &persona.Persona{}); err != nil || old {
			t.Errorf("Basis-Persona mit alten Schlüsseln geschrieben (%v)", err)
		}
	}
	ps, err := persona.LoadDir(filepath.Join("..", "..", "testdata", "personas"))
	if err != nil {
		t.Fatal(err)
	}
	var got *persona.Persona
	for _, q := range ps {
		if q.Persona.ID == ID {
			got = q
		}
	}
	if got == nil {
		t.Fatal("Basis-Persona nicht geladen")
	}
	if errs := persona.ValidateSet(ps); len(errs) > 0 {
		t.Error(errs)
	}
	got.File = ""
	if !reflect.DeepEqual(got.Areas, p.Areas) || !reflect.DeepEqual(got.Persona, p.Persona) {
		t.Errorf("geladen ≠ geschrieben:\n%+v\n%+v", got.Persona, p.Persona)
	}
}

func TestBuildTooLow(t *testing.T) {
	k := catalog(t)
	if _, err := Build(k, Interests{Detected: 3, Shares: map[string]float64{"sport": 1}}, ""); err == nil {
		t.Error("erwartet Fehler bei zu dünnem Verlauf")
	}
}

func TestWeights(t *testing.T) {
	for _, raw := range [][]float64{{1}, {0.9, 0.05, 0.05}, {0.3, 0.3, 0.2, 0.1, 0.05, 0.05}, {0.5, 0.5}} {
		w := weights(raw, 0.92)
		s := 0
		hi := max(maxWeight, 0.92/float64(len(w)))
		for i, x := range w {
			s += int(x*100 + 0.5)
			if len(w) > 1 && (x < minWeight-0.011 || x > hi+0.011) {
				t.Errorf("%v → %v: Gewicht %d außerhalb", raw, w, i)
			}
		}
		if s != 92 {
			t.Errorf("%v → %v: Summe %d", raw, w, s)
		}
	}
}

func TestLanguages(t *testing.T) {
	cases := []struct {
		in, acc string
		langs   map[string]float64
	}{
		{"", "de-DE,de;q=0.9,en-US;q=0.8,en;q=0.7", map[string]float64{"de": 0.7, "en": 0.3}},
		{"en-US,en", "en-US,en;q=0.9", map[string]float64{"en": 1}},
		{"ar,de-DE,de,en,fr", "ar,de-DE;q=0.9,de;q=0.8,en;q=0.7,fr;q=0.6", map[string]float64{"ar": 0.6, "de": 0.3, "en": 0.1}},
		{"fr-FR,fr", "de-DE,de;q=0.9,en-US;q=0.8,en;q=0.7", map[string]float64{"de": 0.7, "en": 0.3}},
	}
	for _, c := range cases {
		langs, acc := languages(c.in)
		if acc != c.acc || !reflect.DeepEqual(langs, c.langs) {
			t.Errorf("languages(%q) = %v, %q", c.in, langs, acc)
		}
	}
}

// The embedded catalogue uses the current (English) keys only.
func TestCatalogUsesNewKeys(t *testing.T) {
	old, err := compat.TOMLUsesAliases(string(catalogTOML), &Catalog{})
	if err != nil || old {
		t.Fatalf("katalog.toml: alte Schlüssel (%v)", err)
	}
}
