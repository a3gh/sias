package drive

import (
	"math/rand/v2"
	"strings"
	"testing"
	"time"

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
		// Ergebnisseiten: der Titel enthält den Suchbegriff – nie ein Captcha.
		{"https://www.google.com/search?q=security+check+flughafen", "security check flughafen - Google Suche", ""},
		{"https://search.brave.com/search?q=just+a+moment", "just a moment - Brave Search", ""},
		{"https://duckduckgo.com/?q=captcha+geht+nicht", "captcha geht nicht at DuckDuckGo", ""},
		{"https://www.google.com/search?q=recaptcha", "Just a moment lyrics - Google Suche", ""},
		// Gewöhnliche Seiten: nur am Anfang des Titels, nicht das nackte Wort.
		{"https://de.wikipedia.org/wiki/CAPTCHA", "CAPTCHA – Wikipedia", ""},
		{"https://www.youtube.com/watch?v=x", "Song – Just a Moment (Live) - YouTube", ""},
	}
	search := func(h string) bool {
		return h == "www.google.com" || h == "search.brave.com" || h == "duckduckgo.com"
	}
	for _, c := range cases {
		if got := captchaKind(safety.Page{URL: c.url, Title: c.title}, search); got != c.want {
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

// Über Sitzungen gemiedene Hosts (Captcha/Sperrseite): nie als Einstieg, nie aufgerufen.
func TestAvoidAcrossSessions(t *testing.T) {
	p, f, _ := setup(t)
	i := areaOf(p, "www.reddit.com/r/incremental_games")
	av := map[string]time.Time{"www.reddit.com": time.Now().Add(time.Hour)}
	hosts := map[string]bool{}
	s := newSession(Options{Rand: rand.New(rand.NewPCG(2, 2)), Avoid: av, Log: func(string, ...any) {}, Trace: func(string, ...any) {}}, p, f, nil)
	s.topic = i
	for range 300 {
		hosts[strings.SplitN(s.pickSeed(), "/", 2)[0]] = true
	}
	if hosts["www.reddit.com"] {
		t.Error("gemiedener Host als Einstieg")
	}
	if s.navigate("https://www.reddit.com/r/WebGames") {
		t.Error("gemiedener Host aufgerufen")
	}
	var got string
	s2 := newSession(Options{Rand: rand.New(rand.NewPCG(2, 2)), Log: func(string, ...any) {}, OnAvoid: func(h string) { got = h }}, p, f, nil)
	s2.onCaptcha(safety.Page{URL: "https://www.reddit.com/r/x"}, "Sperrseite")
	if got != "www.reddit.com" {
		t.Errorf("OnAvoid %q", got)
	}
}

// Ein Titel wie eine Prüfseite auf einer Seite voller Links ist kein Captcha.
func TestCaptchaOfNeedsSparsePage(t *testing.T) {
	p, f, _ := setup(t)
	s := newSession(Options{Rand: rand.New(rand.NewPCG(1, 1))}, p, f, nil)
	pg := pageInfo{Page: safety.Page{URL: "https://www.youtube.com/watch?v=x", Title: "Are you a robot? (Official Video) - YouTube"}}
	for range 30 {
		pg.Links = append(pg.Links, link{Href: "https://www.youtube.com/watch?v=y", Text: "Ein anderes Video mit Titel"})
	}
	if k := s.captchaOf(pg); k != "" {
		t.Errorf("Video als Captcha erkannt: %s", k)
	}
	pg.Links = pg.Links[:2]
	if k := s.captchaOf(pg); k != "Titel" {
		t.Errorf("karge Prüfseite nicht erkannt: %q", k)
	}
}

func TestCaptchaIframe(t *testing.T) {
	p, f, _ := setup(t)
	s := newSession(Options{Rand: rand.New(rand.NewPCG(1, 1))}, p, f, nil)
	pg := pageInfo{Page: safety.Page{URL: "https://www.kicker.de/", Title: "kicker"}, Challenge: true}
	if s.captchaOf(pg) != "iframe" {
		t.Error("Captcha im iframe nicht erkannt")
	}
}

func TestLeaveWallAvoidsHostForSession(t *testing.T) {
	p, f, _ := setup(t)
	s := newSession(Options{Rand: rand.New(rand.NewPCG(1, 1))}, p, f, nil)
	s.wall = true
	s.leaveWall("https://WWW.Golem.de/news/")
	if s.wall || s.walls != 1 {
		t.Errorf("wall=%v walls=%d", s.wall, s.walls)
	}
	if !s.avoided("https://www.golem.de/specials/") {
		t.Error("Host nach „Zustimmen oder Abo“ nicht gemieden")
	}
	if s.avoided("https://www.heise.de/") {
		t.Error("fremder Host gemieden")
	}
	// Nur für die Sitzung: nichts landet in der 24-h-Liste.
	if len(s.o.Avoid) != 0 {
		t.Error("Abo-Wand darf nicht in die 24-h-Liste")
	}
}

func TestBotCheck(t *testing.T) {
	if !botCheck("confirm you’re not a bot") || !botCheck("bestätigen, dass du kein Bot bist") {
		t.Error("Bot-Prüfung nicht erkannt")
	}
	if botCheck("Access Denied") {
		t.Error("Sperrseite als Bot-Prüfung")
	}
}
