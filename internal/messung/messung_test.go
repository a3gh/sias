package messung

import (
	"testing"
	"time"
)

// proben builds one operating day: waiting, session with rising memory, waiting.
func tag(start time.Time, baseKB, peakKB, tagBytes int64) []Probe {
	var ps []Probe
	for i := 0; i < 30; i++ {
		t := start.Add(time.Duration(i) * time.Minute)
		p := Probe{T: t, BravePSS: baseKB, DaemonKB: 20 << 10, DayBytes: tagBytes, MonthBytes: tagBytes}
		if i >= 10 && i < 20 {
			p.Session = true
			p.BravePSS = baseKB + (peakKB-baseKB)*int64(i-9)/10
		}
		ps = append(ps, p)
	}
	return ps
}

func TestEvaluateMet(t *testing.T) {
	var ps []Probe
	t0 := time.Date(2026, 12, 1, 10, 0, 0, 0, time.Local)
	for d := 0; d < 7; d++ {
		for k := 0; k < 2; k++ {
			ps = append(ps, tag(t0.AddDate(0, 0, d).Add(time.Duration(k)*2*time.Hour), 2<<20, 2<<20+600<<10, 1<<30)...)
		}
	}
	r := Evaluate(ps)
	if r.OperatingDays != 7 || len(r.Sessions) != 14 || r.NoBase != 0 {
		t.Fatalf("Betriebstage %d, Sitzungen %d, ohne Basis %d", r.OperatingDays, len(r.Sessions), r.NoBase)
	}
	if r.RAMMaxKB != 600<<10 || r.RAMMedianKB != 600<<10 {
		t.Errorf("RAM %d/%d, erwartet 600 MB", r.RAMMedianKB, r.RAMMaxKB)
	}
	if r.Bandwidth() != "erfüllt" || r.RAM() != "erfüllt" {
		t.Errorf("Bandbreite %s, RAM %s", r.Bandwidth(), r.RAM())
	}
}

func TestEvaluateLimits(t *testing.T) {
	t0 := time.Date(2026, 12, 1, 10, 0, 0, 0, time.Local)
	r := Evaluate(tag(t0, 2<<20, 5<<20, 11<<30))
	if r.Bandwidth() != "überschritten" {
		t.Errorf("11 GB an einem Tag: %s", r.Bandwidth())
	}
	if r.RAM() != "läuft" {
		t.Errorf("ein Tag: RAM %s statt läuft", r.RAM())
	}
	var ps []Probe
	for d := 0; d < 7; d++ {
		for k := 0; k < 2; k++ {
			ps = append(ps, tag(t0.AddDate(0, 0, d).Add(time.Duration(k)*2*time.Hour), 2<<20, 5<<20, 1<<30)...)
		}
	}
	if got := Evaluate(ps).RAM(); got != "nicht entscheidbar" {
		t.Errorf("3 GB Mehrspeicher: %s statt nicht entscheidbar", got)
	}
}

func TestSessionAtStartWithoutBase(t *testing.T) {
	t0 := time.Date(2026, 12, 1, 10, 0, 0, 0, time.Local)
	ps := []Probe{{T: t0, Session: true, BravePSS: 1}, {T: t0.Add(time.Minute), Session: true, BravePSS: 2}}
	r := Evaluate(ps)
	if r.NoBase != 1 || len(r.Sessions) != 0 {
		t.Errorf("ohne Basis %d, Sitzungen %d", r.NoBase, len(r.Sessions))
	}
}

func TestBravePSSReads(t *testing.T) {
	if kb := selfRSS(); kb <= 0 {
		t.Errorf("RSS %d", kb)
	}
}
