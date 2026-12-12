package drive

import (
	"context"
	"net/url"
	"strings"
	"time"

	"sias/internal/typing"
)

// Suche innerhalb von Seiten (F-N8, F-D1): Auf YouTube, Wikipedia, Fandom, Reddit, in Foren und
// Bibliotheken sucht die Persona mit ihren Suchbegriffen im Suchfeld der Seite. Getippt wird
// nur in ein reines GET-Suchformular desselben Hosts (die Erweiterung prüft das). Findet sich
// kein Feld, nutzt sias für bekannte Seiten deren Such-Adresse – wie nach dem Absenden.
const (
	siteSearchRate  = 0.05 // Anteil der Aktionen nach dem Lesen einer Seite
	siteSearchType  = 0.75 // Anteil, der im Suchfeld tippt (statt Such-Adresse direkt)
	siteSearchStart = 0.6  // auf Startseiten mit Suchschwerpunkt (YouTube): Suche statt Klick
)

// siteSearchURL: Ergebnisseite der Suche nach q auf der Seite u, für bekannte Seiten; sonst "".
func siteSearchURL(u *url.URL, q string) string {
	h := strings.ToLower(u.Hostname())
	e := url.QueryEscape(q)
	switch {
	case h == "www.youtube.com" || h == "youtube.com" || h == "m.youtube.com":
		return "https://" + h + "/results?search_query=" + e
	case strings.HasSuffix(h, ".wikipedia.org"):
		return "https://" + h + "/w/index.php?search=" + e
	case strings.HasSuffix(h, ".fandom.com"):
		return "https://" + h + "/wiki/Special:Search?query=" + e
	case h == "www.reddit.com" || h == "old.reddit.com":
		if p := strings.Split(strings.Trim(u.Path, "/"), "/"); len(p) >= 2 && p[0] == "r" {
			return "https://" + h + "/r/" + p[1] + "/search/?q=" + e + "&restrict_sr=1"
		}
		return "https://" + h + "/search/?q=" + e
	}
	return ""
}

// searchFirst: Startseiten, auf denen Menschen fast immer zuerst suchen (ohne Verlauf zeigt
// YouTube keine Empfehlungen).
func searchFirst(u *url.URL) bool {
	h := strings.ToLower(u.Hostname())
	return (h == "www.youtube.com" || h == "youtube.com") && strings.Trim(u.Path, "/") == ""
}

// siteSearch sucht auf der aktuellen Seite. false: keine Suche möglich (Suchmaschine, kein
// Suchbegriff, kein Suchfeld und keine bekannte Such-Adresse).
func (s *session) siteSearch(ctx context.Context, pg pageInfo) bool {
	u, err := url.Parse(pg.URL)
	if err != nil || s.f.IsSearchHost(u.Hostname()) {
		return false
	}
	// Der Begriff passt zur Seite: aus dem Bereich, zu dem sie gehört (sonst Sitzungsthema).
	s.qFixed = s.areaOfPage(pg.URL)
	if s.qFixed < 0 {
		s.qFixed = s.topic
	}
	q := s.pickQuery()
	s.qFixed = -1
	if q == "" {
		return false
	}
	direct := siteSearchURL(u, q)
	// Auch die getippte Suche ist ein Aufruf des Hosts: Rate-Limit (F-X4).
	if err := s.f.Take(pg.URL, time.Now()); err != nil {
		return false
	}
	if s.rng.Float64() < siteSearchType {
		keys := typing.Plan(s.rng, q, typing.Default)
		tr, err := s.srv.Call("type", map[string]any{"tabId": s.tab, "keys": keys, "submit": true, "site": true}, 120*time.Second)
		s.arrived = time.Now()
		if err == nil && tr["found"] == true {
			if tr["submitted"] == true {
				s.f.Note(pg.URL, s.arrived) // abgeschickt wird erst nach dem Tippen
			}
			if tr["submitted"] == true && !s.stayed(ctx, pg.URL) {
				s.siteSearches++
				s.depth++
				s.trace("    Seitensuche getippt: %q auf %s", q, u.Hostname())
				return true
			}
			// Feld ohne Formular (Suche per Skript) oder abgeschickt ohne Seitenwechsel (check24.de
			// öffnet eine Ebene, 07.12.2026): Ergebnisseite direkt, falls bekannt.
			if direct != "" && s.f.CheckURL(direct) == nil {
				s.arrived = time.Now()
				_, _ = s.srv.Call("navigate", map[string]any{"tabId": s.tab, "url": direct}, 45*time.Second)
				s.siteSearches++
				s.depth++
				s.trace("    Seitensuche getippt, Ergebnisse direkt: %q auf %s", q, u.Hostname())
				return true
			}
			return false
		}
	}
	if direct != "" && s.f.CheckURL(direct) == nil {
		s.arrived = time.Now()
		_, _ = s.srv.Call("navigate", map[string]any{"tabId": s.tab, "url": direct}, 45*time.Second)
		s.siteSearches++
		s.depth++
		s.trace("    Seitensuche: %q auf %s", q, u.Hostname())
		return true
	}
	return false
}

