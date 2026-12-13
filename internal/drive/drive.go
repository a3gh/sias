// Package drive führt eine Sitzung einer Persona im echten Brave aus (Stufe S2): Einstieg über
// Startseite oder getippte Suche, Lesen (Scrollen, Verweilen), Link-Folgen, Zurück.
// Der Daemon (sias run) und die Test-Sitzung (sias drive) nutzen denselben Ablauf.
//
// Jedes Ziel läuft vorher durch den Safety-Filter (internal/safety), jede geladene Seite danach
// noch einmal (End-URL nach Weiterleitungen, Titel). Zusätzlich setzt die Erweiterung die
// Positivliste im Browser durch.
package drive

import (
	"context"
	"errors"
	"fmt"
	"math"
	"math/rand/v2"
	"net/url"
	"os/exec"
	"strings"
	"time"

	"sias/internal/bridge"
	"sias/internal/calibrate"
	"sias/internal/discover"
	"sias/internal/persona"
	"sias/internal/safety"
	"sias/internal/state"
	"sias/internal/typing"
	"sias/internal/vorgaben"
	"sias/internal/wm"
)

type Options struct {
	BraveBin   string
	ProfileDir string // z. B. "Profile 1"
	// BraveArgs: nur Test – eigene Brave-Instanz (--user-data-dir=… und --profile-directory=…);
	// sie darf von sias gestartet werden, dein Brave nie.
	BraveArgs    []string
	Steps        int           // Anzahl Seiten; 0 = nur Duration
	Duration     time.Duration // Sitzungsdauer; 0 = nur Steps
	DwellScale   float64       // 1 = realistisch; < 1 verkürzt Wartezeiten für Tests
	I3Config     string        // Pfad der i3-Konfiguration (Regel für Rausch-Fenster)
	Virt         bool          // Fenster auf den virtuellen Monitor legen statt im Scratchpad lassen
	BlocklistDir string        // optionale Sperrlisten
	Mix          Mix
	// Start: nur Test – Einstieg über diese Startseite der Persona (Host[/Pfad] wie in der
	// Datei); ihr Bereich wird Sitzungsthema.
	Start string
	// Log: Betriebsmeldungen ohne URLs, Titel oder Suchbegriffe (landen im Journal).
	Log func(format string, a ...any)
	// Trace: Einzelheiten mit URLs – nur für Tests (sias drive) oder ausdrücklich -debug.
	Trace func(format string, a ...any)
	// Stop: zusätzliche Abbruchbedingung, z. B. Nutzer im Modus parallel nicht mehr aktiv.
	Stop func() error
	// OnPage: nach jeder gelesenen Seite (Budget-Zählung).
	OnPage func()
	// OnVideo: geschätzte Bytes nach jedem angesehenen Video (Budget-Zählung).
	OnVideo func(bytes int64)
	// OnZeit: wofür die Zeit auf einer Seite draufging – nur Zahlen, keine Adressen.
	OnZeit func(Zeit)
	// LowVideo: true = Videos in 360p statt 480p (z. B. wenn das Tagesbudget knapp wird).
	LowVideo func() bool
	Rand     *rand.Rand
	// Now: nur Test – Zeitpunkt für die Drift (F-P3); leer = jetzt.
	Now time.Time
	// SeedCheck: nur Test-Instanz – jede Startseite einmal aufrufen und das Ergebnis melden.
	SeedCheck bool
	// TabTest: nur Test – Hintergrund-Tabs, Wechsel und Neuladen viel häufiger (F-N4).
	TabTest bool
	// MapsTest: nur Test – gleich zu Beginn und danach oft ein Maps-Ausflug.
	MapsTest bool
	// OnCaptcha: nach jeder erkannten Captcha- oder Sperrseite (Zählung, Abnahme 10.7).
	OnCaptcha func()
	// Avoid: Hosts, die vorerst gemieden werden (Captcha/Sperrseite in früheren Sitzungen).
	Avoid map[string]time.Time
	// OnAvoid: ein Host zeigte Captcha oder Sperrseite – über Sitzungen hinweg meiden.
	OnAvoid func(host string)
	// Discovery: Gedächtnis der Entdeckung (F-D1–F-D7); nil = nur Startseiten (Standard).
	// Der Aufrufer lädt und speichert es.
	Discovery *discover.Store
	// Queries: Gedächtnis nur für gelernte Suchbegriffe (F-D2, F-P4), auch ohne Entdeckung. Neue
	// Domains kommen dabei nie hinzu. Bei aktiver Entdeckung gilt deren Gedächtnis.
	Queries *discover.Store
}

// Mix: Anteile der Aktionen nach dem Lesen einer Seite; der Rest folgt einem Link.
type Mix struct {
	Search float64 // neue Suche (getippt)
	Entry  float64 // neuer Einstieg über eine Startseite (getippt/Lesezeichen)
	Back   float64 // zurück
	// StartSearch: Anteil der Sitzungen, die mit einer Suche statt einer Startseite beginnen.
	StartSearch float64
	// Omnibox: Anteil der Suchen über die Adressleiste (Ergebnisseite direkt, ohne Tippen im
	// Suchfeld der Seite und damit ohne Vorschlags-Anfragen); der Rest tippt im Seitenformular.
	Omnibox float64
	// Neue Tabs: Anteil der Links auf derselben Seite (NeuerTabGleich) und auf eine andere
	// Seite (NeuerTabFremd), die in einem neuen Tab geöffnet werden, sowie der Einstiege und
	// Suchen, sobald schon eine Seite offen ist (NeuerTabEinstieg).
	NeuerTabGleich   float64
	NeuerTabFremd    float64
	NeuerTabEinstieg float64
	// Karte: Anteil der Sitzungen mit einem Maps-Ausflug; KarteAnsichten: Median der
	// Kartenansichten je Ausflug (nur Personas mit Orten).
	Karte          float64
	KarteAnsichten float64
	// Lesezeit je Seitentyp (calibrate.TypSeite, TypSuche, TypStart); Median 0 = Vorgabe.
	Lesezeit [3]Lesezeit
	// Ansicht: Zeit auf einer neuen Ansicht innerhalb derselben Seite (Web-Apps, Adresse ändert
	// sich ohne neues Laden); Median 0 = wie eine Seite.
	Ansicht Lesezeit
	// Pause: Anteil der Seiten, nach denen die Persona minutenlang nichts tut, und Median der
	// Pause in Sekunden (nur aus der Kalibrierung; zusammen mit der kurzen Lesezeit).
	Pause    float64
	PauseSek float64
	// Nach einer Suche: Treffer öffnen; sonst mit Erneut gleich noch einmal suchen, sonst etwas
	// anderes. Treffer 0 = ohne Kalibrierung, es gelten die Anteile oben.
	Treffer float64
	Erneut  float64
}

// Lesezeit: Log-Normal-Verteilung der Zeit auf einer Seite, Scrollen eingeschlossen.
type Lesezeit struct{ Median, Sigma float64 }

// DefaultMix gilt ohne Kalibrierung.
var DefaultMix = Mix{Search: 0.06, Entry: 0.10, Back: 0.06, StartSearch: 0.25, Omnibox: 0.5,
	NeuerTabGleich: 0.6, NeuerTabFremd: 0.25, NeuerTabEinstieg: 0.25,
	Karte: 0.15, KarteAnsichten: 15}

