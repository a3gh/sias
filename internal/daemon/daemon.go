// Package daemon is sias's continuous operation (sias run, as systemd user service): it wakes
// up according to the time model (internal/schedule), decides depending on mode and user
// activity whether a session starts, and runs it (internal/drive).
//
// Logging (spec §6): by default the daemon only writes start, end and errors – without URLs,
// titles, search terms and without session times. -v adds session start/end (without URLs),
// -debug additionally all details. Both end up in the journal and reveal when noise ran – only
// turn them on for debugging.
package daemon

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"math/rand/v2"
	"os"
	"path/filepath"
	"sias/internal/compat"
	"sias/internal/config"
	"sync/atomic"
	"time"

	"sias/internal/activity"
	"sias/internal/avoid"
	"sias/internal/basis"
	"sias/internal/brave"
	"sias/internal/bridge"
	"sias/internal/budget"
	"sias/internal/calibrate"
	"sias/internal/defaults"
	"sias/internal/discover"
	"sias/internal/drive"
	"sias/internal/guard"
	"sias/internal/metrics"
	"sias/internal/netwatch"
	"sias/internal/persona"
	"sias/internal/safety"
	"sias/internal/schedule"
	"sias/internal/state"
	"sias/internal/uptime"
	"sias/internal/wm"
)

type Config struct {
	PersonaDir string
	PersonaID  string
	I3Config   string
	Verbose    bool
	Debug      bool
	Now        bool // first session at once (test), then by schedule
	Log        func(format string, a ...any)
}

// Status lives in RAM ($XDG_RUNTIME_DIR/sias/daemon.json) for sias status.
type Status struct {
	PID   int       `json:"pid"`
	Since time.Time `json:"since"`
	Phase string    `json:"phase"` // wartet | Sitzung (sias status -json maps them to waiting | session)
}

// StatusFile returns the path of the status file.
func StatusFile() (string, error) {
	d, err := state.RuntimeDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(d, "daemon.json"), nil
}

// currentPhase: last written phase, for the samples (acceptance 10.5).
var currentPhase atomic.Value

func writeStatus(phase string, since time.Time) {
	currentPhase.Store(phase)
	p, err := StatusFile()
	if err != nil {
		return
	}
	b, _ := json.Marshal(Status{PID: os.Getpid(), Since: since, Phase: phase})
	_ = os.WriteFile(p, b, 0o600)
}

// ReadStatus reads the status file; ok=false if no daemon process for it is running.
func ReadStatus() (Status, bool) {
	p, err := StatusFile()
	if err != nil {
		return Status{}, false
	}
	b, err := os.ReadFile(p)
	if err != nil {
		return Status{}, false
	}
	var s Status
	if json.Unmarshal(b, &s) != nil || s.PID == 0 {
		return Status{}, false
	}
	if _, err := os.Stat(fmt.Sprintf("/proc/%d", s.PID)); err != nil {
		return Status{}, false
	}
	return s, true
}

// RecalibrateAfter: age of the calibration from which the daemon recalibrates.
const RecalibrateAfter = defaults.RecalibrateAfter

// RealProfileDir: folder of your real Brave profile (browser.real_profile, set with
// sias profiles real; otherwise "Default").
func RealProfileDir() string { return brave.RealProfile(realWanted()) }

// realWanted: configured real profile, empty = automatic. A broken configuration counts as
// automatic here; the service loop refuses sessions while the file is broken.
func realWanted() string {
	cfg, _ := config.Load()
	return cfg.Browser.RealProfile
}

// Recalibrate re-evaluates your profile's history (90 days) and stores the distributions.
func Recalibrate() (calibrate.Stats, error) {
	dd, err := brave.UserDataDir()
	if err != nil {
		return calibrate.Stats{}, err
	}
	since := time.Now().AddDate(0, 0, -90)
	vs, err := calibrate.ReadHistory(filepath.Join(dd, RealProfileDir()), since)
	if err != nil {
		return calibrate.Stats{}, err
	}
	st := calibrate.Compute(vs)
	WithUptime(&st, since)
	return st, SaveCalibration(st)
}

