package drive

import (
	"math/rand/v2"

	"sias/internal/safety"
	"testing"
	"time"
)

func TestGameTime(t *testing.T) {
	rng := rand.New(rand.NewPCG(3, 4))
	var sum time.Duration
	for range 2000 {
		d := gameTime(rng, 1)
		if d < 40*time.Second || d > 12*time.Minute {
			t.Fatalf("Spielzeit %s außerhalb", d)
		}
		sum += d
	}
	if avg := sum / 2000; avg < 2*time.Minute || avg > 4*time.Minute {
		t.Errorf("mittlere Spielzeit %s", avg)
	}
	if d := gameTime(rng, 0.15); d > 108*time.Second {
		t.Errorf("verkürzt %s", d)
	}
}

func TestGameContext(t *testing.T) {
	p, f, _ := setup(t)
	s := newSession(Options{Rand: rand.New(rand.NewPCG(1, 1))}, p, f, nil)
	for _, c := range []struct {
		url, title string
		want       bool
	}{
		{"https://www.wiwo.de/spiele/sudoku-online/1", "Sudoku kostenlos spielen", true},
		{"https://www.crazygames.com/game/x", "X", true},
		{"https://www.jstor.org/stable/community.28536373", "\"El Sassafras\" on JSTOR", false},
	} {
		if got := s.gameContext(pageInfo{Page: safety.Page{URL: c.url, Title: c.title}}); got != c.want {
			t.Errorf("gameContext(%s) = %v, erwartet %v", c.url, got, c.want)
		}
	}
}

// Je Website und Sitzung nur ein Spiel.
func TestWantPlay(t *testing.T) {
	p, f, _ := setup(t)
	s := newSession(Options{Rand: rand.New(rand.NewPCG(1, 1))}, p, f, nil)
	for i, c := range []struct {
		url        string
		game, want bool
	}{
		{"https://lichess.org/training", true, true},
		{"https://lichess.org/tv", true, false},
		{"https://www.heise.de/news", false, false},
		{"https://diep.io/", true, true},
	} {
		if got := s.wantPlay(pageInfo{Page: safety.Page{URL: c.url}, Game: c.game}); got != c.want {
			t.Errorf("Fall %d: wantPlay = %v", i, got)
		}
	}
}
