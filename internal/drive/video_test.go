package drive

import (
	"math/rand/v2"
	"testing"
	"time"

	"sias/internal/vorgaben"
)

func TestWatchPlan(t *testing.T) {
	rng := rand.New(rand.NewPCG(3, 3))
	const n = 20000
	length := 600.0 // 10 min video
	var none, short, full int
	var total time.Duration
	for i := 0; i < n; i++ {
		d := watchPlan(rng, length, time.Hour)
		switch {
		case d == 0:
			none++
		case d < time.Minute:
			short++
		case d == 10*time.Minute:
			full++
		}
		if d > 10*time.Minute {
			t.Fatalf("länger als das Video: %s", d)
		}
		total += d
	}
	frac := func(k int) float64 { return float64(k) / n }
	if f := frac(none); f < 0.17 || f > 0.23 {
		t.Errorf("nicht geschaut %.2f, erwartet ~0.2", f)
	}
	if f := frac(short); f < 0.20 || f > 0.28 { // 0.8 · 0.3
		t.Errorf("kurz reingeschaut %.2f, erwartet ~0.24", f)
	}
	if f := frac(full); f < 0.11 || f > 0.17 { // 0.8 · 0.7 · 0.25
		t.Errorf("ganz geschaut %.2f, erwartet ~0.14", f)
	}
	// Never short clips; the rest of the session and the upper limit are respected.
	if watchPlan(rng, 15, time.Hour) != 0 {
		t.Error("Clip unter 20 s geschaut")
	}
	for i := 0; i < 1000; i++ {
		if d := watchPlan(rng, 7200, 3*time.Minute); d > 3*time.Minute {
			t.Fatalf("über das Sitzungsende hinaus: %s", d)
		}
		if d := watchPlan(rng, 7200, 5*time.Hour); d > vorgaben.VideoMax {
			t.Fatalf("über vorgaben.VideoMax: %s", d)
		}
	}
	if watchPlan(rng, -1, time.Hour) != 0 {
		t.Error("Livestream (Dauer unbekannt) geschaut")
	}
}

func TestVideoPage(t *testing.T) {
	for raw, want := range map[string]bool{
		"https://www.youtube.com/":                true,
		"https://www.tagesschau.de/video/x":       true,
		"https://www.kongregate.com/en/games/a/b": false,
		"https://notyoutube.com/":                 false,
	} {
		if got := videoPage(raw); got != want {
			t.Errorf("videoPage(%q) = %v", raw, got)
		}
	}
}
