package drive

import (
	"errors"
	"net/url"
	"strings"
	"time"

	"sias/internal/safety"
)

// Entdeckung neuer Domains (Pflichtenheft 5.8). Nur aktiv, wenn Options.Discovery gesetzt ist:
// Die Sitzung sammelt Hosts von Links auf fremde Domains als Kandidaten, ruft sie aber nie auf.
// Aufgerufen werden nur Domains, die zwischen den Sitzungen geprüft und zugelassen wurden (sie
// stehen von Anfang an in der Positivliste der Sitzung).

const maxCandidatesPerPage = 20

// notePage merkt Kandidaten der Seite und zählt den Aufruf einer neu entdeckten Domain.
func (s *session) notePage(pg pageInfo) {
	d := s.o.Discovery
	if d == nil {
		return
	}
	now := time.Now()
	if u, err := url.Parse(pg.URL); err == nil {
		if h := s.f.DiscoveredHost(u.Hostname()); h != "" {
			d.Visit(h, now)
		}
	}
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
		d.Note(h, bereich, s.relevance(l), now)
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
