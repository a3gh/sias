package drive

import "unicode"

// Schriften der Sprachen, die eine Persona lesen kann. Unbekannte Sprachen gelten als lateinisch.
var langScript = map[string]*unicode.RangeTable{
	"ar": unicode.Arabic, "fa": unicode.Arabic, "ur": unicode.Arabic,
	"ru": unicode.Cyrillic, "uk": unicode.Cyrillic, "bg": unicode.Cyrillic, "sr": unicode.Cyrillic,
	"el": unicode.Greek, "he": unicode.Hebrew, "ja": unicode.Han, "zh": unicode.Han, "ko": unicode.Hangul,
}

var scripts = []*unicode.RangeTable{unicode.Latin, unicode.Arabic, unicode.Cyrillic, unicode.Greek,
	unicode.Hebrew, unicode.Han, unicode.Hangul, unicode.Hiragana, unicode.Katakana, unicode.Thai,
	unicode.Devanagari, unicode.Armenian, unicode.Georgian}

// readable: Der Linktext steht überwiegend in einer Schrift, die eine der Sprachen langs nutzt.
// Texte ohne Buchstaben (Symbole, Zahlen) gelten als lesbar.
func readable(text string, langs map[string]float64) bool {
	count := map[*unicode.RangeTable]int{}
	letters := 0
	for _, r := range text {
		if !unicode.IsLetter(r) {
			continue
		}
		letters++
		for _, sc := range scripts {
			if unicode.Is(sc, r) {
				count[sc]++
				break
			}
		}
	}
	if letters == 0 {
		return true
	}
	var top *unicode.RangeTable
	for sc, n := range count {
		if top == nil || n > count[top] {
			top = sc
		}
	}
	if top == nil {
		return true
	}
	if top == unicode.Hiragana || top == unicode.Katakana {
		top = unicode.Han
	}
	for l, w := range langs {
		if w <= 0 {
			continue
		}
		sc, ok := langScript[l]
		if !ok {
			sc = unicode.Latin
		}
		if sc == top {
			return true
		}
	}
	return false
}
