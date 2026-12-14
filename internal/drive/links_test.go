package drive

import (
	"context"
	"math/rand/v2"
	"testing"
	"time"
)

func TestThemeHit(t *testing.T) {
	for _, c := range []struct {
		text, topic string
		want        bool
	}{
		{"digitale kameras", "git", false},
		{"https://x.example/git/rebase", "git", true},
		{"kapital", "api", false},
		{"rest api, erklärt", "api", true},
		{"digital: git hilfe", "git", true},
		{"browserspiele", "spiel", true},
		{"frames und fps", "fps", true},
	} {
		if got := themeHit(c.text, c.topic); got != c.want {
			t.Errorf("themeHit(%q, %q) = %v", c.text, c.topic, got)
		}
	}
}

// Interests beat chance; footer and help pages hardly ever come up.
func TestChooseLinkInterests(t *testing.T) {
	p, f, _ := setup(t)
	pg := pageInfo{}
	pg.URL = "https://www.amazon.de/"
	for _, x := range []string{"a", "b", "c", "d", "e", "g", "h", "i"} {
		pg.Links = append(pg.Links, link{Href: "https://www.amazon.de/garten/" + x, Text: "Gartenschere, 20 cm, Modell " + x})
	}
	topic := "https://www.amazon.de/multiplayer"
	footer, help := "https://www.amazon.de/partnernet", "https://www.amazon.de/gp/help/zahlung"
	pg.Links = append(pg.Links, link{Href: topic, Text: "Multiplayer"},
		link{Href: footer, Text: "Geld verdienen mit uns", Place: "fuss"}, link{Href: help, Text: "Hilfe zu deiner Lieferzeit"})
	n := map[string]int{}
	rng := rand.New(rand.NewPCG(7, 7))
	for i := 0; i < 4000; i++ {
		n[chooseLink(rng, p, 0, f, pg, false)]++
	}
	if n[topic] < 1200 {
		t.Errorf("Thema nur %d von 4000", n[topic])
	}
	if n[footer]+n[help] > 80 {
		t.Errorf("Fußzeile %d, Hilfe %d von 4000", n[footer], n[help])
	}
}

// heise.de/security is a section, not a page about the site.
func TestPlaceWeightSection(t *testing.T) {
	for href, want := range map[string]float64{
		"https://www.heise.de/security/meldung/x": 1, "https://x.example/user/status/1": 1,
		"https://www.amazon.de/gp/help/zahlung": 0.005, "https://t3n.de/jobs/": 0.005,
	} {
		if got := placeWeight(link{Href: href}); got != want {
			t.Errorf("placeWeight(%s) = %v, erwartet %v", href, got, want)
		}
	}
}

// If sias is stopped while waiting for the minimum gap, no further visit follows.
func TestTurnPageStopped(t *testing.T) {
	p, f, rng := setup(t)
	s := newSession(Options{Rand: rng, Stop: func() error { return ErrStopped }}, p, f, nil)
	next := "https://www.reddit.com/r/WebGames/?page=2"
	if err := f.Take(next, time.Now()); err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if !s.turnPage(ctx, next) {
		t.Error("gestoppt, aber die Sitzung würde etwas anderes aufrufen")
	}
}
