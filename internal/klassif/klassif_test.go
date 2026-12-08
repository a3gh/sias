package klassif

import (
	"math"
	"math/rand"
	"testing"
	"time"
)

func TestAUC(t *testing.T) {
	for _, c := range []struct {
		p, n []float64
		want float64
	}{
		{[]float64{3, 4}, []float64{1, 2}, 1},
		{[]float64{1, 2}, []float64{3, 4}, 0},
		{[]float64{1, 1}, []float64{1, 1}, 0.5},
		{[]float64{1, 3}, []float64{2}, 0.5},
		{[]float64{2, 2}, []float64{1, 2}, 0.75},
	} {
		if got := AUC(c.p, c.n); math.Abs(got-c.want) > 1e-12 {
			t.Errorf("AUC(%v, %v) = %v, erwartet %v", c.p, c.n, got, c.want)
		}
	}
}

func synth(n int, shift float64, rng *rand.Rand) [][]float64 {
	out := make([][]float64, n)
	for i := range out {
		out[i] = []float64{rng.NormFloat64() + shift, rng.NormFloat64(), 5} // Spalte 3 konstant
	}
	return out
}

func TestKreuzvalidiert(t *testing.T) {
	rng := rand.New(rand.NewSource(1))
	cols := []int{0, 1, 2}
	gleich := Kreuzvalidiert(synth(60, 0, rng), synth(200, 0, rng), cols, 5, 2)
	if gleich.AUC < 0.35 || gleich.AUC > 0.65 {
		t.Errorf("gleiche Verteilung: AUC %.2f, erwartet um 0,5", gleich.AUC)
	}
	getrennt := Kreuzvalidiert(synth(60, 3, rng), synth(200, 0, rng), cols, 5, 2)
	if getrennt.AUC < 0.95 {
		t.Errorf("getrennte Verteilung: AUC %.2f, erwartet nahe 1", getrennt.AUC)
	}
	if !(getrennt.KIu <= getrennt.AUC+0.05 && getrennt.KIo >= getrennt.KIu) {
		t.Errorf("Intervall unplausibel: %+v", getrennt)
	}
	if r := Kreuzvalidiert(synth(1, 0, rng), synth(10, 0, rng), cols, 5, 2); !math.IsNaN(r.AUC) {
		t.Errorf("eine Rausch-Sitzung: AUC %v statt NaN", r.AUC)
	}
}

func TestSitzungen(t *testing.T) {
	t0 := time.Date(2026, 12, 8, 10, 0, 0, 0, time.Local)
	bs := []besuch{
		{id: 1, t: t0, tr: tTyped, host: "a", url: "a/1"},
		{id: 2, from: 1, t: t0.Add(time.Minute), tr: tLink, host: "a", url: "a/2"},
		{id: 3, from: 2, t: t0.Add(2 * time.Minute), tr: tLink, host: "b", url: "b/1"},
		{id: 4, t: t0.Add(3 * time.Hour), tr: tLink, host: "c", url: "c/1"}, // eigene Sitzung, zu kurz
	}
	ss := Sitzungen(bs, 2)
	if len(ss) != 1 {
		t.Fatalf("%d Sitzungen, erwartet 1", len(ss))
	}
	if len(ss[0].X) != len(Merkmale) {
		t.Fatalf("%d Merkmale, erwartet %d", len(ss[0].X), len(Merkmale))
	}
	idx := func(name string) int {
		for i, m := range Merkmale {
			if m.Name == name {
				return i
			}
		}
		t.Fatalf("Merkmal %q fehlt", name)
		return -1
	}
	x := ss[0].X
	if math.Abs(x[idx("getippt (anteil)")]-1.0/3) > 1e-9 || x[idx("einstieg per eingabe")] != 1 {
		t.Errorf("getippt/Einstieg falsch: %v", x)
	}
	if math.Abs(x[idx("kettentiefe max (log)")]-math.Log1p(2)) > 1e-9 {
		t.Errorf("Kettentiefe falsch: %v", x[idx("kettentiefe max (log)")])
	}
	if math.Abs(x[idx("domains je besuch")]-2.0/3) > 1e-9 {
		t.Errorf("Domains je Besuch falsch")
	}
}
