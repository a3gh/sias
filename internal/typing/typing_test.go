package typing

import (
	"math/rand/v2"
	"testing"
)

func TestPlanProducesText(t *testing.T) {
	rng := rand.New(rand.NewPCG(7, 8))
	texts := []string{"beste browsergames ohne download", "krunker settings", "Steam Sale Angebote", "عربي نص", "a", ""}
	typos := 0
	for i := 0; i < 500; i++ {
		for _, s := range texts {
			keys := Plan(rng, s, Default)
			if got := Apply(keys); got != s {
				t.Fatalf("Plan für %q ergibt %q", s, got)
			}
			for _, k := range keys {
				if k.Delay < 35 {
					t.Fatalf("Abstand %d ms zu kurz", k.Delay)
				}
				if k.K == Backspace {
					typos++
				}
			}
		}
	}
	if typos == 0 {
		t.Fatal("nie ein Tippfehler")
	}
}

func TestTypoRateRoughly(t *testing.T) {
	rng := rand.New(rand.NewPCG(9, 10))
	s := "multiplayer browserspiel kostenlos"
	n, withTypo := 2000, 0
	for i := 0; i < n; i++ {
		for _, k := range Plan(rng, s, Default) {
			if k.K == Backspace {
				withTypo++
				break
			}
		}
	}
	// 31 Buchstaben × 3,5 % → etwa 2/3 der Anfragen haben mindestens einen Fehler.
	if r := float64(withTypo) / float64(n); r < 0.45 || r > 0.85 {
		t.Errorf("Anteil Anfragen mit Tippfehler %.2f", r)
	}
}
