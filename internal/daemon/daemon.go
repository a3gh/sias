// Package daemon ist der Dauerbetrieb von sias (sias run, als systemd-User-Dienst): Er wacht nach
// dem Zeitmodell (internal/schedule) auf, entscheidet je nach Modus und Nutzeraktivität, ob eine
// Sitzung beginnt, und führt sie aus (internal/drive).
//
// Protokoll (Pflichtenheft §6): Standardmäßig schreibt der Daemon nur Start, Ende und Fehler –
// ohne URLs, Titel, Suchbegriffe und ohne Sitzungszeiten. -v ergänzt Sitzungsbeginn/-ende
// (ohne URLs), -debug zusätzlich alle Einzelheiten. Beides landet im Journal und verrät, wann
// Rauschen lief – nur zur Fehlersuche einschalten.
package daemon

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"math/rand/v2"
	"os"
	"path/filepath"
	"sync/atomic"
	"time"

	"sias/internal/activity"
	"sias/internal/avoid"
	"sias/internal/basis"
	"sias/internal/brave"
	"sias/internal/bridge"
	"sias/internal/budget"
	"sias/internal/calibrate"
	"sias/internal/discover"
	"sias/internal/drive"
	"sias/internal/guard"
	"sias/internal/messung"
	"sias/internal/netwatch"
	"sias/internal/persona"
	"sias/internal/safety"
	"sias/internal/schedule"
	"sias/internal/state"
	"sias/internal/uptime"
	"sias/internal/vorgaben"
	"sias/internal/wm"
)

type Config struct {
	PersonaDir string
	PersonaID  string
	I3Config   string
	Verbose    bool
	Debug      bool
	Now        bool // erste Sitzung sofort (Test), danach nach Zeitplan
	Log        func(format string, a ...any)
}

// Status liegt im RAM ($XDG_RUNTIME_DIR/sias/daemon.json) für sias status.
type Status struct {
	PID   int       `json:"pid"`
	Since time.Time `json:"since"`
	Phase string    `json:"phase"` // wartet | Sitzung
}

// StatusFile liefert den Pfad der Statusdatei.
func StatusFile() (string, error) {
	d, err := state.RuntimeDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(d, "daemon.json"), nil
}

// aktuellePhase: zuletzt geschriebene Phase, für die Stichproben (Abnahme 10.5).
var aktuellePhase atomic.Value

func writeStatus(phase string, since time.Time) {
	aktuellePhase.Store(phase)
	p, err := StatusFile()
	if err != nil {
		return
	}
	b, _ := json.Marshal(Status{PID: os.Getpid(), Since: since, Phase: phase})
	_ = os.WriteFile(p, b, 0o600)
}

// ReadStatus liest die Statusdatei; ok=false, wenn kein Daemon-Prozess dazu läuft.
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

// RecalibrateAfter: Alter der Kalibrierung, ab dem der Daemon neu kalibriert.
const RecalibrateAfter = vorgaben.RecalibrateAfter

// EchtesProfil: Ordner deines echten Brave-Profils (eingestellt mit sias profiles echt, sonst
// "Default").
func EchtesProfil() string { return brave.RealProfile(echtesWunsch()) }

// echtesWunsch: eingestelltes echtes Profil, leer = automatisch.
func echtesWunsch() string {
	st, _ := state.Load()
	return st.EchtesProfil
}

// Recalibrate wertet den Verlauf deines Profils (90 Tage) neu aus und speichert die
// Verteilungen.
func Recalibrate() (calibrate.Stats, error) {
	dd, err := brave.UserDataDir()
	if err != nil {
		return calibrate.Stats{}, err
	}
	since := time.Now().AddDate(0, 0, -90)
	vs, err := calibrate.ReadHistory(filepath.Join(dd, EchtesProfil()), since)
	if err != nil {
		return calibrate.Stats{}, err
	}
	st := calibrate.Compute(vs)
	MitLaufzeit(&st, since)
	return st, SaveCalibration(st)
}

// MitLaufzeit trägt ein, wann der Rechner seit since lief (Bootliste). Reicht die Liste nicht so
// weit zurück, bleibt die Laufzeit leer und sias plant nach dem Wochenprofil.
func MitLaufzeit(st *calibrate.Stats, since time.Time) {
	bs, err := uptime.Boots()
	if err != nil || len(bs) == 0 || bs[0].Von.After(since) {
		return
	}
	st.Laufzeit = uptime.Slots(bs, since, time.Now())
}

