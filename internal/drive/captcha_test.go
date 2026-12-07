package drive

import (
	"math/rand/v2"
	"testing"

	"sias/internal/safety"
)

func TestCaptchaKind(t *testing.T) {
	cases := []struct {
		url, title, want string
	}{
		{"https://www.google.com/sorry/index?continue=x", "", "Google"},
		{"https://www.google.de/sorry/index", "", "Google"},
		{"https://forum.example/cdn-cgi/challenge-platform/h/b", "", "Cloudflare"},
		{"https://forum.example/?__cf_chl_rt_tk=abc", "", "Cloudflare"},
		{"https://forum.example/thread", "Just a moment...", "Titel"},
		{"https://shop.example/", "Attention Required! | Cloudflare", "Titel"},
		{"https://search.example/captcha?x=1", "", "Adresse"},
		{"https://news.example/artikel", "Bundestag beschließt Haushalt", ""},
		{"https://www.google.com/search?q=sorry", "sorry - Google Suche", ""},
	}
	for _, c := range cases {
		if got := captchaKind(safety.Page{URL: c.url, Title: c.title}); got != c.want {
			t.Errorf("captchaKind(%s, %q) = %q, erwartet %q", c.url, c.title, got, c.want)
		}
	}
}

func TestOnCaptcha(t *testing.T) {
	p, f, _ := setup(t)
	n := 0
	s := newSession(Options{Rand: rand.New(rand.NewPCG(1, 1)), Log: func(string, ...any) {}, Trace: func(string, ...any) {}, OnCaptcha: func() { n++ }}, p, f, nil)
	seed := "https://" + p.Bereiche[0].Seiten[0]
	if s.onCaptcha(safety.Page{URL: seed, Title: "Just a moment..."}, "Titel") {
		t.Error("Captcha auf gewöhnlicher Seite beendet die Sitzung")
	}
	if !s.avoided(seed + "/anderer/pfad") {
		t.Error("Host nach Captcha nicht gemieden")
	}
	if s.navigate(seed) {
		t.Error("gemiedener Host aufgerufen")
	}
	var engine string
	for m := range p.Persona.Suchmaschinen {
		engine = m
	}
	if !s.onCaptcha(safety.Page{URL: "https://" + engine + "/sorry/index"}, "Google") {
		t.Error("Captcha der Suchmaschine beendet die Sitzung nicht")
	}
	if n != 2 || s.captchas != 2 {
		t.Errorf("gezählt %d/%d", n, s.captchas)
	}
}
