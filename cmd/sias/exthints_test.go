package main

import (
	"strings"
	"testing"
	"time"

	"sias/internal/brave"
)

func TestExtHintsFor(t *testing.T) {
	since := time.Date(2026, 12, 16, 19, 0, 0, 0, time.Local)
	before, after := since.Add(-time.Minute), since.Add(10*time.Minute)
	cases := []struct {
		d    brave.ExtDiag
		want []string // substrings, one per hint, in order
	}{
		{brave.ExtDiag{Registered: true, Disabled: true, Saved: after}, []string{"ausgeschaltet"}},
		{brave.ExtDiag{Saved: before}, []string{"nicht gespeichert"}},
		{brave.ExtDiag{Saved: after}, []string{"zuletzt um 19:10", "/x/extension"}},
		{brave.ExtDiag{Saved: after, Elsewhere: []string{"Privat"}, Orphans: []string{"/old/extension"}},
			[]string{`anderen Profil: "Privat"`, "gelöschten Ordner registriert (/old/extension)", "zuletzt um"}},
		{brave.ExtDiag{}, []string{"nicht lesbar"}},
	}
	for i, c := range cases {
		got := extHintsFor(c.d, "Freizeit", "Example Helper", "abc", "/x/extension", since)
		n := len(c.want)
		if strings.Contains(c.want[n-1], "/x/") { // both substrings in one hint
			n = 1
		}
		if len(got) != n {
			t.Errorf("%d: %d Hinweise, erwartet %d: %q", i, len(got), n, got)
			continue
		}
		all := strings.Join(got, "\n")
		for _, w := range c.want {
			if !strings.Contains(all, w) {
				t.Errorf("%d: %q fehlt in %q", i, w, all)
			}
		}
	}
}