// RegenerateBasis erzeugt die Basis-Persona (F-P5) aus den Themen deines Profils der
// letzten days Tage neu und schreibt sie nach persona.GeneratedFile. Aus dem Verlauf bleiben nur
// Anteile; zurückgegeben werden sie zur Anzeige.
func RegenerateBasis(days int) (*persona.Persona, basis.Interessen, string, error) {
	var in basis.Interessen
	k, err := basis.LoadKatalog()
	if err != nil {
		return nil, in, "", err
	}
	dd, err := brave.UserDataDir()
	if err != nil {
		return nil, in, "", err
	}
	echt := EchtesProfil()
	in, err = basis.Read(k, filepath.Join(dd, echt), time.Now().AddDate(0, 0, -days))
	if err != nil {
		return nil, in, "", err
	}
	langs, _ := brave.Languages(dd, echt)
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

// PrepareDiscovery lädt das Entdeckungs-Gedächtnis der Persona und prüft reife Kandidaten
// offline (F-D7), wenn die Entdeckung eingeschaltet ist und die Persona sie darf; sonst nil.
// Protokolliert nur Zahlen, nie Hosts.
func PrepareDiscovery(st state.State, p *persona.Persona, blocklistDir string, logf, vlog func(string, ...any)) *discover.Store {
	if !st.Entdeckung {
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
		// Ohne Listen wird nichts neu zugelassen; bereits geprüfte Domains bleiben nutzbar.
		logf("Entdeckung: Prüfung entfällt: %v", err)
	} else if e.Geprueft > 0 || e.Verblasst > 0 {
		vlog("Entdeckung: %d geprüft, %d zugelassen, %d gesperrt, %d verblasst", e.Geprueft, len(e.Zugelassen), len(e.Gesperrt), e.Verblasst)
	}
	if err := ds.Save(); err != nil {
		logf("Entdeckung speichern: %v", err)
	}
	return ds
}

// PrepareQueries lädt das Gedächtnis der gelernten Suchbegriffe (F-D2, F-P4), wenn die
// Entdeckung aus ist. Es gilt für dieselben Personas wie die Entdeckung (discover.Eligible);
// neue Domains kommen dabei nie hinzu. nil, wenn nicht erlaubt oder nicht lesbar.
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

// AvoidNow: Hosts, die nach Captcha oder Sperrseite noch gemieden werden (leer bei Fehlern).
func AvoidNow(dir string) map[string]time.Time {
	m, _ := avoid.Load(dir, time.Now())
	return m
}

// CaptchaPause: so lange ruht sias, nachdem eine Suchmaschine ein Captcha verlangt hat.
const CaptchaPause = vorgaben.CaptchaPause

// pauseFor pausiert sias für d (verlängert eine kürzere Pause, verkürzt keine längere).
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

// basisEnabled: Die Basis-Persona wird nur neu erzeugt, wenn du sie mit 'sias basis' angelegt hast.
func basisEnabled() bool {
	path, err := persona.GeneratedFile()
	if err != nil {
		return false
	}
	_, err = os.Stat(path)
	return err == nil
}

// SaveCalibration speichert die Verteilungen (nur Statistik, keine URLs).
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

// LoadCalibration liest die gespeicherten Verteilungen.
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
	return st, json.Unmarshal(b, &st)
}

