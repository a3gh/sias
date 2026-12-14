package main

// Machine-readable output (-json) for the commands a graphical interface needs (OPEN-SOURCE.md
// chapter 4, roadmap 7a). Each command first collects its data into a struct; the text output
// for people is printed from the same struct and stays as it was. Keys are English and stable,
// mode values too ("parallel", "autonomous", "mixed"), times in RFC 3339.

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"sias/internal/brave"
	"sias/internal/budget"
	"sias/internal/config"
	"sias/internal/daemon"
	"sias/internal/discover"
	"sias/internal/guard"
	"sias/internal/persona"
	"sias/internal/safety"
	"sias/internal/service"
	"sias/internal/state"
	"sort"
	"time"
)

// jsonFlag removes -json/--json from args (at any position, also after a duration such as
// "sias pause 2h -json") and reports whether it was there.
func jsonFlag(args []string) (bool, []string) {
	on := false
	rest := make([]string, 0, len(args))
	for _, a := range args {
		if a == "-json" || a == "--json" {
			on = true
			continue
		}
		rest = append(rest, a)
	}
	return on, rest
}

func printJSON(v any) error {
	b, err := json.MarshalIndent(v, "", "  ")
	if err != nil {
		return err
	}
	fmt.Println(string(b))
	return nil
}

// englishMode: stored mode value → English name for programs.
func englishMode(m string) string {
	for en, de := range modeNames {
		if de == m {
			return en
		}
	}
	return m
}

// ---------- status ----------

type statusReport struct {
	State         string     `json:"state"` // on | paused | off
	Description   string     `json:"description"`
	Mode          string     `json:"mode"`           // permanent mode
	EffectiveMode string     `json:"effective_mode"` // the one that applies now
	TempMode      string     `json:"temp_mode,omitempty"`
	TempModeUntil *time.Time `json:"temp_mode_until,omitempty"`
	PausedUntil   *time.Time `json:"paused_until,omitempty"`
	Service       struct {
		Running   bool   `json:"running"`
		PID       int    `json:"pid,omitempty"`
		Phase     string `json:"phase,omitempty"`    // as the service writes it (German)
		Activity  string `json:"activity,omitempty"` // waiting | session | other
		Installed bool   `json:"installed"`
		Active    string `json:"active,omitempty"`
	} `json:"service"`
	ConfigError string `json:"config_error,omitempty"`
	Guard       struct {
		Blocked string  `json:"blocked,omitempty"` // reason, empty = free
		Factor  float64 `json:"factor"`
	} `json:"guard"`
	Budget *struct {
		DayMB         int64  `json:"day_mb"`
		MonthMB       int64  `json:"month_mb"`
		DayLimitMB    int64  `json:"day_limit_mb"`
		MonthLimitMB  int64  `json:"month_limit_mb"`
		Exceeded      string `json:"exceeded,omitempty"`
		CaptchasDay   int    `json:"captchas_day"`
		CaptchasMonth int    `json:"captchas_month"`
		AvoidedHosts  int    `json:"avoided_hosts"`
	} `json:"budget,omitempty"`
	Blocklists *struct {
		Present bool `json:"present"`
		AgeDays int  `json:"age_days"`
		Stale   bool `json:"stale"`
	} `json:"blocklists,omitempty"`
	Discovery struct {
		Enabled bool `json:"enabled"`
		UT1     bool `json:"ut1_lists"`
	} `json:"discovery"`
	BasePersona string          `json:"base_persona_generated,omitempty"` // date
	Settings    *settingsReport `json:"profile_settings,omitempty"`

	blocklistsKnown bool
}

// settingsReport: comparison of the noise profiles' settings with your profile.
type settingsReport struct {
	Synced      int          `json:"synced"` // profiles adjusted just now
	Differences []settingDif `json:"differences"`
	Error       string       `json:"error,omitempty"`
}

type settingDif struct {
	Profile string `json:"profile"`
	Text    string `json:"text"`
}

