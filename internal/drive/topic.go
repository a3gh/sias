package drive

import (
	"context"
	"net/url"
	"strings"
	"time"

	"sias/internal/behavior"
	"sias/internal/bridge"
	"sias/internal/persona"
	"sias/internal/safety"
)

// Topic clusters per session (spec 6): a session has a main area, drawn by the persona's
// weights. Entries and searches mostly stay there; occasionally they go into another area – a
// digression only temporarily, otherwise the session's topic changes with some probability.
// Main area, digressions and switches all follow the weights, so that over many sessions the
// shares match the persona's weights.
// Shares: defaults.TopicStay, defaults.TopicSwitch.

func newSession(o Options, p *persona.Persona, f *safety.Filter, srv *bridge.Server) *session {
	s := &session{o: o, p: p, srv: srv, f: f, rng: o.Rand, badMach: map[string]bool{}, qArea: -1, qFixed: -1}
	s.now = o.Now
	if s.now.IsZero() {
		s.now = time.Now()
	}
	s.areaW = areaWeights(p, s.now)
	s.topic = s.weighted(func(b persona.Area) bool { return len(b.Pages) > 0 })
	return s
}

// area picks the area for the next entry (search: for the next search, then only areas with
// search terms). -1 if no area fits.
func (s *session) area(search bool) int {
	ok := func(b persona.Area) bool {
		if search {
			return len(b.Searches) > 0
		}
		return len(b.Pages) > 0
	}
	if s.topic >= 0 && ok(s.p.Areas[s.topic]) && s.rng.Float64() < behavior.Get().TopicStay {
		return s.topic
	}
	i := s.weighted(ok)
	if i >= 0 && i != s.topic && s.p.Areas[i].Kind != "abschweifung" && s.rng.Float64() < behavior.Get().TopicSwitch {
		s.trace("    Themenwechsel: %s → %s", s.areaName(s.topic), s.p.Areas[i].Name)
		s.topic = i
	}
	return i
}

// weighted draws an area by weight among those for which ok holds; -1 if none.
func (s *session) weighted(ok func(persona.Area) bool) int {
	var total float64
	last := -1
	for i, b := range s.p.Areas {
		if ok(b) {
			total += s.weight(i)
			last = i
		}
	}
	if last < 0 || total <= 0 {
		return last
	}
	x := s.rng.Float64() * total
	for i, b := range s.p.Areas {
		if !ok(b) {
			continue
		}
		x -= s.weight(i)
		if x <= 0 {
			return i
		}
	}
	return last
}

// weight: weight of area i in this session (with drift, F-P3).
func (s *session) weight(i int) float64 {
	if i < len(s.areaW) {
		return s.areaW[i]
	}
	return s.p.Areas[i].Weight
}

// areaOfPage: area a page belongs to – the start page with the longest matching prefix
// (host[/path]). If the host belongs to several areas (YouTube, Reddit start page), the
// session topic applies if it is among them. -1 if no start page fits.
func (s *session) areaOfPage(raw string) int {
	u, err := url.Parse(raw)
	if err != nil {
		return -1
	}
	page := strings.ToLower(strings.TrimPrefix(u.Hostname(), "www.") + strings.TrimSuffix(u.Path, "/"))
	best, bestLen, tie := -1, 0, map[int]bool{}
	for i, b := range s.p.Areas {
		for _, seed := range b.Pages {
			sd := strings.ToLower(strings.TrimSuffix(strings.TrimPrefix(seed, "www."), "/"))
			if page != sd && !strings.HasPrefix(page, sd+"/") {
				continue
			}
			switch {
			case len(sd) > bestLen:
				best, bestLen, tie = i, len(sd), map[int]bool{i: true}
			case len(sd) == bestLen:
				tie[i] = true
			}
		}
	}
	if len(tie) > 1 {
		if tie[s.topic] {
			return s.topic
		}
		return -1
	}
	return best
}

// areaOf: index of the area that lists seed as start page, or -1.
func areaOf(p *persona.Persona, seed string) int {
	for i, b := range p.Areas {
		for _, x := range b.Pages {
			if x == seed {
				return i
			}
		}
	}
	return -1
}

func (s *session) areaName(i int) string {
	if i < 0 || i >= len(s.p.Areas) {
		return "-"
	}
	return s.p.Areas[i].Name
}

// wantPage decides after reading whether to page on to the next page, and returns its address
// or "". A run starts with defaults.PageStart (results pages: defaults.PageStartSearch, then
// only one page) and lasts runLength pages.
func (s *session) wantPage(pg pageInfo) string {
	next := nextPage(pg)
	if next == "" || s.f.CheckLink(next, "", "") != nil {
		s.paging = 0
		return ""
	}
	if s.paging > 0 {
		s.paging--
		return next
	}
	// End of a run: do not start the next one right away – otherwise a persona paged through the heise
	// start page up to ?p=18 on 08.12.2026. Only again after another step.
	if s.pageRun {
		s.pageRun = false
		return ""
	}
	onSearch := false
	if u, err := url.Parse(pg.URL); err == nil {
		onSearch = s.f.IsSearchHost(u.Hostname())
	}
	if onSearch {
		if s.rng.Float64() < behavior.Get().PageStartSearch {
			return next
		}
		return ""
	}
	if s.rng.Float64() < behavior.Get().PageStart {
		s.paging = runLength(s.rng, s.pageMean()) - 1
		s.pageRun = true
		return next
	}
	return ""
}

func (s *session) pageMean() float64 {
	if m := s.p.Discovery.Paging; m >= 1 {
		return m
	}
	return behavior.Get().PageMean
}

// turnPage turns the page (click on the visible link). Paging does not count against
// max_tiefe. false: the host's rate limit, then the session goes on normally.
func (s *session) turnPage(ctx context.Context, next string) bool {
	if !s.take(ctx, next) {
		s.paging = 0
		// Stopped while waiting: true, so that the main loop ends instead of visiting anything else.
		return s.checkStop(ctx) != nil
	}
	if !s.clickTo(next) {
		s.paging = 0 // loading aborted: run over
		return true
	}
	s.paged++
	s.trace("    geblättert (noch %d): %s", s.paging, shortURL(next))
	return true
}

func (s *session) trace(format string, a ...any) {
	if s.o.Trace != nil {
		s.o.Trace(format, a...)
	}
}