// MixFromStats übernimmt aus der Kalibrierung nur die Verhältnisse der Übergangsarten
// (Formular/Suche, getippt/Lesezeichen), begrenzt auf plausible Bereiche.
func MixFromStats(st calibrate.Stats) Mix {
	m := DefaultMix
	if st.Besuche == 0 {
		return m
	}
	u := st.Uebergaenge
	m.Search = clamp(u["formular"]+u["suche_adressleiste"], vorgaben.SuchenMin, vorgaben.SuchenMax)
	m.Entry = clamp(u["getippt"]+u["lesezeichen"], vorgaben.EinstiegMin, vorgaben.EinstiegMax)
	if t := u["formular"] + u["suche_adressleiste"]; t > 0 {
		m.Omnibox = clamp(u["suche_adressleiste"]/t, vorgaben.OmniboxMin, vorgaben.OmniboxMax)
	}
	// Neue Tabs (12.12.2026, dein Verlauf): Links auf derselben Seite 43 % im neuen Tab, auf
	// eine andere Seite 64 %.
	if st.LinksGleich >= vorgaben.MinLinksTab {
		m.NeuerTabGleich = clamp(st.NeuerTabGleich, vorgaben.NeuerTabGleichMin, vorgaben.NeuerTabMax)
	}
	if st.LinksFremd >= vorgaben.MinLinksTab {
		m.NeuerTabFremd = clamp(st.NeuerTabFremd, vorgaben.NeuerTabMin, vorgaben.NeuerTabMax)
	}
	if st.LinksOhneHerkunft >= vorgaben.MinLinksTab {
		m.NeuerTabEinstieg = clamp(st.NeuerTabEinstieg, vorgaben.NeuerTabMin, vorgaben.NeuerTabMax)
	}
	// Lesezeit aus der Vordergrundzeit. Startseiten bleiben bei dir oft einfach offen (90 %:
	// 396 s) – Median und Streuung sind deshalb begrenzt.
	for typ, q := range map[int]calibrate.Quantile{calibrate.TypSeite: st.LesezeitSeite, calibrate.TypSuche: st.LesezeitSuche, calibrate.TypStart: st.LesezeitStart} {
		if st.LesezeitN[typ] >= vorgaben.MinLinksTab && q.P10 > 0 && q.P90 > q.P10 {
			m.Lesezeit[typ] = Lesezeit{Median: clamp(q.P50, vorgaben.LesezeitMedianMin, vorgaben.LesezeitMedianMax), Sigma: clamp(math.Log(q.P90/q.P10)/2.563, vorgaben.LesezeitSigmaMin, vorgaben.LesezeitSigmaMax)}
		}
	}
	// Ansichten innerhalb einer Seite (13.12.2026, dein Verlauf: Median 4 s, 90 % unter 2 min).
	if q := st.Ansicht; st.AnsichtN >= vorgaben.MinLinksTab && q.P10 > 0 && q.P90 > q.P10 {
		m.Ansicht = Lesezeit{Median: clamp(q.P50, vorgaben.AnsichtMedianMin, vorgaben.AnsichtMedianMax), Sigma: clamp(math.Log(q.P90/q.P10)/2.563, vorgaben.AnsichtSigmaMin, vorgaben.AnsichtSigmaMax)}
	}
	if m.Lesezeit[calibrate.TypSeite].Median > 0 && st.PausenSek.P50 > 0 {
		m.Pause = clamp(vorgaben.PauseAnteil*st.PausenAnteil, 0, vorgaben.PauseMax)
		m.PauseSek = clamp(st.PausenSek.P50, calibrate.PauseAb.Seconds(), vorgaben.PauseMedianMax)
	}
	// Suchen (12.12.2026, dein Verlauf): Search gilt für Seiten, die keine Ergebnisseite sind; die
	// Folgesuchen kommen über Erneut hinzu und sind hier herausgerechnet.
	if st.SuchenN >= vorgaben.MinLinksTab && st.SuchenAnteil < 1 {
		m.Treffer, m.Erneut = clamp(st.SucheTreffer, vorgaben.TrefferMin, vorgaben.TrefferMax), clamp(st.SucheErneut, 0, vorgaben.ErneutMax)
		folge := (1 - m.Treffer) * m.Erneut
		m.Search = clamp(st.SuchenAnteil*(1-folge)/(1-st.SuchenAnteil), vorgaben.SuchenMin, vorgaben.SuchenMax)
	}
	// Maps (11.12.2026, dein Verlauf): 26 % der Sitzungen, Median 21 Ansichten je Ausflug.
	if st.Sitzungen >= vorgaben.MinSitzungenKarte {
		m.Karte = clamp(st.KartenSitzungen, 0, vorgaben.KarteMax)
		if st.KartenAnsichten.P50 > 0 {
			m.KarteAnsichten = clamp(st.KartenAnsichten.P50, vorgaben.KarteAnsichtenMin, vorgaben.KarteAnsichtenMax)
		}
	}
	return m
}

func clamp(x, lo, hi float64) float64 { return math.Max(lo, math.Min(hi, x)) }

type session struct {
	o            Options
	p            *persona.Persona
	srv          *bridge.Server
	f            *safety.Filter
	rng          *rand.Rand
	tab          any
	arrived      time.Time // seit wann die aktuelle Seite zu sehen ist (ungefähr); leer = unbekannt
	started      bool      // im Tab ist schon eine Seite geladen (danach neue Tabs möglich)
	depth        int
	tabRoot      int             // Tiefe der ersten Seite im aktuellen Tab: davor gibt es kein „zurück“
	badMach      map[string]bool // Suchmaschinen (Schlüssel aus der Persona), die in dieser Sitzung scheiterten
	searches     int
	pages        int
	blocked      int
	topic        int                // Index des Hauptbereichs dieser Sitzung (Themen-Cluster, Pflichtenheft 6)
	paging       int                // verbleibende Seiten des laufenden Blätter-Laufs
	pageRun      bool               // ein Blätter-Lauf läuft oder ist gerade zu Ende gegangen
	usedQ        map[string]bool    // Suchbegriffe dieser Sitzung
	paged        int                // geblätterte Seiten (Zusammenfassung)
	videos       int                // angesehene Videos
	siteSearches int                // Suchen innerhalb von Seiten
	seenVideo    map[string]bool    // Seiten, deren Video schon lief
	consented    map[string]bool    // Hosts, auf denen der Cookie-Banner schon geprüft wurde
	start        time.Time          // Beginn der Sitzung
	qArea        int                // Bereich der letzten Suche (gelernte Begriffe F-D2, Nachsuchen F-P9)
	qLang        string             // Sprache der letzten Suche (F-P9)
	qFixed       int                // Bereich für die nächste Suche festgelegt (Seitensuche); -1 = frei
	captchas     int                // Captchas in dieser Sitzung
	now          time.Time          // Sitzungsbeginn (Drift, F-P3)
	areaW        []float64          // Gewichte der Bereiche mit Drift
	wall         bool               // letzte Einwilligung war „Zustimmen oder Abo“
	walls        int                // deshalb verlassene Seiten
	maps         int                // Maps-Ausflüge
	mapsPlan     int                // 0 = noch nicht entschieden, 1 = Ausflug geplant, -1 = keiner
	played       map[string]bool    // Websites, auf denen schon gespielt wurde
	games        int                // Spielseiten, auf denen die Persona verweilte (F-N7)
	avoid        map[string]bool    // Hosts mit Captcha: in dieser Sitzung nicht mehr aufrufen
	bg           []bgTab            // Hintergrund-Tabs (F-N4), ältester zuerst
	cur          string             // Adresse der zuletzt gelesenen Seite
	swallow      map[string]bool    // Websites, die Klicks verschlucken (Spiele, Web-Apps)
	docs         map[string]float64 // Tab → Dokument (performance.timeOrigin) der zuletzt gelesenen Seite
	onResults    bool               // die zuletzt gelesene Seite ist eine Ergebnisseite
	readEnd      time.Time          // Ende des Lesens der vorigen Seite (Zeit.Weg)
	moved        bool               // aktiver Tab verschwunden, in einen anderen gewechselt (tabEvents)
	skipCount    bool               // nächste gelesene Seite schon beim Öffnen gezählt
	bgOpened     int
	bgSwitched   int
	newTabs      int // Links, Einstiege und Suchen in einem neuen Tab
	reloads      int
	aborted      int
}

