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

// Captchas (spec 7.4, acceptance 10.7). sias never solves a captcha. On an ordinary page the
// persona leaves it and avoids the host for the rest of the session. If a search engine
// demands a captcha, it suspects a bot behind your IP – that also hits your own browsing.
// Then the session ends (ErrCaptcha) and the daemon pauses.

// ErrCaptcha: a search engine demanded a captcha.
var ErrCaptcha = errors.New("Captcha einer Suchmaschine")

var captchaTitles = []string{
	"just a moment", "attention required! | cloudflare", "verify you are human", "verifying you are human",
	"confirm you are human", "let's confirm you are human", "let’s confirm you are human",
	"are you a robot", "are you human", "human verification", "please verify you are a human",
	"unusual traffic", "ungewöhnlicher datenverkehr", "bist du ein mensch", "sind sie ein mensch",
	"sind sie ein roboter", "bist du ein roboter", "ddos-guard", "security check", "sicherheitsüberprüfung",
	"التحقق من أنك إنسان", "هل أنت إنسان",
}

// captchaKind detects a captcha or bot check page by address and title; "" if none.
// Check pages have short, fixed titles: only the start of the title is compared. On search
// engines only the address counts – the title of a results page contains the search term
// ("security check flughafen – Google Suche").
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

// CaptchaKind detects a captcha page in a history entry (acceptance 10.7: your own rate).
// Common search engines count as such.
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

// captchaOf: captchaKind for a page that was read. A title hit only counts on pages with fewer
// than 10 links – real check pages are sparse, a video "Are you a robot?" is not. This keeps a
// false alarm from blocking a big host for 24 hours.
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

// waitChallenge waits up to 12 s for a check page to disappear by itself and then reads the
// page again. true with the new page if it is no longer a captcha.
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

// avoided: hosts that showed a captcha in this session.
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

// onCaptcha handles a captcha page. true: end the session (search engine).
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

// leaveWall remembers "accept or subscribe" on the host of raw: the persona declines cookies
// and avoids the host for the rest of the session (decision 07.12.2026).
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

// botCheck: message of a bot check above the content ("Sign in to confirm you're not a bot").
func botCheck(msg string) bool {
	m := strings.ToLower(msg)
	return strings.Contains(m, "not a bot") || strings.Contains(m, "kein bot")
}
