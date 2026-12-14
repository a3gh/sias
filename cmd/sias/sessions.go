package main

import (
	"flag"
	"fmt"
	"path/filepath"
	"sias/internal/config"
	"sort"
	"time"

	"sias/internal/brave"
	"sias/internal/bridge"
	"sias/internal/calibrate"
	"sias/internal/persona"
	"sias/internal/state"
)

// cmdSessions shows each noise session next to your values. Both sides are computed by the
// same evaluation (calibrate.Compute). Read-only, on copies; only numbers are printed.
func cmdSessions(args []string) error {
	fs := flag.NewFlagSet("sitzungen", flag.ExitOnError)
	sinceS := fs.String("since", lastChange, "Rausch-Sitzungen ab diesem Zeitpunkt (JJJJ-MM-TT [HH:MM])")
	days := fs.Int("days", 90, "Zeitraum deines Verlaufs in Tagen")
	minB := fs.Int("min", 2, "Mindestzahl Besuche je Sitzung")
	test := fs.Bool("test", false, "Sitzungen der Test-Instanz statt der echten zeigen")
	alias(fs, "seit", "since", "tage", "days")
	asJSON, args := jsonFlag(args)
	_ = fs.Parse(args)

	since, err := parseSince(*sinceS)
	if err != nil {
		return err
	}
	dd, realDir, noiseDirs, err := realAndNoise()
	if err != nil {
		return err
	}
	source := "Rausch-Sitzungen"
	dirs := make([]string, 0, len(noiseDirs))
	for _, d := range noiseDirs {
		dirs = append(dirs, filepath.Join(dd, d))
	}
	if *test {
		sd, err := state.Dir()
		if err != nil {
			return err
		}
		source, dirs = "Test-Sitzungen", []string{filepath.Join(sd, "test-brave", testProfile)}
	}

	var ss [][]calibrate.Visit
	var warnings []string
	for _, d := range dirs {
		vs, err := calibrate.ReadHistory(d, since)
		if err != nil {
			warnings = append(warnings, fmt.Sprintf("Profil %s nicht lesbar: %v", filepath.Base(d), err))
			if !asJSON {
				fmt.Printf("  · Profil %s nicht lesbar: %v\n", filepath.Base(d), err)
			}
			continue
		}
		ss = append(ss, calibrate.Sessions(vs, *minB)...)
	}
	sort.Slice(ss, func(i, j int) bool { return ss[i][0].Time.Before(ss[j][0].Time) })
	you, err := calibrate.ReadHistory(filepath.Join(dd, realDir), time.Now().AddDate(0, 0, -*days))
	if err != nil {
		return fmt.Errorf("dein Profil: %w", err)
	}

	if asJSON {
		out := sessionsReport{Test: *test, Since: since, Sessions: []sessionRow{}, Warnings: warnings}
		var all []calibrate.Visit
		for _, s := range ss {
			t := s[0].Time
			out.Sessions = append(out.Sessions, newSessionRow(&t, calibrate.Compute(s), mapsStats(s)))
			all = append(all, s...)
		}
		if len(ss) > 0 {
			r := newSessionRow(nil, calibrate.Compute(all), mapsStats(all))
			out.Together = &r
		}
		var yours []calibrate.Visit
		for _, s := range calibrate.Sessions(you, *minB) {
			yours = append(yours, s...)
		}
		r := newSessionRow(nil, calibrate.Compute(yours), -1)
		out.You = &r
		out.PauseFromMin = calibrate.PauseFrom.Minutes()
		return printJSON(out)
	}
	fmt.Printf("%s seit %s: %d", source, since.Format("02.01.2006 15:04"), len(ss))
	fmt.Printf("\n\n%-13s%5s%7s%9s%8s%7s%13s%13s%8s%9s%6s\n", "Beginn", "Min.", "Seiten", "Abstand", "Pausen", "Lesen", "Tab gleiche", "Tab andere", "Suchen", "Treffer", "Maps")
	var all []calibrate.Visit
	for _, s := range ss {
		st := calibrate.Compute(s)
		sessionLine(s[0].Time.Format("02.01. 15:04"), st, mapsStats(s))
		all = append(all, s...)
	}
	if len(ss) > 1 {
		sessionLine("zusammen", calibrate.Compute(all), mapsStats(all))
	}
	var yours []calibrate.Visit
	for _, s := range calibrate.Sessions(you, *minB) {
		yours = append(yours, s...)
	}
	sessionLine("du", calibrate.Compute(yours), -1)

	fmt.Printf(`
Min., Seiten   Dauer und neue Seiten je Sitzung („zusammen“ und „du“: Median der Dauer, Mittel der Seiten)
Abstand        Median zwischen zwei neuen Seiten; Lesen: Median im Vordergrund (beides in s)
Pausen         Anteil der Abstände über %.0f min
Tab            Links in neuem Tab, auf dieselbe bzw. eine andere Website (dahinter: Zahl der Links)
Suchen         Anteil an den neuen Seiten; Treffer: Suchen mit geöffnetem Treffer
Maps           Kartenansichten; bei „du“ Anteil der Sitzungen mit Maps
`, calibrate.PauseFrom.Minutes())
	if len(ss) < 5 {
		fmt.Println("\nEinzelne Sitzungen schwanken stark – ein Vergleich lohnt sich ab etwa 5.")
	}
	return nil
}