func collectStatus() (statusReport, error) {
	var r statusReport
	s, err := state.Load()
	if err != nil {
		return r, err
	}
	now := time.Now()
	r.Description = s.Describe(now)
	switch {
	case !s.Enabled:
		r.State = "off"
	case now.Before(s.PausedUntil):
		r.State = "paused"
	default:
		r.State = "on"
	}
	if now.Before(s.PausedUntil) {
		t := s.PausedUntil
		r.PausedUntil = &t
	}
	r.Mode, r.EffectiveMode = englishMode(s.Mode), englishMode(s.ModeAt(now))
	if s.TempMode != "" && now.Before(s.TempModeUntil) {
		t := s.TempModeUntil
		r.TempMode, r.TempModeUntil = englishMode(s.TempMode), &t
	}
	if ds, ok := daemon.ReadStatus(); ok {
		r.Service.Running, r.Service.PID, r.Service.Phase = true, ds.PID, ds.Phase
		switch ds.Phase {
		case "wartet":
			r.Service.Activity = "waiting"
		case "Sitzung":
			r.Service.Activity = "session"
		default:
			r.Service.Activity = "other"
		}
	}
	r.Service.Installed = r.Service.Running || service.Installed()
	if !r.Service.Running && r.Service.Installed {
		r.Service.Active = service.Active()
	}
	cfg, cerr := config.Load()
	if cerr != nil {
		r.ConfigError = cerr.Error()
	}
	g := &guard.Check{}
	lim := cfg.Limits()
	if cerr == nil {
		g.SetLimits(&lim)
	}
	r.Guard.Blocked, r.Guard.Factor = g.Blocked()
	if sd, err := state.Dir(); err == nil {
		if u, err := budget.Load(sd); err == nil {
			b := &struct {
				DayMB         int64  `json:"day_mb"`
				MonthMB       int64  `json:"month_mb"`
				DayLimitMB    int64  `json:"day_limit_mb"`
				MonthLimitMB  int64  `json:"month_limit_mb"`
				Exceeded      string `json:"exceeded,omitempty"`
				CaptchasDay   int    `json:"captchas_day"`
				CaptchasMonth int    `json:"captchas_month"`
				AvoidedHosts  int    `json:"avoided_hosts"`
			}{}
			b.DayMB, b.MonthMB = u.Today(now)
			b.DayLimitMB, b.MonthLimitMB = cfg.Budget.DayMB, cfg.Budget.MonthMB
			b.CaptchasDay, b.CaptchasMonth = u.Captchas(now)
			b.AvoidedHosts = len(daemon.AvoidNow(sd))
			b.Exceeded = u.Exceeded(now, cfg.Budget.DayMB, cfg.Budget.MonthMB)
			r.Budget = b
		}
		dir := filepath.Join(sd, "blocklists")
		age, ok := safety.Age(dir)
		r.blocklistsKnown = true
		r.Blocklists = &struct {
			Present bool `json:"present"`
			AgeDays int  `json:"age_days"`
			Stale   bool `json:"stale"`
		}{ok, int(age.Hours() / 24), ok && age > safety.UpdateAfter}
		r.Discovery.Enabled = s.Discovery
		_, r.Discovery.UT1 = safety.UT1Age(dir)
	}
	if g, err := persona.GeneratedFile(); err == nil {
		if fi, err := os.Stat(g); err == nil {
			r.BasePersona = fi.ModTime().Format("2006-01-02")
		}
	}
	r.Settings = collectSettings()
	return r, nil
}

// collectSettings adjusts the noise profiles' settings (as status always did) and compares.
func collectSettings() *settingsReport {
	dir, err := filepath.Abs(persona.DirFromEnv())
	if err != nil {
		return nil
	}
	sr := &settingsReport{Differences: []settingDif{}}
	if n, err := daemon.SyncProfileSettings(dir); err == nil {
		sr.Synced = n
	}
	diffs, err := daemon.ProfileDiffs(dir)
	if err != nil {
		sr.Error = err.Error()
		return sr
	}
	var dirs []string
	for d := range diffs {
		dirs = append(dirs, d)
	}
	sort.Strings(dirs)
	for _, d := range dirs {
		for _, t := range diffs[d] {
			sr.Differences = append(sr.Differences, settingDif{d, fmt.Sprint(t)})
		}
	}
	return sr
}

