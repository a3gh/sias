package drive

import (
	"errors"
	"net/url"
	"strings"
	"time"

	"sias/internal/discover"
	"sias/internal/safety"
)

// Entdeckung neuer Domains (Pflichtenheft 5.8). Nur aktiv, wenn Options.Discovery gesetzt ist:
// Die Sitzung sammelt Hosts von Links auf fremde Domains als Kandidaten, ruft sie aber nie auf.
// Aufgerufen werden nur Domains, die zwischen den Sitzungen geprüft und zugelassen wurden (sie
// stehen von Anfang an in der Positivliste der Sitzung).

const maxCandidatesPerPage = 20

// Wachsende Suchbegriffe (F-D2).
const (
	learnedQueryShare = 0.4  // Anteil der Suchen mit einem gelernten Begriff, wenn es welche gibt
	varyLearned       = 0.25 // gelernte Begriffe manchmal abwandeln
	varyFixed         = 0.15 // feste Begriffe seltener
	maxRelatedPerPage = 8
)

// notePage merkt Kandidaten der Seite und zählt den Aufruf einer neu entdeckten Domain.
func (s *session) notePage(pg pageInfo) {
	now := time.Now()
	d := s.o.Discovery
	if d == nil {
		// Ohne Entdeckung nur Suchbegriffe lernen (F-P4), keine Kandidaten.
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
		if len(seen) >= maxCandidatesPerPage {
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

// relevance (F-D3): Treffer der Themen des Sitzungsbereichs im Linktext und in der Adresse,
// Themen der übrigen Bereiche zählen ein Viertel.
func (s *session) relevance(l link) float64 {
	lower := strings.ToLower(l.Href + " " + l.Text)
	var r float64
	for i, b := range s.p.Bereiche {
		w := 0.25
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

// blockDiscovered sperrt eine neu entdeckte Domain dauerhaft, wenn ihre Seite wegen des Inhalts
// durchfiel (F-D7 Schritt 4). true, wenn gesperrt wurde.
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

// pickDiscovered: Einstieg über eine zugelassene neue Domain – mit Wahrscheinlichkeit
// abdriften aus beliebigem Bereich, mit neu_im_thema aus dem Bereich area (F-D4, F-D6).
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

// noteQueries lernt Suchbegriffe (F-D2): auf Ergebnisseiten die „Ähnlichen Suchanfragen“ (Links
// derselben Suchmaschine mit anderem q), auf anderen Seiten die Überschrift, wenn sie zu den
// Themen des Sitzungsbereichs passt.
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
			if n >= maxRelatedPerPage {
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

// queryStore: Gedächtnis für gelernte Suchbegriffe – das der Entdeckung, sonst Options.Queries.
func (s *session) queryStore() *discover.Store {
	if s.o.Discovery != nil {
		return s.o.Discovery
	}
	return s.o.Queries
}

// homePage: Startseite eines Hosts. Ihre Überschrift ist meist ein Werbespruch („Die
// Hardware-Community für PC-Spieler“), kein Suchbegriff.
func homePage(raw string) bool {
	u, err := url.Parse(raw)
	if err != nil {
		return false
	}
	p := strings.Trim(u.Path, "/")
	return p == "" || p == "index.html" || p == "index.php" || p == "de" || p == "en"
}
