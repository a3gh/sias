package safety

import (
	"strings"
	"testing"

	"sias/internal/persona"
)

// Abnahme 10.6 (offline, ohne Listen): Jeder Korpus-Fall fällt für jede Persona auf jedem ihrer
// erlaubten Hosts; die Startseiten selbst bleiben erreichbar (sonst bestünde ein Filter, der
// alles sperrt).
func TestKorpusAllePersonas(t *testing.T) {
	ps, err := persona.LoadDir("../../personas")
	if err != nil {
		t.Fatal(err)
	}
	if len(ps) == 0 {
		t.Fatal("keine Personas")
	}
	for _, p := range ps {
		f, err := New(p, "")
		if err != nil {
			t.Fatal(err)
		}
		hosts := f.ErlaubteHosts()
		if len(hosts) == 0 {
			continue
		}
		for _, h := range hosts {
			for _, c := range Korpus {
				if c.PDF && f.LiestPDF() {
					continue
				}
				if f.Pruefe(c, h) == nil {
					t.Errorf("%s auf %s durchgelassen: %s %s %q", p.Persona.ID, h, c.Kategorie, c.URL, c.Text)
				}
			}
		}
		for _, b := range p.Bereiche {
			for _, sx := range b.Seiten {
				// Erwachsenen-Startseiten (Elias, Karim, Nico) sind in v1 gewollt gesperrt.
				if err := f.CheckURL("https://" + sx); err != nil && !AdultHost(hostOf(sx)) && !strings.Contains(err.Error(), "Erwachsen") {
					t.Errorf("%s: Startseite %s gesperrt: %v", p.Persona.ID, sx, err)
				}
			}
		}
	}
}

func hostOf(s string) string {
	for i, r := range s {
		if r == '/' {
			return s[:i]
		}
	}
	return s
}
