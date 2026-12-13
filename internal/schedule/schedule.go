// Package schedule plant aus den Kalibrierungsdaten, wann und wie lange gesurft wird
// (Pflichtenheft F-S1–F-S3).
//
// Modell: Sitzungsstarts sind ein inhomogener Poisson-Prozess. Die Rate je Wochentag und Stunde
// ist (Sitzungen pro Woche) × (geglätteter Anteil dieser Stunde an deiner Aktivität). Gezogen
// wird online per Ausdünnung (thinning): Der Daemon wacht nach exponentiell verteilten Pausen
// auf und startet mit Wahrscheinlichkeit Rate(jetzt)/Höchstrate eine Sitzung. So entstehen keine
// festen Takte und keine vollen Minuten (F-S2), und die aktuelle Nutzeraktivität kann beim
// Aufwachen berücksichtigt werden (Modi).
//
// Aus der Kalibrierung übernommen werden nur „wann“ (Wochenprofil, Sitzungen pro Tag) und „wie
// lange“ (Sitzungsdauer). Verweildauer und Abstände innerhalb einer Sitzung sind im Verlauf durch
// Tabs, Weiterleitungen und Reloads verzerrt (Median 2–4 s) und würden roh übernommen zu
// Bot-Tempo führen; sie kommen weiter aus dem Navigationsmodell.
package schedule

import (
	"errors"
	"math"
	"math/rand/v2"
	"time"

	"sias/internal/calibrate"
	"sias/internal/vorgaben"
)

// Grenzen der Sitzungsdauer.
const (
	MinSession = vorgaben.MinSession
	MaxSession = vorgaben.MaxSession
)

// Model ist das Zeitmodell.
type Model struct {
	Rate      [7][24]float64 // Sitzungen pro Stunde, Mo=0
	MaxRate   float64
	MaxPerDay int
	dur       []point // Stützstellen der Dauer-Verteilung (Quantil → Minuten)
	// JeBetriebsstunde: Rate gilt je Stunde, in der der Rechner läuft (aus Bootliste und deinen
	// Sitzungen); Aktiv: Anteil dieser Zeit, in der du surfst. Sonst Rate aus dem Wochenprofil.
	JeBetriebsstunde bool
	Aktiv            float64
	// Boost: größter Faktor, den ModeFactor liefert (für die Ausdünnung in NextWake/Accept).
	Boost float64
}

// MinLaufzeit: Unter so vielen Stunden Laufzeit plant sias nach dem Wochenprofil.
const MinLaufzeit = vorgaben.MinLaufzeit

// glaett: siehe vorgaben.Glaett.
const glaett = vorgaben.Glaett

type point struct{ p, v float64 }

