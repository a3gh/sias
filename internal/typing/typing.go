// Package typing generates human key sequences for search queries (spec F-N5): intervals from
// a log-normal distribution, longer pauses at word boundaries and occasional thinking pauses,
// typos with neighbouring keys (keyboard layout of the computer) that are noticed after a few characters and corrected
// with backspace. The extension plays the plan back in the search field; every character
// triggers an input event, so that the search engine makes real suggestion requests.
package typing

import (
	"math"
	"math/rand/v2"
	"os/exec"
	"strings"
	"sync"
	"testing"
	"unicode"

	"sias/internal/behavior"
	"sias/internal/config"
	"sias/internal/defaults"
)

// Backspace is the backspace key in the plan.
const Backspace = "\b"

// Key is a key press: character (or Backspace) and the wait before it in milliseconds.
type Key struct {
	K     string `json:"k"`
	Delay int    `json:"d"`
}

// Options control the typing behaviour.
type Options struct {
	MedianMs  float64 // median of the interval between two keys
	TypoRate  float64 // probability of a typo per letter
	ThinkRate float64 // probability of a thinking pause at a word boundary
}

// Default corresponds to a practised touch typist with occasional errors (values of this
// installation, package behavior).
func Default() Options {
	b := behavior.Get()
	return Options{MedianMs: b.TypeMedianMs, TypoRate: b.TypeError, ThinkRate: b.TypeThinkPause}
}

// Plan generates the key sequence for text. After playback the result is exactly text.
func Plan(rng *rand.Rand, text string, o Options) []Key {
	var out []Key
	gap := func(scale float64) int {
		ms := math.Exp(math.Log(o.MedianMs)+behavior.Get().TypeSigma*rng.NormFloat64()) * scale
		return int(math.Max(defaults.TypeMinMs, math.Min(ms, defaults.TypeMaxMs)))
	}
	runes := []rune(text)
	for i := 0; i < len(runes); i++ {
		r := runes[i]
		d := gap(1)
		if i == 0 {
			d = gap(defaults.TypeFirstKey)
		} else if runes[i-1] == ' ' {
			d = gap(defaults.TypeWordStart)
			if rng.Float64() < o.ThinkRate {
				d += defaults.TypeThinkMs + rng.IntN(defaults.TypeThinkSpanMs)
			}
		}
		if n, ok := neighbor(rng, r); ok && rng.Float64() < o.TypoRate {
			// Wrong character, then 0–2 further correct characters until the error is noticed.
			out = append(out, Key{string(n), d})
			extra := rng.IntN(defaults.TypeOnMax + 1)
			if i+extra >= len(runes) {
				extra = len(runes) - 1 - i
			}
			for j := 1; j <= extra; j++ {
				out = append(out, Key{string(runes[i+j]), gap(1)})
			}
			pause := defaults.TypeNoticeMs + rng.IntN(defaults.TypeNoticeSpanMs) // noticing
			for j := 0; j <= extra; j++ {
				out = append(out, Key{Backspace, pause})
				pause = gap(defaults.TypeDelete)
			}
			d = gap(defaults.TypeAfterError)
		}
		out = append(out, Key{string(r), d})
	}
	return out
}

// Apply plays a plan back on an empty field (for tests and as a check).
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

// layouts: the unshifted rows of the supported keyboards. qwertz stays exactly as before
// (16.12.2026), so that installations with a German keyboard type as before.
var layouts = map[string][]string{
	"qwertz": {"1234567890ß", "qwertzuiopü", "asdfghjklöä", "yxcvbnm,.-"},
	"qwerty": {"1234567890-", "qwertyuiop[", "asdfghjkl;'", "zxcvbnm,./"},
	"azerty": {"1234567890)", "azertyuiop^", "qsdfghjklmù", "wxcvbn,;:!"},
}

var (
	layoutOnce sync.Once
	layoutName string
)

// Layout: the keyboard the typos follow, determined once per process: config input.keyboard,
// otherwise (auto) the first layout of setxkbmap -query. Tests, no X server, no setxkbmap or an
// unknown answer: qwertz, as before.
func Layout() string {
	layoutOnce.Do(func() {
		layoutName = "qwertz"
		if testing.Testing() {
			return
		}
		if c, err := config.Load(); err == nil && c.Config.Input.Keyboard != "" && c.Config.Input.Keyboard != "auto" {
			layoutName = c.Config.Input.Keyboard
			return
		}
		if out, err := exec.Command("setxkbmap", "-query").Output(); err == nil {
			layoutName = layoutFor(string(out))
		}
	})
	return layoutName
}

// layoutFor maps the output of setxkbmap -query to a layout: the first of several ("de,us").
func layoutFor(query string) string {
	for _, l := range strings.Split(query, "\n") {
		k, v, ok := strings.Cut(l, ":")
		if !ok || strings.TrimSpace(k) != "layout" {
			continue
		}
		first, _, _ := strings.Cut(strings.TrimSpace(v), ",")
		switch first {
		case "de", "at", "ch", "cz", "sk", "hu", "si", "hr":
			return "qwertz"
		case "fr", "be":
			return "azerty"
		case "":
			return "qwertz"
		}
		return "qwerty"
	}
	return "qwertz"
}

// neighbor returns a neighbouring key on the layout (only Latin letters, digits and the
// punctuation of the rows; Arabic letters get no typo).
func neighbor(rng *rand.Rand, r rune) (rune, bool) {
	return neighborOn(layouts[Layout()], rng, r)
}

func neighborOn(rows []string, rng *rand.Rand, r rune) (rune, bool) {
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
