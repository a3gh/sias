package drive

import (
	"context"
	"math"
	"math/rand/v2"
	"strings"
	"time"

	"sias/internal/calibrate"
	"sias/internal/vorgaben"
)

// Browser-Games (Pflichtenheft F-N7). Erkennt die Erweiterung eine große Spielfläche, bleibt die
// Persona deutlich länger: Das Spiel lädt, verbindet sich (WebSocket) und läuft im Leerlauf –
// echter Spielverkehr. Gestartet wird nichts: Ein Klick auf „Play“ ist kein Navigations-,
// Medien- oder Cookie-Element (F-N9), und viele Spiele verlangen dafür einen Namen.

// GameBytes: geschätzter Verkehr eines laufenden Browserspiels (Bytes/s) für das Budget (7.1).
const GameBytes = 30 << 10

// gameTime: Log-Normal (vorgaben.Game*), Median 2,5 min, 40 s bis 12 min.
func gameTime(rng *rand.Rand, scale float64) time.Duration {
	if scale <= 0 {
		scale = 1
	}
	sec := math.Exp(math.Log(vorgaben.GameMedian) + vorgaben.GameSigma*rng.NormFloat64())
	sec = math.Min(math.Max(sec, vorgaben.GameMin), vorgaben.GameMax) * scale
	return time.Duration(sec * float64(time.Second))
}

// wantPlay: auf jeder Website nur ein Spiel je Sitzung. Auf Spielewebsites hat jede Unterseite eine
// Spielfläche: Am 12.12.2026 saß die Persona auf zehn davon je mehrere Minuten, 35 von 56 min der
// Sitzung. Weitere Seiten liest sie wie andere.
func (s *session) wantPlay(pg pageInfo) bool {
	if !pg.Game {
		return false
	}
	h := calibrate.Site(pg.URL)
	if s.played[h] {
		return false
	}
	if s.played == nil {
		s.played = map[string]bool{}
	}
	s.played[h] = true
	return true
}

// play verweilt auf einer Spielseite. Ein kurzer Blick nach unten (Beschreibung, Steuerung)
// gehört dazu; das Sitzungsende gilt auch hier.
func (s *session) play(ctx context.Context, start time.Time) error {
	s.games++
	d := gameTime(s.rng, s.o.DwellScale)
	if s.o.Duration > 0 {
		d = min(d, max(s.o.Duration-time.Since(start), 3*time.Second))
	}
	s.trace("    Spielseite: %s im Leerlauf", d.Round(time.Second))
	if s.srv != nil && s.rng.Float64() < vorgaben.GameScroll {
		_, _ = s.srv.Call("scroll", map[string]any{"tabId": s.tab, "steps": 1, "minDelay": vorgaben.ScrollSpielMinDelayMs, "maxDelay": vorgaben.ScrollMaxDelayMs}, 30*time.Second)
	}
	t0 := time.Now()
	err := sleep(ctx, d, s.checkStop)
	if s.o.OnVideo != nil {
		s.o.OnVideo(int64(time.Since(t0).Seconds() * GameBytes))
	}
	return err
}

// gameWords: Adresse oder Titel einer Spielseite. Eine große Canvas allein ist kein Spiel
// (Bildbetrachter auf JSTOR galten am 07.12.2026 als Spielfläche).
var gameWords = []string{"game", "spiel", "play", "puzzle", "sudoku", "solitaire", "mahjong", "quiz",
	"rätsel", "kreuzwort", "chess", "schach", "لعبة", "ألعاب"}

// gameContext: Die Seite ist plausibel ein Spiel – Spielwort in Adresse oder Titel, oder der Host
// steht in einem Spiele-Bereich der Persona (diep.io heißt nur „diep.io“).
func (s *session) gameContext(pg pageInfo) bool {
	t := strings.ToLower(pg.URL + " " + pg.Title)
	for _, w := range gameWords {
		if strings.Contains(t, w) {
			return true
		}
	}
	if i := s.areaOfPage(pg.URL); i >= 0 {
		n := strings.ToLower(s.p.Bereiche[i].Name)
		return strings.Contains(n, "game") || strings.Contains(n, "spiel")
	}
	return false
}
