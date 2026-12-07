package drive

import (
	"math/rand/v2"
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
