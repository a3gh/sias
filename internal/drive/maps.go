package drive

import (
	"context"
	"math"
	"net/url"
	"time"

	"sias/internal/behavior"
	"sias/internal/calibrate"
	"sias/internal/defaults"
)

// Maps trips (P4, 11.12.2026): in your history most fast visit chains (1–2 s apart, an opener
// per visit, duration about 1 s) come from Google Maps – every new map view appears as a visit
// of its own in the history. The noise had nothing comparable.

// wantMaps: make a Maps trip now? At most one per session (usually one for you), with
// probability Mix.MapsShare, at a random point in time. MapsTest: right away and more often.
func (s *session) wantMaps() bool {
	if len(s.p.Persona.Places) == 0 {
		return false
	}
	if s.o.MapsTest {
		return s.maps == 0 || s.rng.Float64() < 0.3
	}
	if s.mapsPlan == 0 {
		s.mapsPlan = -1
		if s.rng.Float64() < s.o.Mix.MapsShare {
			s.mapsPlan = 1
		}
	}
	return s.mapsPlan == 1 && s.maps == 0 && s.rng.Float64() < defaults.MapsTrip
}

// mapsMoves: number of map moves. Maps writes about 1.2 views per move into the history (tests
// 11.12.2026: 37 views from 31 moves); spread log-normal as for you (median 18, 10 % at 2,
// 90 % at 79), capped at the top.
func (s *session) mapsMoves() int {
	med := max(s.o.Mix.MapsViews, defaults.MapsViewsMin) / 1.2 // views per move (Maps)
	n := int(math.Round(med * math.Exp(defaults.MapsSigma*s.rng.NormFloat64())))
	return min(max(n, defaults.MapsMovesMin), defaults.MapsMovesMax)
}

// mapsTrip searches a place on Google Maps and moves the map a few times (drag, zoom).
func (s *session) mapsTrip(ctx context.Context) bool {
	if s.srv == nil {
		return false
	}
	places := s.p.Persona.Places
	if len(places) == 0 {
		return false
	}
	q := places[s.rng.IntN(len(places))]
	target := "https://www.google.com/maps/search/" + url.PathEscape(q) + "/"
	s.trace("    Karte: %s", q)
	if !s.navigateNew(target) {
		return false
	}
	if err := sleep(ctx, time.Duration(defaults.MapsLoadMs+s.rng.IntN(defaults.MapsLoadSpanMs))*time.Millisecond, s.checkStop); err != nil {
		return true // stopped: visit nothing more, the main loop ends
	}
	if pg, err := s.page(); err == nil {
		if s.consent(pg.URL) {
			s.trace("    Karte: Zustimmungsseite beantwortet")
			_ = sleep(ctx, 3*time.Second, s.checkStop)
		}
	}
	s.maps++
	// Captcha, block page or open consent: move nothing, the main loop handles them.
	if pg, err := s.page(); err != nil || !calibrate.IsMaps(pg.URL) {
		s.trace("    Karte: Maps nicht geöffnet")
		return true
	}
	n, done, moved := s.mapsMoves(), 0, 0
	for i := 0; i < n; i++ {
		if s.o.Duration > 0 && time.Since(s.start) >= s.o.Duration {
			break // the session end applies here too
		}
		kind := "drag"
		if s.rng.Float64() < behavior.Get().MapsZoom {
			kind = "zoom"
		}
		r, err := s.srv.Call("mapPan", map[string]any{"tabId": s.tab, "kind": kind}, 30*time.Second)
		if err != nil {
			s.trace("    Karte: %s fehlgeschlagen: %v", kind, err)
			break
		}
		done++
		if r["moved"] == true {
			moved++
		}
		s.trace("    Karte: %s auf %v, Adresse geändert: %v", kind, r["tag"], r["moved"])
		// Mostly straight on (mapPan itself waits 1.5 s; 1–2 s per view for you), sometimes the
		// persona takes a closer look.
		look := defaults.MapsGlanceMs + s.rng.IntN(defaults.MapsGlanceSpanMs)
		if s.rng.Float64() < behavior.Get().MapsClose {
			look = defaults.MapsCloseMs + s.rng.IntN(defaults.MapsCloseSpanMs)
		}
		if err := sleep(ctx, time.Duration(look)*time.Millisecond, s.checkStop); err != nil {
			return true
		}
	}
	s.trace("    Karte: %d von %d Bewegungen änderten die Adresse (geplant %d)", moved, done, n)
	// The map is still now: from here on the map page's reading time runs. Otherwise the whole
	// trip counted as loading, and readingSince credited defaults.MaxLoadCredit of it to the
	// reading time – the persona left the map right after the last move (13.12.2026: 91 s).
	s.arrived = time.Now()
	return true
}
