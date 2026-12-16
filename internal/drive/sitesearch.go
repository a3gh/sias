package drive

import (
	"context"
	"net/url"
	"strings"
	"time"

	"sias/internal/behavior"
	"sias/internal/typing"
)

// Search within pages (F-N8, F-D1): on YouTube, Wikipedia, Fandom, Reddit, in forums and
// libraries the persona searches with its search terms in the page's search field. Typing only
// happens in a plain GET search form of the same host (the extension checks that). If there is
// no field, sias uses the search address of known sites – as after submitting.
// Shares: defaults.SiteSearch*.

// siteSearchURL: results page of the search for q on site u, for known sites; otherwise "".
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

// searchFirst: start pages on which people almost always search first (without history
// YouTube shows no recommendations).
func searchFirst(u *url.URL) bool {
	h := strings.ToLower(u.Hostname())
	return (h == "www.youtube.com" || h == "youtube.com") && strings.Trim(u.Path, "/") == ""
}

// siteSearch searches on the current page. false: no search possible (search engine, no
// search term, no search field and no known search address).
func (s *session) siteSearch(ctx context.Context, pg pageInfo) bool {
	u, err := url.Parse(pg.URL)
	if err != nil || s.f.IsSearchHost(u.Hostname()) {
		return false
	}
	// The term fits the page: from the area it belongs to (otherwise the session topic).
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
	// The typed search is a visit to the host too: rate limit (F-X4).
	if err := s.f.Take(pg.URL, time.Now()); err != nil {
		return false
	}
	if s.rng.Float64() < behavior.Get().SiteSearchType {
		keys := typing.Plan(s.rng, q, typing.Default())
		tr, err := s.srv.Call("type", map[string]any{"tabId": s.tab, "keys": keys, "submit": true, "site": true}, 120*time.Second)
		s.arrived = time.Now()
		if err == nil && tr["found"] == true {
			if tr["submitted"] == true {
				s.f.Note(pg.URL, s.arrived) // submitted only after typing
			}
			if tr["submitted"] == true && !s.stayed(ctx, pg.URL) {
				s.siteSearches++
				s.depth++
				s.trace("    Seitensuche getippt: %q auf %s", q, u.Hostname())
				return true
			}
			// Field without a form (search by script) or submitted without a page change (check24.de
			// opens a layer, 07.12.2026): results page directly, if known.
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

// Parameters that only create a variant of the same page (translation, sorting, language,
// origin) – not the page itself like v= on YouTube or page= when paging.
var variantKeys = map[string]bool{"tl": true, "sort": true, "hl": true, "lang": true, "ref": true, "ref_source": true, "t": true, "share_id": true}

// variantOf: a is the same page as b, only with other variant parameters (e.g. Reddit
// ?tl=it, the machine translation of a thread).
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

// navWeight damps links people rarely follow: the site's start page (logo, "Home") and "up"
// (a parent path of the current page, e.g. back to the subreddit).
// Videos on YouTube are preferred.
func navWeight(href, cur string) float64 {
	u, err1 := url.Parse(href)
	c, err2 := url.Parse(cur)
	if err1 != nil || err2 != nil {
		return 1
	}
	p := strings.Trim(u.Path, "/")
	if u.Hostname() == c.Hostname() {
		if p == "" && u.RawQuery == "" {
			return behavior.Get().LinkHome
		}
		if cp := strings.Trim(c.Path, "/"); p != "" && strings.HasPrefix(cp, p+"/") && u.RawQuery == "" {
			return behavior.Get().LinkParent
		}
	}
	if h := u.Hostname(); (h == "www.youtube.com" || h == "youtube.com") && p == "watch" {
		return behavior.Get().LinkVideo
	}
	return 1
}

// consentTimeout: the banner check normally takes well under a second. On 14.12.2026 it hung once
// until the old limit of 30 s, and the page stayed in front for about 50 s. A human does not look
// for a banner that long.
var consentTimeout = 5 * time.Second

// consent answers a cookie banner on the host of page once per session, as the persona does
// (cookies = ablehnen | akzeptieren). true: clicked, the page has changed.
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
	r, err := s.srv.Call("consent", map[string]any{"tabId": s.tab, "mode": mode}, consentTimeout)
	if err == nil && r["payOrOk"] == true {
		s.wall = true
	}
	if err != nil || r["clicked"] != true {
		return false
	}
	s.trace("    Cookie-Banner: %q auf %s", r["text"], h)
	return true
}

// stayed: after submitting, the tab is still on before – the search loaded nothing.
func (s *session) stayed(ctx context.Context, before string) bool {
	// Look up to three times: some sites (Wikipedia) load slowly after submitting.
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