// WithUptime records when the computer ran since since (boot list). If the list does not
// reach back that far, the uptime stays empty and sias plans by the weekly profile.
func WithUptime(st *calibrate.Stats, since time.Time) {
	bs, err := uptime.Boots()
	if err != nil || len(bs) == 0 || bs[0].From.After(since) {
		return
	}
	st.Uptime = uptime.Slots(bs, since, time.Now())
}

// RegenerateBase regenerates the base persona (F-P5) from the topics of your profile over the
// last days days and writes it to persona.GeneratedFile. Only shares remain from the history;
// they are returned for display.
func RegenerateBase(days int) (*persona.Persona, basis.Interests, string, error) {
	var in basis.Interests
	k, err := basis.LoadCatalog()
	if err != nil {
		return nil, in, "", err
	}
	dd, err := brave.UserDataDir()
	if err != nil {
		return nil, in, "", err
	}
	realProf := RealProfileDir()
	in, err = basis.Read(k, filepath.Join(dd, realProf), time.Now().AddDate(0, 0, -days))
	if err != nil {
		return nil, in, "", err
	}
	langs, _ := brave.Languages(dd, realProf)
	p, err := basis.Build(k, in, langs)
	if err != nil {
		return nil, in, "", err
	}
	path, err := persona.GeneratedFile()
	if err != nil {
		return nil, in, "", err
	}
	return p, in, path, basis.Write(p, path, in)
}

// PrepareDiscovery loads the persona's discovery memory and checks ripe candidates offline
// (F-D7) if discovery is switched on and the persona may use it; otherwise nil.
// Logs only numbers, never hosts.
func PrepareDiscovery(st state.State, p *persona.Persona, blocklistDir string, logf, vlog func(string, ...any)) *discover.Store {
	if !st.Discovery {
		return nil
	}
	if ok, _ := discover.Eligible(p); !ok {
		return nil
	}
	ds, err := discover.Load(p.Persona.ID)
	if err != nil {
		logf("Entdeckung: %v", err)
		return nil
	}
	if e, err := ds.Check(blocklistDir, time.Now()); err != nil {
		// Without lists nothing new is admitted; already checked domains stay usable.
		logf("Entdeckung: Prüfung entfällt: %v", err)
	} else if e.Checked > 0 || e.Faded > 0 {
		vlog("Entdeckung: %d geprüft, %d zugelassen, %d gesperrt, %d verblasst", e.Checked, len(e.Admitted), len(e.Blocked), e.Faded)
	}
	if err := ds.Save(); err != nil {
		logf("Entdeckung speichern: %v", err)
	}
	return ds
}

// PrepareQueries loads the memory of learned search terms (F-D2, F-P4) when discovery is off.
// It applies to the same personas as discovery (discover.Eligible); new domains are never
// added that way. nil if not allowed or not readable.
func PrepareQueries(p *persona.Persona, logf func(string, ...any)) *discover.Store {
	if ok, _ := discover.Eligible(p); !ok {
		return nil
	}
	ds, err := discover.Load(p.Persona.ID)
	if err != nil {
		logf("Suchbegriffe: %v", err)
		return nil
	}
	ds.FadeQueries(time.Now())
	return ds
}

// AvoidNow: hosts still avoided after a captcha or block page (empty on errors).
func AvoidNow(dir string) map[string]time.Time {
	m, _ := avoid.Load(dir, time.Now())
	return m
}

// CaptchaPause: how long sias rests after a search engine demanded a captcha.
const CaptchaPause = defaults.CaptchaPause

