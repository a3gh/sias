// Package schedule plans from the calibration data when and for how long to browse
// (spec F-S1–F-S3).
//
// Model: session starts are an inhomogeneous Poisson process. The rate per weekday and hour is
// (sessions per week) × (smoothed share of this hour in your activity). Drawing happens online
// by thinning: the daemon wakes up after exponentially distributed pauses and starts a session
// with probability Rate(now)/max rate. This produces no fixed beats and no full minutes
// (F-S2), and the current user activity can be taken into account on waking up (modes).
//
// Only "when" (weekly profile, sessions per day) and "how long" (session duration) are taken
// from the calibration. Dwell time and gaps within a session are distorted in the history by
// tabs, redirects and reloads (median 2–4 s) and taken raw would lead to bot speed; they keep
// coming from the navigation model.
package schedule

import (
	"errors"
	"math"
	"math/rand/v2"
	"time"

	"sias/internal/calibrate"
	"sias/internal/defaults"
)

// Limits of the session duration.
const (
	MinSession = defaults.MinSession
	MaxSession = defaults.MaxSession
)

// Model is the time model.
type Model struct {
	Rate      [7][24]float64 // sessions per hour, Mon=0
	MaxRate   float64
	MaxPerDay int
	dur       []point // support points of the duration distribution (quantile → minutes)
	// PerUptimeHour: the rate applies per hour the computer runs (from the boot list and your
	// sessions); Active: share of that time in which you browse. Otherwise rate from the weekly
	// profile.
	PerUptimeHour bool
	Active        float64
	// Boost: largest factor ModeFactor returns (for the thinning in NextWake/Accept).
	Boost float64
}

// MinUptime: below this many hours of uptime sias plans by the weekly profile.
const MinUptime = defaults.MinUptime

// smooth: see defaults.Smooth.
const smooth = defaults.Smooth

type point struct{ p, v float64 }

// FromStats builds the model from the calibration.
func FromStats(st calibrate.Stats) (Model, error) {
	var m Model
	if st.Visits == 0 || st.Sessions == 0 {
		return m, errors.New("Kalibrierung leer — erst 'sias calibrate'")
	}
	perWeek := st.SessionsPerDay.Mean * 7
	if perWeek <= 0 {
		return m, errors.New("Kalibrierung ohne Sitzungen pro Tag")
	}
	// Smoothing over neighbouring hours (also across midnight into the neighbouring day): 90 days
	// are too few to estimate every single hour reliably. Hours without any activity in the
	// neighbourhood stay 0.
	var w [7][24]float64
	at := func(d, h int) float64 {
		i := ((d*24+h)%(7*24) + 7*24) % (7 * 24)
		return st.WeekProfile[i/24][i%24]
	}
	var sum float64
	for d := 0; d < 7; d++ {
		for h := 0; h < 24; h++ {
			w[d][h] = 0.25*at(d, h-1) + 0.5*at(d, h) + 0.25*at(d, h+1)
			sum += w[d][h]
		}
	}
	if sum == 0 {
		return m, errors.New("Wochenprofil leer")
	}
	for d := 0; d < 7; d++ {
		for h := 0; h < 24; h++ {
			m.Rate[d][h] = perWeek * w[d][h] / sum
			m.MaxRate = math.Max(m.MaxRate, m.Rate[d][h])
		}
	}
	m.MaxPerDay = int(math.Ceil(st.SessionsPerDay.P90)) + 1
	m.Boost = Boost
	m.perUptimeHour(st)

	q := st.SessionDurationMin
	m.dur = []point{{0.10, q.P10}, {0.25, q.P25}, {0.50, q.P50}, {0.75, q.P75}, {0.90, q.P90}}
	return m, nil
}

// perUptimeHour: start rate per hour of uptime (13.12.2026). The weekly profile spreads your
// sessions over all hours in which you ever browsed within 90 days; but your computer only runs
// for part of them. That way sias came to at most 0.45 sessions per operating hour, you to
// 0.73. Per hour: (starts + glaett × total rate) / (uptime + glaett), smoothed over
// neighbouring hours.
func (m *Model) perUptimeHour(st calibrate.Stats) {
	var run, starts float64
	for d := 0; d < 7; d++ {
		for h := 0; h < 24; h++ {
			run += st.Uptime[d][h]
			starts += st.Starts[d][h]
		}
	}
	if run < MinUptime || starts == 0 {
		return
	}
	total := starts / run
	at := func(a *[7][24]float64, d, h int) float64 {
		i := ((d*24+h)%(7*24) + 7*24) % (7 * 24)
		return a[i/24][i%24]
	}
	m.MaxRate = 0
	for d := 0; d < 7; d++ {
		for h := 0; h < 24; h++ {
			s := 0.25*at(&st.Starts, d, h-1) + 0.5*at(&st.Starts, d, h) + 0.25*at(&st.Starts, d, h+1)
			l := 0.25*at(&st.Uptime, d, h-1) + 0.5*at(&st.Uptime, d, h) + 0.25*at(&st.Uptime, d, h+1)
			m.Rate[d][h] = (s + smooth*total) / (l + smooth)
			m.MaxRate = math.Max(m.MaxRate, m.Rate[d][h])
		}
	}
	m.PerUptimeHour = true
	m.Active = clamp(st.InSessionHours/run, defaults.ActiveMin, defaults.ActiveMax)
	m.Boost = math.Max(Boost, 1/m.Active)
}

