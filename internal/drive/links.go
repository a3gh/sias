package drive

import (
	"net/url"
	"strings"
	"unicode"
	"unicode/utf8"

	"sias/internal/vorgaben"
)

// Linkauswahl: Interessen der Persona vor Zufall (12.12.2026: „Freizeit“ klickte sich auf
// kleinanzeigen.de zu Traktor-Ersatzteilen und bei Amazon durch Hilfeseiten).

// themeHit: Thema t kommt in lower (klein geschrieben) vor. Kurze Themen nur als ganzes Wort –
// „git“ steckt auch in „digital“, „api“ in „kapital“; längere auch in Zusammensetzungen
// („browserspiele“).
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

// Pfadteile von Seiten über die Website selbst: Hilfe, Stellen, Presse. Kaum jemand klickt dort
// beim Stöbern hin. Nicht „security“ und „status“: heise.de/security ist eine Rubrik, /status/ ein
// Beitrag in sozialen Netzen.
var metaParts = map[string]bool{
	"help": true, "hilfe": true, "support": true, "faq": true, "contact": true, "kontakt": true, "feedback": true,
	"about": true, "about-us": true, "ueber-uns": true, "über-uns": true, "company": true, "unternehmen": true,
	"jobs": true, "careers": true, "career": true, "karriere": true, "press": true, "presse": true, "legal": true,
	"investors": true, "registry": true, "registries": true, "gift-cards": true, "sitemap": true,
	"barrierefreiheit": true, "accessibility": true, "affiliate": true, "partner": true,
}

// placeWeight dämpft Links in Fußzeile und Menüs sowie Seiten über die Website selbst.
func placeWeight(l link) float64 {
	w := 1.0
	switch l.Ort {
	case "fuss":
		w = vorgaben.LinkFuss
	case "nav":
		w = vorgaben.LinkNav
	}
	if u, err := url.Parse(l.Href); err == nil {
		for _, p := range strings.Split(strings.ToLower(u.Path), "/") {
			if metaParts[p] {
				return min(w, vorgaben.LinkFuss)
			}
		}
	}
	return w
}
