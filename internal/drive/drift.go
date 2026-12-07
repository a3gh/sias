package drive

import (
	"hash/fnv"
	"math"
	"strconv"
	"time"

	"sias/internal/persona"
)

// Langsame Drift (Pflichtenheft F-P3, F-D4): Interessen und Lieblingsseiten einer Persona
// verschieben sich über Wochen, nicht von Sitzung zu Sitzung. Jeder Bereich und jede Startseite
// bekommt einen Faktor aus glattem Rauschen über die Zeit, abgeleitet aus Persona, Name und
// Kalenderwoche – ohne gespeicherten Zustand, auf jedem Rechner gleich. Die Abschweifung bleibt
// fest.
const (
	areaDriftAmp = 0.35 // Bereiche: Faktor etwa 0,7 bis 1,4
	seedDriftAmp = 0.9  // Startseiten: wenige Lieblingsseiten, die langsam wechseln
)

// smoothNoise: Wert in etwa [-1, 1], ändert sich stetig; eine Woche und vier Wochen als Takte.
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

// hashUnit: fester Pseudozufall in [-1, 1] für key und Stützstelle i.
func hashUnit(key string, i int64) float64 {
	h := fnv.New64a()
	h.Write([]byte(key + "|" + strconv.FormatInt(i, 10)))
	x := h.Sum64()
	// splitmix64-Finalizer: FNV allein mischt die oberen Bits bei ähnlichen Schlüsseln kaum.
	x ^= x >> 30
	x *= 0xbf58476d1ce4e5b9
	x ^= x >> 27
	x *= 0x94d049bb133111eb
	x ^= x >> 31
	return float64(x>>11)/float64(1<<53)*2 - 1
}

// areaWeights: Gewichte der Bereiche zur Zeit t, mit Drift.
func areaWeights(p *persona.Persona, t time.Time) []float64 {
	w := make([]float64, len(p.Bereiche))
	for i, b := range p.Bereiche {
		w[i] = b.Gewicht
		if b.Art != "abschweifung" {
			w[i] *= math.Exp(areaDriftAmp * smoothNoise(p.Persona.ID+"|"+b.Name, t))
		}
	}
	return w
}

// seedWeight: relatives Gewicht einer Startseite zur Zeit t.
func seedWeight(p *persona.Persona, area, seed string, t time.Time) float64 {
	return math.Exp(seedDriftAmp * smoothNoise(p.Persona.ID+"|"+area+"|"+seed, t))
}