// Run läuft, bis ctx endet oder sias ausgeschaltet wird (dann Rückgabe nil, Exit-Code 0).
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
		// Ohne X-Verbindung ist der Nutzer nie „aktiv“: parallel pausiert, gemischt läuft wie autonom.
		logf("Aktivitätserkennung nicht verfügbar: %v", err)
	}
	defer mon.Close()

	// Virtueller Monitor nur, solange der Daemon läuft.
	if made, err := wm.SetupVirt(); err != nil {
		logf("Virtueller Monitor: %v", err)
	} else if made {
		defer func() {
			if _, err := wm.TeardownVirt(); err != nil {
				logf("Virtueller Monitor entfernen: %v", err)
			}
		}()
	}

	go watchBrave(ctx, c.PersonaDir, vlog, logf)
	// Stichproben für Abnahme 10.5 (Datenvolumen, Speicher) – nur lokal, kein Netzverkehr.
	go messung.Sammeln(ctx, sd, func() bool { v, _ := aktuellePhase.Load().(string); return v == "Sitzung" })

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
	warned := map[string]bool{} // ungeeignete Personas der Mischung, nur einmal melden
	now := time.Now()
	for {
		// Neukalibrierung (F-K3): wöchentlich, gleitendes 90-Tage-Fenster.
		if time.Since(cal.ErzeugtAm) > RecalibrateAfter {
			if nc, err := Recalibrate(); err != nil {
				logf("Neukalibrierung fehlgeschlagen: %v", err)
				cal.ErzeugtAm = time.Now() // nicht in jeder Runde erneut versuchen
			} else if nm, err := schedule.FromStats(nc); err == nil {
				cal, model, mix = nc, nm, drive.MixFromStats(nc)
				vlog("Neu kalibriert")
			}
			if basisEnabled() {
				if _, _, _, err := RegenerateBasis(90); err != nil {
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
			return nil // ctx beendet (SIGTERM)
		}
		now = time.Now()
		st, err := state.Load()
		if err != nil {
			logf("Zustand nicht lesbar: %v", err)
			continue
		}
		if !st.Active(now) {
			continue // Pause
		}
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
		// Mischung mehrerer Personas (sias persona mix …): Wahl pro Sitzung (F-P2).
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
		// Vorbedingungen: Brave läuft (nie selbst starten), virtueller Monitor vorhanden (sonst
		// würde Chromium das versteckte Fenster drosseln, Ergebnis P0).
		if !drive.BraveRunning() {
			vlog("Sitzung entfällt: Brave läuft nicht")
			continue
		}
		dir, err := profileDir(p)
		if err != nil {
			logf("Sitzung entfällt: %v", err)
			continue
		}
		// Bandbreite (7.1): Budget, und lädst du gerade selbst viel, entfällt die Sitzung.
		if u, err := budget.Load(sd); err == nil {
			if why := u.Exceeded(now, st.BudgetDayMB, st.BudgetMonthMB); why != "" {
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
		// Sperrlisten (F-D7): wöchentlich neu laden, erst hier – nicht in Pausen, bei Videocall
		// oder während du selbst viel lädst; fehlgeschlagen erst nach 12 h wieder.
		if bl := filepath.Join(sd, "blocklists"); time.Since(listsTried) > 12*time.Hour {
			if age, ok := safety.Age(bl); !ok || age > safety.UpdateAfter {
				listsTried = time.Now()
				if err := safety.Update(ctx, bl); err != nil {
					logf("Sperrlisten nicht aktualisiert: %v", err)
				} else {
					vlog("Sperrlisten aktualisiert")
				}
			}
			if age, ok := safety.UT1Age(bl); st.Entdeckung && (!ok || age > safety.UpdateAfter) {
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
			nw = netwatch.StartWatch(sctx, gw, rand.New(rand.NewPCG(rand.Uint64(), rand.Uint64()))) // eigener Zufall: läuft nebenläufig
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
				// je Seite sofort zählen: übersteht auch ein hartes Beenden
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
			OnZeit: func(z drive.Zeit) {
				if err := messung.Seitenzeit(sd, time.Now(), z); err != nil {
					logf("Seitenzeit speichern: %v", err)
				}
			},
			LowVideo:  func() bool { return lowVideo(sd, st) },
			Discovery: disc,
			Queries:   queries,
		})
		cancelWatch()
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
			// Bot-Verdacht gegen deine IP (7.4): länger Ruhe, sichtbar in 'sias status'.
			if err := pauseFor(CaptchaPause); err != nil {
				logf("Pause nach Captcha nicht gespeichert: %v", err)
			}
			logf("Captcha einer Suchmaschine – Pause %s", CaptchaPause)
		default:
			fails++
			logf("Sitzung fehlgeschlagen: %v", err)
			if fails >= vorgaben.FehlerFolge {
				// Fehler führen zu Pause, nie zu Dauerschleifen (7.4).
				back := time.Duration(vorgaben.FehlerPauseMin+rng.IntN(vorgaben.FehlerPauseSpanne)) * time.Minute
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

// waitUntil schläft bis t und prüft dabei regelmäßig den Kill-Switch.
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

// noiseProfiles liefert das Brave-Datenverzeichnis, dein Profil und die Rausch-Profile.
func noiseProfiles(personaDir string) (dd, user string, noise []string, err error) {
	dd, user, noise, _, err = noiseProfilesLangs(personaDir)
	return
}

// noiseProfilesLangs wie noiseProfiles, dazu die Sprachen je Rausch-Profil (Ordner → Sprachen
// der Persona im Brave-Format).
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
		names[p.Persona.Profil] = p
	}
	langs = map[string]string{}
	for _, pr := range profs {
		// Name allein genügt nicht (brave.NoiseDirs): ohne Erweiterung ist es dein Profil.
		if p := names[pr.Name]; p != nil && brave.ExtensionInstalled(dd, pr.Dir, bridge.ExtensionID) {
			noise = append(noise, pr.Dir)
			langs[pr.Dir] = p.BraveLanguages()
		}
	}
	user = brave.UserDir(profs, lastUsed, noise, echtesWunsch())
	return
}

// RestoreStartProfile setzt bei beendetem Brave das Startprofil auf dein Profil zurück und
// entfernt Rausch-Profile aus der Wiederherstellungsliste (Pflichtenheft 3.3).
func RestoreStartProfile(personaDir string) (bool, error) {
	dd, _, noise, err := noiseProfiles(personaDir)
	if err != nil {
		return false, err
	}
	return brave.RestoreUserProfile(dd, noise)
}

// SyncProfileSettings übernimmt bei beendetem Brave deine Datenschutz-Einstellungen in die
// Rausch-Profile (F-B5). Rückgabe: Zahl geänderter Profile.
// Dazu setzt es die Sprachen jedes Rausch-Profils auf die seiner Persona (F-P7).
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

// ProfileDiffs vergleicht deine Einstellungen mit jedem Rausch-Profil (nur lesend).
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

// watchBrave korrigiert das Startprofil, sobald Brave beendet wurde (und beim Start des
// Daemons, falls Brave nicht läuft).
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
			time.Sleep(1500 * time.Millisecond) // Brave schreibt Local State beim Beenden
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
	return drive.ProfileDirFor(byDir, p.Persona.Profil)
}