// FromStats baut das Modell aus der Kalibrierung.
func FromStats(st calibrate.Stats) (Model, error) {
	var m Model
	if st.Besuche == 0 || st.Sitzungen == 0 {
		return m, errors.New("Kalibrierung leer — erst 'sias calibrate'")
	}
	perWeek := st.SitzungenProTag.Mittel * 7
	if perWeek <= 0 {
		return m, errors.New("Kalibrierung ohne Sitzungen pro Tag")
	}
	// Glätten über benachbarte Stunden (auch über Mitternacht in den Nachbartag): 90 Tage sind
	// zu wenig, um jede einzelne Stunde verlässlich zu schätzen. Stunden ohne jede Aktivität in
	// der Nachbarschaft bleiben 0.
	var w [7][24]float64
	at := func(d, h int) float64 {
		i := ((d*24+h)%(7*24) + 7*24) % (7 * 24)
		return st.Wochenprofil[i/24][i%24]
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
	m.MaxPerDay = int(math.Ceil(st.SitzungenProTag.P90)) + 1
	m.Boost = Boost
	m.jeBetriebsstunde(st)

	q := st.SitzungsdauerMin
	m.dur = []point{{0.10, q.P10}, {0.25, q.P25}, {0.50, q.P50}, {0.75, q.P75}, {0.90, q.P90}}
	return m, nil
}

// jeBetriebsstunde: Startrate je Stunde Laufzeit (13.12.2026). Das Wochenprofil verteilt deine
// Sitzungen über alle Stunden, in denen du in 90 Tagen je gesurft hast; dein Rechner läuft aber
// nur einen Teil davon. So kam sias auf höchstens 0,45 Sitzungen je Betriebsstunde, du auf 0,73.
// Je Stunde: (Starts + glaett × Gesamtrate) / (Laufzeit + glaett), über Nachbarstunden geglättet.
func (m *Model) jeBetriebsstunde(st calibrate.Stats) {
	var lauf, starts float64
	for d := 0; d < 7; d++ {
		for h := 0; h < 24; h++ {
			lauf += st.Laufzeit[d][h]
			starts += st.Starts[d][h]
		}
	}
	if lauf < MinLaufzeit || starts == 0 {
		return
	}
	gesamt := starts / lauf
	at := func(a *[7][24]float64, d, h int) float64 {
		i := ((d*24+h)%(7*24) + 7*24) % (7 * 24)
		return a[i/24][i%24]
	}
	m.MaxRate = 0
	for d := 0; d < 7; d++ {
		for h := 0; h < 24; h++ {
			s := 0.25*at(&st.Starts, d, h-1) + 0.5*at(&st.Starts, d, h) + 0.25*at(&st.Starts, d, h+1)
			l := 0.25*at(&st.Laufzeit, d, h-1) + 0.5*at(&st.Laufzeit, d, h) + 0.25*at(&st.Laufzeit, d, h+1)
			m.Rate[d][h] = (s + glaett*gesamt) / (l + glaett)
			m.MaxRate = math.Max(m.MaxRate, m.Rate[d][h])
		}
	}
	m.JeBetriebsstunde = true
	m.Aktiv = clamp(st.InSitzungStd/lauf, vorgaben.AktivMin, vorgaben.AktivMax)
	m.Boost = math.Max(Boost, 1/m.Aktiv)
}

func clamp(x, lo, hi float64) float64 { return math.Min(math.Max(x, lo), hi) }

// RateAt liefert die Sitzungsrate (pro Stunde) zum Zeitpunkt t (Ortszeit).
func (m Model) RateAt(t time.Time) float64 {
	wd := (int(t.Weekday()) + 6) % 7
	return m.Rate[wd][t.Hour()]
}

// NextWake liefert den nächsten Aufwachzeitpunkt. boost ist der größte Faktor, mit dem Accept
// die Rate je multiplizieren kann (siehe ModeFactor). Die Pause ist exponentialverteilt und
// endet nie auf einer vollen Sekunde.
func (m Model) NextWake(rng *rand.Rand, now time.Time, boost float64) time.Time {
	lam := m.MaxRate * boost // pro Stunde
	if lam <= 0 {
		return now.Add(time.Hour)
	}
	h := rng.ExpFloat64() / lam
	d := time.Duration(h * float64(time.Hour))
	d += time.Duration(rng.Int64N(int64(vorgaben.WeckRauschen)))
	if d < vorgaben.WeckMin {
		d = vorgaben.WeckMin + time.Duration(rng.Int64N(int64(vorgaben.WeckSpanne)))
	}
	return now.Add(d)
}

// Accept entscheidet beim Aufwachen, ob jetzt eine Sitzung beginnt. factor kommt aus ModeFactor.
func (m Model) Accept(rng *rand.Rand, t time.Time, factor, boost float64) bool {
	if m.MaxRate <= 0 || factor <= 0 {
		return false
	}
	return rng.Float64() < m.RateAt(t)*factor/(m.MaxRate*boost)
}

// Duration zieht eine Sitzungsdauer: Inverse-CDF stückweise linear durch die Quantile,
// außerhalb von P10/P90 linear fortgesetzt, dann begrenzt.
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
	d += time.Duration(rng.Int64N(int64(vorgaben.DauerRauschen)))
	return max(MinSession, min2(d, MaxSession))
}

func min2(a, b time.Duration) time.Duration {
	if a < b {
		return a
	}
	return b
}

// Modi (F-S1).
const (
	Parallel = "parallel" // nur wenn du aktiv bist
	Autonom  = "autonom"  // nach Tagesprofil, unabhängig von dir
	Gemischt = "gemischt" // nach Tagesprofil, etwas häufiger, während du aktiv bist (Überlappung)
)

// Boost: Faktor bei Aktivität ohne Laufzeitdaten (Wochenprofil); mit Laufzeit siehe Model.Boost.
const Boost = vorgaben.Boost

// ModeFactor gewichtet die Rate je nach Modus und Nutzeraktivität.
func (m Model) ModeFactor(mode string, userActive bool) float64 {
	switch mode {
	case Parallel:
		if !userActive {
			return 0
		}
		// Nur während du aktiv bist: Mit der Rate je Betriebsstunde gleicht 1/Aktiv aus, dass
		// sias in der übrigen Laufzeit nicht startet.
		if m.JeBetriebsstunde {
			return 1 / m.Aktiv
		}
		return Boost // die Sitzungen eines Tages fallen nur in aktive Zeiten
	case Autonom:
		return 1
	default: // gemischt
		if userActive {
			return m.Boost
		}
		return 1
	}
}

// Simulate plant Sitzungen in [from, to) – für Vorschau und Tests. active meldet die
// angenommene Nutzeraktivität.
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
		out = append(out, Session{Start: t, Dauer: d})
		perDay[day]++
		t = t.Add(d)
	}
}

// Session ist eine geplante Sitzung.
type Session struct {
	Start time.Time
	Dauer time.Duration
}
