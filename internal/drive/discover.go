package drive

import (
	"errors"
	"net/url"
	"strings"
	"time"

	"sias/internal/discover"
	"sias/internal/safety"
	"sias/internal/vorgaben"
)

// Discovery of new domains (spec 5.8). Only active if Options.Discovery is set: the session
// collects hosts of links to foreign domains as candidates but never visits them. Only domains
// checked and admitted between sessions are visited (they are on the session's allow list
// from the start).

// notePage remembers the page's candidates and counts the visit of a newly discovered domain.
func (s *session) notePage(pg pageInfo) {
	now := time.Now()
	d := s.o.Discovery
	if d == nil {
		// Without discovery only learn search terms (F-P4), no candidates.
		if s.queryStore() != nil {
			s.noteQueries(pg, now)
		}
		return
	}
	if u, err := url.Parse(pg.URL); err == nil {
		if h := s.f.DiscoveredHost(u.Hostname()); h != "" {
			d.Visit(h, now)
		}
	}
	s.noteQueries(pg, now)
	bereich := s.areaName(s.topic)
	seen := map[string]bool{}
	for _, l := range pg.Links {
		if len(seen) >= vorgaben.MaxCandidatesPerPage {
			break
		}
		h := s.f.Candidate(l.Href, l.Text, l.Rel)
		if h == "" || seen[h] {
			continue
		}
		seen[h] = true
		einstieg := h
		if u, err := url.Parse(l.Href); err == nil {
			einstieg = strings.ToLower(u.Hostname())
		}
		d.Note(h, einstieg, bereich, s.relevance(l), now)
	}
}

// relevance (F-D3): hits of the session area's topics in the link text and in the address;
// topics of the other areas count a quarter.
func (s *session) relevance(l link) float64 {
	lower := strings.ToLower(l.Href + " " + l.Text)
	var r float64
	for i, b := range s.p.Bereiche {
		w := vorgaben.RelevanzAndere
		if i == s.topic {
			w = 1
		}
		for _, t := range b.Themen {
			if t != "" && strings.Contains(lower, strings.ToLower(t)) {
				r += w
			}
		}
	}
	return r
}

// blockDiscovered blocks a newly discovered domain permanently if its page failed because of
// its content (F-D7 step 4). true if it was blocked.
func (s *session) blockDiscovered(pg pageInfo, err error) bool {
	d := s.o.Discovery
	if d == nil || !errors.Is(err, safety.ErrContent) {
		return false
	}
	u, perr := url.Parse(pg.URL)
	if perr != nil {
		return false
	}
	h := s.f.DiscoveredHost(u.Hostname())
	if h == "" {
		return false
	}
	s.f.RemoveDiscovered(h)
	if serr := d.Block(h, "Inhaltsprüfung: "+strings.TrimPrefix(err.Error(), "gesperrt: Inhalt: "), time.Now()); serr != nil {
		s.o.Log("Sperre nicht gespeichert: %v", serr)
	}
	return true
}

// pickDiscovered: entry via an admitted new domain – with probability abdriften from any
// area, with neu_im_thema from area area (F-D4, F-D6).
func (s *session) pickDiscovered(area int) string {
	d := s.o.Discovery
	if d == nil {
		return ""
	}
	e := s.p.Entdeckung
	x := s.rng.Float64()
	switch {
	case x < e.Abdriften:
		return d.Pick(s.rng, "")
	case x < e.Abdriften+e.NeuImThema:
		return d.Pick(s.rng, s.areaName(area))
	}
	return ""
}

// noteQueries learns search terms (F-D2): on results pages the "related searches" (links of
// the same search engine with a different q), on other pages the heading if it fits the
// topics of the session area.
func (s *session) noteQueries(pg pageInfo, now time.Time) {
	d := s.queryStore()
	u, err := url.Parse(pg.URL)
	if err != nil {
		return
	}
	if s.f.IsSearchHost(u.Hostname()) {
		area := s.qArea
		if area < 0 || area >= len(s.p.Bereiche) {
			area = s.topic
		}
		cur := strings.ToLower(strings.TrimSpace(u.Query().Get("q")))
		n := 0
		for _, l := range pg.Links {
			if n >= vorgaben.MaxRelatedPerPage {
				break
			}
			lu, err := url.Parse(l.Href)
			if err != nil || lu.Hostname() != u.Hostname() {
				continue
			}
			q := strings.ToLower(strings.TrimSpace(lu.Query().Get("q")))
			if q == "" || q == cur {
				continue
			}
			if d.NoteQuery(s.areaName(area), q, discover.QuelleVerwandt, now) {
				n++
			}
		}
		return
	}
	if pg.H1 == "" || s.topic < 0 || homePage(pg.URL) {
		return
	}
	h := strings.ToLower(pg.H1)
	for _, t := range s.p.Bereiche[s.topic].Themen {
		if t != "" && strings.Contains(h, strings.ToLower(t)) {
			d.NoteQuery(s.areaName(s.topic), pg.H1, discover.QuelleUeberschrift, now)
			return
		}
	}
}

// queryStore: memory for learned search terms – discovery's, otherwise Options.Queries.
func (s *session) queryStore() *discover.Store {
	if s.o.Discovery != nil {
		return s.o.Discovery
	}
	return s.o.Queries
}

// homePage: start page of a host. Its heading is mostly a slogan ("Die Hardware-Community
// für PC-Spieler"), not a search term.
func homePage(raw string) bool {
	u, err := url.Parse(raw)
	if err != nil {
		return false
	}
	p := strings.Trim(u.Path, "/")
	return p == "" || p == "index.html" || p == "index.php" || p == "de" || p == "en"
}