// Run führt eine Sitzung aus. Sie endet nach Steps/Duration, bei ctx-Abbruch, Kill-Switch oder
// Pause sofort; in jedem Fall werden die Fenster der Erweiterung geschlossen.
func Run(ctx context.Context, p *persona.Persona, o Options) error {
	if o.Log == nil {
		o.Log = func(string, ...any) {}
	}
	if o.Trace == nil {
		o.Trace = func(string, ...any) {}
	}
	if o.Rand == nil {
		o.Rand = rand.New(rand.NewPCG(rand.Uint64(), rand.Uint64()))
	}
	if o.Mix == (Mix{}) {
		o.Mix = DefaultMix
	}
	if o.Steps <= 0 && o.Duration <= 0 {
		return errors.New("Sitzung ohne Steps und Duration")
	}
	logf := o.Log

	unlock, err := state.LockSession()
	if err != nil {
		return err
	}
	defer unlock()

	f, err := safety.New(p, o.BlocklistDir)
	if err != nil {
		return fmt.Errorf("Safety-Filter: %w", err)
	}
	if o.Discovery != nil {
		if ok, why := discover.Eligible(p); !ok {
			return fmt.Errorf("Entdeckung für %s nicht erlaubt: %s", p.Persona.ID, why)
		}
		f.AddDiscovered(o.Discovery.Hosts())
	}
	if !wm.RuleInstalled(o.I3Config, bridge.ParkTitle) {
		return fmt.Errorf("i3-Regel fehlt in %s (siehe README: Rausch-Fenster)", o.I3Config)
	}
	// Läuft Brave nicht, würde der Aufruf unten Brave selbst starten – mit der Park-Seite in der
	// Kommandozeile des Hauptprozesses, sichtbar für jeden, der die Prozessliste liest, und in
	// der cgroup von sias (sias kill würde dein Brave mitbeenden).
	if len(o.BraveArgs) == 0 && !BraveRunning() {
		return ErrNoBrave
	}
	if o.Virt && !wm.VirtReady() {
		return fmt.Errorf("%w: Workspace %q liegt nicht auf %q", ErrNoVirt, wm.VirtWorkspace, wm.VirtOutput)
	}

	srv, err := bridge.Listen()
	if err != nil {
		return err
	}
	launched := time.Now().UnixMilli() // Kennung der Startfenster dieser Sitzung (park.html?t=…)
	defer func() {
		_, _ = srv.Call("closeOthers", map[string]any{"since": launched}, 5*time.Second)
		_, _ = srv.Call("closeAll", nil, 5*time.Second)
		srv.Close()
	}()

	before, err := wm.Windows()
	if err != nil {
		return fmt.Errorf("i3: %w", err)
	}
	focus := wm.Focused()
	// Was auch passiert: Startfenster mit Park-Seite, die diese Sitzung geöffnet hat, nicht
	// versteckt zurücklassen.
	defer func() {
		if n := wm.KillNewParks(before, "Brave-browser", bridge.ParkTitle); n > 0 {
			logf("%d zurückgebliebene(s) Startfenster geschlossen", n)
		}
	}()
	// Profil öffnen: läuft Brave bereits, öffnet dies nur ein Fenster des Profils im bestehenden
	// Prozess (--new-window: sonst landet die Park-Seite als Tab in einem offenen Fenster des
	// Profils, das Brave dabei nach vorn holt); die Erweiterung wacht dabei auf und verbindet
	// sich. Die Park-Seite (fester Titel) lässt i3 das Fenster sofort verstecken.
	launch := func() error {
		park := fmt.Sprintf("chrome-extension://%s/park.html?t=%d", bridge.ExtensionID, launched)
		args := []string{"--profile-directory=" + o.ProfileDir}
		if len(o.BraveArgs) > 0 {
			args = o.BraveArgs
		}
		cmd := exec.Command(o.BraveBin, append(args, "--new-window", park)...)
		if err := cmd.Start(); err != nil {
			return err
		}
		go func() { _ = cmd.Wait() }() // startet es die Test-Instanz, läuft sie weiter
		return nil
	}
	if err := launch(); err != nil {
		return err
	}
	// Angenommen wird nur die Erweiterung, in deren Profil die Park-Seite dieser Sitzung offen ist
	// – andere Rausch-Profile mit derselben Erweiterung können sich ebenfalls melden. Ältere Builds
	// (ohne Profil-Kennung) nur, um sie neu zu laden.
	ours := func(h bridge.Hello) bool { return h.HasPark(launched) }
	h, err := srv.WaitHello(30*time.Second, func(h bridge.Hello) bool {
		return ours(h) || (h.Token == "" && h.Build != bridge.ExtensionBuild)
	})
	if err != nil {
		return err
	}
	if h.Build != bridge.ExtensionBuild {
		logf("Erweiterung veraltet (Build %d, erwartet %d) — lade neu", h.Build, bridge.ExtensionBuild)
		// Vorher das Startfenster schließen: nach dem Neuladen kennt die Erweiterung es nicht mehr,
		// es bliebe als verwaistes Fenster stehen.
		if closeLaunch(srv, launched) == 0 {
			logf("Startfenster vor dem Neuladen nicht gefunden")
		}
		_, _ = srv.Call("reload", nil, 5*time.Second)
		// Profil erneut öffnen: die neue Park-Seite ordnet die Anmeldung eindeutig diesem Profil zu.
		time.Sleep(1500 * time.Millisecond)
		launched = time.Now().UnixMilli()
		if err := launch(); err != nil {
			return err
		}
		if h, err = srv.WaitHello(30*time.Second, ours); err != nil {
			return fmt.Errorf("nach Neuladen: %w", err)
		}
		if h.Build != bridge.ExtensionBuild {
			return fmt.Errorf("Erweiterung meldet Build %d statt %d — in brave://extensions neu laden", h.Build, bridge.ExtensionBuild)
		}
	}
	build := h.Build
	logf("Erweiterung verbunden (Build %d)", build)

	s := newSession(o, p, f, srv)
	startSearch := s.rng.Float64() < o.Mix.StartSearch
	first := "https://" + s.pickSeed()
	if o.Start != "" {
		i := areaOf(p, o.Start)
		if i < 0 {
			return fmt.Errorf("%q ist keine Startseite von %s", o.Start, p.Persona.ID)
		}
		s.topic, first, startSearch = i, "https://"+o.Start, false
	}
	if startSearch {
		if m := s.pickEngine(); m != "" {
			first = "https://" + m + "/"
			if s.rng.Float64() < o.Mix.Omnibox {
				if q := s.pickQuery(); q != "" {
					first = OmniboxURL(m, q)
					startSearch = false // Ergebnisseite direkt, nichts zu tippen
					s.searches++
				}
			}
		} else {
			startSearch = false
		}
	}
	if err := f.CheckURL(first); err != nil {
		return fmt.Errorf("Einstieg %w", err)
	}
	_ = f.Take(first, time.Now())
	r, err := srv.Call("open", map[string]any{"url": first, "allow": f.AllowedHosts()}, 45*time.Second)
	if err != nil {
		// Kurz nach dem Neuladen der Erweiterung schlägt das gelegentlich fehl („No tab with id“).
		time.Sleep(1500 * time.Millisecond)
		if r, err = srv.Call("open", map[string]any{"url": first, "allow": f.AllowedHosts()}, 45*time.Second); err != nil {
			return err
		}
	}
	s.tab = r["tabId"]
	s.started = true
	win := r["windowId"]
	o.Trace("Startfenster geschlossen: %v", closeLaunch(srv, launched))
	// Reste früherer Sitzungen (leere Fenster, z. B. nach hartem Abbruch) aufräumen.
	if c, err := srv.Call("closeOthers", map[string]any{"since": launched, "orphans": true}, 10*time.Second); err == nil {
		if n, _ := c["closed"].(float64); n > 0 {
			logf("%v verwaiste(s) Fenster geschlossen", n)
		}
	}
	var hidden []int64 // X-Fenster dieser Sitzung (für den Notfall: dem Nutzer zeigen)
	if now, err := wm.Windows(); err == nil {
		hidden = wm.NewIDs(before, now, "Brave-browser")
	}
	if o.Virt {
		wm.MoveToVirt(hidden)
	}
	if f := wm.Focused(); f != focus {
		logf("Fokus hatte sich verschoben — zurückgegeben")
		wm.FocusBack(focus)
	}
	foreign := func() bool { return s.tabEvents(func() int { return wm.Show(hidden) }) }
	o.Trace("Start: %s (geladen: %v)", first, r["loaded"])
	if o.SeedCheck {
		logf("Startseiten von %s:", p.Persona.ID)
		res := s.checkSeeds(ctx)
		bad := 0
		for _, x := range res {
			if !strings.HasPrefix(x.Status, "ok") {
				bad++
			}
		}
		logf("%d Startseiten geprüft, %d auffällig. Sperren und Captchas in der Test-Instanz können am frischen Profil liegen.", len(res), bad)
		_, _ = srv.Call("close", map[string]any{"windowId": win}, 10*time.Second)
		return nil
	}
	if startSearch {
		s.typeSearch(ctx, strings.TrimSuffix(strings.TrimPrefix(first, "https://"), "/"))
	}

	if done, err := s.loop(ctx, foreign); !done {
		return err
	}
	_, _ = srv.Call("close", map[string]any{"windowId": win}, 10*time.Second)
	return nil
}

// tabEvents verarbeitet die Meldungen der Erweiterung. true: Sitzung beenden (letzter Tab weg oder
// fremder Tab im Rausch-Fenster; show macht es dann sichtbar). s.moved: Der aktive Tab ist
// verschwunden, sias ist jetzt in einem anderen.
func (s *session) tabEvents(show func() int) bool {
	o, srv, logf := s.o, s.srv, s.o.Log
	s.moved = false
	for {
		select {
		case ev := <-srv.Events():
			if e := ev["event"]; e == "tabGone" || e == "tabReplaced" {
				// Selbst geschlossene Tabs melden sich auch; interessant ist nur der aktive.
				if e == "tabReplaced" || ev["tabId"] == s.tab {
					o.Trace("    Erweiterung: %v", ev)
				}
				if e == "tabReplaced" && ev["removed"] == s.tab {
					s.tab = ev["added"]
				}
				// Aktiver Tab weg (von Brave oder der Seite geschlossen): zu einem offenen
				// Hintergrund-Tab wechseln, sonst Sitzung beenden – jeder weitere Befehl ginge
				// sonst ins Leere (11.12.2026: 20 Einstiege auf einen toten Tab).
				if e == "tabGone" && ev["tabId"] == s.tab {
					if len(s.bg) == 0 {
						logf("Tab der Sitzung geschlossen – Sitzung beendet")
						return true
					}
					s.tab, s.bg = s.bg[0].id, s.bg[1:]
					s.depth, s.tabRoot, s.paging, s.pageRun = 0, 0, 0, false
					s.skipCount, s.moved = true, true // beim Öffnen schon gezählt
					_, _ = srv.Call("switchTab", map[string]any{"tabId": s.tab}, 25*time.Second)
				}
				continue
			}
			if ev["event"] == "foreign" {
				n := show()
				logf("Fremder Tab im Rausch-Fenster (z. B. externer Link) — Fenster freigegeben und sichtbar gemacht (%d), Sitzung beendet", n)
				return true
			}
		default:
			return false
		}
	}
}

