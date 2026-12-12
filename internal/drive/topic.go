package drive

import (
	"context"
	"net/url"
	"strings"
	"time"

	"sias/internal/bridge"
	"sias/internal/persona"
	"sias/internal/safety"
)

// Themen-Cluster pro Sitzung (Pflichtenheft 6): Eine Sitzung hat einen Hauptbereich, gezogen
// nach den Gewichten der Persona. Einstiege und Suchen bleiben meist dort; gelegentlich geht es
// in einen anderen Bereich – eine Abschweifung nur vorübergehend, sonst wechselt mit etwas
// Wahrscheinlichkeit das Thema der Sitzung. Hauptbereich, Ausflüge und Wechsel folgen alle den
// Gewichten, so dass die Anteile über viele Sitzungen den Gewichten der Persona entsprechen.
const (
	topicStay   = 0.7  // Anteil der Einstiege/Suchen im aktuellen Bereich
	topicSwitch = 0.25 // Anteil der Ausflüge, nach denen das Thema der Sitzung wechselt
)

func newSession(o Options, p *persona.Persona, f *safety.Filter, srv *bridge.Server) *session {
	s := &session{o: o, p: p, srv: srv, f: f, rng: o.Rand, badMach: map[string]bool{}, qArea: -1, qFixed: -1}
	s.now = o.Now
	if s.now.IsZero() {
		s.now = time.Now()
	}
	s.areaW = areaWeights(p, s.now)
	s.topic = s.weighted(func(b persona.Bereich) bool { return len(b.Seiten) > 0 })
	return s
}

// area wählt den Bereich für den nächsten Einstieg (search: für die nächste Suche, dann nur
// Bereiche mit Suchbegriffen). -1, wenn kein Bereich passt.
func (s *session) area(search bool) int {
	ok := func(b persona.Bereich) bool {
		if search {
			return len(b.Suchen) > 0
		}
		return len(b.Seiten) > 0
	}
	if s.topic >= 0 && ok(s.p.Bereiche[s.topic]) && s.rng.Float64() < topicStay {
		return s.topic
	}
	i := s.weighted(ok)
	if i >= 0 && i != s.topic && s.p.Bereiche[i].Art != "abschweifung" && s.rng.Float64() < topicSwitch {
		s.trace("    Themenwechsel: %s → %s", s.areaName(s.topic), s.p.Bereiche[i].Name)
		s.topic = i
	}
	return i
}

// weighted zieht einen Bereich nach Gewicht unter denen, für die ok gilt; -1, wenn keiner.
func (s *session) weighted(ok func(persona.Bereich) bool) int {
	var total float64
	last := -1
	for i, b := range s.p.Bereiche {
		if ok(b) {
			total += s.weight(i)
			last = i
		}
	}
	if last < 0 || total <= 0 {
		return last
	}
	x := s.rng.Float64() * total
	for i, b := range s.p.Bereiche {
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

// weight: Gewicht des Bereichs i in dieser Sitzung (mit Drift, F-P3).
func (s *session) weight(i int) float64 {
	if i < len(s.areaW) {
		return s.areaW[i]
	}
	return s.p.Bereiche[i].Gewicht
}

// areaOfPage: Bereich, zu dem eine Seite gehört – die Startseite mit dem längsten passenden
// Präfix (Host[/Pfad]). Gehört der Host zu mehreren Bereichen (YouTube, Reddit-Startseite),
// gilt das Sitzungsthema, falls es darunter ist. -1, wenn keine Startseite passt.
func (s *session) areaOfPage(raw string) int {
	u, err := url.Parse(raw)
	if err != nil {
		return -1
	}
	page := strings.ToLower(strings.TrimPrefix(u.Hostname(), "www.") + strings.TrimSuffix(u.Path, "/"))
	best, bestLen, tie := -1, 0, map[int]bool{}
	for i, b := range s.p.Bereiche {
		for _, seed := range b.Seiten {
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

// areaOf: Index des Bereichs, der seed als Startseite führt, oder -1.
func areaOf(p *persona.Persona, seed string) int {
	for i, b := range p.Bereiche {
		for _, x := range b.Seiten {
			if x == seed {
				return i
			}
		}
	}
	return -1
}

func (s *session) areaName(i int) string {
	if i < 0 || i >= len(s.p.Bereiche) {
		return "-"
	}
	return s.p.Bereiche[i].Name
}

// wantPage entscheidet nach dem Lesen, ob auf die nächste Seite geblättert wird, und liefert
// deren Adresse oder "". Ein Lauf beginnt mit pageStart (Ergebnisseiten: pageStartSearch, dann
// nur eine Seite) und dauert runLength Seiten.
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
	// Ende eines Laufs: Nicht gleich den nächsten beginnen – sonst blätterte Jonas am 08.12.2026
	// die heise-Startseite bis ?p=18 durch. Erst nach einem anderen Schritt wieder.
	if s.pageRun {
		s.pageRun = false
		return ""
	}
	onSearch := false
	if u, err := url.Parse(pg.URL); err == nil {
		onSearch = s.f.IsSearchHost(u.Hostname())
	}
	if onSearch {
		if s.rng.Float64() < pageStartSearch {
			return next
		}
		return ""
	}
	if s.rng.Float64() < pageStart {
		s.paging = runLength(s.rng, s.pageMean()) - 1
		s.pageRun = true
		return next
	}
	return ""
}

func (s *session) pageMean() float64 {
	if m := s.p.Entdeckung.Blaettern; m >= 1 {
		return m
	}
	return pageMean
}

// turnPage blättert um (Klick auf den sichtbaren Link). Blättern zählt nicht gegen max_tiefe.
// false: Rate-Limit des Hosts, dann geht die Sitzung normal weiter.
func (s *session) turnPage(ctx context.Context, next string) bool {
	if !s.take(ctx, next) {
		s.paging = 0
		// Beim Warten gestoppt: true, damit die Hauptschleife endet, statt noch etwas aufzurufen.
		return s.checkStop(ctx) != nil
	}
	if !s.clickTo(next) {
		s.paging = 0 // Laden abgebrochen: Lauf zu Ende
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
