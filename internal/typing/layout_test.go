package typing

import (
	"encoding/json"
	"math/rand/v2"
	"os"
	"strings"
	"testing"
	"unicode"
)

// The German keyboard types exactly as before the layouts (plan of the previous version with a
// fixed seed and a high typo rate, testdata/qwertz-plan.json).
func TestQwertzUnchanged(t *testing.T) {
	if Layout() != "qwertz" {
		t.Fatalf("tests must run with qwertz, got %s", Layout())
	}
	want, err := os.ReadFile("testdata/qwertz-plan.json")
	if err != nil {
		t.Fatal(err)
	}
	rng := rand.New(rand.NewPCG(7, 11))
	o := Options{MedianMs: 170, TypoRate: 0.3, ThinkRate: 0.12}
	var all []Key
	for _, s := range []string{"Wetter Berlin morgen", "linux kernel 6.12 release", "Fußball Ergebnisse"} {
		all = append(all, Plan(rng, s, o)...)
	}
	got, _ := json.Marshal(all)
	if string(got) != strings.TrimSpace(string(want)) {
		t.Error("qwertz plan differs from the previous version")
	}
}

func TestLayoutFor(t *testing.T) {
	for q, want := range map[string]string{
		"rules:      evdev\nmodel:      pc105\nlayout:     de\n": "qwertz",
		"layout:     de,us\n":               "qwertz",
		"layout:     us,de\n":               "qwerty",
		"layout:     gb\n":                  "qwerty",
		"layout:     fr\nvariant:    oss\n": "azerty",
		"layout:     be\n":                  "azerty",
		"layout:     ch\n":                  "qwertz",
		"layout:     ara,us\n":              "qwerty",
		"":                                  "qwertz",
	} {
		if got := layoutFor(q); got != want {
			t.Errorf("%q → %s, want %s", q, got, want)
		}
	}
}

// Neighbours lie on the same keyboard and next to the key; Arabic letters get none.
func TestNeighborLayouts(t *testing.T) {
	rng := rand.New(rand.NewPCG(1, 2))
	cases := map[string]map[rune]string{
		"qwerty": {'y': "tuhg6", 'z': "asx", 'q': "wa1"},
		"azerty": {'a': "zq1", 'w': "qx", 'm': "lùp^!"},
		"qwertz": {'z': "tuhg6", 'y': "ax", 'q': "wa1"},
	}
	for l, keys := range cases {
		for r, allowed := range keys {
			for i := 0; i < 50; i++ {
				n, ok := neighborOn(layouts[l], rng, r)
				if !ok || !strings.ContainsRune(allowed, n) {
					t.Fatalf("%s: neighbour of %c = %c (%v), allowed %s", l, r, n, ok, allowed)
				}
			}
		}
		if n, ok := neighborOn(layouts[l], rng, 'Q'); !ok || !unicode.IsUpper(n) {
			t.Errorf("%s: upper case lost", l)
		}
		if _, ok := neighborOn(layouts[l], rng, 'ب'); ok {
			t.Errorf("%s: Arabic letter got a typo", l)
		}
	}
	// An Arabic query keeps its text.
	if got := Apply(Plan(rng, "طقس برلين غدا", Options{MedianMs: 170, TypoRate: 0.5})); got != "طقس برلين غدا" {
		t.Errorf("Arabic: %q", got)
	}
}