// loop: lesen, entscheiden, weiter – bis Steps/Duration erreicht sind (done), die Sitzung gestoppt
// wird (err) oder foreign ihr Ende meldet.
func (s *session) loop(ctx context.Context, foreign func() bool) (done bool, err error) {
	o, p, f, srv, logf := s.o, s.p, s.f, s.srv, s.o.Log
	start := time.Now()
	s.start = start
	for step := 1; ; step++ {
		if o.Steps > 0 && step > o.Steps {
			break
		}
		if o.Duration > 0 && time.Since(start) >= o.Duration {
			break
		}
		if err := s.checkStop(ctx); err != nil {
			s.summary(start)
			return false, err
		}
		if foreign() {
			return false, nil
		}
		z := Zeit{Laden: -1}
		top := time.Now()
		if !s.arrived.IsZero() {
			z.Laden = max(top.Sub(s.arrived), 0)
		}
		if !s.readEnd.IsZero() {
			z.Weg = max(top.Sub(s.readEnd)-max(z.Laden, 0), 0)
			s.readEnd = time.Time{}
		}
		page, err := s.page()
		z.Einlesen = time.Since(top)
		if errors.Is(err, bridge.ErrLost) {
			s.summary(start)
			return false, err
		}
		if err != nil {
			// Seite nicht lesbar (Ladefehler, von der Positivliste blockiert): neu einsteigen.
			o.Trace("[%d] Seite nicht lesbar: %v", step, err)
			if err := s.recover(ctx); err != nil {
				s.summary(start)
				return false, err
			}
			continue
		}
		kind := s.captchaOf(page)
		if kind == "Cloudflare" || kind == "Titel" {
			// Wartesperren („Just a moment …“) lässt ein echter Browser nach Sekunden von selbst
			// durch: warten wie ein Mensch, nichts anklicken (7.4).
			if p2, ok := s.waitChallenge(ctx); ok {
				o.Trace("    Prüfseite von selbst durchgelassen")
				page, kind = p2, ""
			}
		}
		if kind == "" && page.BlockPage != "" {
			kind = "Sperrseite"
		}
		if kind != "" {
			if page.BlockPage != "" {
				o.Trace("    Sperrseite (%q): %s", page.BlockPage, page.URL)
			} else {
				o.Trace("    Captcha (%s): %s", kind, page.URL)
			}
			if s.onCaptcha(page.Page, kind) {
				s.summary(start)
				return false, ErrCaptcha
			}
			if err := s.recover(ctx); err != nil {
				s.summary(start)
				return false, err
			}
			continue
		}
		if err := f.CheckPage(page.Page); err != nil {
			s.blocked++
			logf("Seite verlassen: %v", err)
			if s.blockDiscovered(page, err) {
				logf("Neu entdeckte Domain dauerhaft gesperrt")
			}
			o.Trace("    verlassen: %s", page.URL)
			if err := s.recover(ctx); err != nil {
				s.summary(start)
				return false, err
			}
			continue
		}
		s.pages++
		if o.OnPage != nil && !s.skipCount {
			o.OnPage()
		}
		s.skipCount = false
		s.notePage(page)
		game := ""
		if page.Game {
			game = ", Spielfläche"
		}
		o.Trace("[%d] %s — %q (Sichtbarkeit %v%s)", step, shortURL(page.URL), page.Title, page.Visibility, game)

		// Cookie-Banner einmal je Host beantworten (7.4); danach die Seite neu lesen.
		mark := time.Now()
		if s.consent(page.URL) {
			continue
		}
		z.Banner = time.Since(mark)
		// „Zustimmen oder Abo“ bei einer Persona, die ablehnt: Seite verlassen, Host für diese
		// Sitzung meiden (Entscheidung 07.12.2026).
		if s.wall {
			s.leaveWall(page.URL)
			o.Trace("    Zustimmen oder Abo – Persona lehnt ab, verlässt die Seite")
			if err := s.recover(ctx); err != nil {
				s.summary(start)
				return false, err
			}
			continue
		}
		// Video ansehen oder lesen (scrollen und verweilen)
		t0 := s.readingSince(time.Now()) // Laden, Einlesen und Videoprüfung zählen zur Lesezeit
		view := s.view(page)
		mark = time.Now()
		// Endet die Sitzung mitten auf der Seite, zählt das Angefangene mit (13.12.2026: eine Seite
		// blieb 325 s vorn, ohne Messwert).
		abbruch := func(err error) {
			z.Gesamt, z.Abbruch = time.Since(t0), err.Error()
			s.zeit(z)
		}
		watched, err := s.watch(ctx, page.URL)
		z.Video = time.Since(mark)
		if err != nil {
			abbruch(err)
			s.summary(start)
			return false, err
		}
		if !watched && s.wantPlay(page) {
			z.Art = "spiel"
			if err := s.play(ctx, start); err != nil {
				abbruch(err)
				s.summary(start)
				return false, err
			}
		} else if watched {
			z.Art = "video"
			// danach kurz unter das Video scrollen (Kommentare, Empfehlungen)
			_, _ = srv.Call("scroll", map[string]any{"tabId": s.tab, "steps": vorgaben.ScrollVideoMin + s.rng.IntN(vorgaben.ScrollVideoSpanne), "minDelay": vorgaben.ScrollMinDelayMs, "maxDelay": vorgaben.ScrollMaxDelayMs}, 60*time.Second)
		} else {
			// Scrollen gehört zur Lesezeit: kurze Blicke scrollen kaum, lange bis zu siebenmal.
			d := s.readTime(page, view)
			z.Art, z.Plan = "lesen", d
			if view {
				z.Art = "ansicht"
			}
			// Ist die Zeit schon fast um, scrollt die Persona gar nicht (schneller Weiterklick).
			if rest := d - time.Since(t0) - time.Second; rest > vorgaben.ScrollAb {
				steps := min(max(int(rest.Seconds()/vorgaben.ScrollAlleSek), 1), vorgaben.ScrollMaxMin+s.rng.IntN(vorgaben.ScrollMaxSpanne))
				mark = time.Now()
				_, _ = srv.Call("scroll", map[string]any{"tabId": s.tab, "steps": steps, "minDelay": vorgaben.ScrollMinDelayMs, "maxDelay": vorgaben.ScrollMaxDelayMs}, 60*time.Second)
				z.Scrollen = time.Since(mark)
			}
			// Bis zum nächsten Klick vergeht noch gut eine Sekunde (pageClick, neuer Tab).
			d = max(d-time.Since(t0)-time.Second, 300*time.Millisecond)
			if p := s.pause(); p > 0 {
				o.Trace("    Pause: %s", p.Round(time.Second))
				// Der kalibrierte Wert ist der ganze Abstand zur nächsten Seite, samt Lesen
				// (12.12.2026: 5 min Lesen + 5 min Pause).
				d = max(d, p)
				z.Pause = p
			}
			if o.Duration > 0 {
				// nicht über das Sitzungsende hinaus verweilen
				d = min(d, max(o.Duration-time.Since(start), 3*time.Second))
			}
			if err := sleep(ctx, d, s.checkStop); err != nil {
				abbruch(err)
				s.summary(start)
				return false, err
			}
		}
		z.Gesamt = time.Since(t0)
		s.zeit(z)
		if foreign() {
			return false, nil
		}

		if s.moved {
			continue // die Links von page gehören zum verschwundenen Tab
		}
		s.onResults, s.cur = s.resultPage(page.URL), page.URL

		if next := s.wantPage(page); next != "" && s.turnPage(ctx, next) {
			continue
		}
		// Suche innerhalb der Seite (YouTube-Startseite meist, sonst gelegentlich).
		if pu, err := url.Parse(page.URL); err == nil {
			if y := s.rng.Float64(); (searchFirst(pu) && y < vorgaben.SiteSearchStart) || y < vorgaben.SiteSearchRate {
				if s.siteSearch(ctx, page) {
					continue
				}
			}
		}
		// Tabs (F-N4): zu einem Hintergrund-Tab wechseln oder selten neu laden.
		_, swRate, rlRate := s.tabRates()
		if len(s.bg) > 0 && s.rng.Float64() < swRate && s.switchBackground() {
			continue
		}
		if s.rng.Float64() < rlRate {
			s.reloadPage()
			continue
		}
		if s.wantMaps() && s.mapsTrip(ctx) {
			continue
		}
		if o.Mix.Treffer > 0 && s.resultPage(page.URL) {
			s.afterSearch(ctx, page)
			continue
		}
		x := s.rng.Float64()
		switch {
		case x < o.Mix.Search:
			s.search(ctx)
		case x < o.Mix.Search+o.Mix.Entry || s.depth >= max(1, p.Entdeckung.MaxTiefe):
			o.Trace("    Lust auf etwas anderes (Tiefe %d)", s.depth)
			s.entry()
		case x < o.Mix.Search+o.Mix.Entry+o.Mix.Back && s.canBack():
			o.Trace("    zurück")
			s.arrived = time.Now()
			if r, err := srv.Call("back", map[string]any{"tabId": s.tab}, 45*time.Second); err == nil {
				s.depth--
				if r["moved"] == false {
					o.Trace("    zurück ohne Seitenwechsel")
				}
			}
		default:
			s.follow(ctx, page)
		}
	}
	s.summary(start)
	return true, nil
}