// pauseFor pauses sias for d (extends a shorter pause, never shortens a longer one).
func pauseFor(d time.Duration) error {
	st, err := state.Load()
	if err != nil {
		return err
	}
	if until := time.Now().Add(d); until.After(st.PausedUntil) {
		st.PausedUntil = until
		return state.Save(st)
	}
	return nil
}

// baseEnabled: the base persona is only regenerated if you created it with 'sias basis'.
func baseEnabled() bool {
	path, err := persona.GeneratedFile()
	if err != nil {
		return false
	}
	_, err = os.Stat(path)
	return err == nil
}

// SaveCalibration stores the distributions (statistics only, no URLs).
func SaveCalibration(st calibrate.Stats) error {
	d, err := state.Dir()
	if err != nil {
		return err
	}
	b, err := json.MarshalIndent(st, "", "  ")
	if err != nil {
		return err
	}
	return os.WriteFile(filepath.Join(d, "calibration.json"), b, 0o600)
}

// LoadCalibration reads the stored distributions.
func LoadCalibration() (calibrate.Stats, error) {
	var st calibrate.Stats
	d, err := state.Dir()
	if err != nil {
		return st, err
	}
	b, err := os.ReadFile(filepath.Join(d, "calibration.json"))
	if err != nil {
		return st, fmt.Errorf("keine Kalibrierung — erst 'sias calibrate': %w", err)
	}
	return st, compat.UnmarshalJSON(b, &st)
}

