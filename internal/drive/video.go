package drive

import (
	"context"
	"math"
	"math/rand/v2"
	"net/url"
	"strings"
	"time"

	"sias/internal/behavior"
	"sias/internal/budget"
	"sias/internal/defaults"
)

// Video (F-N6): on a page with a large video (YouTube, news videos) the persona mostly watches
// for a while: some abort after seconds, others watch part or the whole video. Playback muted
// (the tab is muted) and in low quality; the estimated volume goes into the budget (7.1).
// Shares and limits: defaults.Video*.

// watchPlan: how long a persona watches a video of length length (seconds), at most left.
// 0: do not watch.
func watchPlan(rng *rand.Rand, length float64, left time.Duration) time.Duration {
	if length < defaults.VideoMinLen || rng.Float64() >= behavior.Get().VideoWatch {
		return 0
	}
	var sec float64
	if rng.Float64() < behavior.Get().VideoBounce {
		sec = defaults.VideoShortMin + rng.Float64()*defaults.VideoShortSpan // peeked in, gone
	} else {
		// Part or whole: share uniform between 20 % and 100 %, a quarter to the end.
		f := defaults.VideoPartMin + defaults.VideoPartSpan*rng.Float64()
		if rng.Float64() < behavior.Get().VideoWhole {
			f = 1
		}
		sec = f * length
	}
	d := time.Duration(math.Min(sec, length) * float64(time.Second))
	return min(d, defaults.VideoMax, max(left, 0))
}

// videoPage: the page is about a video (address of a video or video portal).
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

// watch watches the current page's video if there is one and the persona wants to.
// Returns true if it watched (then the normal dwelling is skipped).
func (s *session) watch(ctx context.Context, page string) (bool, error) {
	// Do not watch the same page twice (e.g. start page with a video one returns to).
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
	// Length not loaded yet: YouTube only loads the video data on playback and does not start by
	// itself without a real click. So start muted and wait for the length; if the persona then
	// does not want to watch, pause again.
	started := false
	if length == 0 {
		quality := "large"
		if s.o.LowVideo != nil && s.o.LowVideo() {
			quality = "medium"
		}
		_, _ = s.srv.Call("video", map[string]any{"tabId": s.tab, "action": "play", "quality": quality}, 15*time.Second)
		started = true
	}
	// Outside video pages (games, news) the length mostly stays absent: only wait briefly there
	// instead of 9 s on every page (kongregate.com, 12.12.2026).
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
	left := defaults.VideoMax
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
	// Video on a start page (lead item): only take a short look.
	if u, err := url.Parse(page); err == nil && strings.Trim(u.Path, "/") == "" {
		plan = min(plan, time.Duration(defaults.VideoShortMin+s.rng.IntN(defaults.VideoShortSpan))*time.Second)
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
		// Estimated volume: watching time times rate (buffer ignored).
		if s.o.OnVideo != nil {
			s.o.OnVideo(int64(watched().Seconds() * rate))
		}
	}()
	end := time.Duration(float64(plan) * scale)
	retried := false
	for watched() < end {
		step := defaults.VideoCheckMin + time.Duration(s.rng.Int64N(int64(defaults.VideoCheckMax-defaults.VideoCheckMin)))
		step = min(step, end-watched())
		if err := sleep(ctx, step, s.checkStop); err != nil {
			return true, err
		}
		st, err := s.srv.Call("video", map[string]any{"tabId": s.tab, "action": "probe"}, 15*time.Second)
		if err != nil || st["found"] != true || st["ended"] == true {
			break // page changed (autoplay of the next video or similar) or video over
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
