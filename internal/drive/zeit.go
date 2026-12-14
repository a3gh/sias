package drive

import (
	"encoding/json"
	"fmt"
	"math"
	"time"
)

// Zeit: where the time on a page went. Reason (12.12.2026): in real sessions pages stayed in
// front 22 s instead of the planned 9 s, not in the test instance; the history does not show
// what sias is waiting for meanwhile. No addresses.
type Zeit struct {
	Art      string        // lesen, video, spiel
	Plan     time.Duration // drawn reading time
	Laden    time.Duration // visit until "finished loading" or load limit; -1 = unknown
	Einlesen time.Duration // reading links, several times on sparse pages
	Banner   time.Duration // looking for a cookie banner
	Video    time.Duration // looking for and watching a video
	Scrollen time.Duration
	Pause    time.Duration // planned pause
	Gesamt   time.Duration // credited load time until deciding how to go on
	Weg      time.Duration // from the end of reading the previous page to visiting this one (clicks, tabs, rate limit)
	Abbruch  string        // the session ended on this page: reason (without addresses)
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

// zeitJSON: seconds with one decimal place.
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