// Run runs until ctx ends or sias is switched off (then returns nil, exit code 0).
func Run(ctx context.Context, c Config) error {
	logf := c.Log
	vlog := func(string, ...any) {}
	if c.Verbose || c.Debug {
		vlog = logf
	}
	var trace func(string, ...any)
	if c.Debug {
		trace = logf
	}

	st, err := state.Load()
	if err != nil {
		return err
	}
	if !st.Enabled {
		logf("ausgeschaltet – beendet")
		return nil
	}
	cal, err := LoadCalibration()
	if err != nil {
		return err
	}
	model, err := schedule.FromStats(cal)
	if err != nil {
		return err
	}
	mix := drive.MixFromStats(cal)
	p, err := loadPersona(c.PersonaDir, c.PersonaID)
	if err != nil {
		return err
	}
	if errs := p.Validate(); len(errs) > 0 {
		return fmt.Errorf("Persona %s ungültig: %v", p.Persona.ID, errs[0])
	}
	bin, err := brave.Binary()
	if err != nil {
		return err
	}
	sd, err := state.Dir()
	if err != nil {
		return err
	}
	mon, err := activity.Open()
	if err != nil {
		// Without an X connection the user is never "active": parallel pauses, gemischt runs like autonom.
		logf("Aktivitätserkennung nicht verfügbar: %v", err)
	}
	defer mon.Close()

	// Virtual monitor only while the daemon runs.
	if made, err := wm.SetupVirt(); err != nil {
		logf("Virtueller Monitor: %v", err)
	} else if made {
		defer func() {
			if _, err := wm.TeardownVirt(); err != nil {
				logf("Virtueller Monitor entfernen: %v", err)
			}
		}()
	}
	// Keep your mouse and your windows off it (15.12.2026: windows opened on the invisible
	// workspace while the pointer was beyond the right screen edge).
	if wm.VirtReady() {
		b, err := wm.BlockVirt()
		if err != nil {
			logf("Mausgrenze zum virtuellen Monitor: %v", err)
		}
		defer b.Close()
		go wm.WatchVirt(ctx, b, 2*time.Second, logf)
	}

	go watchBrave(ctx, c.PersonaDir, vlog, logf)
	// Samples for acceptance 10.5 (data volume, memory) – local only, no network traffic.
	go metrics.Collect(ctx, sd, func() bool { v, _ := currentPhase.Load().(string); return v == "Sitzung" })

	rng := rand.New(rand.NewPCG(rand.Uint64(), rand.Uint64()))
	logf("gestartet (Modus %s)", st.ModeAt(time.Now()))
	defer logf("beendet")
	defer func() {
		if f, err := StatusFile(); err == nil {
			_ = os.Remove(f)
		}
	}()

	g := &guard.Check{}
	day, today, fails := "", 0, 0
	var listsTried time.Time
	warned := map[string]bool{} // unsuitable personas of the mix, report only once
	now := time.Now()
	for {
		// Recalibration (F-K3): weekly, sliding 90-day window.
		if time.Since(cal.CreatedAt) > RecalibrateAfter {
			if nc, err := Recalibrate(); err != nil {
				logf("Neukalibrierung fehlgeschlagen: %v", err)
				cal.CreatedAt = time.Now() // do not retry in every round
			} else if nm, err := schedule.FromStats(nc); err == nil {
				cal, model, mix = nc, nm, drive.MixFromStats(nc)
				vlog("Neu kalibriert")
			}
			if baseEnabled() {
				if _, _, _, err := RegenerateBase(90); err != nil {
					logf("Basis-Persona nicht neu erzeugt: %v", err)
				}
			}
		}
		writeStatus("wartet", now)
		wake := model.NextWake(rng, time.Now(), model.Boost)
		forced := c.Now
		if forced {
			c.Now = false
			wake = time.Now()
		}
		if err := waitUntil(ctx, wake); err != nil {
			if errors.Is(err, errOff) {
				logf("ausgeschaltet")
				return nil
			}
			return nil // ctx ended (SIGTERM)
		}
		now = time.Now()
		st, err := state.Load()
		if err != nil {
			logf("Zustand nicht lesbar: %v", err)
			continue
		}
		if !st.Active(now) {
			continue // pause
		}
		// Configuration per round: sias config set … takes effect without a restart. A broken
		// file stops the sessions instead of silently using other values.
		cfg, err := config.Load()
		if err != nil {
			logf("Sitzung entfällt, Konfiguration fehlerhaft: %v", err)
			continue
		}
		lim := cfg.Limits()
		g.SetLimits(&lim)
		if d := now.Format("2006-01-02"); d != day {
			day, today = d, 0
		}
		if today >= model.MaxPerDay {
			continue
		}
		active := mon.UserActive()
		why, gfac := g.Blocked()
		if why != "" || (!forced && !model.Accept(rng, now, model.ModeFactor(st.ModeAt(now), active)*gfac, model.Boost)) {
			if why != "" {
				vlog("Sitzung entfällt: %s", why)
			}
			continue
		}
		// Mix of several personas (sias persona mix …): choice per session (F-P2).
		if len(st.Weights) > 0 {
			np, _, err := PickPersona(rng, c.PersonaDir, st.Weights, func(id string, err error) {
				if !warned[id] {
					warned[id] = true
					logf("Persona %s nicht in der Mischung: %v", id, err)
				}
			})
			if err != nil {
				logf("Sitzung entfällt: %v", err)
				continue
			}
			p = np
		} else if id := st.Persona; id != "" && id != p.Persona.ID { // sias persona use …
			if np, err := loadPersona(c.PersonaDir, id); err != nil {
				logf("Persona %q: %v", id, err)
			} else if errs := np.Validate(); len(errs) > 0 {
				logf("Persona %q ungültig: %v", id, errs[0])
			} else {
				p = np
			}
		}
		// Preconditions: Brave runs (never start it ourselves), virtual monitor present (otherwise
		// Chromium would throttle the hidden window, result P0).
		if !drive.BraveRunning() {
			vlog("Sitzung entfällt: Brave läuft nicht")
			continue
		}
		dir, err := profileDir(p)
		if err != nil {
			logf("Sitzung entfällt: %v", err)
			continue
		}
		// Bandwidth (7.1): budget, and if you are downloading a lot yourself, the session is skipped.
		if u, err := budget.Load(sd); err == nil {
			if why := u.Exceeded(now, cfg.Budget.DayMB, cfg.Budget.MonthMB); why != "" {
				vlog("Sitzung entfällt: %s", why)
				continue
			}
		}
		iface, gw, nerr := netwatch.DefaultRoute()
		if nerr == nil {
			if r, err := netwatch.RxRate(ctx, iface, 10*time.Second); err == nil && r > netwatch.BusyRate {
				vlog("Sitzung entfällt: Netz ausgelastet (%.1f MB/s)", r/(1<<20))
				continue
			}
		}
		// Block lists (F-D7): reload weekly, only here – not during pauses, video calls or while you
		// download a lot yourself; after a failure only again after 12 h.
		if bl := filepath.Join(sd, "blocklists"); time.Since(listsTried) > 12*time.Hour {
			if age, ok := safety.Age(bl); !ok || age > safety.UpdateAfter {
				listsTried = time.Now()
				if err := safety.Update(ctx, bl); err != nil {
					logf("Sperrlisten nicht aktualisiert: %v", err)
				} else {
					vlog("Sperrlisten aktualisiert")
				}
			}
			if age, ok := safety.UT1Age(bl); st.Discovery && (!ok || age > safety.UpdateAfter) {
				listsTried = time.Now()
				if err := safety.UpdateUT1(ctx, bl); err != nil {
					logf("UT1-Listen nicht aktualisiert: %v", err)
				}
			}
		}
		disc := PrepareDiscovery(st, p, filepath.Join(sd, "blocklists"), logf, vlog)
		var queries *discover.Store
		if disc == nil {
			queries = PrepareQueries(p, logf)
		}
		dur := model.Duration(rng)
		vlog("Sitzung beginnt (Persona %s, geplant %s)", p.Persona.ID, dur.Round(time.Minute))
		writeStatus("Sitzung", now)
		parallel := st.ModeAt(now) == schedule.Parallel
		sctx, cancelWatch := context.WithCancel(ctx)
		var nw *netwatch.Watch
		if nerr == nil {
			nw = netwatch.StartWatch(sctx, gw, rand.New(rand.NewPCG(rand.Uint64(), rand.Uint64()))) // own randomness: runs concurrently
		}
		stop := func() error {
			if err := nw.Err(); err != nil {
				return fmt.Errorf("%w: %v", errGuard, err)
			}
			if parallel && !mon.StillThere() {
				return errUserGone
			}
			if why, _ := g.Blocked(); why != "" {
				return fmt.Errorf("%w: %s", errGuard, why)
			}
			return nil
		}
		err = drive.Run(ctx, p, drive.Options{
			BraveBin: bin, ProfileDir: dir, Duration: dur, DwellScale: 1, I3Config: c.I3Config,
			Virt: true, BlocklistDir: filepath.Join(sd, "blocklists"), Mix: mix, Stop: stop, Rand: rng,
			Log: vlog, Trace: trace, OnPage: func() {
				// count each page at once: survives a hard kill too
				if err := budget.AddPages(sd, 1, time.Now()); err != nil {
					logf("Budget speichern: %v", err)
				}
			},
			Avoid:   AvoidNow(sd),
			OnAvoid: func(h string) { _ = avoid.Add(sd, h, time.Now()) },
			OnCaptcha: func() {
				if err := budget.AddCaptcha(sd, time.Now()); err != nil {
					logf("Captcha zählen: %v", err)
				}
			},
			OnVideo: func(n int64) {
				if err := budget.AddBytes(sd, n, time.Now()); err != nil {
					logf("Budget speichern: %v", err)
				}
			},
			OnTiming: func(z drive.Timing) {
				if err := metrics.PageTime(sd, time.Now(), z); err != nil {
					logf("Seitenzeit speichern: %v", err)
				}
			},
			LowVideo:  func() bool { return lowVideo(sd, st) },
			Discovery: disc,
			Queries:   queries,
		})
		cancelWatch()
		// The session is over, whatever follows (error pause, captcha pause): otherwise the phase
		// stayed "Sitzung" through a 50-minute error pause and the samples counted it as a session.
		writeStatus("wartet", time.Now())
		if disc != nil {
			if err := disc.Save(); err != nil {
				logf("Entdeckung speichern: %v", err)
			}
		}
		if queries != nil {
			if err := queries.Save(); err != nil {
				logf("Suchbegriffe speichern: %v", err)
			}
		}
		switch {
		case err == nil, errors.Is(err, errUserGone), errors.Is(err, errGuard):
			if err != nil {
				vlog("Sitzung vorzeitig beendet: %v", err)
			}
			today++
			fails = 0
		case errors.Is(err, drive.ErrStopped):
			if s, _ := state.Load(); !s.Enabled {
				logf("ausgeschaltet")
				return nil
			}
		case ctx.Err() != nil:
			return nil
		case errors.Is(err, drive.ErrNoBrave), errors.Is(err, drive.ErrNoVirt):
			vlog("Sitzung entfällt: %v", err)
		case errors.Is(err, drive.ErrCaptcha):
			// Bot suspicion against your IP (7.4): rest longer, visible in 'sias status'.
			if err := pauseFor(CaptchaPause); err != nil {
				logf("Pause nach Captcha nicht gespeichert: %v", err)
			}
			logf("Captcha einer Suchmaschine – Pause %s", CaptchaPause)
		default:
			fails++
			logf("Sitzung fehlgeschlagen: %v", err)
			if fails >= defaults.FailStreak {
				// Errors lead to a pause, never to endless loops (7.4).
				back := time.Duration(defaults.ErrorPauseMin+rng.IntN(defaults.ErrorPauseSpan)) * time.Minute
				logf("%d Fehlschläge in Folge — Pause %s", fails, back.Round(time.Minute))
				if err := waitUntil(ctx, time.Now().Add(back)); err != nil {
					return nil
				}
			}
		}
	}
}

