package messung

import (
	"sort"
	"time"
)

// Grenzen aus Pflichtenheft 7.1/7.2 und Abnahme 10.5.
const (
	TagGrenze      = int64(10) << 30   // 10 GB/Tag
	MonatGrenze    = int64(200) << 30  // 200 GB/Monat
	RAMZielKB      = int64(1536) << 10 // 1,5 GB zusätzlich im Normalbetrieb
	RAMHartKB      = int64(2560) << 10 // harte Grenze 2,5 GB
	Betriebstage   = 7
	MinSitzungen   = 10
	vorlauf        = 3 * time.Minute // Ausgangswert höchstens so lange vor Sitzungsbeginn
	sitzungsLuecke = 2 * Takt        // Proben-Lücke, die eine Sitzung trennt
)

// SitzungRAM: Mehrspeicher einer Sitzung (Spitze minus Ausgangswert direkt davor).
type SitzungRAM struct {
	Start   time.Time
	DeltaKB int64
}

// Tag: Datenvolumen eines Tages (höchster Zählerstand).
type Tag struct {
	Datum     string
	Bytes     int64
	Sitzungen bool
}

// Bericht der Auswertung.
type Bericht struct {
	Proben       int
	Von, Bis     time.Time
	Tage         []Tag
	Betriebstage int
	MonatMax     int64
	Sitzungen    []SitzungRAM
	OhneBasis    int // Sitzungen ohne Ausgangswert davor (z. B. direkt nach dem Start)
	DaemonMaxKB  int64
	RAMMedianKB  int64
	RAMMaxKB     int64
}

// Auswerten fasst Proben (zeitlich sortiert) zusammen.
func Auswerten(ps []Probe) Bericht {
	var r Bericht
	r.Proben = len(ps)
	if len(ps) == 0 {
		return r
	}
	r.Von, r.Bis = ps[0].T, ps[len(ps)-1].T
	tage := map[string]*Tag{}
	var order []string
	for _, p := range ps {
		d := p.T.Format("2006-01-02")
		t := tage[d]
		if t == nil {
			t = &Tag{Datum: d}
			tage[d] = t
			order = append(order, d)
		}
		if p.TagBytes > t.Bytes {
			t.Bytes = p.TagBytes
		}
		if p.Sitzung {
			t.Sitzungen = true
		}
		if p.MonatByte > r.MonatMax {
			r.MonatMax = p.MonatByte
		}
		if p.DaemonKB > r.DaemonMaxKB {
			r.DaemonMaxKB = p.DaemonKB
		}
	}
	for _, d := range order {
		r.Tage = append(r.Tage, *tage[d])
		if tage[d].Sitzungen {
			r.Betriebstage++
		}
	}

	// Sitzungen: zusammenhängende Proben mit Sitzung=true.
	for i := 0; i < len(ps); {
		if !ps[i].Sitzung {
			i++
			continue
		}
		j := i
		peak := ps[i].BravePSS
		for j+1 < len(ps) && ps[j+1].Sitzung && ps[j+1].T.Sub(ps[j].T) <= sitzungsLuecke {
			j++
			if ps[j].BravePSS > peak {
				peak = ps[j].BravePSS
			}
		}
		if i > 0 && !ps[i-1].Sitzung && ps[i].T.Sub(ps[i-1].T) <= vorlauf && ps[i-1].BravePSS > 0 {
			d := peak - ps[i-1].BravePSS
			if d < 0 {
				d = 0
			}
			r.Sitzungen = append(r.Sitzungen, SitzungRAM{Start: ps[i].T, DeltaKB: d})
		} else {
			r.OhneBasis++
		}
		i = j + 1
	}
	if n := len(r.Sitzungen); n > 0 {
		ds := make([]int64, n)
		for i, s := range r.Sitzungen {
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

// Bandbreite: "erfüllt", "überschritten" oder "läuft" (zu wenige Betriebstage).
func (r Bericht) Bandbreite() string {
	for _, t := range r.Tage {
		if t.Bytes > TagGrenze {
			return "überschritten"
		}
	}
	if r.MonatMax > MonatGrenze {
		return "überschritten"
	}
	if r.Betriebstage < Betriebstage {
		return "läuft"
	}
	return "erfüllt"
}

// RAM: "erfüllt", "nicht entscheidbar" (die Obergrenze enthält auch deine eigenen Tabs) oder
// "läuft" (zu wenige Betriebstage oder Sitzungen).
func (r Bericht) RAM() string {
	if len(r.Sitzungen) > 0 && r.RAMMedianKB+r.DaemonMaxKB <= RAMZielKB && r.RAMMaxKB+r.DaemonMaxKB <= RAMHartKB {
		if r.Betriebstage < Betriebstage || len(r.Sitzungen) < MinSitzungen {
			return "läuft"
		}
		return "erfüllt"
	}
	if r.Betriebstage < Betriebstage || len(r.Sitzungen) < MinSitzungen {
		return "läuft"
	}
	return "nicht entscheidbar"
}