// zeit meldet die Zeiten einer Seite.
func (s *session) zeit(z Zeit) {
	s.readEnd = time.Now()
	s.trace("    Zeit: %s", z)
	if s.o.OnZeit != nil {
		s.o.OnZeit(z)
	}
}

func (s *session) summary(start time.Time) {
	s.o.Log("Sitzung beendet nach %s: %d Seiten (%d geblättert), %d Videos, %d Suchen (%d auf Seiten), %d verlassen, %d Captchas, %d Spiele, %d Karten, %d „Zustimmen oder Abo“, Tabs: %d neu, %d im Hintergrund, %d gewechselt, %d neu geladen, %d abgebrochen", time.Since(start).Round(time.Second), s.pages, s.paged, s.videos, s.searches+s.siteSearches, s.siteSearches, s.blocked, s.captchas, s.games, s.maps, s.walls, s.newTabs, s.bgOpened, s.bgSwitched, s.reloads, s.aborted)
}

// closeLaunch schließt das Startfenster dieser Sitzung (Park-Seite seit launched). Es kann der
// Erweiterung kurz nach dem Start noch unbekannt sein: bis zu 3 s nachfassen. Von außen per i3
// lässt Brave sich das Fenster nicht schließen.
func closeLaunch(srv *bridge.Server, launched int64) float64 {
	closed := 0.0
	for i := 0; i < 6 && closed == 0; i++ {
		if i > 0 {
			time.Sleep(500 * time.Millisecond)
		}
		if c, err := srv.Call("closeOthers", map[string]any{"since": launched}, 10*time.Second); err == nil {
			closed, _ = c["closed"].(float64)
		}
	}
	return closed
}

// Fehler, bei denen der Daemon die Sitzung einfach ausfallen lässt.
var (
	ErrNoBrave = errors.New("Brave läuft nicht")
	ErrNoVirt  = errors.New("virtueller Monitor fehlt")
)

// BraveRunning meldet, ob Brave läuft.
func BraveRunning() bool { return exec.Command("pgrep", "-x", "brave").Run() == nil }

type pageInfo struct {
	safety.Page
	Visibility string
	Links      []link
	Next       string  // <link rel="next"> aus dem Seitenkopf (nur Hinweis)
	Game       bool    // große Spielfläche (Canvas/iframe), F-N7
	Challenge  bool    // Captcha im großen iframe (DataDome, hCaptcha …), 7.4
	BlockPage  string  // Meldung einer Sperrseite („blocked by network security“), 7.4
	Doc        float64 // performance.timeOrigin: gleich = dasselbe Dokument (Ansicht), 0 = unbekannt
}

type link struct {
	Href, Text, Rel string
	Ort             string // „fuss“ (Fußzeile), „nav“ (Kopf, Menü) oder leer (Inhalt)
}

// page liest die aktuelle Seite. Seiten wie YouTube laden ihre Inhalte nach: Gibt es kaum
// Inhaltslinks, liest sias nach einer kurzen Pause noch einmal.
func (s *session) page() (pageInfo, error) {
	pi, err := s.readPage()
	if err != nil || contentLinks(pi) >= 5 {
		return pi, err
	}
	// Spielflächen (F-N7) ändern beim Laden ihre Größe: einmal erkannt, gilt die Seite als Spiel.
	game := pi.Game
	for i := 0; i < 2; i++ {
		time.Sleep(time.Duration(vorgaben.SpielNachsehenMs+s.rng.IntN(vorgaben.SpielNachsehenSpanneMs)) * time.Millisecond)
		p2, err := s.readPage()
		if err != nil {
			break
		}
		game = game || p2.Game
		pi = p2
		// Noch ganz leer (Spiele, Single-Page-Apps): ein drittes Mal lesen.
		if len(p2.Links) > 0 || game {
			break
		}
	}
	pi.Game = game
	return pi, nil
}

// contentLinks zählt Links mit längerem Text (Artikel-, Thread-, Videotitel).
func contentLinks(pi pageInfo) int {
	n := 0
	for _, l := range pi.Links {
		if len(l.Text) > 15 {
			n++
		}
	}
	return n
}

func (s *session) readPage() (pageInfo, error) {
	lr, err := s.srv.Call("links", map[string]any{"tabId": s.tab}, 20*time.Second)
	if err != nil {
		return pageInfo{}, err
	}
	return s.parsePage(lr), nil
}

// parsePage wertet die Antwort der Erweiterung auf „links“ aus.
func (s *session) parsePage(lr map[string]any) pageInfo {
	str := func(k string) string { v, _ := lr[k].(string); return v }
	pi := pageInfo{Page: safety.Page{URL: str("url"), Title: str("title"), H1: str("h1"), Rating: str("rating")}, Visibility: str("visibility"), Next: str("next")}
	pi.Game, _ = lr["game"].(bool)
	pi.Game = pi.Game && s.gameContext(pi)
	// Ergebnisseiten von Suchmaschinen sind nie Spiele (Brave Search zeigte bei „io spiele“ eine
	// große Fläche, 07.12.2026).
	if u, err := url.Parse(pi.URL); err == nil && s.f.IsSearchHost(u.Hostname()) {
		pi.Game = false
	}
	pi.Challenge, _ = lr["challenge"].(bool)
	pi.Doc, _ = lr["doc"].(float64)
	pi.BlockPage, _ = lr["blockpage"].(string)
	ls, _ := lr["links"].([]any)
	for _, l := range ls {
		m, _ := l.(map[string]any)
		h, _ := m["href"].(string)
		t, _ := m["text"].(string)
		r, _ := m["rel"].(string)
		o, _ := m["ort"].(string)
		pi.Links = append(pi.Links, link{Href: h, Text: t, Rel: r, Ort: o})
	}
	// Sperrseiten sind karg; ein kurzer Beitrag über „Access denied“ hat Navigation und Links.
	// Ausnahme: Bot-Prüfungen über dem Inhalt (YouTube) – die Seite darunter kann voller Links sein.
	if len(pi.Links) >= 10 && !botCheck(pi.BlockPage) {
		pi.BlockPage = ""
	}
	return pi
}

// navigate prüft das Ziel und ruft es auf. false: gesperrt oder Rate-Limit.
func (s *session) navigate(target string) bool {
	if s.avoided(target) {
		s.o.Trace("    gemieden (Captcha): %s", shortURL(target))
		return false
	}
	if err := s.f.CheckURL(target); err != nil {
		s.o.Trace("    nicht aufgerufen (%v): %s", err, shortURL(target))
		return false
	}
	if err := s.f.Take(target, time.Now()); err != nil {
		s.o.Trace("    später (%v): %s", err, shortURL(target))
		return false
	}
	s.load(target, false)
	s.started = true
	return true
}

// navigateNew: wie navigate, aber ein Einstieg oder eine Suche öffnet manchmal einen neuen Tab,
// sobald schon eine Seite offen ist. Im selben Tab steht der Besuch ohne Herkunft in der
// History (fresh), im neuen Tab als Link von einer anderen Seite – NeuerTabEinstieg hält beide im
// Verhältnis wie bei dir (getippte Aufrufe kann eine Erweiterung nicht erzeugen).
func (s *session) navigateNew(target string) bool {
	// Von einer Ergebnisseite aus nicht: Im neuen Tab stünde sie als Herkunft in der History, als
	// wäre ein Treffer geöffnet worden (Test 12.12.2026). Bei dir kommt nach einer Suche ohne
	// Treffer ein getippter Aufruf, und der hat keine Herkunft.
	newTab := s.started && !s.onResults && s.rng.Float64() < s.o.Mix.NeuerTabEinstieg
	if s.avoided(target) || s.f.CheckURL(target) != nil {
		return s.navigate(target) // meldet den Grund
	}
	if err := s.f.Take(target, time.Now()); err != nil {
		s.o.Trace("    später (%v): %s", err, shortURL(target))
		return false
	}
	if newTab {
		if ok, loaded := s.openNewTab(target, false); ok || loaded {
			return ok
		}
	}
	s.load(target, true)
	s.started = true
	return true
}