func printStatus(r statusReport) {
	fmt.Println("sias:", r.Description)
	switch {
	case r.Service.Running:
		fmt.Printf("Dienst: läuft (PID %d, %s)\n", r.Service.PID, r.Service.Phase)
	case r.Service.Installed:
		fmt.Println("Dienst: eingerichtet,", r.Service.Active)
	default:
		fmt.Println("Dienst: nicht eingerichtet (sias service install)")
	}
	if r.ConfigError != "" {
		fmt.Println("Konfiguration: fehlerhaft, der Dienst startet keine Sitzungen –", r.ConfigError)
	}
	switch {
	case r.Guard.Blocked != "":
		fmt.Println("Wächter: keine Sitzungen –", r.Guard.Blocked)
	case r.Guard.Factor < 1:
		fmt.Printf("Wächter: Akkubetrieb, Sitzungen ×%.1f\n", r.Guard.Factor)
	default:
		fmt.Println("Wächter: frei")
	}
	if b := r.Budget; b != nil {
		fmt.Printf("Datenvolumen (geschätzt): heute %d MB, Monat %d MB", b.DayMB, b.MonthMB)
		if b.CaptchasMonth > 0 {
			fmt.Printf(" · Captchas heute %d, Monat %d", b.CaptchasDay, b.CaptchasMonth)
		}
		if b.AvoidedHosts > 0 {
			fmt.Printf(" · %d Host(s) nach Captcha/Sperrseite vorerst gemieden", b.AvoidedHosts)
		}
		if b.Exceeded != "" {
			fmt.Print(" – ", b.Exceeded)
		}
		fmt.Println()
	}
	if r.blocklistsKnown {
		if bl := r.Blocklists; !bl.Present {
			fmt.Println("Sperrlisten: fehlen – sias blocklists update")
		} else if bl.Stale {
			fmt.Printf("Sperrlisten: %d Tage alt – sias blocklists update\n", bl.AgeDays)
		}
		switch {
		case !r.Discovery.Enabled:
			fmt.Println("Entdeckung neuer Domains: aus · Suchbegriffe lernen: an (F-P4)")
		case r.Discovery.UT1:
			fmt.Println("Entdeckung: an (sias discovery zeigt Einzelheiten)")
		default:
			fmt.Println("Entdeckung: an, aber UT1-Listen fehlen – nichts wird neu zugelassen (sias blocklists update)")
		}
	}
	if r.BasePersona != "" {
		fmt.Printf("Basis-Persona: erzeugt am %s\n", r.BasePersona)
	}
	printSettings(r.Settings, false)
}

func printSettings(sr *settingsReport, verbose bool) {
	if sr == nil {
		return
	}
	if sr.Synced > 0 {
		fmt.Printf("\nEinstellungen in %d Rausch-Profil(en) angeglichen (dein Profil, Sprachen der Persona).\n", sr.Synced)
	}
	if sr.Error != "" {
		fmt.Fprintln(os.Stderr, "Einstellungsvergleich:", sr.Error)
		return
	}
	if len(sr.Differences) == 0 {
		fmt.Println("\nEinstellungen: Rausch-Profile gleich wie dein Profil (Shields, Cookies, DNS), Sprachen wie ihre Persona.")
		return
	}
	fmt.Printf("\nEinstellungen: %d Abweichung(en).", len(sr.Differences))
	if !verbose {
		fmt.Println(" Details: sias profiles")
		return
	}
	fmt.Println(" Werden beim nächsten Beenden von Brave angeglichen (Erweiterungen bitte selbst installieren):")
	for _, d := range sr.Differences {
		fmt.Printf("  %s: %s\n", d.Profile, d.Text)
	}
}