// sessionsReport: sias sessions -json. Only numbers, like the text form.
type sessionsReport struct {
	Test         bool         `json:"test"`
	Since        time.Time    `json:"since"`
	Sessions     []sessionRow `json:"sessions"`
	Together     *sessionRow  `json:"together,omitempty"` // all noise sessions as one sample
	You          *sessionRow  `json:"you"`                // your sessions (your profile, -days)
	PauseFromMin float64      `json:"pause_from_min"`     // gaps above this count as pauses
	Warnings     []string     `json:"warnings,omitempty"`
}

// sessionRow: one line of sias sessions as numbers (shares 0–1, null where nothing to count).
type sessionRow struct {
	Start       *time.Time `json:"start,omitempty"`
	Sessions    int        `json:"sessions"`
	DurationMin float64    `json:"duration_min"`  // median
	Pages       float64    `json:"pages"`         // new pages per session (mean)
	GapSec      float64    `json:"gap_sec"`       // median between two new pages
	PauseShare  *float64   `json:"pause_share"`   // gaps above pause_from_min
	ReadSec     float64    `json:"read_sec"`      // median in the foreground
	NewTabSame  *float64   `json:"new_tab_same"`  // links opened in a new tab, same site
	LinksSame   int        `json:"links_same"`    //
	NewTabOther *float64   `json:"new_tab_other"` // … other site
	LinksOther  int        `json:"links_other"`   //
	SearchShare *float64   `json:"search_share"`  // searches among the new pages
	SearchHit   *float64   `json:"search_hit"`    // searches with an opened result
	MapsViews   *int       `json:"maps_views"`    // noise: map views
	MapsShare   *float64   `json:"maps_sessions"` // you: share of sessions with Maps
}

func newSessionRow(start *time.Time, st calibrate.Stats, maps int) sessionRow {
	share := func(x float64, n int) *float64 {
		if n == 0 {
			return nil
		}
		return &x
	}
	r := sessionRow{Start: start, Sessions: st.Sessions, DurationMin: st.SessionDurationMin.P50,
		GapSec: st.GapNewSec.P50, PauseShare: share(st.PausesShare, st.NewPages-1), ReadSec: st.ReadTimePage.P50,
		NewTabSame: share(st.NewTabSame, st.LinksSame), LinksSame: st.LinksSame,
		NewTabOther: share(st.NewTabOther, st.LinksOther), LinksOther: st.LinksOther,
		SearchShare: share(st.SearchShare, st.NewPages), SearchHit: share(st.SearchHit, st.SearchN)}
	if st.Sessions > 0 {
		r.Pages = float64(st.NewPages) / float64(st.Sessions)
	}
	if maps < 0 {
		r.MapsShare = share(st.MapSessions, st.Sessions)
	} else {
		r.MapsViews = &maps
	}
	return r
}

// mapsStats counts the map views.
func mapsStats(vs []calibrate.Visit) int {
	n := 0
	for _, v := range vs {
		if v.MapsShare {
			n++
		}
	}
	return n
}

// sessionLine: maps < 0 shows the share of sessions with Maps instead of the views.
func sessionLine(name string, st calibrate.Stats, maps int) {
	pct := func(x float64, n int) string {
		if n == 0 {
			return "–"
		}
		return fmt.Sprintf("%.0f %%", 100*x)
	}
	from := func(x float64, n int) string {
		if n == 0 {
			return "–"
		}
		return fmt.Sprintf("%.0f %% (%d)", 100*x, n)
	}
	sec := func(x float64) string {
		if x == 0 {
			return "–"
		}
		return fmt.Sprintf("%.1f", x)
	}
	m := fmt.Sprint(maps)
	if maps < 0 {
		m = pct(st.MapSessions, st.Sessions)
	}
	pages := 0.0
	if st.Sessions > 0 {
		pages = float64(st.NewPages) / float64(st.Sessions)
	}
	fmt.Printf("%-13s%5.0f%7.0f%9s%8s%7s%13s%13s%8s%9s%6s\n", name, st.SessionDurationMin.P50, pages,
		sec(st.GapNewSec.P50), pct(st.PausesShare, st.NewPages-1), sec(st.ReadTimePage.P50),
		from(st.NewTabSame, st.LinksSame), from(st.NewTabOther, st.LinksOther),
		pct(st.SearchShare, st.NewPages), pct(st.SearchHit, st.SearchN), m)
}

// lastChange: installation of the last behaviour change (extension build 39: short views
// in web apps, no entries in a new tab after a search, swallowed clicks not repeated). Older
// sessions show old behaviour; they can still be evaluated with -since.
const lastChange = "2026-12-14 18:23"

// realAndNoise: Brave folder, your profile and the noise profiles in it.
func realAndNoise() (dd, realProf string, noise []string, err error) {
	if dd, err = brave.UserDataDir(); err != nil {
		return
	}
	ps, err := persona.LoadDir(persona.DirFromEnv())
	if err != nil {
		return
	}
	profs, last, err := brave.Profiles(dd)
	if err != nil {
		return
	}
	names := map[string]bool{}
	for _, p := range ps {
		names[p.Persona.Profile] = true
	}
	noise = brave.NoiseDirs(dd, profs, names, bridge.ExtensionID())
	return dd, brave.UserDir(profs, last, noise, wishProfile()), noise, nil
}

func parseSince(s string) (time.Time, error) {
	for _, f := range []string{"2006-01-02 15:04", "2006-01-02"} {
		if t, err := time.ParseInLocation(f, s, time.Local); err == nil {
			return t, nil
		}
	}
	return time.Time{}, fmt.Errorf("-seit %q: Format JJJJ-MM-TT [HH:MM]", s)
}

// wishProfile: configured real profile (browser.real_profile), empty = automatic.
func wishProfile() string {
	cfg, _ := config.Load()
	return cfg.Browser.RealProfile
}
