// Package uptime reports when the computer ran: the uptime in hours per weekday and hour.
// The source is the systemd journal's boot list (first to last entry per boot). Other systems
// would need a source of their own here; without data sias plans by the weekly profile as
// before.
package uptime

import (
	"encoding/json"
	"os/exec"
	"time"
)

// Boot is a period in which the computer ran.
type Boot struct{ From, Until time.Time }

// Boots reads the journal's boot list. The current boot ends now.
func Boots() ([]Boot, error) {
	out, err := exec.Command("journalctl", "--list-boots", "-o", "json", "--no-pager").Output()
	if err != nil {
		return nil, err
	}
	var raw []struct {
		First int64 `json:"first_entry"`
		Last  int64 `json:"last_entry"`
	}
	if err := json.Unmarshal(out, &raw); err != nil {
		return nil, err
	}
	bs := make([]Boot, 0, len(raw))
	for i, b := range raw {
		e := time.UnixMicro(b.Last)
		if i == len(raw)-1 {
			e = time.Now()
		}
		bs = append(bs, Boot{time.UnixMicro(b.First), e})
	}
	return bs, nil
}

// Slots distributes the uptime in [von, bis) over weekday (Mon=0) × hour (local time), in hours.
func Slots(bs []Boot, from, until time.Time) [7][24]float64 {
	var s [7][24]float64
	for _, b := range bs {
		a, e := b.From, b.Until
		if a.Before(from) {
			a = from
		}
		if e.After(until) {
			e = until
		}
		for a.Before(e) {
			t := a.Local()
			next := time.Date(t.Year(), t.Month(), t.Day(), t.Hour(), 0, 0, 0, time.Local).Add(time.Hour)
			if next.After(e) {
				next = e
			}
			s[(int(t.Weekday())+6)%7][t.Hour()] += next.Sub(a).Hours()
			a = next
		}
	}
	return s
}
