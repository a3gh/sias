package drive

import (
	"encoding/json"
	"fmt"
	"math"
	"time"
)

// Zeit: wofür die Zeit auf einer Seite draufging. Anlass (12.12.2026): In echten Sitzungen blieben
// Seiten 22 s vorn statt der geplanten 9 s, in der Test-Instanz nicht; die History zeigt nicht,
// worauf sias dabei wartet. Keine Adressen.
type Zeit struct {
	Art      string        // lesen, video, spiel
	Plan     time.Duration // gezogene Lesezeit
	Laden    time.Duration // Aufruf bis „fertig geladen“ oder Ladegrenze; -1 = unbekannt
	Einlesen time.Duration // Links lesen, bei kargen Seiten mehrmals
	Banner   time.Duration // Cookie-Banner suchen
	Video    time.Duration // Video suchen und ansehen
	Scrollen time.Duration
	Pause    time.Duration // geplante Pause
	Gesamt   time.Duration // angerechnete Ladezeit bis zur Entscheidung, wie es weitergeht
}

func sek(d time.Duration) float64 { return math.Round(d.Seconds()*10) / 10 }

func (z Zeit) String() string {
	return fmt.Sprintf("%s, Plan %.1f, Laden %.1f, Einlesen %.1f, Banner %.1f, Video %.1f, Scrollen %.1f, Pause %.0f, gesamt %.1f s",
		z.Art, sek(z.Plan), sek(z.Laden), sek(z.Einlesen), sek(z.Banner), sek(z.Video), sek(z.Scrollen), sek(z.Pause), sek(z.Gesamt))
}

// MarshalJSON: Sekunden mit einer Nachkommastelle.
func (z Zeit) MarshalJSON() ([]byte, error) {
	return json.Marshal(map[string]any{"art": z.Art, "plan": sek(z.Plan), "laden": sek(z.Laden), "einlesen": sek(z.Einlesen),
		"banner": sek(z.Banner), "video": sek(z.Video), "scrollen": sek(z.Scrollen), "pause": sek(z.Pause), "gesamt": sek(z.Gesamt)})
}
