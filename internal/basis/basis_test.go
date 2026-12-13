package basis

import (
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"

	"sias/internal/persona"
	"sias/internal/safety"
)

func katalog(t *testing.T) *Katalog {
	t.Helper()
	k, err := LoadKatalog()
	if err != nil {
		t.Fatal(err)
	}
	return k
}

// Jede Domain gehört zu genau einer Kategorie, sonst hinge die Einordnung von der Reihenfolge ab.
func TestKatalogEindeutig(t *testing.T) {
	k := katalog(t)
	if len(k.Kategorien) < 12 {
		t.Fatalf("nur %d Kategorien", len(k.Kategorien))
	}
	owner := map[string]string{}
	names := map[string]bool{}
	for _, c := range k.Kategorien {
		if names[c.Name] {
			t.Errorf("Kategorie %q doppelt", c.Name)
		}
		names[c.Name] = true
		if c.Name == "abschweifung" {
			t.Error("„abschweifung“ ist für die feste Abschweifung reserviert")
		}
		hosts := map[string]bool{}
		for _, s := range append(append([]string(nil), c.Seiten...), c.ErkennungDomains...) {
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
		if len(c.Seiten) < 6 || len(c.ErkennungWoerter) < 8 || len(c.Themen) == 0 || len(c.Suchen["de"]) == 0 {
			t.Errorf("Kategorie %q zu dünn", c.Name)
		}
		for _, w := range c.ErkennungWoerter {
			if w != strings.ToLower(w) {
				t.Errorf("%s: Wort %q nicht klein geschrieben", c.Name, w)
			}
		}
	}
}

// Alle Katalogseiten müssen als Persona gültig sein und am Safety-Filter vorbeikommen; der
// Katalog enthält keine Erwachsenen-Plattformen.
func TestKatalogSicher(t *testing.T) {
	k := katalog(t)
	p := KatalogPersona(k)
	if errs := p.Validate(); len(errs) > 0 {
		t.Fatal(errs)
	}
	f, err := safety.New(p, "")
	if err != nil {
		t.Fatal(err)
	}
	for _, b := range p.Bereiche {
		for _, s := range b.Seiten {
			if err := f.CheckURL("https://" + s); err != nil {
				t.Errorf("%s: Seite %s: %v", b.Name, s, err)
			}
		}
	}
}

func TestClassify(t *testing.T) {
	k := katalog(t)
	name := func(i int) string {
		switch i {
		case ignorieren:
			return "ignorieren"
		case sonstige:
			return "sonstige"
		}
		return k.Kategorien[i].Name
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

// verlauf erzeugt einen synthetischen Verlauf mit eigenen, nicht im Katalog stehenden Domains.
func verlauf(c *Counter) {
	day := time.Date(2026, 11, 1, 10, 0, 0, 0, time.Local)
	for d := range 40 {
		t := day.AddDate(0, 0, d)
		for r := range 5 { // Neuladen zählt nur einmal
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

func TestReadInteressen(t *testing.T) {
	k := katalog(t)
	c := NewCounter(k)
	verlauf(c)
	in := c.Result()
	// 40 Tage × (privat-forum, kicker, brave-suche, geheim-hobby) + 20 × (chefkoch, google)
	if in.Einheiten != 40*4+20*2 {
		t.Errorf("Einheiten = %d", in.Einheiten)
	}
	for name := range in.Anteile {
		found := false
		for _, kc := range k.Kategorien {
			found = found || kc.Name == name
		}
		if !found {
			t.Errorf("Anteil für %q – kein Katalogschlüssel", name)
		}
	}
	if in.Anteile["linux-opensource"] == 0 || in.Anteile["sport"] == 0 || in.Anteile["finanzen"] == 0 || in.Anteile["kochen"] == 0 {
		t.Errorf("Anteile %v", in.Anteile)
	}
	if in.Suchmaschinen["search.brave.com"] != 40 || in.Suchmaschinen["www.google.com"] != 20 {
		t.Errorf("Suchmaschinen %v", in.Suchmaschinen)
	}
}

func TestBuild(t *testing.T) {
	k := katalog(t)
	c := NewCounter(k)
	verlauf(c)
	in := c.Result()
	p, err := Build(k, in, "de-DE,de,en-US,en")
	if err != nil {
		t.Fatal(err)
	}
	if errs := p.Validate(); len(errs) > 0 {
		t.Fatal(errs)
	}
	if p.Persona.ID != ID || p.Persona.Erwachsen != 0 {
		t.Errorf("Meta %+v", p.Persona)
	}
	if p.Persona.AcceptLanguage != "de-DE,de;q=0.9,en-US;q=0.8,en;q=0.7" {
		t.Errorf("AcceptLanguage %q", p.Persona.AcceptLanguage)
	}
	if !reflect.DeepEqual(p.Persona.Sprachen, map[string]float64{"de": 0.7, "en": 0.3}) {
		t.Errorf("Sprachen %v", p.Persona.Sprachen)
	}
	if !reflect.DeepEqual(p.Persona.Suchmaschinen, map[string]float64{"search.brave.com": 0.67, "www.google.com": 0.33}) {
		t.Errorf("Suchmaschinen %v", p.Persona.Suchmaschinen)
	}
	// Keine Domain aus dem Verlauf in den Seiten.
	for _, b := range p.Bereiche {
		for _, s := range b.Seiten {
			if strings.Contains(s, ".example") {
				t.Errorf("Verlaufs-Domain %s in %s", s, b.Name)
			}
		}
	}
	if last := p.Bereiche[len(p.Bereiche)-1]; last.Art != "abschweifung" {
		t.Errorf("letzter Bereich %q", last.Name)
	}
	// Determinismus: gleiche Eingabe, gleiche Persona.
	p2, _ := Build(k, in, "de-DE,de,en-US,en")
	if !reflect.DeepEqual(p, p2) {
		t.Error("Build nicht deterministisch")
	}

	// Schreiben und über den gemeinsamen Lader wieder lesen.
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
	got.Datei = ""
	if !reflect.DeepEqual(got.Bereiche, p.Bereiche) || !reflect.DeepEqual(got.Persona, p.Persona) {
		t.Errorf("geladen ≠ geschrieben:\n%+v\n%+v", got.Persona, p.Persona)
	}
}

func TestBuildZuWenig(t *testing.T) {
	k := katalog(t)
	if _, err := Build(k, Interessen{Erkannt: 3, Anteile: map[string]float64{"sport": 1}}, ""); err == nil {
		t.Error("erwartet Fehler bei zu dünnem Verlauf")
	}
}

func TestWeights(t *testing.T) {
	for _, raw := range [][]float64{{1}, {0.9, 0.05, 0.05}, {0.3, 0.3, 0.2, 0.1, 0.05, 0.05}, {0.5, 0.5}} {
		w := weights(raw, 0.92)
		s := 0
		hi := max(maxGewicht, 0.92/float64(len(w)))
		for i, x := range w {
			s += int(x*100 + 0.5)
			if len(w) > 1 && (x < minGewicht-0.011 || x > hi+0.011) {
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
		spr     map[string]float64
	}{
		{"", "de-DE,de;q=0.9,en-US;q=0.8,en;q=0.7", map[string]float64{"de": 0.7, "en": 0.3}},
		{"en-US,en", "en-US,en;q=0.9", map[string]float64{"en": 1}},
		{"ar,de-DE,de,en,fr", "ar,de-DE;q=0.9,de;q=0.8,en;q=0.7,fr;q=0.6", map[string]float64{"ar": 0.6, "de": 0.3, "en": 0.1}},
		{"fr-FR,fr", "de-DE,de;q=0.9,en-US;q=0.8,en;q=0.7", map[string]float64{"de": 0.7, "en": 0.3}},
	}
	for _, c := range cases {
		spr, acc := languages(c.in)
		if acc != c.acc || !reflect.DeepEqual(spr, c.spr) {
			t.Errorf("languages(%q) = %v, %q", c.in, spr, acc)
		}
	}
}
