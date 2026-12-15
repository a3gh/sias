package drive

import (
	"context"
	"errors"
	"net/url"
	"strings"
	"time"

	"sias/internal/bridge"
	"sias/internal/defaults"
)

// Search harvest for the persona generator (F-P6, phase G3; test instance only): searches each
// query once on one of the persona's search engines and reads the results page – which domains
// it lists and which related searches it offers. Nothing of the results is opened; the extension
// only lets the tab go to the persona's allowed hosts anyway.

// ddgHTML: DuckDuckGo without script – the results are in the page as delivered.
const ddgHTML = "html.duckduckgo.com"

// HarvestQuery: one search of the harvest.
type HarvestQuery struct {
	Keyword string // the keyword the search belongs to
	Query   string
}

// HarvestResult: what one results page showed.
type HarvestResult struct {
	Keyword, Query, Engine string
	Hosts                  []string // hosts of the results, in order of appearance, without search engines
	Texts                  []string // per host: link text and path of its first result link (lower case)
	Related                []string // related searches offered by the engine
	Status                 string   // "ok" or why nothing came (captcha, error …)
}

// searchOwned: hosts of the search engines themselves and their services – never results.
func searchOwned(h string) bool {
	for _, s := range []string{"google.", "googleusercontent.", "gstatic.", "brave.com", "duckduckgo.",
		"bing.com", "microsoft.com", "ecosia.", "startpage.", "qwant."} {
		if strings.HasPrefix(h, s) || strings.Contains(h, "."+s) {
			return true
		}
	}
	return false
}

// resultHosts: hosts of the content links on a results page and the related searches (links back to
// the same engine with another q).
func resultHosts(pg pageInfo, engine string) (hosts, texts, related []string) {
	cur := ""
	if u, err := url.Parse(pg.URL); err == nil {
		cur = strings.ToLower(strings.TrimSpace(u.Query().Get("q")))
	}
	seen := map[string]bool{}
	for _, l := range pg.Links {
		u, err := url.Parse(l.Href)
		if err != nil || (u.Scheme != "https" && u.Scheme != "http") {
			continue
		}
		// DuckDuckGo's HTML results go through a redirect (/l/?uddg=<target>).
		if strings.HasSuffix(u.Hostname(), "duckduckgo.com") && strings.HasPrefix(u.Path, "/l/") {
			if t, err := url.Parse(u.Query().Get("uddg")); err == nil && t.Hostname() != "" {
				u = t
			}
		}
		h := strings.TrimPrefix(strings.ToLower(u.Hostname()), "www.")
		if h == strings.TrimPrefix(engine, "www.") || engine == ddgHTML && h == "html.duckduckgo.com" {
			if q := strings.ToLower(strings.TrimSpace(u.Query().Get("q"))); q != "" && q != cur && !seen["q:"+q] && len(related) < defaults.MaxRelatedPerPage {
				seen["q:"+q] = true
				related = append(related, q)
			}
			continue
		}
		if l.Place != "" || h == "" || searchOwned(h) || seen[h] {
			continue
		}
		seen[h] = true
		hosts = append(hosts, h)
		texts = append(texts, strings.ToLower(strings.Join(strings.Fields(l.Text), " ")+" "+u.Path))
	}
	return hosts, texts, related
}

func (s *session) harvest(ctx context.Context) {
	var engines []string
	for e := range s.p.Persona.SearchEngines {
		if e != ddgHTML {
			engines = append(engines, e)
		}
	}
	for i, q := range s.o.Harvest {
		if ctx.Err() != nil || s.checkStop(ctx) != nil {
			return
		}
		// DuckDuckGo's HTML page first (all results in the page, no script), then Brave Search; in
		// the fresh test profile Google often shows its check page.
		tries := []string{}
		if _, ok := s.p.Persona.SearchEngines[ddgHTML]; ok {
			tries = append(tries, ddgHTML)
		}
		if _, ok := s.p.Persona.SearchEngines["search.brave.com"]; ok {
			tries = append(tries, "search.brave.com")
		}
		for _, j := range s.rng.Perm(len(engines)) {
			if engines[j] != "search.brave.com" {
				tries = append(tries, engines[j])
			}
		}
		var r HarvestResult
		for _, e := range tries {
			r = s.harvestOne(ctx, q, e)
			if r.Status == "ok" || strings.HasPrefix(r.Status, "abgebrochen") {
				break
			}
			s.o.Trace("    %s: %s", e, r.Status)
		}
		s.o.Log("  Suche %d/%d: %d Treffer-Domains, %d verwandte Suchen (%s)", i+1, len(s.o.Harvest), len(r.Hosts), len(r.Related), r.Status)
		if s.o.OnHarvest != nil {
			s.o.OnHarvest(r)
		}
		if strings.HasPrefix(r.Status, "abgebrochen") {
			return
		}
	}
}

func (s *session) harvestOne(ctx context.Context, q HarvestQuery, engine string) HarvestResult {
	r := HarvestResult{Keyword: q.Keyword, Query: q.Query, Engine: engine}
	target := OmniboxURL(engine, q.Query)
	if engine == ddgHTML {
		target = "https://html.duckduckgo.com/html/?q=" + url.QueryEscape(q.Query)
	}
	if err := s.f.CheckURL(target); err != nil {
		r.Status = "vom Filter gesperrt: " + err.Error()
		return r
	}
	for i := 0; s.f.Take(target, time.Now()) != nil; i++ {
		if i >= 12 {
			r.Status = "Rate-Limit"
			return r
		}
		if err := sleep(ctx, 5*time.Second, s.checkStop); err != nil {
			r.Status = "abgebrochen"
			return r
		}
	}
	_, err := s.srv.Call("navigate", map[string]any{"tabId": s.tab, "url": target, "timeout": 30000}, 45*time.Second)
	if errors.Is(err, bridge.ErrLost) {
		r.Status = "abgebrochen: " + err.Error()
		return r
	}
	if err != nil {
		r.Status = "Fehler: " + err.Error()
		return r
	}
	if s.o.OnPage != nil {
		s.o.OnPage()
	}
	// Results pages fill in after "loaded" (infobox, results by script): read a little later.
	_ = sleep(ctx, time.Duration(2*defaults.CheckLoadMs+s.rng.IntN(defaults.CheckLoadSpanMs))*time.Millisecond, s.checkStop)
	pg, err := s.page()
	switch {
	case err != nil:
		r.Status = "nicht lesbar: " + err.Error()
		return r
	case pg.BlockPage != "":
		r.Status = "Sperrseite"
		return r
	}
	if k := s.captchaOf(pg); k != "" {
		p2, ok := s.waitChallenge(ctx)
		if !ok {
			r.Status = "Captcha (" + k + ")"
			return r
		}
		pg = p2
	}
	r.Hosts, r.Texts, r.Related = resultHosts(pg, engine)
	for i, h := range r.Hosts {
		s.o.Trace("    %s  %q", h, shorten(r.Texts[i], 80))
	}
	if len(r.Hosts) == 0 {
		r.Status = "keine Treffer gelesen"
		return r
	}
	r.Status = "ok"
	return r
}

func shorten(s string, n int) string {
	if r := []rune(s); len(r) > n {
		return string(r[:n]) + "…"
	}
	return s
}
