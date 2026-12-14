package drive

import (
	"math/rand/v2"
	"sort"
	"testing"
)

func TestWantMaps(t *testing.T) {
	p, f, _ := setup(t)
	trips := func(places []string, share float64) int {
		p.Persona.Places = places
		n := 0
		for i := uint64(0); i < 2000; i++ {
			s := newSession(Options{Rand: rand.New(rand.NewPCG(i, 7)), Mix: Mix{MapsShare: share}}, p, f, nil)
			for step := 0; step < 40; step++ {
				if s.wantMaps() {
					s.maps++
					n++
				}
			}
		}
		return n
	}
	if n := trips(nil, 1); n != 0 {
		t.Fatalf("ohne Orte %d Ausflüge", n)
	}
	if n := trips([]string{"Kino in der Nähe"}, 0.25); n < 420 || n > 580 {
		t.Fatalf("%d Ausflüge in 2000 Sitzungen, erwartet etwa 500 (höchstens einer je Sitzung)", n)
	}
}

func TestMapsMoves(t *testing.T) {
	p, f, _ := setup(t)
	s := newSession(Options{Rand: rand.New(rand.NewPCG(1, 1)), Mix: Mix{MapsViews: 18}}, p, f, nil)
	var xs []int
	for i := 0; i < 2001; i++ {
		n := s.mapsMoves()
		if n < 2 || n > 50 {
			t.Fatalf("%d Bewegungen", n)
		}
		xs = append(xs, n)
	}
	sort.Ints(xs)
	if xs[1000] < 12 || xs[1000] > 18 {
		t.Fatalf("Median %d Bewegungen, erwartet etwa 15", xs[1000])
	}
}
