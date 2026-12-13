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
	Weg      time.Duration // vom Ende des Lesens der vorigen Seite bis zum Aufruf dieser (Klicks, Tabs, Rate-Limit)
	Abbruch  string        // Sitzung endete auf dieser Seite: Grund (ohne Adressen)
}

func sek(d time.Duration) float64 { return math.Round(d.Seconds()*10) / 10 }

func (z Zeit) String() string {
	s := fmt.Sprintf("%s, Plan %.1f, Laden %.1f, Einlesen %.1f, Banner %.1f, Video %.1f, Scrollen %.1f, Pause %.0f, gesamt %.1f s, Weg %.1f",
		z.Art, sek(z.Plan), sek(z.Laden), sek(z.Einlesen), sek(z.Banner), sek(z.Video), sek(z.Scrollen), sek(z.Pause), sek(z.Gesamt), sek(z.Weg))
	if z.Abbruch != "" {
		s += ", abgebrochen: " + z.Abbruch
	}
	return s
}

// zeitJSON: Sekunden mit einer Nachkommastelle.
type zeitJSON struct {
	Art      string  `json:"art"`
	Plan     float64 `json:"plan"`
	Laden    float64 `json:"laden"`
	Einlesen float64 `json:"einlesen"`
	Banner   float64 `json:"banner"`
	Video    float64 `json:"video"`
	Scrollen float64 `json:"scrollen"`
	Pause    float64 `json:"pause"`
	Gesamt   float64 `json:"gesamt"`
	Weg      float64 `json:"weg"`
	Abbruch  string  `json:"abbruch,omitempty"`
}

func (z Zeit) MarshalJSON() ([]byte, error) {
	return json.Marshal(zeitJSON{z.Art, sek(z.Plan), sek(z.Laden), sek(z.Einlesen), sek(z.Banner), sek(z.Video), sek(z.Scrollen), sek(z.Pause), sek(z.Gesamt), sek(z.Weg), z.Abbruch})
}

func (z *Zeit) UnmarshalJSON(b []byte) error {
	var j zeitJSON
	if err := json.Unmarshal(b, &j); err != nil {
		return err
	}
	d := func(x float64) time.Duration { return time.Duration(x * float64(time.Second)) }
	*z = Zeit{j.Art, d(j.Plan), d(j.Laden), d(j.Einlesen), d(j.Banner), d(j.Video), d(j.Scrollen), d(j.Pause), d(j.Gesamt), d(j.Weg), j.Abbruch}
	return nil
}
