package drive

import (
	"context"
	"math"
	"math/rand/v2"
	"strings"
	"time"
)

// Browser-Games (Pflichtenheft F-N7). Erkennt die Erweiterung eine große Spielfläche, bleibt die
// Persona deutlich länger: Das Spiel lädt, verbindet sich (WebSocket) und läuft im Leerlauf –
// echter Spielverkehr. Gestartet wird nichts: Ein Klick auf „Play“ ist kein Navigations-,
// Medien- oder Cookie-Element (F-N9), und viele Spiele verlangen dafür einen Namen.

// GameBytes: geschätzter Verkehr eines laufenden Browserspiels (Bytes/s) für das Budget (7.1).
const GameBytes = 30 << 10

// gameTime: Log-Normal, Median 2,5 min, 40 s bis 12 min.
func gameTime(rng *rand.Rand, scale float64) time.Duration {
	if scale <= 0 {
		scale = 1
	}
	sec := math.Exp(math.Log(150) + 0.6*rng.NormFloat64())
	sec = math.Min(math.Max(sec, 40), 720) * scale
	return time.Duration(sec * float64(time.Second))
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
	if s.srv != nil && s.rng.Float64() < 0.4 {
		_, _ = s.srv.Call("scroll", map[string]any{"tabId": s.tab, "steps": 1, "minDelay": 800, "maxDelay": 2500}, 30*time.Second)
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
