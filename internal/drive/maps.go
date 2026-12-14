package drive

import (
	"context"
	"math"
	"net/url"
	"time"

	"sias/internal/calibrate"
	"sias/internal/vorgaben"
)

// Maps-Ausflüge (P4, 11.12.2026): In deinem Verlauf stammen die meisten schnellen Besuchsketten
// (1–2 s Abstand, je Besuch ein Opener, Dauer etwa 1 s) aus Google Maps – jede neue Kartenansicht
// steht als eigener Besuch in der History. Das Rauschen hatte nichts Vergleichbares.

// wantMaps: jetzt einen Maps-Ausflug machen? Höchstens einer je Sitzung (bei dir meist einer),
// mit Wahrscheinlichkeit Mix.Karte, zu einem zufälligen Zeitpunkt. MapsTest: gleich und öfter.
func (s *session) wantMaps() bool {
	if len(s.p.Persona.Orte) == 0 {
		return false
	}
	if s.o.MapsTest {
		return s.maps == 0 || s.rng.Float64() < 0.3
	}
	if s.mapsPlan == 0 {
		s.mapsPlan = -1
		if s.rng.Float64() < s.o.Mix.Karte {
			s.mapsPlan = 1
		}
	}
	return s.mapsPlan == 1 && s.maps == 0 && s.rng.Float64() < vorgaben.MapsAusflug
}

// mapsMoves: Zahl der Kartenbewegungen. Maps schreibt je Bewegung etwa 1,2 Ansichten in die
// History (Tests 11.12.2026: 37 Ansichten aus 31 Bewegungen); Streuung log-normal wie bei dir
// (Median 18, 10 % bei 2, 90 % bei 79), nach oben begrenzt.
func (s *session) mapsMoves() int {
	med := max(s.o.Mix.KarteAnsichten, vorgaben.KarteAnsichtenMin) / 1.2 // Ansichten je Bewegung (Maps)
	n := int(math.Round(med * math.Exp(vorgaben.MapsSigma*s.rng.NormFloat64())))
	return min(max(n, vorgaben.MapsMovesMin), vorgaben.MapsMovesMax)
}

// mapsTrip sucht einen Ort auf Google Maps und bewegt die Karte einige Male (ziehen, zoomen).
func (s *session) mapsTrip(ctx context.Context) bool {
	if s.srv == nil {
		return false
	}
	orte := s.p.Persona.Orte
	if len(orte) == 0 {
		return false
	}
	q := orte[s.rng.IntN(len(orte))]
	target := "https://www.google.com/maps/search/" + url.PathEscape(q) + "/"
	s.trace("    Karte: %s", q)
	if !s.navigateNew(target) {
		return false
	}
	if err := sleep(ctx, time.Duration(vorgaben.MapsLadenMs+s.rng.IntN(vorgaben.MapsLadenSpanneMs))*time.Millisecond, s.checkStop); err != nil {
		return true // gestoppt: nichts mehr aufrufen, die Hauptschleife endet
	}
	if pg, err := s.page(); err == nil {
		if s.consent(pg.URL) {
			s.trace("    Karte: Zustimmungsseite beantwortet")
			_ = sleep(ctx, 3*time.Second, s.checkStop)
		}
	}
	s.maps++
	// Captcha, Sperrseite oder offene Zustimmung: nichts bewegen, die Hauptschleife behandelt sie.
	if pg, err := s.page(); err != nil || !calibrate.IsMaps(pg.URL) {
		s.trace("    Karte: Maps nicht geöffnet")
		return true
	}
	n, done, moved := s.mapsMoves(), 0, 0
	for i := 0; i < n; i++ {
		if s.o.Duration > 0 && time.Since(s.start) >= s.o.Duration {
			break // Sitzungsende gilt auch hier
		}
		kind := "drag"
		if s.rng.Float64() < vorgaben.MapsZoom {
			kind = "zoom"
		}
		r, err := s.srv.Call("mapPan", map[string]any{"tabId": s.tab, "kind": kind}, 30*time.Second)
		if err != nil {
			s.trace("    Karte: %s fehlgeschlagen: %v", kind, err)
			break
		}
		done++
		if r["moved"] == true {
			moved++
		}
		s.trace("    Karte: %s auf %v, Adresse geändert: %v", kind, r["tag"], r["moved"])
		// Meist gleich weiter (mapPan wartet selbst 1,5 s; bei dir 1–2 s je Ansicht), manchmal
		// schaut die Persona genauer hin.
		look := vorgaben.MapsBlickMs + s.rng.IntN(vorgaben.MapsBlickSpanneMs)
		if s.rng.Float64() < vorgaben.MapsGenau {
			look = vorgaben.MapsGenauMs + s.rng.IntN(vorgaben.MapsGenauSpanneMs)
		}
		if err := sleep(ctx, time.Duration(look)*time.Millisecond, s.checkStop); err != nil {
			return true
		}
	}
	s.trace("    Karte: %d von %d Bewegungen änderten die Adresse (geplant %d)", moved, done, n)
	// Die Karte steht jetzt: Ab hier läuft die Lesezeit der Kartenseite. Sonst zählte der ganze
	// Ausflug als Laden, und readingSince rechnete davon vorgaben.MaxLoadCredit auf die Lesezeit
	// an – die Persona verließ die Karte direkt nach der letzten Bewegung (13.12.2026: 91 s).
	s.arrived = time.Now()
	return true
}
