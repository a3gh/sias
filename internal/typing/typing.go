// Package typing erzeugt menschliche Tastenfolgen für Suchanfragen (Pflichtenheft F-N5):
// Abstände aus einer Log-Normal-Verteilung, längere Pausen an Wortgrenzen und gelegentliche
// Denkpausen, Tippfehler mit Nachbartasten (QWERTZ), die nach ein paar Zeichen bemerkt und mit
// Rücktaste korrigiert werden. Die Erweiterung spielt den Plan im Suchfeld ab; jedes Zeichen
// löst ein input-Ereignis aus, sodass die Suchmaschine echte Vorschlags-Anfragen stellt.
package typing

import (
	"math"
	"math/rand/v2"
	"strings"
	"unicode"

	"sias/internal/vorgaben"
)

// Backspace ist die Rücktaste im Plan.
const Backspace = "\b"

// Key ist ein Tastendruck: Zeichen (oder Backspace) und Wartezeit davor in Millisekunden.
type Key struct {
	K     string `json:"k"`
	Delay int    `json:"d"`
}

// Options steuern das Tippverhalten.
type Options struct {
	MedianMs  float64 // Median des Abstands zwischen zwei Tasten
	TypoRate  float64 // Wahrscheinlichkeit eines Tippfehlers pro Buchstabe
	ThinkRate float64 // Wahrscheinlichkeit einer Denkpause an einer Wortgrenze
}

// Default entspricht einem geübten Zehn-Finger-Tipper mit gelegentlichen Fehlern.
var Default = Options{MedianMs: vorgaben.TippMedianMs, TypoRate: vorgaben.TippFehler, ThinkRate: vorgaben.TippDenkpause}

// Plan erzeugt die Tastenfolge für text. Das Ergebnis ergibt nach dem Abspielen genau text.
func Plan(rng *rand.Rand, text string, o Options) []Key {
	var out []Key
	gap := func(scale float64) int {
		ms := math.Exp(math.Log(o.MedianMs)+vorgaben.TippSigma*rng.NormFloat64()) * scale
		return int(math.Max(vorgaben.TippMinMs, math.Min(ms, vorgaben.TippMaxMs)))
	}
	runes := []rune(text)
	for i := 0; i < len(runes); i++ {
		r := runes[i]
		d := gap(1)
		if i == 0 {
			d = gap(vorgaben.TippErsteTaste)
		} else if runes[i-1] == ' ' {
			d = gap(vorgaben.TippWortanfang)
			if rng.Float64() < o.ThinkRate {
				d += vorgaben.TippDenkMs + rng.IntN(vorgaben.TippDenkSpanneMs)
			}
		}
		if n, ok := neighbor(rng, r); ok && rng.Float64() < o.TypoRate {
			// Falsches Zeichen, dann 0–2 weitere richtige Zeichen, bis der Fehler auffällt.
			out = append(out, Key{string(n), d})
			extra := rng.IntN(vorgaben.TippWeiterMax + 1)
			if i+extra >= len(runes) {
				extra = len(runes) - 1 - i
			}
			for j := 1; j <= extra; j++ {
				out = append(out, Key{string(runes[i+j]), gap(1)})
			}
			pause := vorgaben.TippBemerkenMs + rng.IntN(vorgaben.TippBemerkenSpanneMs) // Bemerken
			for j := 0; j <= extra; j++ {
				out = append(out, Key{Backspace, pause})
				pause = gap(vorgaben.TippLoeschen)
			}
			d = gap(vorgaben.TippNachFehler)
		}
		out = append(out, Key{string(r), d})
	}
	return out
}

// Apply spielt einen Plan auf einem leeren Feld ab (für Tests und zur Kontrolle).
func Apply(keys []Key) string {
	var b []rune
	for _, k := range keys {
		if k.K == Backspace {
			if len(b) > 0 {
				b = b[:len(b)-1]
			}
			continue
		}
		b = append(b, []rune(k.K)...)
	}
	return string(b)
}

var rows = []string{"1234567890ß", "qwertzuiopü", "asdfghjklöä", "yxcvbnm,.-"}

// neighbor liefert eine Nachbartaste auf QWERTZ (nur lateinische Buchstaben und Ziffern).
func neighbor(rng *rand.Rand, r rune) (rune, bool) {
	lower := unicode.ToLower(r)
	for y, row := range rows {
		x := strings.IndexRune(row, lower)
		if x < 0 {
			continue
		}
		rr := []rune(row)
		x = len([]rune(row[:x]))
		var cand []rune
		if x > 0 {
			cand = append(cand, rr[x-1])
		}
		if x+1 < len(rr) {
			cand = append(cand, rr[x+1])
		}
		for _, oy := range []int{y - 1, y + 1} {
			if oy >= 0 && oy < len(rows) {
				or := []rune(rows[oy])
				if x < len(or) {
					cand = append(cand, or[x])
				}
			}
		}
		if len(cand) == 0 {
			return 0, false
		}
		n := cand[rng.IntN(len(cand))]
		if unicode.IsUpper(r) {
			n = unicode.ToUpper(n)
		}
		return n, true
	}
	return 0, false
}