// showStatus prints the status as text or JSON (also after pause, resume and mode).
func showStatus(asJSON bool) error {
	r, err := collectStatus()
	if err != nil {
		return err
	}
	if asJSON {
		return printJSON(r)
	}
	printStatus(r)
	return nil
}

// ---------- personas ----------

type personaEntry struct {
	ID         string             `json:"id"`
	Profile    string             `json:"profile"`
	Areas      int                `json:"areas"`
	StartPages int                `json:"start_pages"`
	Languages  map[string]float64 `json:"languages"`
	Adult      float64            `json:"adult"`
	Valid      bool               `json:"valid"`
	Errors     []string           `json:"errors"`
}

type personasReport struct {
	SetErrors []string       `json:"set_errors"`
	Personas  []personaEntry `json:"personas"`
	Problems  int            `json:"problems"`
}

func collectPersonas() (personasReport, []*persona.Persona, error) {
	r := personasReport{SetErrors: []string{}, Personas: []personaEntry{}}
	ps, err := persona.LoadDir(persona.DirFromEnv())
	if err != nil {
		return r, nil, err
	}
	for _, e := range persona.ValidateSet(ps) {
		r.SetErrors = append(r.SetErrors, fmt.Sprint(e))
		r.Problems++
	}
	for _, p := range ps {
		e := personaEntry{ID: p.Persona.ID, Profile: p.Persona.Profile, Areas: len(p.Areas),
			StartPages: p.PageCount(), Languages: p.Persona.Languages, Adult: p.Persona.Adult, Errors: []string{}}
		if e.Languages == nil {
			e.Languages = map[string]float64{}
		}
		for _, err := range p.Validate() {
			e.Errors = append(e.Errors, fmt.Sprint(err))
		}
		e.Valid = len(e.Errors) == 0
		r.Problems += len(e.Errors)
		r.Personas = append(r.Personas, e)
	}
	return r, ps, nil
}

// ---------- profiles ----------

type profilesReport struct {
	Brave struct {
		Version string `json:"version"`
		Binary  string `json:"binary"`
		DataDir string `json:"data_dir"`
	} `json:"brave"`
	StartProfileRestored bool `json:"start_profile_restored"`
	Profiles             []struct {
		Dir      string `json:"dir"`
		Name     string `json:"name"`
		Role     string `json:"role"` // real | persona | own
		Persona  string `json:"persona,omitempty"`
		LastUsed bool   `json:"last_used"`
	} `json:"profiles"`
	Planned []struct {
		Profile string `json:"profile"`
		Persona string `json:"persona"`
		Exists  bool   `json:"exists"`
	} `json:"planned"`
	Settings *settingsReport `json:"profile_settings,omitempty"`
}

func collectProfiles() (profilesReport, error) {
	var r profilesReport
	bin, err := brave.Binary()
	if err != nil {
		return r, err
	}
	ver, _ := brave.Version(bin)
	dd, err := brave.UserDataDir()
	if err != nil {
		return r, err
	}
	r.Brave.Version, r.Brave.Binary, r.Brave.DataDir = ver, bin, dd
	if dir, err := filepath.Abs(persona.DirFromEnv()); err == nil {
		r.StartProfileRestored, _ = daemon.RestoreStartProfile(dir)
	}
	profs, last, err := brave.Profiles(dd)
	if err != nil {
		return r, err
	}
	byName := map[string]string{}
	ps, perr := persona.LoadDir(persona.DirFromEnv())
	if perr == nil {
		for _, p := range ps {
			byName[p.Persona.Profile] = p.Persona.ID
		}
	}
	realProf := daemon.RealProfileDir()
	existing := map[string]bool{}
	for _, p := range profs {
		e := struct {
			Dir      string `json:"dir"`
			Name     string `json:"name"`
			Role     string `json:"role"`
			Persona  string `json:"persona,omitempty"`
			LastUsed bool   `json:"last_used"`
		}{Dir: p.Dir, Name: p.Name, Role: "own", LastUsed: p.Dir == last}
		if p.Dir == realProf {
			e.Role = "real"
		}
		if id, ok := byName[p.Name]; ok {
			e.Role, e.Persona = "persona", id
		}
		r.Profiles = append(r.Profiles, e)
		existing[p.Name] = true
	}
	if perr == nil {
		for _, p := range ps {
			r.Planned = append(r.Planned, struct {
				Profile string `json:"profile"`
				Persona string `json:"persona"`
				Exists  bool   `json:"exists"`
			}{p.Persona.Profile, p.Persona.ID, existing[p.Persona.Profile]})
		}
	}
	r.Settings = collectSettings()
	return r, nil
}

