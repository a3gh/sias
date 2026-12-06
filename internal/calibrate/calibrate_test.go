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
