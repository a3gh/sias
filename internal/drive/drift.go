package drive

import (
	"hash/fnv"
	"math"
	"strconv"
	"time"

	"sias/internal/persona"
	"sias/internal/vorgaben"
)

// Slow drift (spec F-P3, F-D4): a persona's interests and favourite pages shift over weeks,
// not from session to session. Every area and every start page gets a factor from smooth
// noise over time, derived from persona, name and calendar week – without stored state, the
// same on every computer. The digression stays fixed.
// Strength: vorgaben.AreaDriftAmp, vorgaben.SeedDriftAmp.

// smoothNoise: value in about [-1, 1], changes smoothly; one week and four weeks as periods.
func smoothNoise(key string, t time.Time) float64 {
	weeks := float64(t.Unix()) / (7 * 86400)
	return 0.6*octave(key+"|w", weeks) + 0.4*octave(key+"|m", weeks/4)
}

func octave(key string, x float64) float64 {
	x0 := math.Floor(x)
	f := x - x0
	a, b := hashUnit(key, int64(x0)), hashUnit(key, int64(x0)+1)
	s := (1 - math.Cos(math.Pi*f)) / 2
	return a + (b-a)*s
}

// hashUnit: fixed pseudo-random value in [-1, 1] for key and support point i.
func hashUnit(key string, i int64) float64 {
	h := fnv.New64a()
	h.Write([]byte(key + "|" + strconv.FormatInt(i, 10)))
	x := h.Sum64()
	// splitmix64 finalizer: FNV alone hardly mixes the upper bits for similar keys.
	x ^= x >> 30
	x *= 0xbf58476d1ce4e5b9
	x ^= x >> 27
	x *= 0x94d049bb133111eb
	x ^= x >> 31
	return float64(x>>11)/float64(1<<53)*2 - 1
}

// areaWeights: weights of the areas at time t, with drift.
func areaWeights(p *persona.Persona, t time.Time) []float64 {
	w := make([]float64, len(p.Bereiche))
	for i, b := range p.Bereiche {
		w[i] = b.Gewicht
		if b.Art != "abschweifung" {
			w[i] *= math.Exp(vorgaben.AreaDriftAmp * smoothNoise(p.Persona.ID+"|"+b.Name, t))
		}
	}
	return w
}

// seedWeight: relative weight of a start page at time t.
func seedWeight(p *persona.Persona, area, seed string, t time.Time) float64 {
	return math.Exp(vorgaben.SeedDriftAmp * smoothNoise(p.Persona.ID+"|"+area+"|"+seed, t))
}
