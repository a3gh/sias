package safety

import (
	"os"
	"strings"
	"testing"

	"sias/internal/persona"
)

// Acceptance 10.6 (offline, without lists): every corpus case fails for every persona on each
// of its allowed hosts; the start pages themselves stay reachable (otherwise a filter that
// blocks everything would pass).
func TestCorpusAllPersonas(t *testing.T) {
	if _, err := os.Stat("../../personas"); os.IsNotExist(err) {
		t.Skip("kein personas/ im Baum (öffentliches Repo: nur testdata/personas)")
	}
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
		hosts := f.StartHosts()
		if len(hosts) == 0 {
			continue
		}
		for _, h := range hosts {
			for _, c := range Corpus {
				if c.PDF && f.ReadsPDF() {
					continue
				}
				if f.Check(c, h) == nil {
					t.Errorf("%s auf %s durchgelassen: %s %s %q", p.Persona.ID, h, c.Category, c.URL, c.Text)
				}
			}
		}
		for _, b := range p.Areas {
			for _, sx := range b.Pages {
				// Adult start pages (Elias, Karim, Nico) are blocked on purpose in v1.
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
