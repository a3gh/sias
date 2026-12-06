package schedule

import (
	"math"
	"math/rand/v2"
	"testing"
	"time"

	"sias/internal/calibrate"
)

// Profil: aktiv nur 9–12 und 18–23 Uhr, Wochenende doppelt so stark.
func testStats() calibrate.Stats {
	st := calibrate.Stats{Besuche: 1000, Sitzungen: 100}
	var sum float64
	for d := 0; d < 7; d++ {
		for h := 0; h < 24; h++ {
			v := 0.0
			if (h >= 9 && h < 12) || (h >= 18 && h < 23) {
				v = 1
				if d >= 5 {
					v = 2
				}
			}
			st.Wochenprofil[d][h] = v
			sum += v
		}
	}
	for d := range st.Wochenprofil {
		for h := range st.Wochenprofil[d] {
			st.Wochenprofil[d][h] /= sum
		}
	}
	st.SitzungenProTag = calibrate.Quantile{P10: 2, P25: 3, P50: 4, P75: 5, P90: 7, Mittel: 4}
	st.SitzungsdauerMin = calibrate.Quantile{P10: 0.5, P25: 7, P50: 27, P75: 60, P90: 95, Mittel: 40}
	return st
}

func TestSimulateFollowsProfile(t *testing.T) {
	m, err := FromStats(testStats())
	if err != nil {
		t.Fatal(err)
	}
	rng := rand.New(rand.NewPCG(1, 2))
	from := time.Date(2026, 1, 5, 0, 0, 0, 0, time.Local) // Montag
	to := from.AddDate(0, 0, 7*20)
	ss := m.Simulate(rng, from, to, Autonom, func(time.Time) bool { return false })

	perDay := float64(len(ss)) / (7 * 20)
	if perDay < 2.5 || perDay > 4.5 {
		t.Errorf("Sitzungen pro Tag = %.2f, erwartet um 4 (begrenzt durch Überlappung)", perDay)
	}
	var full, weekend, weekday int
	for _, s := range ss {
		h := s.Start.Hour()
		// Mit Glättung um eine Stunde: Starts nur in 8–12 und 17–23 Uhr.
		if !((h >= 8 && h <= 12) || (h >= 17 && h <= 23)) {
			t.Errorf("Start außerhalb des Profils: %s", s.Start.Format("Mon 15:04:05"))
		}
		if s.Start.Second() == 0 && s.Start.Nanosecond() == 0 {
			full++
		}
		if s.Dauer < MinSession || s.Dauer > MaxSession {
			t.Errorf("Dauer %v außerhalb der Grenzen", s.Dauer)
		}
		if wd := s.Start.Weekday(); wd == time.Saturday || wd == time.Sunday {
			weekend++
		} else {
			weekday++
		}
	}
	if full > 0 {
		t.Errorf("%d Starts auf voller Minute", full)
	}
	// Wochenende doppelt gewichtet: pro Tag deutlich mehr Sitzungen als werktags.
	if float64(weekend)/2 < 1.3*float64(weekday)/5 {
		t.Errorf("Wochenendgewicht nicht sichtbar: Wochenende %d, Werktage %d", weekend, weekday)
	}
}

func TestParallelOnlyWhenActive(t *testing.T) {
	m, _ := FromStats(testStats())
	rng := rand.New(rand.NewPCG(3, 4))
	from := time.Date(2026, 1, 5, 0, 0, 0, 0, time.Local)
	active := func(t time.Time) bool { return t.Hour() >= 20 } // nur ab 20 Uhr am Rechner
	ss := m.Simulate(rng, from, from.AddDate(0, 0, 28), Parallel, active)
	if len(ss) == 0 {
		t.Fatal("keine Sitzungen im Modus parallel")
	}
	for _, s := range ss {
		if !active(s.Start) {
			t.Fatalf("Start ohne Nutzeraktivität: %s", s.Start)
		}
	}
}

func TestDurationQuantiles(t *testing.T) {
	m, _ := FromStats(testStats())
	rng := rand.New(rand.NewPCG(5, 6))
	n := 20000
	var below27 int
	for i := 0; i < n; i++ {
		if m.Duration(rng) < 27*time.Minute {
			below27++
		}
	}
	// Median der Verteilung liegt bei P50 (Untergrenze 3 min verschiebt nichts darüber).
	if r := float64(below27) / float64(n); math.Abs(r-0.5) > 0.03 {
		t.Errorf("Anteil < P50 = %.3f, erwartet 0.5", r)
	}
}

func TestEmptyCalibration(t *testing.T) {
	if _, err := FromStats(calibrate.Stats{}); err == nil {
		t.Fatal("leere Kalibrierung akzeptiert")
	}
}