func printProfiles(r profilesReport) {
	fmt.Printf("Brave: %s (%s)\nDaten: %s\n\n", r.Brave.Version, r.Brave.Binary, r.Brave.DataDir)
	if r.StartProfileRestored {
		fmt.Println("Startprofil auf dein Profil zurückgesetzt (Brave lief nicht).")
	}
	fmt.Println("Vorhandene Brave-Profile:")
	for _, p := range r.Profiles {
		who := "eigenes Profil"
		switch p.Role {
		case "real":
			who = "dein echtes Profil (Kalibrierung)"
		case "persona":
			who = "Persona " + p.Persona
		}
		mark := ""
		if p.LastUsed {
			mark = "  (zuletzt genutzt)"
		}
		fmt.Printf("  %-12s %-16q %s%s\n", p.Dir, p.Name, who, mark)
	}
	fmt.Println("\nGeplante Rausch-Profile (noch nicht angelegt, falls oben nicht aufgeführt):")
	for _, p := range r.Planned {
		st := "fehlt"
		if p.Exists {
			st = "vorhanden"
		}
		fmt.Printf("  %-12q → %-8s %s\n", p.Profile, p.Persona, st)
	}
	printSettings(r.Settings, true)
}

// ---------- persona choice ----------

type personaChoice struct {
	Mode     string             `json:"mode"`              // mix | single | default
	Active   string             `json:"active,omitempty"`  // with single
	Weights  map[string]float64 `json:"weights,omitempty"` // with mix
	Default  string             `json:"default,omitempty"` // with default: the service's persona
	Personas []choiceEntry      `json:"personas"`
}

type choiceEntry struct {
	ID      string  `json:"id"`
	Profile string  `json:"profile"`
	Share   float64 `json:"share"`  // 0–1 of the mix; 1 for the single active persona
	Active  bool    `json:"active"` // chosen (single), in the mix, or the service's default
	Ready   bool    `json:"ready"`
	Problem string  `json:"problem,omitempty"`
}

func collectPersonaChoice(st state.State) (personaChoice, error) {
	r := personaChoice{Personas: []choiceEntry{}}
	ps, err := persona.LoadDir(persona.DirFromEnv())
	if err != nil {
		return r, err
	}
	var total float64
	for _, w := range st.Weights {
		total += w
	}
	switch {
	case len(st.Weights) > 0:
		r.Mode, r.Weights = "mix", st.Weights
	case st.Persona != "":
		r.Mode, r.Active = "single", st.Persona
	default:
		r.Mode, r.Default = "default", "jonas"
	}
	for _, p := range ps {
		id := p.Persona.ID
		e := choiceEntry{ID: id, Profile: p.Persona.Profile, Ready: true}
		if w := st.Weights[id]; w > 0 {
			e.Share, e.Active = w/total, true
		} else if r.Mode == "single" && id == st.Persona || r.Mode == "default" && id == r.Default {
			e.Share, e.Active = 1, true
		}
		if _, err := daemon.Eligible(p); err != nil {
			e.Ready, e.Problem = false, err.Error()
		}
		r.Personas = append(r.Personas, e)
	}
	return r, nil
}

