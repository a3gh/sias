package drive

import (
	"context"
	"math"
	"math/rand/v2"
	"net/url"
	"strings"
	"time"

	"sias/internal/budget"
)

// Video (F-N6): Auf einer Seite mit einem großen Video (YouTube, Nachrichtenvideos) schaut die
// Persona meist eine Weile zu: manche brechen nach Sekunden ab, andere sehen einen Teil oder
// das ganze Video. Wiedergabe stumm (der Tab ist stummgeschaltet) und in niedriger Qualität;
// das geschätzte Volumen geht ins Budget (7.1).
const (
	videoMinLen   = 20.0             // kürzere Clips (Vorschauen, Hintergrundvideos) zählen nicht
	videoWatch    = 0.8              // Anteil der Videoseiten, auf denen geschaut wird
	videoBounce   = 0.3              // davon: Abbruch nach kurzer Zeit
	videoMax      = 25 * time.Minute // längstes Zuschauen am Stück
	videoCheckMin = 20 * time.Second // Abstand der Zustandsabfragen
	videoCheckMax = 45 * time.Second
)

// watchPlan: wie lange eine Persona ein Video der Länge length (Sekunden) ansieht, höchstens
// left. 0: nicht schauen.
func watchPlan(rng *rand.Rand, length float64, left time.Duration) time.Duration {
	if length < videoMinLen || rng.Float64() >= videoWatch {
		return 0
	}
	var sec float64
	if rng.Float64() < videoBounce {
		sec = 8 + rng.Float64()*50 // reingeschaut, weg
	} else {
		// Teil oder ganz: Anteil gleichverteilt zwischen 20 % und 100 %, ein Viertel bis zum Ende.
		f := 0.2 + 0.8*rng.Float64()
		if rng.Float64() < 0.25 {
			f = 1
		}
		sec = f * length
	}
	d := time.Duration(math.Min(sec, length) * float64(time.Second))
	return min(d, videoMax, max(left, 0))
}

// videoPage: Auf der Seite geht es um ein Video (Adresse eines Videos oder Videoportal).
func videoPage(raw string) bool {
	u, err := url.Parse(raw)
	if err != nil {
		return false
	}
	h := "." + u.Hostname()
	for _, d := range []string{".youtube.com", ".youtu.be", ".vimeo.com", ".twitch.tv", ".dailymotion.com", ".ardmediathek.de", ".zdf.de", ".arte.tv"} {
		if strings.HasSuffix(h, d) {
			return true
		}
	}
	return strings.Contains(u.Path, "/watch") || strings.Contains(u.Path, "/video")
}

// watch schaut das Video der aktuellen Seite, falls es eines gibt und die Persona will.
// Rückgabe: true, wenn geschaut wurde (dann entfällt das normale Verweilen).
func (s *session) watch(ctx context.Context, page string) (bool, error) {
	// Dieselbe Seite nicht zweimal schauen (z. B. Startseite mit Video, zu der man zurückkehrt).
	key := strip(page)
	if s.seenVideo[key] {
		return false, nil
	}
	pr, err := s.srv.Call("video", map[string]any{"tabId": s.tab, "action": "probe"}, 15*time.Second)
	if err != nil || pr["found"] != true {
		if strings.Contains(page, "/watch") {
			s.trace("    Video: kein Video-Element gefunden (%v)", err)
		}
		return false, nil
	}
	length, _ := pr["duration"].(float64)
	// Länge noch nicht geladen: YouTube lädt die Videodaten erst beim Abspielen und startet
	// ohne echten Klick nicht selbst. Also stumm starten und auf die Länge warten; will die
	// Persona dann nicht schauen, wird wieder angehalten.
	started := false
	if length == 0 {
		quality := "large"
		if s.o.LowVideo != nil && s.o.LowVideo() {
			quality = "medium"
		}
		_, _ = s.srv.Call("video", map[string]any{"tabId": s.tab, "action": "play", "quality": quality}, 15*time.Second)
		started = true
	}
	// Außerhalb von Videoseiten (Spiele, Nachrichten) bleibt die Länge meist aus: dort nur kurz
	// warten statt auf jeder Seite 9 s (kongregate.com, 12.12.2026).
	tries := 2
	if videoPage(page) {
		tries = 6
	}
	for i := 0; i < tries && length == 0; i++ {
		if err := sleep(ctx, 1500*time.Millisecond, s.checkStop); err != nil {
			return false, err
		}
		if pr, err = s.srv.Call("video", map[string]any{"tabId": s.tab, "action": "probe"}, 15*time.Second); err != nil || pr["found"] != true {
			return false, nil
		}
		length, _ = pr["duration"].(float64)
	}
	if length == 0 {
		s.trace("    Video: Länge nicht geladen – übersprungen")
	}
	left := videoMax
	if s.o.Duration > 0 {
		left = s.o.Duration - time.Since(s.start)
	}
	plan := watchPlan(s.rng, length, left)
	if plan <= 0 {
		if started {
			_, _ = s.srv.Call("video", map[string]any{"tabId": s.tab, "action": "pause"}, 15*time.Second)
		}
		return false, nil
	}
	// Video auf einer Startseite (Aufmacher): nur kurz hineinsehen.
	if u, err := url.Parse(page); err == nil && strings.Trim(u.Path, "/") == "" {
		plan = min(plan, time.Duration(8+s.rng.IntN(50))*time.Second)
	}
	quality, rate := "large", float64(budget.Video480)
	if s.o.LowVideo != nil && s.o.LowVideo() {
		quality, rate = "medium", float64(budget.Video360)
	}
	if _, err := s.srv.Call("video", map[string]any{"tabId": s.tab, "action": "play", "quality": quality}, 15*time.Second); err != nil {
		return false, nil
	}
	s.videos++
	if s.seenVideo == nil {
		s.seenVideo = map[string]bool{}
	}
	s.seenVideo[key] = true
	s.trace("    Video: %.0f s lang, schaue %s (%s)", length, plan.Round(time.Second), quality)
	scale := s.o.DwellScale
	if scale <= 0 {
		scale = 1
	}
	start := time.Now()
	watched := func() time.Duration { return time.Since(start) }
	defer func() {
		// Geschätztes Volumen: Zuschauzeit mal Rate (Puffer ignoriert).
		if s.o.OnVideo != nil {
			s.o.OnVideo(int64(watched().Seconds() * rate))
		}
	}()
	end := time.Duration(float64(plan) * scale)
	retried := false
	for watched() < end {
		step := videoCheckMin + time.Duration(s.rng.Int64N(int64(videoCheckMax-videoCheckMin)))
		step = min(step, end-watched())
		if err := sleep(ctx, step, s.checkStop); err != nil {
			return true, err
		}
		st, err := s.srv.Call("video", map[string]any{"tabId": s.tab, "action": "probe"}, 15*time.Second)
		if err != nil || st["found"] != true || st["ended"] == true {
			break // Seite gewechselt (Autoplay des nächsten Videos o. Ä.) oder Video zu Ende
		}
		if st["paused"] == true {
			if retried {
				break
			}
			retried = true
			_, _ = s.srv.Call("video", map[string]any{"tabId": s.tab, "action": "play", "quality": quality}, 15*time.Second)
		}
	}
	return true, nil
}