var (
	errOff      = errors.New("ausgeschaltet")
	errUserGone = errors.New("Nutzer gesperrt oder länger ohne Eingabe (Modus parallel)")
	errGuard    = errors.New("Ressourcen-Wächter")
)

// waitUntil sleeps until t and checks the kill switch regularly meanwhile.
func waitUntil(ctx context.Context, t time.Time) error {
	for {
		d := time.Until(t)
		if d <= 0 {
			return nil
		}
		timer := time.NewTimer(min(d, 3*time.Second))
		select {
		case <-ctx.Done():
			timer.Stop()
			return ctx.Err()
		case <-timer.C:
		}
		if s, err := state.Load(); err == nil && !s.Enabled {
			return errOff
		}
	}
}

// noiseProfiles returns the Brave data directory, your profile and the noise profiles.
func noiseProfiles(personaDir string) (dd, user string, noise []string, err error) {
	dd, user, noise, _, err = noiseProfilesLangs(personaDir)
	return
}

// noiseProfilesLangs like noiseProfiles, plus the languages per noise profile (folder →
// languages of the persona in Brave format).
func noiseProfilesLangs(personaDir string) (dd, user string, noise []string, langs map[string]string, err error) {
	dd, err = brave.UserDataDir()
	if err != nil {
		return
	}
	profs, lastUsed, err := brave.Profiles(dd)
	if err != nil {
		return
	}
	ps, err := persona.LoadDir(personaDir)
	if err != nil {
		return
	}
	names := map[string]*persona.Persona{}
	for _, p := range ps {
		names[p.Persona.Profile] = p
	}
	langs = map[string]string{}
	for _, pr := range profs {
		// The name alone is not enough (brave.NoiseDirs): without the extension it is your profile.
		if p := names[pr.Name]; p != nil && brave.ExtensionInstalled(dd, pr.Dir, bridge.ExtensionID()) {
			noise = append(noise, pr.Dir)
			langs[pr.Dir] = p.BraveLanguages()
		}
	}
	user = brave.UserDir(profs, lastUsed, noise, realWanted())
	return
}