func printPersonaChoice(r personaChoice) {
	switch r.Mode {
	case "mix":
		fmt.Println("Mischung (Wahl pro Sitzung):")
	case "single":
		fmt.Println("Aktive Persona:", r.Active)
	default:
		fmt.Println("Aktive Persona: Vorgabe des Dienstes (sias service install -persona …, Standard jonas)")
	}
	fmt.Println()
	for _, e := range r.Personas {
		share := ""
		switch {
		case r.Mode == "mix" && e.Active:
			share = fmt.Sprintf("%3.0f %%", 100*e.Share)
		case r.Mode == "single" && e.Active:
			share = "aktiv"
		}
		status := "bereit"
		if !e.Ready {
			status = e.Problem
		}
		fmt.Printf("  %-8s %-12q %-6s %s\n", e.ID, e.Profile, share, status)
	}
	fmt.Println("\nMischung setzen: sias persona mix jonas=3 frank=1 · eine Persona: sias persona use <id>")
}

// ---------- discovery ----------

type discoveryReport struct {
	Enabled  bool             `json:"enabled"`
	UT1      bool             `json:"ut1_lists"`
	Personas []discoveryEntry `json:"personas,omitempty"`
}

type discoveryEntry struct {
	ID         string `json:"id"`
	Eligible   bool   `json:"eligible"`
	Reason     string `json:"reason,omitempty"` // why it does not discover
	Admitted   int    `json:"admitted"`
	Candidates int    `json:"candidates"`
	Blocked    int    `json:"blocked"`
	Terms      int    `json:"terms"`
	Check      *struct {
		Checked  int `json:"checked"`
		Admitted int `json:"admitted"`
		Blocked  int `json:"blocked"`
		Faded    int `json:"faded"`
	} `json:"check,omitempty"`
}

// discoveryJSON: sias discovery [on|off|check|show <persona>] -json. Same effects as the text
// form; show gives the persona's discovery store as it is saved.
func discoveryJSON(sub string, args []string) error {
	st, err := state.Load()
	if err != nil {
		return err
	}
	sd, err := state.Dir()
	if err != nil {
		return err
	}
	bl := filepath.Join(sd, "blocklists")
	r := discoveryReport{}
	switch sub {
	case "on", "off":
		st.Discovery = sub == "on"
		if err := state.Save(st); err != nil {
			return err
		}
		r.Enabled = st.Discovery
		_, r.UT1 = safety.UT1Age(bl)
		return printJSON(r)
	case "show":
		if len(args) < 2 {
			return fmt.Errorf("Aufruf: sias discovery show <persona> -json")
		}
		ds, err := discover.Load(args[1])
		if err != nil {
			return err
		}
		return printJSON(ds)
	case "", "check":
	default:
		return fmt.Errorf("Aufruf: sias discovery [on|off|check|show <persona>] [-json]")
	}
	r.Enabled = st.Discovery
	_, r.UT1 = safety.UT1Age(bl)
	ps, err := persona.LoadDir(persona.DirFromEnv())
	if err != nil {
		return err
	}
	for _, p := range ps {
		e := discoveryEntry{ID: p.Persona.ID}
		ok, why := discover.Eligible(p)
		e.Eligible, e.Reason = ok, why
		if ok {
			ds, err := discover.Load(p.Persona.ID)
			if err != nil {
				return err
			}
			if sub == "check" {
				o, err := ds.Check(bl, time.Now())
				if err != nil {
					return err
				}
				if err := ds.Save(); err != nil {
					return err
				}
				e.Check = &struct {
					Checked  int `json:"checked"`
					Admitted int `json:"admitted"`
					Blocked  int `json:"blocked"`
					Faded    int `json:"faded"`
				}{o.Checked, len(o.Admitted), len(o.Blocked), o.Faded}
			}
			e.Admitted, e.Candidates, e.Blocked, e.Terms = len(ds.Admitted), len(ds.Candidates), len(ds.Blocked), ds.TermCount()
		}
		r.Personas = append(r.Personas, e)
	}
	return printJSON(r)
}

// ---------- kill ----------

type killReport struct {
	State                string `json:"state"` // always off
	Killed               int    `json:"killed"`
	StartProfileRestored bool   `json:"start_profile_restored"`
	VirtRemoved          bool   `json:"virt_removed"`
	Warning              string `json:"warning,omitempty"`
}
