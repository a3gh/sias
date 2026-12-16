package drive

import (
	"context"
	"math"
	"math/rand/v2"
	"strings"
	"time"

	"sias/internal/behavior"
	"sias/internal/calibrate"
	"sias/internal/defaults"
)

// Browser games (spec F-N7). If the extension detects a large play area, the persona stays
// much longer: the game loads, connects (WebSocket) and runs idle – real game traffic. Nothing
// is started: a click on "Play" is not a navigation, media or cookie element (F-N9), and many
// games require a name for it.

// GameBytes: estimated traffic of a running browser game (bytes/s) for the budget (7.1).
const GameBytes = 30 << 10

// gameTime: log-normal (defaults.Game*), median 2.5 min, 40 s to 12 min.
func gameTime(rng *rand.Rand, scale float64) time.Duration {
	if scale <= 0 {
		scale = 1
	}
	sec := math.Exp(math.Log(defaults.GameMedian) + defaults.GameSigma*rng.NormFloat64())
	sec = math.Min(math.Max(sec, defaults.GameMin), defaults.GameMax) * scale
	return time.Duration(sec * float64(time.Second))
}

// wantPlay: only one game per site and session. On game sites every subpage has a play area:
// on 12.12.2026 the persona sat on ten of them for several minutes each, 35 of the session's
// 56 min. It reads further pages like others.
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

// play lingers on a game page. A short glance down (description, controls) is part of it; the
// session end applies here too.
func (s *session) play(ctx context.Context, start time.Time) error {
	s.games++
	d := gameTime(s.rng, s.o.DwellScale)
	if s.o.Duration > 0 {
		d = min(d, max(s.o.Duration-time.Since(start), 3*time.Second))
	}
	s.trace("    Spielseite: %s im Leerlauf", d.Round(time.Second))
	if s.srv != nil && s.rng.Float64() < behavior.Get().GameScroll {
		_, _ = s.srv.Call("scroll", map[string]any{"tabId": s.tab, "steps": 1, "minDelay": behavior.Get().ScrollGameMinDelayMs, "maxDelay": behavior.Get().ScrollMaxDelayMs}, 30*time.Second)
	}
	t0 := time.Now()
	err := sleep(ctx, d, s.checkStop)
	if s.o.OnVideo != nil {
		s.o.OnVideo(int64(time.Since(t0).Seconds() * GameBytes))
	}
	return err
}

// gameWords: address or title of a game page. A large canvas alone is not a game (image
// viewers on JSTOR counted as play area on 07.12.2026).
var gameWords = []string{"game", "spiel", "play", "puzzle", "sudoku", "solitaire", "mahjong", "quiz",
	"rätsel", "kreuzwort", "chess", "schach", "لعبة", "ألعاب"}

// gameContext: the page is plausibly a game – game word in address or title, or the host is in
// one of the persona's game areas (diep.io is just called "diep.io").
func (s *session) gameContext(pg pageInfo) bool {
	t := strings.ToLower(pg.URL + " " + pg.Title)
	for _, w := range gameWords {
		if strings.Contains(t, w) {
			return true
		}
	}
	if i := s.areaOfPage(pg.URL); i >= 0 {
		n := strings.ToLower(s.p.Areas[i].Name)
		return strings.Contains(n, "game") || strings.Contains(n, "spiel")
	}
	return false
}
