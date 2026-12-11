package calibrate

import (
	"testing"
	"time"
)

func TestComputeSessions(t *testing.T) {
	base := time.Date(2026, 11, 2, 20, 0, 0, 0, time.Local) // Montag 20 Uhr
	vs := []Visit{
		{Time: base, Duration: 30 * time.Second, Transition: tTyped},
		{Time: base.Add(1 * time.Minute), Duration: 60 * time.Second, Transition: tLink},
		{Time: base.Add(3 * time.Minute), Transition: tLink},
		// > 30 min Pause → neue Sitzung
		{Time: base.Add(2 * time.Hour), Transition: tAutoBookmark},
	}
	st := Compute(vs)
	if st.Sitzungen != 2 {
		t.Fatalf("Sitzungen = %d, erwartet 2", st.Sitzungen)
	}
	if st.SeitenProSitzung.Mittel != 2 || st.SeitenProSitzung.P50 != 2 {
		t.Fatalf("Seiten pro Sitzung unplausibel: %+v", st.SeitenProSitzung)
	}
	if got := st.Wochenprofil[0][20]; got != 0.75 {
		t.Fatalf("Wochenprofil Mo 20h = %v, erwartet 0.75", got)
	}
	if st.Uebergaenge["link"] != 0.5 || st.Uebergaenge["getippt"] != 0.25 {
		t.Fatalf("Übergänge falsch: %v", st.Uebergaenge)
	}
	if st.VerweildauerSek.P50 != 45 {
		t.Fatalf("Verweildauer-Median = %v, erwartet 45", st.VerweildauerSek.P50)
	}
}

func TestComputeEmpty(t *testing.T) {
	if st := Compute(nil); st.Besuche != 0 || st.Sitzungen != 0 {
		t.Fatalf("leere Eingabe: %+v", st)
	}
}

func TestChromeTime(t *testing.T) {
	ts := time.Date(2026, 11, 29, 12, 0, 0, 0, time.UTC)
	if got := fromChrome(toChrome(ts)); !got.Equal(ts) {
		t.Fatalf("Rundreise: %v != %v", got, ts)
	}
	// 13 000 000 000 000 000 µs nach 1601 ≈ Mai 2012
	if y := fromChrome(13_000_000_000_000_000).UTC().Year(); y != 2012 {
		t.Fatalf("Jahr %d, erwartet 2012", y)
	}
}

func TestKeepVisit(t *testing.T) {
	for _, c := range []struct {
		tr   uint32
		keep bool
	}{
		{0x30000000 | tLink, true},          // normaler Link
		{0x70000000 | tGenerated, true},     // Adressleisten-Suche (Brave: Client-Redirect mit Kettenanfang)
		{0x70000000 | tLink, false},         // JS-/Meta-Weiterleitung
		{0xA0000000 | tTyped, false},        // Ziel einer Server-Weiterleitung
		{0x60000000 | tGenerated, false},    // Weiterleitungsziel ohne Kettenanfang
		{0x30000000 | tAutoSubframe, false}, // Frame
	} {
		if keepVisit(c.tr) != c.keep {
			t.Errorf("%#x: erwartet %v", c.tr, c.keep)
		}
	}
}

func TestComputeNeuerTab(t *testing.T) {
	base := time.Date(2026, 12, 11, 20, 0, 0, 0, time.Local)
	var vs []Visit
	add := func(n int, h int, opener bool) {
		for i := 0; i < n; i++ {
			vs = append(vs, Visit{Time: base.Add(time.Duration(len(vs)) * time.Second), Transition: tLink, Herkunft: h, Opener: opener})
		}
	}
	add(8, HerkunftGleich, true)
	add(2, HerkunftGleich, false)
	add(1, HerkunftFremd, true)
	add(3, HerkunftFremd, false)
	add(3, HerkunftUnbekannt, false)
	add(5, HerkunftSync, true) // zählt nicht
	vs = append(vs, Visit{Time: base.Add(time.Hour), Transition: tTyped, Herkunft: HerkunftUnbekannt})
	st := Compute(vs)
	if st.LinksGleich != 10 || st.LinksFremd != 4 || st.LinksOhneHerkunft != 3 {
		t.Fatalf("Anzahlen: %d %d %d", st.LinksGleich, st.LinksFremd, st.LinksOhneHerkunft)
	}
	if st.NeuerTabGleich != 0.8 || st.NeuerTabFremd != 0.25 || st.NeuerTabEinstieg != 0.25 {
		t.Fatalf("Anteile: %v %v %v", st.NeuerTabGleich, st.NeuerTabFremd, st.NeuerTabEinstieg)
	}
}

func TestSite(t *testing.T) {
	for in, want := range map[string]string{
		"https://www.example.org/a": "example.org",
		"https://forum.example.org": "forum.example.org",
		"about:blank":               "",
	} {
		if got := Site(in); got != want {
			t.Errorf("Site(%q) = %q, erwartet %q", in, got, want)
		}
	}
}

func TestKarten(t *testing.T) {
	base := time.Date(2026, 12, 11, 20, 0, 0, 0, time.Local)
	at := func(m float64) time.Time { return base.Add(time.Duration(m * float64(time.Minute))) }
	vs := []Visit{
		// Sitzung 1: Ausflug mit 3 Ansichten, andere Seite, nach 5 min ein zweiter mit 2
		{Time: at(0)}, {Time: at(1), Karte: true}, {Time: at(1.1), Karte: true}, {Time: at(1.2), Karte: true},
		{Time: at(2)}, {Time: at(7)}, {Time: at(8), Karte: true}, {Time: at(8.1), Karte: true},
		// Sitzung 2: ohne Maps
		{Time: at(120)}, {Time: at(121)},
	}
	share, q := karten(vs)
	if share != 0.5 {
		t.Fatalf("Anteil = %v, erwartet 0.5", share)
	}
	if q.Mittel != 2.5 {
		t.Fatalf("Ansichten je Ausflug: %+v, erwartet Mittel 2.5", q)
	}
}
