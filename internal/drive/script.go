package drive

import "unicode"

// Scripts of the languages a persona can read. Unknown languages count as Latin.
var langScript = map[string]*unicode.RangeTable{
	"ar": unicode.Arabic, "fa": unicode.Arabic, "ur": unicode.Arabic,
	"ru": unicode.Cyrillic, "uk": unicode.Cyrillic, "bg": unicode.Cyrillic, "sr": unicode.Cyrillic,
	"el": unicode.Greek, "he": unicode.Hebrew, "ja": unicode.Han, "zh": unicode.Han, "ko": unicode.Hangul,
}

var scripts = []*unicode.RangeTable{unicode.Latin, unicode.Arabic, unicode.Cyrillic, unicode.Greek,
	unicode.Hebrew, unicode.Han, unicode.Hangul, unicode.Hiragana, unicode.Katakana, unicode.Thai,
	unicode.Devanagari, unicode.Armenian, unicode.Georgian}

// readable: the link text is mostly in a script used by one of the languages langs.
// Texts without letters (symbols, numbers) count as readable.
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
