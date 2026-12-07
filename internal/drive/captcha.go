package drive

import (
	"errors"
	"net/url"
	"strings"

	"sias/internal/safety"
)

// Captchas (Pflichtenheft 7.4, Abnahme 10.7). sias löst nie ein Captcha. Auf einer gewöhnlichen
// Seite verlässt die Persona sie und meidet den Host für den Rest der Sitzung. Verlangt eine
// Suchmaschine ein Captcha, hat sie Bot-Verdacht gegen deine IP – das trifft auch dein eigenes
// Surfen. Dann endet die Sitzung (ErrCaptcha), und der Daemon pausiert.

// ErrCaptcha: Eine Suchmaschine hat ein Captcha verlangt.
var ErrCaptcha = errors.New("Captcha einer Suchmaschine")

var captchaTitles = []string{
	"just a moment", "attention required! | cloudflare", "verify you are human", "verifying you are human",
	"are you a robot", "are you human", "human verification", "please verify you are a human",
	"unusual traffic", "ungewöhnlicher datenverkehr", "bist du ein mensch", "sind sie ein mensch",
	"sind sie ein roboter", "bist du ein roboter", "ddos-guard", "security check", "sicherheitsüberprüfung",
	"captcha", "التحقق من أنك إنسان", "هل أنت إنسان",
}

// captchaKind erkennt eine Captcha- oder Bot-Prüfseite an Adresse und Titel; "" wenn keine.
func captchaKind(p safety.Page) string {
	u, err := url.Parse(p.URL)
	if err == nil {
		h, path := strings.ToLower(u.Hostname()), strings.ToLower(u.Path)
		switch {
		case strings.Contains(h, "google.") && strings.HasPrefix(path, "/sorry"):
			return "Google"
		case strings.Contains(path, "/cdn-cgi/challenge-platform") || strings.Contains(u.RawQuery, "__cf_chl"):
			return "Cloudflare"
		case h == "challenges.cloudflare.com":
			return "Cloudflare"
		case strings.Contains(path, "captcha"):
			return "Adresse"
		}
	}
	t := strings.ToLower(p.Title)
	for _, w := range captchaTitles {
		if strings.Contains(t, w) {
			return "Titel"
		}
	}
	return ""
}

// avoided: Hosts, die in dieser Sitzung ein Captcha zeigten.
func (s *session) avoided(target string) bool {
	if len(s.avoid) == 0 {
		return false
	}
	u, err := url.Parse(target)
	return err == nil && s.avoid[strings.ToLower(u.Hostname())]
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
	s.o.Log("Captcha (%s) – Seite verlassen", kind)
	return false
}
