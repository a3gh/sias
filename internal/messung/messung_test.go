package messung

import (
	"testing"
	"time"
)

// proben builds one operating day: waiting, session with rising memory, waiting.
func tag(start time.Time, basisKB, spitzeKB, tagBytes int64) []Probe {
	var ps []Probe
	for i := 0; i < 30; i++ {
		t := start.Add(time.Duration(i) * time.Minute)
		p := Probe{T: t, BravePSS: basisKB, DaemonKB: 20 << 10, TagBytes: tagBytes, MonatByte: tagBytes}
		if i >= 10 && i < 20 {
			p.Sitzung = true
			p.BravePSS = basisKB + (spitzeKB-basisKB)*int64(i-9)/10
		}
		ps = append(ps, p)
	}
	return ps
}

func TestAuswertenErfuellt(t *testing.T) {
	var ps []Probe
	t0 := time.Date(2026, 12, 1, 10, 0, 0, 0, time.Local)
	for d := 0; d < 7; d++ {
		for k := 0; k < 2; k++ {
			ps = append(ps, tag(t0.AddDate(0, 0, d).Add(time.Duration(k)*2*time.Hour), 2<<20, 2<<20+600<<10, 1<<30)...)
		}
	}
	r := Auswerten(ps)
	if r.Betriebstage != 7 || len(r.Sitzungen) != 14 || r.OhneBasis != 0 {
		t.Fatalf("Betriebstage %d, Sitzungen %d, ohne Basis %d", r.Betriebstage, len(r.Sitzungen), r.OhneBasis)
	}
	if r.RAMMaxKB != 600<<10 || r.RAMMedianKB != 600<<10 {
		t.Errorf("RAM %d/%d, erwartet 600 MB", r.RAMMedianKB, r.RAMMaxKB)
	}
	if r.Bandbreite() != "erfüllt" || r.RAM() != "erfüllt" {
		t.Errorf("Bandbreite %s, RAM %s", r.Bandbreite(), r.RAM())
	}
}

func TestAuswertenGrenzen(t *testing.T) {
	t0 := time.Date(2026, 12, 1, 10, 0, 0, 0, time.Local)
	r := Auswerten(tag(t0, 2<<20, 5<<20, 11<<30))
	if r.Bandbreite() != "überschritten" {
		t.Errorf("11 GB an einem Tag: %s", r.Bandbreite())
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
	if got := Auswerten(ps).RAM(); got != "nicht entscheidbar" {
		t.Errorf("3 GB Mehrspeicher: %s statt nicht entscheidbar", got)
	}
}

func TestSitzungAmAnfangOhneBasis(t *testing.T) {
	t0 := time.Date(2026, 12, 1, 10, 0, 0, 0, time.Local)
	ps := []Probe{{T: t0, Sitzung: true, BravePSS: 1}, {T: t0.Add(time.Minute), Sitzung: true, BravePSS: 2}}
	r := Auswerten(ps)
	if r.OhneBasis != 1 || len(r.Sitzungen) != 0 {
		t.Errorf("ohne Basis %d, Sitzungen %d", r.OhneBasis, len(r.Sitzungen))
	}
}

func TestBravePSSLiest(t *testing.T) {
	if kb := selfRSS(); kb <= 0 {
		t.Errorf("RSS %d", kb)
	}
}
