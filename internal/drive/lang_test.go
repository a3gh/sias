package drive

import (
	"math/rand/v2"
	"testing"

	"sias/internal/persona"
)

func langPersona(de, en, ar float64) *persona.Persona {
	return &persona.Persona{
		Persona: persona.Meta{ID: "t", Sprachen: map[string]float64{"de": de, "en": en, "ar": ar}},
		Bereiche: []persona.Bereich{{Name: "a", Gewicht: 1, Seiten: []string{"a.example"},
			Suchen: map[string][]string{"de": {"de eins", "de zwei"}, "en": {"en one", "en two"}, "ar": {"عربي واحد", "عربي اثنان"}}}},
	}
}

// Follow-up searches in the same area switch language more often than independent draws would.
func TestCrossLanguageFollowUp(t *testing.T) {
	p := langPersona(0.9, 0.1, 0)
	switches, pairs := 0, 0
	for i := range 2000 {
		s := newSession(Options{Rand: rand.New(rand.NewPCG(uint64(i), 11))}, p, nil, nil)
		_ = s.pickQueryOnce()
		first := s.qLang
		_ = s.pickQueryOnce()
		pairs++
		if s.qLang != first {
			switches++
		}
	}
	// Independent: 2·0.9·0.1 = 0.18 (languages without a share only get 0.01).
	if r := float64(switches) / float64(pairs); r < 0.35 {
		t.Errorf("Sprachwechsel in %.2f der Folgesuchen, erwartet deutlich über 0,18", r)
	}
}

func TestOtherLang(t *testing.T) {
	// Rana-like: 5 % English is too little for a follow-up search.
	p := langPersona(0.3, 0.05, 0.65)
	s := newSession(Options{Rand: rand.New(rand.NewPCG(1, 1))}, p, nil, nil)
	for range 200 {
		if l := s.otherLang([]string{"ar", "de", "en"}, "ar"); l != "de" {
			t.Fatalf("otherLang = %q", l)
		}
	}
	if l := s.otherLang([]string{"de"}, "de"); l != "" {
		t.Errorf("ohne zweite Sprache: %q", l)
	}
}