// RestoreStartProfile resets the start profile to your profile while Brave is not running and
// removes noise profiles from the restore list (spec 3.3).
func RestoreStartProfile(personaDir string) (bool, error) {
	dd, _, noise, err := noiseProfiles(personaDir)
	if err != nil {
		return false, err
	}
	return brave.RestoreUserProfile(dd, noise)
}

// SyncProfileSettings copies your privacy settings into the noise profiles while Brave is not
// running (F-B5). Returns the number of changed profiles.
// It also sets the languages of each noise profile to those of its persona (F-P7).
func SyncProfileSettings(personaDir string) (int, error) {
	dd, user, noise, langs, err := noiseProfilesLangs(personaDir)
	if err != nil {
		return 0, err
	}
	if user == "" {
		return 0, errors.New("kein Nutzerprofil gefunden")
	}
	n, err := brave.SyncSettings(dd, user, noise)
	if err != nil {
		return n, err
	}
	m, err := brave.SetLanguages(dd, langs)
	return max(n, m), err
}

// ProfileDiffs compares your settings with each noise profile (read-only).
func ProfileDiffs(personaDir string) (map[string][]brave.Diff, error) {
	dd, user, noise, langs, err := noiseProfilesLangs(personaDir)
	if err != nil {
		return nil, err
	}
	if user == "" {
		return nil, errors.New("kein Nutzerprofil gefunden")
	}
	out := map[string][]brave.Diff{}
	for _, n := range noise {
		d, err := brave.CompareSettings(dd, user, n)
		if err != nil {
			return nil, err
		}
		ld, err := brave.CompareLanguages(dd, n, langs[n])
		if err != nil {
			return nil, err
		}
		out[n] = append(d, ld...)
	}
	return out, nil
}

