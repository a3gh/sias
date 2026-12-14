package metrics

import (
	"sort"
	"time"
)

// Limits from spec 7.1/7.2 and acceptance 10.5.
const (
	DayLimit      = int64(10) << 30   // 10 GB/day
	MonthLimit    = int64(200) << 30  // 200 GB/month
	RAMTargetKB   = int64(1536) << 10 // 1.5 GB extra in normal operation
	RAMHardKB     = int64(2560) << 10 // hard limit 2.5 GB
	OperatingDays = 7
	MinSessions   = 10
	lead          = 3 * time.Minute // baseline at most this long before session start
	sessionGap    = 2 * Interval    // sample gap that separates a session
)

// SessionRAM: extra memory of a session (peak minus the baseline right before).
type SessionRAM struct {
	Start   time.Time
	DeltaKB int64
}

// Day: data volume of a day (highest counter reading).
type Day struct {
	Date     string
	Bytes    int64
	Sessions bool
}

// Report of the evaluation.
type Report struct {
	Samples       int
	From, Until   time.Time
	Days          []Day
	OperatingDays int
	MonthMax      int64
	Sessions      []SessionRAM
	NoBase        int // sessions without a baseline before (e.g. right after the start)
	DaemonMaxKB   int64
	RAMMedianKB   int64
	RAMMaxKB      int64
}

// Evaluate summarises samples (sorted by time).
func Evaluate(ps []Probe) Report {
	var r Report
	r.Samples = len(ps)
	if len(ps) == 0 {
		return r
	}
	r.From, r.Until = ps[0].T, ps[len(ps)-1].T
	days := map[string]*Day{}
	var order []string
	for _, p := range ps {
		d := p.T.Format("2006-01-02")
		t := days[d]
		if t == nil {
			t = &Day{Date: d}
			days[d] = t
			order = append(order, d)
		}
		if p.DayBytes > t.Bytes {
			t.Bytes = p.DayBytes
		}
		if p.Session {
			t.Sessions = true
		}
		if p.MonthBytes > r.MonthMax {
			r.MonthMax = p.MonthBytes
		}
		if p.DaemonKB > r.DaemonMaxKB {
			r.DaemonMaxKB = p.DaemonKB
		}
	}
	for _, d := range order {
		r.Days = append(r.Days, *days[d])
		if days[d].Sessions {
			r.OperatingDays++
		}
	}

	// Sessions: contiguous samples with Session=true.
	for i := 0; i < len(ps); {
		if !ps[i].Session {
			i++
			continue
		}
		j := i
		peak := ps[i].BravePSS
		for j+1 < len(ps) && ps[j+1].Session && ps[j+1].T.Sub(ps[j].T) <= sessionGap {
			j++
			if ps[j].BravePSS > peak {
				peak = ps[j].BravePSS
			}
		}
		if i > 0 && !ps[i-1].Session && ps[i].T.Sub(ps[i-1].T) <= lead && ps[i-1].BravePSS > 0 {
			d := peak - ps[i-1].BravePSS
			if d < 0 {
				d = 0
			}
			r.Sessions = append(r.Sessions, SessionRAM{Start: ps[i].T, DeltaKB: d})
		} else {
			r.NoBase++
		}
		i = j + 1
	}
	if n := len(r.Sessions); n > 0 {
		ds := make([]int64, n)
		for i, s := range r.Sessions {
			ds[i] = s.DeltaKB
		}
		sort.Slice(ds, func(a, b int) bool { return ds[a] < ds[b] })
		r.RAMMaxKB = ds[n-1]
		if n%2 == 1 {
			r.RAMMedianKB = ds[n/2]
		} else {
			r.RAMMedianKB = (ds[n/2-1] + ds[n/2]) / 2
		}
	}
	return r
}

// Bandwidth: "erfüllt", "überschritten" or "läuft" (too few operating days).
func (r Report) Bandwidth() string {
	for _, t := range r.Days {
		if t.Bytes > DayLimit {
			return "überschritten"
		}
	}
	if r.MonthMax > MonthLimit {
		return "überschritten"
	}
	if r.OperatingDays < OperatingDays {
		return "läuft"
	}
	return "erfüllt"
}

// RAM: "erfüllt", "nicht entscheidbar" (the upper limit also contains your own tabs) or
// "läuft" (too few operating days or sessions).
func (r Report) RAM() string {
	if len(r.Sessions) > 0 && r.RAMMedianKB+r.DaemonMaxKB <= RAMTargetKB && r.RAMMaxKB+r.DaemonMaxKB <= RAMHardKB {
		if r.OperatingDays < OperatingDays || len(r.Sessions) < MinSessions {
			return "läuft"
		}
		return "erfüllt"
	}
	if r.OperatingDays < OperatingDays || len(r.Sessions) < MinSessions {
		return "läuft"
	}
	return "nicht entscheidbar"
}