// load ruft target im aktuellen Tab auf. fresh: ohne die vorige Seite als Herkunft – Einstiege und
// Suchen aus der Adressleiste. Bis 12.12.2026 standen sie als Link von der vorigen Seite in der
// History: mindestens 11 der 22 „Links auf andere Websites“ waren solche Aufrufe, und ein Einstieg
// nach einer Suche zählte als geöffneter Treffer.
func (s *session) load(target string, fresh bool) {
	s.arrived = time.Now()
	_, _ = s.srv.Call("navigate", map[string]any{"tabId": s.tab, "url": target, "fresh": fresh}, 45*time.Second)
}

// recover: kurz innehalten (wie ein Mensch vor einer Fehlerseite), dann neu einsteigen. Die
// Pause verhindert, dass wiederholte Fehler zu schnellen Folgeaufrufen führen.
func (s *session) recover(ctx context.Context) error {
	if err := sleep(ctx, time.Duration(vorgaben.InnehaltenMs+s.rng.IntN(vorgaben.InnehaltenSpanneMs))*time.Millisecond, s.checkStop); err != nil {
		return err
	}
	s.entry()
	return nil
}

// entry: neuer Einstieg über eine Startseite.
func (s *session) entry() {
	for i := 0; i < 5; i++ {
		seed := "https://" + s.pickSeed()
		if s.navigateNew(seed) {
			s.depth, s.tabRoot = 0, 0
			s.paging = 0
			s.o.Trace("    neuer Einstieg: %s", seed)
			return
		}
	}
}

// resultPage: Ergebnisseite einer Suchmaschine (nicht deren Startseite).
func (s *session) resultPage(raw string) bool {
	u, err := url.Parse(raw)
	return err == nil && s.f.IsSearchHost(u.Hostname()) && u.Query().Get("q") != ""
}

// afterSearch: Wie bei dir führt nur ein Teil der Suchen zu einem Treffer; oft folgt gleich die
// nächste Suche oder etwas ganz anderes (die Antwort stand schon auf der Ergebnisseite).
func (s *session) afterSearch(ctx context.Context, pg pageInfo) {
	switch {
	case s.rng.Float64() < s.o.Mix.Treffer:
		s.follow(ctx, pg)
	case s.rng.Float64() < s.o.Mix.Erneut:
		s.o.Trace("    sucht gleich weiter")
		s.search(ctx)
	default:
		s.o.Trace("    Antwort gelesen, etwas anderes")
		s.entry()
	}
}

// follow folgt einem passenden Link der aktuellen Seite, sonst neuer Einstieg.
func (s *session) follow(ctx context.Context, pg pageInfo) {
	onSearch := false
	if u, err := url.Parse(pg.URL); err == nil {
		onSearch = s.f.IsSearchHost(u.Hostname())
	}
	s.paging, s.pageRun = 0, false
	if open, _, _ := s.tabRates(); s.rng.Float64() < open {
		s.openBackground(pg, onSearch)
	}
	for i := 0; i < 3; i++ {
		next := chooseLink(s.rng, s.p, s.topic, s.f, pg, onSearch)
		if next == "" {
			break
		}
		if s.avoided(next) || s.inBackground(next) {
			continue
		}
		if !s.take(ctx, next) {
			if s.checkStop(ctx) != nil {
				return
			}
			continue
		}
		ok, loaded := false, false
		if s.rng.Float64() < s.newTabRate(pg.URL, next) {
			ok, loaded = s.openNewTab(next, true)
		}
		if ok {
			s.trace("    in neuem Tab")
		} else if loaded || !s.clickTo(next) {
			return // abgebrochen, wieder auf der alten Seite
		}
		s.depth++
		s.o.Trace("    → %s", shortURL(next))
		return
	}
	// Keine passende Verknüpfung: auf der Seite suchen, sonst neu einsteigen.
	allowed := 0
	for _, l := range pg.Links {
		if s.f.CheckLink(l.Href, l.Text, l.Rel) == nil {
			allowed++
		}
	}
	s.trace("    kein passender Link (%d Links, %d erlaubt, %d mit Titel)", len(pg.Links), allowed, contentLinks(pg))
	if !s.siteSearch(ctx, pg) {
		s.entry()
	}
}

// take bucht einen Aufruf beim Host. Fehlt nur noch etwas Mindestabstand (schneller Weiterklick,
// Hintergrund-Tab beim selben Host), liest die Persona genau so lange weiter.
func (s *session) take(ctx context.Context, next string) bool {
	return s.settle(ctx, next) && s.f.Take(next, time.Now()) == nil
}

// settle wartet einen kurzen Rest des Mindestabstands ab. false: zu lang, Zeitfenster voll oder
// gestoppt.
func (s *session) settle(ctx context.Context, next string) bool {
	d, ok := s.f.Wait(next, time.Now())
	if !ok || d > vorgaben.MaxTakeWait {
		return false
	}
	return d <= 0 || sleep(ctx, d+time.Duration(vorgaben.ReaktionMs+s.rng.IntN(vorgaben.ReaktionSpanneMs))*time.Millisecond, s.checkStop) == nil
}

// readingSince: ab wann die Lesezeit der aktuellen Seite läuft. Dein Verlauf misst ab dem
// Erscheinen der Seite, also samt Laden; sias zählte bis 12.12.2026 erst ab dem fertigen Einlesen
// und war dadurch je Seite mehrere Sekunden zu langsam. Höchstens vorgaben.MaxLoadCredit wird angerechnet:
// Auf eine sehr langsame Seite wartet auch ein Mensch, bevor er liest.
func (s *session) readingSince(now time.Time) time.Time {
	t := s.arrived
	s.arrived = time.Time{}
	if t.IsZero() || t.After(now) {
		return now
	}
	if now.Sub(t) > vorgaben.MaxLoadCredit {
		return now.Add(-vorgaben.MaxLoadCredit)
	}
	return t
}

// clickTo folgt next per Klick auf den Link. Wechselt die Seite danach nicht (Klick von
// Router oder Overlay geschluckt), ruft sias das Ziel direkt auf – sonst bliebe die Sitzung
// auf derselben Seite hängen. false: Laden abgebrochen, wieder auf der alten Seite.
func (s *session) clickTo(next string) bool {
	if s.swallows(s.cur) {
		// Kein Klick, der wieder ins Leere ginge; der Aufruf trägt die Seite als Herkunft wie ein Link.
		s.load(next, false)
		return true
	}
	s.arrived = time.Now().Add(vorgaben.ClickLag)
	cr, err := s.srv.Call("click", map[string]any{"tabId": s.tab, "href": next, "timeout": s.patience()}, 45*time.Second)
	if err == nil && cr["navigated"] == true {
		if cr["loaded"] == false {
			// Lädt zu lange: zurück, wie ein ungeduldiger Mensch (F-N4, Abbruch während des Ladens).
			s.aborted++
			s.trace("    lädt zu lange – zurück")
			_, _ = s.srv.Call("back", map[string]any{"tabId": s.tab}, 45*time.Second)
			return false
		}
		return true
	}
	if err == nil && cr["clicked"] == true {
		s.trace("    Klick ohne Seitenwechsel – direkt aufgerufen")
		s.swallowed(s.cur)
	}
	_, _ = s.srv.Call("navigate", map[string]any{"tabId": s.tab, "url": next}, 45*time.Second)
	return true
}

// search sucht bei einer Suchmaschine der Persona: über die Adressleiste (Ergebnisseite direkt)
// oder getippt im Suchfeld der Seite – im Verhältnis aus deiner Kalibrierung.
func (s *session) search(ctx context.Context) {
	m := s.pickEngine()
	// Gleich die nächste Suche: den Mindestabstand abwarten, sonst würde daraus ein Einstieg.
	if m != "" && !s.settle(ctx, "https://"+m+"/") && s.checkStop(ctx) != nil {
		return
	}
	if m != "" && s.rng.Float64() < s.o.Mix.Omnibox {
		if q := s.pickQuery(); q != "" && s.navigateNew(OmniboxURL(m, q)) {
			s.searches++
			s.depth, s.tabRoot = 0, 0
			s.o.Trace("    Adressleiste: %q bei %s", q, m)
			return
		}
	}
	if m == "" || !s.navigateNew("https://"+m+"/") {
		s.entry()
		return
	}
	s.typeSearch(ctx, m)
}