// watchBrave corrects the start profile as soon as Brave exited (and at daemon start if Brave
// is not running).
func watchBrave(ctx context.Context, personaDir string, vlog, logf func(string, ...any)) {
	dd, err := brave.UserDataDir()
	if err != nil {
		return
	}
	fix := func() {
		if changed, err := RestoreStartProfile(personaDir); err != nil {
			logf("Startprofil zurücksetzen: %v", err)
		} else if changed {
			vlog("Startprofil zurückgesetzt")
		}
		if n, err := SyncProfileSettings(personaDir); err != nil {
			logf("Einstellungen abgleichen: %v", err)
		} else if n > 0 {
			vlog("Einstellungen in %d Rausch-Profil(en) angeglichen", n)
		}
	}
	was := brave.RunningFor(dd)
	if !was {
		fix()
	}
	t := time.NewTicker(2 * time.Second)
	defer t.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-t.C:
		}
		now := brave.RunningFor(dd)
		if was && !now {
			time.Sleep(1500 * time.Millisecond) // Brave writes Local State when it exits
			if !brave.RunningFor(dd) {
				fix()
			}
		}
		was = now
	}
}

func loadPersona(dir, id string) (*persona.Persona, error) {
	ps, err := persona.LoadDir(dir)
	if err != nil {
		return nil, err
	}
	for _, p := range ps {
		if p.Persona.ID == id {
			return p, nil
		}
	}
	return nil, fmt.Errorf("Persona %q nicht gefunden in %s", id, dir)
}

func profileDir(p *persona.Persona) (string, error) {
	dd, err := brave.UserDataDir()
	if err != nil {
		return "", err
	}
	profs, _, err := brave.Profiles(dd)
	if err != nil {
		return "", err
	}
	byDir := map[string]string{}
	for _, pr := range profs {
		byDir[pr.Dir] = pr.Name
	}
	return drive.ProfileDirFor(byDir, p.Persona.Profile)
}
