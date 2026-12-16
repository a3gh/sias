package drive

import (
	"math"
	"math/rand/v2"
	"testing"
	"time"
)

func TestDriftSmoothAndSlow(t *testing.T) {
	p, _, _ := setup(t)
	t0 := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	lo, hi := math.Inf(1), math.Inf(-1)
	prev := areaWeights(p, t0)
	for d := 1; d <= 365; d++ {
		w := areaWeights(p, t0.AddDate(0, 0, d))
		for i, b := range p.Areas {
			r := w[i] / b.Weight
			lo, hi = math.Min(lo, r), math.Max(hi, r)
			if b.Kind == "abschweifung" && r != 1 {
				t.Errorf("Abschweifung driftet: %v", r)
			}
			// from day to day at most a few percent
			if c := w[i] / prev[i]; c < 0.9 || c > 1.1 {
				t.Errorf("Tag %d, %s: Sprung %.2f", d, b.Name, c)
			}
		}
		prev = w
	}
	if lo > 0.85 || hi < 1.15 || lo < 0.65 || hi > 1.5 {
		t.Errorf("Drift-Faktoren %.2f–%.2f", lo, hi)
	}
	// same time, same weights (no state)
	a, b := areaWeights(p, t0), areaWeights(p, t0)
	for i := range a {
		if a[i] != b[i] {
			t.Fatal("nicht deterministisch")
		}
	}
}

// Favourite pages: the most frequent start page of an area comes clearly more often than with
// a uniform distribution, and after a few months it is often a different one.
func TestSeedFavorites(t *testing.T) {
	p, f, _ := setup(t)
	top := func(at time.Time) (string, float64) {
		s := newSession(Options{Rand: rand.New(rand.NewPCG(5, 5)), Now: at}, p, f, nil)
		s.topic = 0
		n := map[string]int{}
		const draws = 4000
		for range draws {
			b := p.Areas[0]
			r := s.rng.Float64()
			var total float64
			for _, x := range b.Pages {
				total += seedWeight(p, b.Name, x, at)
			}
			r *= total
			for _, x := range b.Pages {
				if r -= seedWeight(p, b.Name, x, at); r <= 0 {
					n[x]++
					break
				}
			}
		}
		best, bn := "", 0
		for x, c := range n {
			if c > bn {
				best, bn = x, c
			}
		}
		return best, float64(bn) / draws
	}
	k := len(p.Areas[0].Pages)
	changed := 0
	t0 := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	// Mean over the months: at a single date the result depends on the hash of the page names.
	first, sum := top(t0)
	n := 1
	for m := 3; m <= 24; m += 3 {
		x, share := top(t0.AddDate(0, m, 0))
		if x != first {
			changed++
		}
		sum += share
		n++
	}
	if mean := sum / float64(n); mean < 1.4/float64(k) {
		t.Errorf("Lieblingsseite im Mittel nur %.0f %% bei %d Seiten", mean*100, k)
	}
	if changed == 0 {
		t.Error("Lieblingsseite wechselt nie")
	}
}