// typeSearch tippt auf der geladenen Startseite der Suchmaschine engine (Schlüssel aus der
// Persona) eine Anfrage und schickt sie ab. Scheitert das, wird engine für den Rest der
// Sitzung gemieden.
func (s *session) typeSearch(ctx context.Context, engine string) {
	pg, err := s.page()
	host := ""
	if err == nil {
		if u, e := url.Parse(pg.URL); e == nil {
			host = u.Hostname()
		}
	}
	if err != nil || !s.f.IsSearchHost(host) {
		// z. B. Zustimmungsseite (consent.google.com), von der Positivliste blockiert
		s.badMach[engine] = true
		s.o.Trace("    Suchmaschine %s nicht nutzbar (gelandet auf %q)", engine, host)
		s.entry()
		return
	}
	q := s.pickQuery()
	if q == "" {
		s.entry()
		return
	}
	keys := typing.Plan(s.rng, q, typing.Default)
	tr, err := s.srv.Call("type", map[string]any{"tabId": s.tab, "keys": keys, "submit": true}, 120*time.Second)
	// Die Ergebnisseite erscheint erst jetzt; die Uhr lief noch ab der Startseite der Suchmaschine,
	// die Persona verließ die Ergebnisse nach 0 s (12.12.2026).
	s.arrived = time.Now()
	if err != nil || tr["found"] != true {
		s.o.Trace("    kein Suchfeld gefunden (%v)", err)
		s.badMach[engine] = true
		s.entry()
		return
	}
	s.searches++
	s.depth, s.tabRoot = 0, 0
	s.o.Trace("    getippt: %q (%d Tasten, %v Vorschlags-Anfragen, abgeschickt %v)", q, len(keys), tr["suggest"], tr["submitted"])
	stuck, sent := false, s.arrived
	if tr["submitted"] == true {
		// Abgeschickt, aber noch auf der Startseite (Google lud am 07.12.2026 einmal nicht weiter)?
		_ = sleep(ctx, 1500*time.Millisecond, s.checkStop)
		if p2, err := s.readPage(); err == nil && searchHome(p2.URL) {
			stuck = true
			s.o.Trace("    Ergebnisseite nicht geladen – direkt aufgerufen")
		}
	}
	if tr["submitted"] == true && !stuck {
		// Das Abschicken ist ein eigener Aufruf der Suchmaschine: Ohne ihn folgte die nächste Suche
		// manchmal schon nach 2 s (F-X4).
		s.f.Note("https://"+host+"/", sent)
	}
	if tr["submitted"] != true || stuck {
		// Kein GET-Suchformular gefunden oder hängen geblieben: Ergebnisseite direkt aufrufen.
		path := "/search?q="
		if strings.Contains(host, "duckduckgo") {
			path = "/?q="
		}
		s.navigate("https://" + host + path + url.QueryEscape(q))
	}
}

// OmniboxURL bildet die Adresse, die Brave bei einer Suche aus der Adressleiste aufruft
// (Suchvorlagen aus Brave; Vorschläge in der Adressleiste sind wie in deinem Profil aus).
// Google: q, oq, sourceid, ie in dieser Reihenfolge – so auch in deinem Verlauf.
func OmniboxURL(engine, q string) string {
	e := url.QueryEscape(q)
	switch engine {
	case "www.google.com":
		return "https://www.google.com/search?q=" + e + "&oq=" + e + "&sourceid=chrome&ie=UTF-8"
	case "search.brave.com":
		return "https://search.brave.com/search?q=" + e + "&source=desktop"
	case "duckduckgo.com":
		return "https://duckduckgo.com/?q=" + e + "&t=brave"
	}
	return "https://" + engine + "/search?q=" + e
}

func (s *session) checkStop(ctx context.Context) error {
	if err := checkStop(ctx); err != nil {
		return err
	}
	if s.o.Stop != nil {
		return s.o.Stop()
	}
	return nil
}

func checkStop(ctx context.Context) error {
	if ctx.Err() != nil {
		return ctx.Err()
	}
	st, err := state.Load()
	if err != nil {
		return err
	}
	if !st.Active(time.Now()) {
		return ErrStopped
	}
	return nil
}

// ErrStopped: Kill-Switch oder Pause während der Sitzung.
var ErrStopped = errors.New("sias ist aus oder pausiert — Sitzung abgebrochen")

func sleep(ctx context.Context, d time.Duration, check func(context.Context) error) error {
	t := time.NewTimer(d)
	defer t.Stop()
	tick := time.NewTicker(2 * time.Second)
	defer tick.Stop()
	for {
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-t.C:
			return nil
		case <-tick.C:
			if err := check(ctx); err != nil {
				return err
			}
		}
	}
}

// readTime: Zeit auf einer Seite samt Scrollen, aus der Kalibrierung; ohne sie dwellTime.
// Artikel, Threads und Buchseiten etwas länger als andere Seiten: Der gemessene Median umfasst
// beide, bei dir sind tiefe Seiten 1,2-mal so lange vorn wie flache (12.12.2026).
//
// Ansicht: Die Seite wechselte nur ihre Ansicht (dasselbe Dokument). Brave rechnet deren Zeit dem
// ersten Besuch zu; eine volle Lesezeit je Ansicht machte daraus 30–60 s (13.12.2026: sias 58 s,
// du 18 s je Seite mit Ansichten). Dann gilt die eigene, kurze Zeit je Ansicht.
func (s *session) readTime(pg pageInfo, view bool) time.Duration {
	if a := s.o.Mix.Ansicht; view && a.Median > 0 {
		scale := s.o.DwellScale
		if scale <= 0 {
			scale = 1
		}
		sec := a.Median * math.Exp(a.Sigma*s.rng.NormFloat64())
		return time.Duration(min(max(sec, vorgaben.LeseMin), vorgaben.LeseMax) * scale * float64(time.Second))
	}
	f := s.dwellFactor(pg)
	typ, k := calibrate.TypSeite, vorgaben.LeseFaktorSeite
	switch f {
	case vorgaben.DwellSearch:
		typ, k = calibrate.TypSuche, 1
	case vorgaben.DwellHome:
		typ, k = calibrate.TypStart, 1
	case vorgaben.DwellArticle:
		k = vorgaben.LeseFaktorArtikel
	}
	l := s.o.Mix.Lesezeit[typ]
	if l.Median <= 0 {
		return dwellTime(s.rng, s.o.DwellScale*f)
	}
	scale := s.o.DwellScale
	if scale <= 0 {
		scale = 1
	}
	sec := l.Median * k * math.Exp(l.Sigma*s.rng.NormFloat64())
	return time.Duration(min(max(sec, vorgaben.LeseMin), vorgaben.LeseMax) * scale * float64(time.Second))
}

// view: page zeigt dasselbe Dokument wie die zuletzt gelesene Seite in diesem Tab, also nur eine
// neue Ansicht (Klick in einer Web-App, Adresse per Skript geändert). Merkt sich das Dokument.
func (s *session) view(pg pageInfo) bool {
	if s.docs == nil {
		s.docs = map[string]float64{}
	}
	k := fmt.Sprint(s.tab)
	same := pg.Doc != 0 && s.docs[k] == pg.Doc
	s.docs[k] = pg.Doc
	if same {
		s.trace("    Ansicht derselben Seite (ohne neues Laden)")
	} else if pg.Doc == 0 {
		s.trace("    Dokument unbekannt (Erweiterung meldet kein timeOrigin)")
	}
	return same
}

// pause: meist 0, sonst eine Pause von Minuten (Log-Normal um den Median der Kalibrierung).
func (s *session) pause() time.Duration {
	if s.o.Mix.Pause <= 0 || s.rng.Float64() >= s.o.Mix.Pause {
		return 0
	}
	scale := s.o.DwellScale
	if scale <= 0 {
		scale = 1
	}
	sec := s.o.Mix.PauseSek * math.Exp(vorgaben.PauseSigma*s.rng.NormFloat64())
	return time.Duration(min(max(sec, calibrate.PauseAb.Seconds()), vorgaben.PauseLaengeMax) * scale * float64(time.Second))
}

// dwellTime: Log-Normal-Verteilung (vorgaben.Dwell*) – Vorgabe ohne Kalibrierung. Die Verweildauer der
// Tabelle visits ist durch Tabs, Weiterleitungen und Reloads verzerrt und wird nicht übernommen.
func dwellTime(rng *rand.Rand, scale float64) time.Duration {
	if scale <= 0 {
		scale = 1
	}
	sec := math.Exp(math.Log(vorgaben.DwellMedian) + vorgaben.DwellSigma*rng.NormFloat64())
	sec = math.Min(math.Max(sec, vorgaben.DwellMin), vorgaben.DwellMax) * scale
	return time.Duration(sec * float64(time.Second))
}

// Seitentypen (F-N2): Ergebnisseiten werden überflogen, Start- und Übersichtsseiten kurz
// gemustert, Artikel, Threads und Buchseiten gelesen (Faktoren: vorgaben.Dwell*).

// dwellFactor schätzt den Seitentyp aus Adresse und Titel.
func (s *session) dwellFactor(pg pageInfo) float64 {
	u, err := url.Parse(pg.URL)
	if err != nil {
		return 1
	}
	if s.f != nil && s.f.IsSearchHost(u.Hostname()) {
		return vorgaben.DwellSearch
	}
	path := strings.Trim(u.Path, "/")
	if path == "" || path == "index.html" || path == "index.php" {
		return vorgaben.DwellHome
	}
	// Tiefe Pfade mit sprechendem Titel: Artikel, Thread, Buchseite.
	if strings.Count(path, "/") >= 1 && len([]rune(pg.Title)) >= 30 {
		return vorgaben.DwellArticle
	}
	return 1
}

