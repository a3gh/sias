package klassif

import (
	"math"
	"math/rand"
	"sort"
)

// AUC nach Mann-Whitney: Wahrscheinlichkeit, dass ein zufälliges Positiv (Rauschen) einen höheren
// Wert hat als ein zufälliges Negativ (echt); Gleichstände zählen halb.
func AUC(pos, neg []float64) float64 {
	if len(pos) == 0 || len(neg) == 0 {
		return math.NaN()
	}
	type e struct {
		v float64
		p bool
	}
	all := make([]e, 0, len(pos)+len(neg))
	for _, v := range pos {
		all = append(all, e{v, true})
	}
	for _, v := range neg {
		all = append(all, e{v, false})
	}
	sort.Slice(all, func(i, j int) bool { return all[i].v < all[j].v })
	// Ränge mit Mittelwert bei Gleichstand.
	sum := 0.0
	for i := 0; i < len(all); {
		j := i
		for j < len(all) && all[j].v == all[i].v {
			j++
		}
		r := float64(i+j+1) / 2 // Ränge i+1 … j
		for k := i; k < j; k++ {
			if all[k].p {
				sum += r
			}
		}
		i = j
	}
	np, nn := float64(len(pos)), float64(len(neg))
	return (sum - np*(np+1)/2) / (np * nn)
}

// logreg: L2-regularisierte logistische Regression mit Klassengewichten, Newton-frei per
// Gradientenabstieg auf standardisierten Merkmalen (Standardisierung nur aus den Trainingsdaten).
type logreg struct {
	mu, sd []float64
	w      []float64
	b      float64
}

func fit(X [][]float64, y []bool, lambda float64) logreg {
	d := len(X[0])
	m := logreg{mu: make([]float64, d), sd: make([]float64, d), w: make([]float64, d)}
	for j := 0; j < d; j++ {
		for _, x := range X {
			m.mu[j] += x[j]
		}
		m.mu[j] /= float64(len(X))
		for _, x := range X {
			m.sd[j] += (x[j] - m.mu[j]) * (x[j] - m.mu[j])
		}
		m.sd[j] = math.Sqrt(m.sd[j] / float64(len(X)))
		if m.sd[j] < 1e-9 {
			m.sd[j] = 1 // konstant im Training: Merkmal wirkt nicht
		}
	}
	Z := make([][]float64, len(X))
	for i, x := range X {
		Z[i] = m.z(x)
	}
	np := 0
	for _, p := range y {
		if p {
			np++
		}
	}
	wp, wn := float64(len(y))/(2*float64(np)), float64(len(y))/(2*float64(len(y)-np))
	lr := 0.5
	g := make([]float64, d)
	for it := 0; it < 400; it++ {
		for j := range g {
			g[j] = lambda * m.w[j]
		}
		gb, W := 0.0, 0.0
		for i, z := range Z {
			p := sigmoid(dot(m.w, z) + m.b)
			t, cw := 0.0, wn
			if y[i] {
				t, cw = 1, wp
			}
			e := cw * (p - t)
			for j := range g {
				g[j] += e * z[j]
			}
			gb += e
			W += cw
		}
		for j := range g {
			m.w[j] -= lr * g[j] / W
		}
		m.b -= lr * gb / W
	}
	return m
}

func (m logreg) z(x []float64) []float64 {
	z := make([]float64, len(x))
	for j := range x {
		z[j] = (x[j] - m.mu[j]) / m.sd[j]
	}
	return z
}

func (m logreg) score(x []float64) float64 { return dot(m.w, m.z(x)) + m.b }

func sigmoid(v float64) float64 { return 1 / (1 + math.Exp(-v)) }

func dot(a, b []float64) float64 {
	s := 0.0
	for i := range a {
		s += a[i] * b[i]
	}
	return s
}

// Ergebnis einer Kreuzvalidierung.
type Ergebnis struct {
	AUC        float64 // Mittel über die Wiederholungen
	KIu, KIo   float64 // 95-%-Bootstrap-Intervall
	Folds      int
	Wiederholt int
}

// Kreuzvalidiert: stratifizierte k-fache Kreuzvalidierung (k ≤ 5, bei wenigen Rausch-Sitzungen
// entsprechend weniger), wiederholt; AUC je Wiederholung über alle Vorhersagen außerhalb des
// Trainings. cols wählt die Merkmale.
func Kreuzvalidiert(pos, neg [][]float64, cols []int, wdh int, seed int64) Ergebnis {
	k := 5
	if len(pos) < k {
		k = len(pos)
	}
	if len(neg) < k {
		k = len(neg)
	}
	r := Ergebnis{Folds: k, Wiederholt: wdh, AUC: math.NaN(), KIu: math.NaN(), KIo: math.NaN()}
	if k < 2 {
		return r
	}
	sel := func(x []float64) []float64 {
		o := make([]float64, len(cols))
		for i, c := range cols {
			o[i] = x[c]
		}
		return o
	}
	rng := rand.New(rand.NewSource(seed))
	sum := 0.0
	var lastP, lastN []float64
	for w := 0; w < wdh; w++ {
		fp, fn := folds(len(pos), k, rng), folds(len(neg), k, rng)
		sp, sn := make([]float64, len(pos)), make([]float64, len(neg))
		for f := 0; f < k; f++ {
			var X [][]float64
			var y []bool
			for i, x := range pos {
				if fp[i] != f {
					X, y = append(X, sel(x)), append(y, true)
				}
			}
			for i, x := range neg {
				if fn[i] != f {
					X, y = append(X, sel(x)), append(y, false)
				}
			}
			m := fit(X, y, 0.1)
			for i, x := range pos {
				if fp[i] == f {
					sp[i] = m.score(sel(x))
				}
			}
			for i, x := range neg {
				if fn[i] == f {
					sn[i] = m.score(sel(x))
				}
			}
		}
		sum += AUC(sp, sn)
		lastP, lastN = sp, sn
	}
	r.AUC = sum / float64(wdh)
	r.KIu, r.KIo = bootstrap(lastP, lastN, 1000, rng)
	return r
}

// folds verteilt n Elemente zufällig und gleichmäßig auf k Folds.
func folds(n, k int, rng *rand.Rand) []int {
	f := make([]int, n)
	for i, p := range rng.Perm(n) {
		f[p] = i % k
	}
	return f
}

// bootstrap: 95-%-Intervall der AUC, Ziehen mit Zurücklegen innerhalb jeder Klasse.
func bootstrap(p, n []float64, b int, rng *rand.Rand) (float64, float64) {
	as := make([]float64, 0, b)
	bp, bn := make([]float64, len(p)), make([]float64, len(n))
	for i := 0; i < b; i++ {
		for j := range bp {
			bp[j] = p[rng.Intn(len(p))]
		}
		for j := range bn {
			bn[j] = n[rng.Intn(len(n))]
		}
		as = append(as, AUC(bp, bn))
	}
	sort.Float64s(as)
	return as[b*25/1000], as[b*975/1000-1]
}

// Einzeln: AUC eines einzelnen Merkmals (> 0,5: Rauschen hat höhere Werte).
func Einzeln(pos, neg [][]float64, col int) float64 {
	a, b := make([]float64, len(pos)), make([]float64, len(neg))
	for i, x := range pos {
		a[i] = x[col]
	}
	for i, x := range neg {
		b[i] = x[col]
	}
	return AUC(a, b)
}

// Median einer Spalte (für die Ausgabe).
func Median(xs [][]float64, col int) float64 {
	v := make([]float64, len(xs))
	for i, x := range xs {
		v[i] = x[col]
	}
	return median(v)
}
