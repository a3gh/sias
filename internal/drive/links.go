package drive

import (
	"net/url"
	"strings"
	"unicode"
	"unicode/utf8"

	"sias/internal/behavior"
	"sias/internal/defaults"
)

// Link choice: the persona's interests before chance (otherwise a gaming persona clicked its way to
// tractor spare parts on kleinanzeigen.de and through help pages at Amazon).

// themeHit: topic t occurs in lower (lower case). Short topics only as a whole word – "git"
// is also in "digital", "api" in "kapital"; longer ones also in compounds ("browserspiele").
func themeHit(lower, t string) bool {
	if utf8.RuneCountInString(t) > 4 {
		return strings.Contains(lower, t)
	}
	letter := func(r rune) bool { return unicode.IsLetter(r) || unicode.IsDigit(r) }
	for from := 0; ; {
		i := strings.Index(lower[from:], t)
		if i < 0 {
			return false
		}
		i += from
		before, _ := utf8.DecodeLastRuneInString(lower[:i])
		after, _ := utf8.DecodeRuneInString(lower[i+len(t):])
		if (i == 0 || !letter(before)) && (i+len(t) == len(lower) || !letter(after)) {
			return true
		}
		from = i + len(t)
	}
}

// Path parts of pages about the site itself: help, jobs, press. Hardly anyone clicks there
// while browsing. Not "security" and "status": heise.de/security is a section, /status/ a post
// on social networks.
var metaParts = map[string]bool{
	"help": true, "hilfe": true, "support": true, "faq": true, "contact": true, "kontakt": true, "feedback": true,
	"about": true, "about-us": true, "ueber-uns": true, "über-uns": true, "company": true, "unternehmen": true,
	"jobs": true, "careers": true, "career": true, "karriere": true, "press": true, "presse": true, "legal": true,
	"investors": true, "registry": true, "registries": true, "gift-cards": true, "sitemap": true,
	"barrierefreiheit": true, "accessibility": true, "affiliate": true, "partner": true,
}

// placeWeight damps links in the footer and menus as well as pages about the site itself.
func placeWeight(l link) float64 {
	w := 1.0
	switch l.Place {
	case "fuss":
		w = defaults.LinkFooter
	case "nav":
		w = behavior.Get().LinkNav
	}
	if u, err := url.Parse(l.Href); err == nil {
		for _, p := range strings.Split(strings.ToLower(u.Path), "/") {
			if metaParts[p] {
				return min(w, defaults.LinkFooter)
			}
		}
	}
	return w
}