func clamp(x, lo, hi float64) float64 { return math.Min(math.Max(x, lo), hi) }

// RateAt returns the session rate (per hour) at time t (local time).
func (m Model) RateAt(t time.Time) float64 {
	wd := (int(t.Weekday()) + 6) % 7
	return m.Rate[wd][t.Hour()]
}

// NextWake returns the next wake-up time. boost is the largest factor by which Accept may ever
// multiply the rate (see ModeFactor). The pause is exponentially distributed and never ends on
// a full second.
func (m Model) NextWake(rng *rand.Rand, now time.Time, boost float64) time.Time {
	lam := m.MaxRate * boost // per hour
	if lam <= 0 {
		return now.Add(time.Hour)
	}
	h := rng.ExpFloat64() / lam
	d := time.Duration(h * float64(time.Hour))
	d += time.Duration(rng.Int64N(int64(defaults.WakeNoise)))
	if d < defaults.WakeMin {
		d = defaults.WakeMin + time.Duration(rng.Int64N(int64(defaults.WakeSpan)))
	}
	return now.Add(d)
}

// Accept decides on waking up whether a session starts now. factor comes from ModeFactor.
func (m Model) Accept(rng *rand.Rand, t time.Time, factor, boost float64) bool {
	if m.MaxRate <= 0 || factor <= 0 {
		return false
	}
	return rng.Float64() < m.RateAt(t)*factor/(m.MaxRate*boost)
}

// Duration draws a session duration: inverse CDF piecewise linear through the quantiles,
// continued linearly outside P10/P90, then limited.
func (m Model) Duration(rng *rand.Rand) time.Duration {
	if len(m.dur) == 0 {
		return MinSession
	}
	u := rng.Float64()
	ps := m.dur
	var min float64
	switch {
	case u <= ps[0].p:
		min = ps[0].v * u / ps[0].p
	case u >= ps[len(ps)-1].p:
		a, b := ps[len(ps)-2], ps[len(ps)-1]
		slope := (b.v - a.v) / (b.p - a.p)
		min = b.v + slope*(u-b.p)
	default:
		for i := 1; i < len(ps); i++ {
			if u <= ps[i].p {
				a, b := ps[i-1], ps[i]
				min = a.v + (b.v-a.v)*(u-a.p)/(b.p-a.p)
				break
			}
		}
	}
	d := time.Duration(min * float64(time.Minute))
	d += time.Duration(rng.Int64N(int64(defaults.DurationNoise)))
	return max(MinSession, min2(d, MaxSession))
}

func min2(a, b time.Duration) time.Duration {
	if a < b {
		return a
	}
	return b
}

// Modes (F-S1).
const (
	Parallel   = "parallel" // only while you are active
	Autonomous = "autonom"  // by daily profile, independent of you
	Mixed      = "gemischt" // by daily profile, somewhat more often while you are active (overlap)
)

// Boost: factor during activity without uptime data (weekly profile); with uptime see
// Model.Boost.
const Boost = defaults.Boost

// ModeFactor weights the rate depending on mode and user activity.
func (m Model) ModeFactor(mode string, userActive bool) float64 {
	switch mode {
	case Parallel:
		if !userActive {
			return 0
		}
		// Only while you are active: with the rate per operating hour, 1/Active compensates for sias
		// not starting in the rest of the uptime.
		if m.PerUptimeHour {
			return 1 / m.Active
		}
		return Boost // the sessions of a day fall only into active times
	case Autonomous:
		return 1
	default: // gemischt
		if userActive {
			return m.Boost
		}
		return 1
	}
}

// Simulate plans sessions in [from, to) – for preview and tests. active reports the assumed
// user activity.
func (m Model) Simulate(rng *rand.Rand, from, to time.Time, mode string, active func(time.Time) bool) []Session {
	var out []Session
	perDay := map[string]int{}
	t := from
	for {
		t = m.NextWake(rng, t, m.Boost)
		if !t.Before(to) {
			return out
		}
		day := t.Format("2006-01-02")
		if perDay[day] >= m.MaxPerDay {
			continue
		}
		if !m.Accept(rng, t, m.ModeFactor(mode, active(t)), m.Boost) {
			continue
		}
		d := m.Duration(rng)
		out = append(out, Session{Start: t, Duration: d})
		perDay[day]++
		t = t.Add(d)
	}
}

// Session is a planned session.
type Session struct {
	Start    time.Time
	Duration time.Duration
}
