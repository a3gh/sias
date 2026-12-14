package drive

import (
	"encoding/json"
	"fmt"
	"math"
	"sias/internal/compat"
	"time"
)

// Timing: where the time on a page went. Reason (12.12.2026): in real sessions pages stayed in
// front 22 s instead of the planned 9 s, not in the test instance; the history does not show
// what sias is waiting for meanwhile. No addresses.
type Timing struct {
	Kind      string        // lesen, video, spiel
	Plan      time.Duration // drawn reading time
	Loading   time.Duration // visit until "finished loading" or load limit; -1 = unknown
	ReadIn    time.Duration // reading links, several times on sparse pages
	Banner    time.Duration // looking for a cookie banner
	Video     time.Duration // looking for and watching a video
	Scrolling time.Duration
	Pause     time.Duration // planned pause
	Total     time.Duration // credited load time until deciding how to go on
	Gap       time.Duration // from the end of reading the previous page to visiting this one (clicks, tabs, rate limit)
	Abort     string        // the session ended on this page: reason (without addresses)
}

func sec(d time.Duration) float64 { return math.Round(d.Seconds()*10) / 10 }

func (z Timing) String() string {
	s := fmt.Sprintf("%s, Plan %.1f, Laden %.1f, Einlesen %.1f, Banner %.1f, Video %.1f, Scrollen %.1f, Pause %.0f, gesamt %.1f s, Weg %.1f",
		z.Kind, sec(z.Plan), sec(z.Loading), sec(z.ReadIn), sec(z.Banner), sec(z.Video), sec(z.Scrolling), sec(z.Pause), sec(z.Total), sec(z.Gap))
	if z.Abort != "" {
		s += ", abgebrochen: " + z.Abort
	}
	return s
}

// timingJSON: seconds with one decimal place.
type timingJSON struct {
	Kind      string  `json:"kind" alias:"art"`
	Plan      float64 `json:"plan"`
	Loading   float64 `json:"loading" alias:"laden"`
	ReadIn    float64 `json:"read_in" alias:"einlesen"`
	Banner    float64 `json:"banner"`
	Video     float64 `json:"video"`
	Scrolling float64 `json:"scrolling" alias:"scrollen"`
	Pause     float64 `json:"pause"`
	Total     float64 `json:"total" alias:"gesamt"`
	Gap       float64 `json:"gap" alias:"weg"`
	Abort     string  `json:"abort,omitempty" alias:"abbruch"`
}

func (z Timing) MarshalJSON() ([]byte, error) {
	return json.Marshal(timingJSON{z.Kind, sec(z.Plan), sec(z.Loading), sec(z.ReadIn), sec(z.Banner), sec(z.Video), sec(z.Scrolling), sec(z.Pause), sec(z.Total), sec(z.Gap), z.Abort})
}

func (z *Timing) UnmarshalJSON(b []byte) error {
	var j timingJSON
	if err := compat.UnmarshalJSON(b, &j); err != nil {
		return err
	}
	d := func(x float64) time.Duration { return time.Duration(x * float64(time.Second)) }
	*z = Timing{j.Kind, d(j.Plan), d(j.Loading), d(j.ReadIn), d(j.Banner), d(j.Video), d(j.Scrolling), d(j.Pause), d(j.Total), d(j.Gap), j.Abort}
	return nil
}