// Parameter, die nur eine Variante derselben Seite erzeugen (Übersetzung, Sortierung, Sprache,
// Herkunft) – nicht die Seite selbst wie v= bei YouTube oder page= beim Blättern.
var variantKeys = map[string]bool{"tl": true, "sort": true, "hl": true, "lang": true, "ref": true, "ref_source": true, "t": true, "share_id": true}

// variantOf: a ist dieselbe Seite wie b, nur mit anderen Varianten-Parametern (z. B. Reddit
// ?tl=it, die maschinelle Übersetzung eines Threads).
func variantOf(a, b string) bool {
	ua, err1 := url.Parse(a)
	ub, err2 := url.Parse(b)
	if err1 != nil || err2 != nil || ua.Host != ub.Host || ua.Path != ub.Path {
		return false
	}
	core := func(u *url.URL) string {
		q := u.Query()
		for k := range q {
			if variantKeys[strings.ToLower(k)] || strings.HasPrefix(strings.ToLower(k), "utm_") {
				q.Del(k)
			}
		}
		return q.Encode()
	}
	return core(ua) == core(ub)
}

// navWeight dämpft Links, denen Menschen selten folgen: Startseite der Website (Logo, „Home“)
// und „nach oben“ (ein übergeordneter Pfad der aktuellen Seite, z. B. zurück zum Subreddit).
// Videos auf YouTube werden bevorzugt.
func navWeight(href, cur string) float64 {
	u, err1 := url.Parse(href)
	c, err2 := url.Parse(cur)
	if err1 != nil || err2 != nil {
		return 1
	}
	p := strings.Trim(u.Path, "/")
	if u.Hostname() == c.Hostname() {
		if p == "" && u.RawQuery == "" {
			return 0.15
		}
		if cp := strings.Trim(c.Path, "/"); p != "" && strings.HasPrefix(cp, p+"/") && u.RawQuery == "" {
			return 0.3
		}
	}
	if h := u.Hostname(); (h == "www.youtube.com" || h == "youtube.com") && p == "watch" {
		return 3
	}
	return 1
}

// consent beantwortet einen Cookie-Banner auf dem Host von page einmal je Sitzung, wie die
// Persona es tut (cookies = ablehnen | akzeptieren). true: geklickt, Seite hat sich geändert.
func (s *session) consent(page string) bool {
	u, err := url.Parse(page)
	if err != nil {
		return false
	}
	h := u.Hostname()
	if s.consented[h] {
		return false
	}
	if s.consented == nil {
		s.consented = map[string]bool{}
	}
	s.consented[h] = true
	mode := s.p.Persona.Cookies
	if mode == "" {
		mode = "ablehnen"
	}
	s.wall = false
	r, err := s.srv.Call("consent", map[string]any{"tabId": s.tab, "mode": mode}, 30*time.Second)
	if err == nil && r["payOrOk"] == true {
		s.wall = true
	}
	if err != nil || r["clicked"] != true {
		return false
	}
	s.trace("    Cookie-Banner: %q auf %s", r["text"], h)
	return true
}

// stayed: Nach dem Abschicken steht der Tab noch auf before – die Suche hat nichts geladen.
func (s *session) stayed(ctx context.Context, before string) bool {
	// Bis zu dreimal nachsehen: Manche Seiten (Wikipedia) laden nach dem Abschicken langsam.
	for i := 0; i < 3; i++ {
		if sleep(ctx, 1500*time.Millisecond, s.checkStop) != nil {
			return false
		}
		p, err := s.readPage()
		if err != nil || p.URL != before {
			return false
		}
	}
	s.trace("    Seitensuche abgeschickt, aber kein Seitenwechsel")
	return true
}
