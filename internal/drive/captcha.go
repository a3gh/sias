package drive

import (
	"context"
	"errors"
	"net/url"
	"strings"
	"time"

	"sias/internal/safety"
	"sias/internal/vorgaben"
)

// Captchas (Pflichtenheft 7.4, Abnahme 10.7). sias löst nie ein Captcha. Auf einer gewöhnlichen
// Seite verlässt die Persona sie und meidet den Host für den Rest der Sitzung. Verlangt eine
// Suchmaschine ein Captcha, hat sie Bot-Verdacht gegen deine IP – das trifft auch dein eigenes
// Surfen. Dann endet die Sitzung (ErrCaptcha), und der Daemon pausiert.

// ErrCaptcha: Eine Suchmaschine hat ein Captcha verlangt.
var ErrCaptcha = errors.New("Captcha einer Suchmaschine")

var captchaTitles = []string{
	"just a moment", "attention required! | cloudflare", "verify you are human", "verifying you are human",
	"confirm you are human", "let's confirm you are human", "let’s confirm you are human",
	"are you a robot", "are you human", "human verification", "please verify you are a human",
	"unusual traffic", "ungewöhnlicher datenverkehr", "bist du ein mensch", "sind sie ein mensch",
	"sind sie ein roboter", "bist du ein roboter", "ddos-guard", "security check", "sicherheitsüberprüfung",
	"التحقق من أنك إنسان", "هل أنت إنسان",
}

// captchaKind erkennt eine Captcha- oder Bot-Prüfseite an Adresse und Titel; "" wenn keine.
// Prüfseiten haben kurze, feste Titel: verglichen wird nur der Anfang des Titels. Auf
// Suchmaschinen zählt nur die Adresse – der Titel einer Ergebnisseite enthält den Suchbegriff
// („security check flughafen – Google Suche“).
func captchaKind(p safety.Page, searchHost func(string) bool) string {
	u, err := url.Parse(p.URL)
	if err != nil {
		return ""
	}
	h, path := strings.ToLower(u.Hostname()), strings.ToLower(u.Path)
	switch {
	case strings.Contains(h, "google.") && strings.HasPrefix(path, "/sorry"):
		return "Google"
	case strings.Contains(path, "/cdn-cgi/challenge-platform") || strings.Contains(u.RawQuery, "__cf_chl"):
		return "Cloudflare"
	case h == "challenges.cloudflare.com":
		return "Cloudflare"
	case strings.HasPrefix(path, "/captcha") || strings.Contains(path, "/sorry/captcha"):
		return "Adresse"
	}
	if searchHost != nil && searchHost(h) {
		return ""
	}
	t := strings.TrimSpace(strings.ToLower(p.Title))
	for _, w := range captchaTitles {
		if strings.HasPrefix(t, w) {
			return "Titel"
		}
	}
	return ""
}

// CaptchaKind erkennt eine Captcha-Seite in einem Verlaufseintrag (Abnahme 10.7: deine eigene
// Rate). Gängige Suchmaschinen gelten als solche.
func CaptchaKind(rawURL, title string) string {
	return captchaKind(safety.Page{URL: rawURL, Title: title}, commonSearchHost)
}

func commonSearchHost(h string) bool {
	switch {
	case strings.Contains(h, "google."), strings.HasSuffix(h, "bing.com"), h == "search.brave.com",
		strings.HasSuffix(h, "duckduckgo.com"), strings.HasSuffix(h, "startpage.com"),
		strings.HasSuffix(h, "ecosia.org"), strings.HasSuffix(h, "qwant.com"):
		return true
	}
	return false
}

// captchaOf: captchaKind für eine gelesene Seite. Ein Titel-Treffer zählt nur auf Seiten mit
// weniger als 10 Links – echte Prüfseiten sind karg, ein Video „Are you a robot?“ nicht. Das
// verhindert, dass ein Fehlalarm einen großen Host 24 Stunden sperrt.
func (s *session) captchaOf(pg pageInfo) string {
	if pg.Challenge {
		return "iframe"
	}
	k := captchaKind(pg.Page, s.f.IsSearchHost)
	if k == "Titel" && len(pg.Links) >= 10 {
		return ""
	}
	return k
}

// waitChallenge wartet bis zu 12 s, ob eine Prüfseite von selbst verschwindet, und liest die
// Seite dann neu. true mit der neuen Seite, wenn sie kein Captcha mehr ist.
func (s *session) waitChallenge(ctx context.Context) (pageInfo, bool) {
	if s.srv == nil {
		return pageInfo{}, false
	}
	for i := 0; i < 3; i++ {
		if err := sleep(ctx, time.Duration(vorgaben.CaptchaWarteMs+s.rng.IntN(vorgaben.CaptchaWarteSpanneMs))*time.Millisecond, s.checkStop); err != nil {
			return pageInfo{}, false
		}
		p, err := s.readPage()
		if err != nil {
			return pageInfo{}, false
		}
		if s.captchaOf(p) == "" && p.BlockPage == "" {
			return p, true
		}
	}
	return pageInfo{}, false
}

// avoided: Hosts, die in dieser Sitzung ein Captcha zeigten.
func (s *session) avoided(target string) bool {
	if len(s.avoid) == 0 && len(s.o.Avoid) == 0 {
		return false
	}
	u, err := url.Parse(target)
	if err != nil {
		return false
	}
	h := strings.ToLower(u.Hostname())
	return s.avoid[h] || s.o.Avoid[h].After(time.Now())
}

// onCaptcha behandelt eine Captcha-Seite. true: Sitzung beenden (Suchmaschine).
func (s *session) onCaptcha(p safety.Page, kind string) bool {
	s.captchas++
	if s.o.OnCaptcha != nil {
		s.o.OnCaptcha()
	}
	u, err := url.Parse(p.URL)
	if err != nil {
		return false
	}
	h := strings.ToLower(u.Hostname())
	if s.f.IsSearchHost(h) || (kind == "Google" && strings.Contains(h, "google.")) {
		s.o.Log("Captcha einer Suchmaschine (%s) – Sitzung beendet", kind)
		return true
	}
	if s.avoid == nil {
		s.avoid = map[string]bool{}
	}
	s.avoid[h] = true
	if s.o.OnAvoid != nil {
		s.o.OnAvoid(h)
	}
	s.o.Log("Captcha (%s) – Seite verlassen, Host vorerst gemieden", kind)
	return false
}

// leaveWall merkt sich „Zustimmen oder Abo“ auf dem Host von raw: Die Persona lehnt Cookies ab
// und meidet den Host für den Rest der Sitzung (Entscheidung 07.12.2026).
func (s *session) leaveWall(raw string) {
	s.wall = false
	s.walls++
	u, err := url.Parse(raw)
	if err != nil || u.Hostname() == "" {
		return
	}
	if s.avoid == nil {
		s.avoid = map[string]bool{}
	}
	s.avoid[strings.ToLower(u.Hostname())] = true
}

// botCheck: Meldung einer Bot-Prüfung über dem Inhalt („Sign in to confirm you’re not a bot“).
func botCheck(msg string) bool {
	m := strings.ToLower(msg)
	return strings.Contains(m, "not a bot") || strings.Contains(m, "kein bot")
}