// pickSeed wählt eine Startseite aus dem Bereich, in dem die Sitzung gerade ist (area), bei
// aktiver Entdeckung manchmal eine zugelassene neue Domain.
func (s *session) pickSeed() string {
	i := s.area(false)
	if h := s.pickDiscovered(i); h != "" {
		return h + "/"
	}
	b := s.p.Bereiche[i]
	// Lieblingsseiten mit langsamer Drift (F-D4, F-P3) statt Gleichverteilung.
	var total float64
	ws := make([]float64, len(b.Seiten))
	for j, x := range b.Seiten {
		if !s.avoided("https://" + x) {
			ws[j] = seedWeight(s.p, b.Name, x, s.now)
		}
		total += ws[j]
	}
	if total == 0 {
		return b.Seiten[s.rng.IntN(len(b.Seiten))] // alle gemieden: navigate lehnt ab, neuer Versuch
	}
	r := s.rng.Float64() * total
	for j, w := range ws {
		if r -= w; r <= 0 {
			return b.Seiten[j]
		}
	}
	return b.Seiten[len(b.Seiten)-1]
}

// pickEngine wählt eine Suchmaschine nach Gewicht, ohne die in dieser Sitzung gescheiterten.
func (s *session) pickEngine() string {
	var total float64
	for m, w := range s.p.Persona.Suchmaschinen {
		if !s.badMach[m] {
			total += w
		}
	}
	if total == 0 {
		return ""
	}
	x := s.rng.Float64() * total
	var last string
	for _, m := range sortedKeys(s.p.Persona.Suchmaschinen) {
		if s.badMach[m] {
			continue
		}
		last = m
		x -= s.p.Persona.Suchmaschinen[m]
		if x <= 0 {
			return m
		}
	}
	return last
}

// pickQuery wählt einen Suchbegriff: Bereich wie bei area (nur Bereiche mit Suchen), Sprache
// nach dem Sprachprofil der Persona (nur Sprachen, für die der Bereich Begriffe hat).
func (s *session) pickQuery() string {
	// Dieselbe Anfrage zweimal in einer Sitzung wirkt maschinell: bis zu 8 Versuche.
	var q string
	for i := 0; i < 8; i++ {
		if q = s.pickQueryOnce(); q == "" || !s.usedQ[q] {
			break
		}
	}
	if q != "" {
		if s.usedQ == nil {
			s.usedQ = map[string]bool{}
		}
		s.usedQ[q] = true
	}
	return q
}

func (s *session) pickQueryOnce() string {
	prevArea, prevLang := s.qArea, s.qLang
	i := s.qFixed
	if i < 0 || i >= len(s.p.Bereiche) || len(s.p.Bereiche[i].Suchen) == 0 {
		i = s.area(true)
	}
	if i < 0 {
		return ""
	}
	s.qArea = i
	b := s.p.Bereiche[i]
	var lt float64
	langs := sortedKeys(b.Suchen)
	for _, l := range langs {
		lt += s.p.Persona.Sprachen[l] + 0.01
	}
	y := s.rng.Float64() * lt
	lang := langs[len(langs)-1]
	for _, l := range langs {
		y -= s.p.Persona.Sprachen[l] + 0.01
		if y <= 0 {
			lang = l
			break
		}
	}
	// Mehrsprachig nachsuchen (F-P9): Bleibt die Suche im selben Bereich, wechselt sie manchmal die
	// Sprache – erst arabisch, dann dasselbe Thema auf Englisch –, wie mehrsprachige Menschen.
	if i == prevArea && lang == prevLang && s.rng.Float64() < vorgaben.CrossLang {
		if l := s.otherLang(langs, lang); l != "" {
			s.trace("    nachsuchen auf %s statt %s", l, lang)
			lang = l
		}
	}
	s.qLang = lang
	// Mit Begriffs-Gedächtnis: manchmal ein gelernter Begriff, manchmal abgewandelt (F-D2, F-P4).
	if d := s.queryStore(); d != nil {
		now := time.Now()
		if s.rng.Float64() < vorgaben.LearnedQueryShare {
			if q := d.PickQuery(s.rng, b.Name, lang, now); q != "" {
				return discover.Vary(s.rng, q, lang, vorgaben.VaryLearned, now)
			}
		}
		if qs := b.Suchen[lang]; len(qs) > 0 {
			return discover.Vary(s.rng, qs[s.rng.IntN(len(qs))], lang, vorgaben.VaryFixed, now)
		}
		return ""
	}
	qs := b.Suchen[lang]
	if len(qs) == 0 {
		return ""
	}
	return qs[s.rng.IntN(len(qs))]
}

// otherLang wählt eine andere Sprache des Bereichs nach dem Sprachprofil der Persona; nur Sprachen
// mit mindestens 10 % Anteil, sonst "".
func (s *session) otherLang(langs []string, cur string) string {
	var cands []string
	var total float64
	for _, l := range langs {
		if w := s.p.Persona.Sprachen[l]; l != cur && w >= vorgaben.SpracheMin {
			cands = append(cands, l)
			total += w
		}
	}
	if len(cands) == 0 {
		return ""
	}
	x := s.rng.Float64() * total
	for _, l := range cands {
		x -= s.p.Persona.Sprachen[l]
		if x <= 0 {
			return l
		}
	}
	return cands[len(cands)-1]
}

func sortedKeys[V any](m map[string]V) []string {
	ks := make([]string, 0, len(m))
	for k := range m {
		ks = append(ks, k)
	}
	for i := 1; i < len(ks); i++ {
		for j := i; j > 0 && ks[j] < ks[j-1]; j-- {
			ks[j], ks[j-1] = ks[j-1], ks[j]
		}
	}
	return ks
}

// chooseLink wählt einen sichtbaren Link, den der Safety-Filter erlaubt, und bevorzugt Links,
// deren Text oder URL zu den Themen der Persona passt, vor allem zu denen des Sitzungsbereichs
// topic (Index in p.Bereiche; -1 = keiner). Auf Ergebnisseiten einer Suchmaschine
// nur Treffer außerhalb der Suchmaschine.
func chooseLink(rng *rand.Rand, p *persona.Persona, topic int, f *safety.Filter, pg pageInfo, onSearch bool) string {
	// Themen des Sitzungsbereichs zählen stark, die übrigen Bereiche der Persona schwach.
	type thema struct {
		wort string
		w    float64
	}
	var themen []thema
	for i, b := range p.Bereiche {
		w := vorgaben.ThemaGewicht
		if i == topic {
			w = vorgaben.ThemaGewichtSitzung
		}
		for _, t := range b.Themen {
			if t != "" {
				themen = append(themen, thema{strings.ToLower(t), w})
			}
		}
	}
	type cand struct {
		href string
		w    float64
	}
	var cs []cand
	var total float64
	cur := strings.SplitN(pg.URL, "#", 2)[0]
	for _, l := range pg.Links {
		h := strings.SplitN(l.Href, "#", 2)[0]
		// „…#“ ist eine Schaltfläche, kein Ziel (music.youtube.com, 12.12.2026).
		if h == cur || variantOf(h, cur) || strings.HasSuffix(l.Href, "#") {
			continue
		}
		if f.CheckLink(l.Href, l.Text, l.Rel) != nil {
			continue
		}
		if onSearch {
			if u, err := url.Parse(l.Href); err != nil || f.IsSearchHost(u.Hostname()) {
				continue
			}
		}
		lower := strings.ToLower(l.Href + " " + l.Text)
		w := 1.0
		if len(l.Text) > vorgaben.LinkTitelAb {
			w += vorgaben.LinkTitel // Artikel-/Thread-Titel eher als Icons
		}
		for _, t := range themen {
			if themeHit(lower, t.wort) {
				w += t.w
			}
		}
		w *= navWeight(l.Href, pg.URL) * placeWeight(l)
		if !readable(l.Text, p.Persona.Sprachen) {
			w *= vorgaben.LinkUnlesbar // „Українська“ für eine deutsch-englische Persona (07.12.2026)
		}
		cs = append(cs, cand{l.Href, w})
		total += w
	}
	if len(cs) == 0 {
		return ""
	}
	x := rng.Float64() * total
	for _, c := range cs {
		x -= c.w
		if x <= 0 {
			return c.href
		}
	}
	return cs[len(cs)-1].href
}

func shortURL(s string) string {
	if len(s) > 100 {
		return s[:100] + "…"
	}
	return s
}

// ProfileDirFor sucht den Brave-Profilordner zum Anzeigenamen.
func ProfileDirFor(profiles map[string]string, name string) (string, error) {
	for dir, n := range profiles {
		if n == name {
			return dir, nil
		}
	}
	return "", fmt.Errorf("Brave-Profil %q nicht gefunden (sias profile create …)", name)
}

// searchHome: Startseite einer Suchmaschine ohne Suchanfrage in der Adresse.
func searchHome(raw string) bool {
	u, err := url.Parse(raw)
	if err != nil {
		return false
	}
	p := strings.Trim(u.Path, "/")
	return (p == "" || p == "webhp") && u.Query().Get("q") == ""
}
