package drive

import "testing"

func TestReadable(t *testing.T) {
	deEn := map[string]float64{"de": 0.85, "en": 0.15}
	ar := map[string]float64{"ar": 0.7, "en": 0.2, "de": 0.1}
	for _, c := range []struct {
		text  string
		langs map[string]float64
		want  bool
	}{
		{"Українська", deEn, false},
		{"Kindergeld beantragen", deEn, true},
		{"", deEn, true},
		{"→ 42", deEn, true},
		{"العربية", deEn, false},
		{"صحيح البخاري", ar, true},
		{"Kindergeld", ar, true},
		{"中文", ar, false},
	} {
		if got := readable(c.text, c.langs); got != c.want {
			t.Errorf("readable(%q) = %v, erwartet %v", c.text, got, c.want)
		}
	}
}
