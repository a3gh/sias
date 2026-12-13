// Package uptime liefert, wann der Rechner lief: je Wochentag und Stunde die Laufzeit in Stunden.
// Quelle ist die Bootliste des systemd-Journals (erster bis letzter Eintrag je Boot). Andere
// Systeme bräuchten hier eine eigene Quelle; ohne Daten plant sias wie früher nach dem Wochenprofil.
package uptime

import (
	"encoding/json"
	"os/exec"
	"time"
)

// Boot ist ein Zeitraum, in dem der Rechner lief.
type Boot struct{ Von, Bis time.Time }

// Boots liest die Bootliste des Journals. Der laufende Boot endet jetzt.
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

// Slots verteilt die Laufzeit in [von, bis) auf Wochentag (Mo=0) × Stunde (Ortszeit), in Stunden.
func Slots(bs []Boot, von, bis time.Time) [7][24]float64 {
	var s [7][24]float64
	for _, b := range bs {
		a, e := b.Von, b.Bis
		if a.Before(von) {
			a = von
		}
		if e.After(bis) {
			e = bis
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
