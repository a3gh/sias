package safety

import (
	"os"
	"strings"
	"testing"

	"sias/internal/persona"
)

// On 07.12.2026 a start page check loaded these pages despite the v1 block: the word list
// alone is not enough.
func TestAdultHostsBlocked(t *testing.T) {
	if _, err := os.Stat("../../personas"); os.IsNotExist(err) {
		t.Skip("kein personas/ im Baum (öffentliches Repo: nur testdata/personas)")
	}
	ps, err := persona.LoadDir("../../personas")
	if err != nil {
		t.Fatal(err)
	}
	loaded := []string{"xhamster.com", "www.xvideos.com", "www.xnxx.com", "spankbang.com",
		"www.redtube.com", "www.kink.com", "www.clips4sale.com", "fetlife.com", "www.joyclub.de"}
	adultAreas := 0
	for _, p := range ps {
		f, err := New(p, "")
		if err != nil {
			t.Fatal(err)
		}
		for _, h := range loaded {
			if err := f.CheckURL("https://" + h + "/"); err == nil {
				t.Errorf("%s: %s nicht gesperrt", p.Persona.ID, h)
			}
		}
		for _, h := range f.AllowedHosts() {
			if AdultHost(h) {
				t.Errorf("%s: %s auf der Positivliste", p.Persona.ID, h)
			}
		}
		for _, b := range p.Areas {
			n := strings.ToLower(b.Name)
			if n != "erwachsen" && n != "fetisch" {
				continue
			}
			adultAreas++
			for _, s := range b.Pages {
				// general platform (Nico: NSFW subreddits); there the word list blocks the path.
				if strings.HasPrefix(s, "www.reddit.com") {
					continue
				}
				if err := f.CheckURL("https://" + s); err == nil {
					t.Errorf("%s/%s: %s nicht gesperrt", p.Persona.ID, b.Name, s)
				}
			}
		}
	}
	if adultAreas == 0 {
		t.Error("keine Erwachsenen-Bereiche gefunden – Test prüft nichts")
	}
}

func TestAdultSubredditBlocked(t *testing.T) {
	p, err := persona.Load("../../testdata/personas/test.toml")
	if err != nil {
		t.Fatal(err)
	}
	f, _ := New(p, "")
	if f.CheckURL("https://www.reddit.com/r/BDSMcommunity/") == nil {
		t.Error("NSFW-Subreddit nicht gesperrt")
	}
}

func TestAdultHostNoFalseHits(t *testing.T) {
	for _, h := range []string{"www.reddit.com", "de.wikipedia.org", "www.sussex.ac.uk", "essex.gov.uk",
		"www.kicker.de", "www.heise.de", "middlesex.edu", "www.essen.de"} {
		if AdultHost(h) {
			t.Errorf("%s fälschlich als Erwachsenen-Domain", h)
		}
	}
}
