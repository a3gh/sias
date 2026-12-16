// Package drive runs a persona's session in the real Brave (stage S2): entry via a start page
// or typed search, reading (scrolling, dwelling), following links, going back.
// The daemon (sias run) and the test session (sias drive) use the same flow.
//
// Every target passes the safety filter (internal/safety) beforehand, every loaded page once
// more afterwards (final URL after redirects, title). In addition the extension enforces the
// allow list in the browser.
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

	"sias/internal/behavior"
	"sias/internal/bridge"
	"sias/internal/calibrate"
	"sias/internal/defaults"
	"sias/internal/discover"
	"sias/internal/persona"
	"sias/internal/safety"
	"sias/internal/state"
	"sias/internal/typing"
	"sias/internal/wm"
)

type Options struct {
	BraveBin   string
	ProfileDir string // e.g. "Profile 1"
	// BraveArgs: test only – own Brave instance (--user-data-dir=… and --profile-directory=…);
	// sias may start it, never your Brave.
	BraveArgs    []string
	Steps        int           // number of pages; 0 = Duration only
	Duration     time.Duration // session duration; 0 = Steps only
	DwellScale   float64       // 1 = realistic; < 1 shortens waits for tests
	I3Config     string        // path of the i3 configuration (rule for noise windows)
	Virt         bool          // put windows on the virtual monitor instead of leaving them in the scratchpad
	BlocklistDir string        // optional block lists
	Mix          Mix
	// Start: test only – entry via this start page of the persona (host[/path] as in the file);
	// its area becomes the session topic.
	Start string
	// Log: operational messages without URLs, titles or search terms (end up in the journal).
	Log func(format string, a ...any)
	// Trace: details with URLs – only for tests (sias drive) or explicitly -debug.
	Trace func(format string, a ...any)
	// Stop: additional abort condition, e.g. user no longer active in mode parallel.
	Stop func() error
	// OnPage: after every page read (budget count).
	OnPage func()
	// OnVideo: estimated bytes after every watched video (budget count).
	OnVideo func(bytes int64)
	// OnTiming: where the time on a page went – numbers only, no addresses.
	OnTiming func(Timing)
	// LowVideo: true = videos in 360p instead of 480p (e.g. when the daily budget runs short).
	LowVideo func() bool
	Rand     *rand.Rand
	// Now: test only – point in time for the drift (F-P3); empty = now.
	Now time.Time
	// SeedCheck: test instance only – visit every start page once and report the result.
	SeedCheck bool
	// Harvest: test instance only – search these queries once each and report the results pages
	// (persona generator, G3); nothing else happens in the session.
	Harvest   []HarvestQuery
	OnHarvest func(HarvestResult)
	// OnSeed: with SeedCheck, the result of every start page (status as in the log, see SeedVerdict).
	OnSeed func(page, status string)
	// TabTest: test only – background tabs, switching and reloading much more often (F-N4).
	TabTest bool
	// MapsTest: test only – a Maps trip right at the start and often afterwards.
	MapsTest bool
	// OnCaptcha: after every detected captcha or block page (count, acceptance 10.7).
	OnCaptcha func()
	// Avoid: hosts avoided for now (captcha/block page in earlier sessions).
	Avoid map[string]time.Time
	// OnAvoid: a host showed a captcha or block page – avoid it across sessions.
	OnAvoid func(host string)
	// Discovery: discovery memory (F-D1–F-D7); nil = start pages only (default).
	// The caller loads and saves it.
	Discovery *discover.Store
	// Queries: memory only for learned search terms (F-D2, F-P4), also without discovery. New
	// domains are never added that way. With active discovery its memory applies.
	Queries *discover.Store
}

// Mix: shares of the actions after reading a page; the rest follows a link.
type Mix struct {
	Search float64 // new search (typed)
	Entry  float64 // new entry via a start page (typed/bookmark)
	Back   float64 // back
	// StartSearch: share of sessions that start with a search instead of a start page.
	StartSearch float64
	// Omnibox: share of searches via the address bar (results page directly, without typing in
	// the page's search field and thus without suggestion requests); the rest types in the page
	// form.
	Omnibox float64
	// New tabs: share of links to the same site (NewTabSame) and to another site
	// (NewTabOther) opened in a new tab, and of entries and searches once a page is already
	// open (NewTabEntry).
	NewTabSame  float64
	NewTabOther float64
	NewTabEntry float64
	// MapsShare: share of sessions with a Maps trip; MapsViews: median of the map views per trip
	// (only personas with places).
	MapsShare float64
	MapsViews float64
	// reading time per page type (calibrate.TypePage, TypeSearch, TypeStart); median 0 = default.
	ReadTime [3]ReadTime
	// View: time on a new view within the same page (web apps, the address changes without a
	// new load); median 0 = like a page.
	View ReadTime
	// Pause: share of pages after which the persona does nothing for minutes, and median of the
	// pause in seconds (only from the calibration; together with the short reading time).
	Pause    float64
	PauseSec float64
	// After a search: open a result; otherwise search again right away with Again, otherwise
	// something else. Hits 0 = without calibration, the shares above apply.
	Hits  float64
	Again float64
}

// ReadTime: log-normal distribution of the time on a page, scrolling included.
type ReadTime struct{ Median, Sigma float64 }

// DefaultMix applies without calibration.
var DefaultMix = Mix{Search: 0.06, Entry: 0.10, Back: 0.06, StartSearch: 0.25, Omnibox: 0.5,
	NewTabSame: 0.6, NewTabOther: 0.25, NewTabEntry: 0.25,
	MapsShare: 0.15, MapsViews: 15}

// MixFromStats takes from the calibration only the ratios of the transition kinds
// (form/search, typed/bookmark), limited to plausible ranges.
func MixFromStats(st calibrate.Stats) Mix {
	m := DefaultMix
	if st.Visits == 0 {
		return m
	}
	u := st.Transitions
	m.Search = clamp(u["formular"]+u["suche_adressleiste"], defaults.SearchMin, defaults.SearchMax)
	m.Entry = clamp(u["getippt"]+u["lesezeichen"], defaults.EntryMin, defaults.EntryMax)
	if t := u["formular"] + u["suche_adressleiste"]; t > 0 {
		m.Omnibox = clamp(u["suche_adressleiste"]/t, defaults.OmniboxMin, defaults.OmniboxMax)
	}
	// New tabs (12.12.2026, your history): links to the same site 43 % in a new tab, to another
	// site 64 %.
	if st.LinksSame >= defaults.MinLinksTab {
		m.NewTabSame = clamp(st.NewTabSame, defaults.NewTabSameMin, defaults.NewTabMax)
	}
	if st.LinksOther >= defaults.MinLinksTab {
		m.NewTabOther = clamp(st.NewTabOther, defaults.NewTabMin, defaults.NewTabMax)
	}
	if st.LinksNoOrigin >= defaults.MinLinksTab {
		m.NewTabEntry = clamp(st.NewTabEntry, defaults.NewTabMin, defaults.NewTabMax)
	}
	// Reading time from the foreground time. Start pages often simply stay open for you (90 %:
	// 396 s) – median and spread are therefore limited.
	for kind, q := range map[int]calibrate.Quantile{calibrate.TypePage: st.ReadTimePage, calibrate.TypeSearch: st.ReadTimeSearch, calibrate.TypeStart: st.ReadTimeStart} {
		if st.ReadTimeN[kind] >= defaults.MinLinksTab && q.P10 > 0 && q.P90 > q.P10 {
			m.ReadTime[kind] = ReadTime{Median: clamp(q.P50, defaults.ReadTimeMedianMin, defaults.ReadTimeMedianMax), Sigma: clamp(math.Log(q.P90/q.P10)/2.563, defaults.ReadTimeSigmaMin, defaults.ReadTimeSigmaMax)}
		}
	}
	// views within a page (13.12.2026, your history: median 4 s, 90 % below 2 min).
	if q := st.View; st.ViewN >= defaults.MinLinksTab && q.P10 > 0 && q.P90 > q.P10 {
		m.View = ReadTime{Median: clamp(q.P50, defaults.ViewMedianMin, defaults.ViewMedianMax), Sigma: clamp(math.Log(q.P90/q.P10)/2.563, defaults.ViewSigmaMin, defaults.ViewSigmaMax)}
	}
	if m.ReadTime[calibrate.TypePage].Median > 0 && st.PausesSec.P50 > 0 {
		m.Pause = clamp(defaults.PauseShare*st.PausesShare, 0, defaults.PauseMax)
		m.PauseSec = clamp(st.PausesSec.P50, calibrate.PauseFrom.Seconds(), defaults.PauseMedianMax)
	}
	// Searches (12.12.2026, your history): Search applies to pages that are not results pages;
	// follow-up searches come in via Again and are taken out here.
	if st.SearchN >= defaults.MinLinksTab && st.SearchShare < 1 {
		m.Hits, m.Again = clamp(st.SearchHit, defaults.HitsMin, defaults.HitsMax), clamp(st.SearchAgain, 0, defaults.AgainMax)
		streak := (1 - m.Hits) * m.Again
		m.Search = clamp(st.SearchShare*(1-streak)/(1-st.SearchShare), defaults.SearchMin, defaults.SearchMax)
	}
	// Maps (11.12.2026, your history): 26 % of sessions, median 21 views per trip.
	if st.Sessions >= defaults.MinSessionsMaps {
		m.MapsShare = clamp(st.MapSessions, 0, defaults.MapsShareMax)
		if st.MapViews.P50 > 0 {
			m.MapsViews = clamp(st.MapViews.P50, defaults.MapsViewsMin, defaults.MapsViewsMax)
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
	arrived      time.Time // since when the current page is visible (roughly); empty = unknown
	started      bool      // a page is already loaded in the tab (new tabs possible afterwards)
	depth        int
	tabRoot      int             // depth of the first page in the current tab: there is no "back" before it
	badMach      map[string]bool // search engines (key from the persona) that failed in this session
	searches     int
	pages        int
	blocked      int
	topic        int                // index of this session's main area (topic cluster, spec 6)
	paging       int                // remaining pages of the current paging run
	pageRun      bool               // a paging run is going on or just ended
	usedQ        map[string]bool    // search terms of this session
	paged        int                // paged pages (summary)
	videos       int                // watched videos
	siteSearches int                // searches within pages
	seenVideo    map[string]bool    // pages whose video already ran
	consented    map[string]bool    // hosts on which the cookie banner was already checked
	start        time.Time          // start of the session
	qArea        int                // area of the last search (learned terms F-D2, follow-up searches F-P9)
	qLang        string             // language of the last search (F-P9)
	qFixed       int                // area fixed for the next search (site search); -1 = free
	captchas     int                // captchas in this session
	now          time.Time          // session start (drift, F-P3)
	areaW        []float64          // weights of the areas with drift
	wall         bool               // last consent was "accept or subscribe"
	walls        int                // pages left because of it
	maps         int                // Maps trips
	mapsPlan     int                // 0 = not decided yet, 1 = trip planned, -1 = none
	played       map[string]bool    // sites on which a game was already played
	games        int                // game pages the persona lingered on (F-N7)
	avoid        map[string]bool    // hosts with a captcha: do not visit again in this session
	bg           []bgTab            // background tabs (F-N4), oldest first
	cur          string             // address of the page read last
	swallow      map[string]bool    // sites that swallow clicks (games, web apps)
	docs         map[string]float64 // tab → document (performance.timeOrigin) of the page read last
	onResults    bool               // the page read last is a results page
	readEnd      time.Time          // end of reading the previous page (Timing.Weg)
	moved        bool               // active tab vanished, switched to another one (tabEvents)
	skipCount    bool               // next page read already counted when it was opened
	bgOpened     int
	bgSwitched   int
	newTabs      int // links, entries and searches in a new tab
	reloads      int
	aborted      int
}

// Run runs a session. It ends after Steps/Duration, and at once on ctx abort, kill switch or
// pause; in every case the extension's windows are closed.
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
	if !wm.RuleInstalled(o.I3Config, bridge.ParkTitle()) {
		return fmt.Errorf("i3-Regel fehlt in %s (siehe README: Rausch-Fenster)", o.I3Config)
	}
	// If Brave is not running, the call below would start Brave itself – with the park page on the
	// main process's command line, visible to anyone reading the process list, and in sias's
	// cgroup (sias kill would take your Brave down too).
	if len(o.BraveArgs) == 0 && !BraveRunning() {
		return ErrNoBrave
	}
	if o.Virt && !wm.VirtReady() {
		return fmt.Errorf("%w: Workspace %q liegt nicht auf %q", ErrNoVirt, wm.VirtWorkspace(), wm.VirtOutput())
	}

	srv, err := bridge.Listen()
	if err != nil {
		return err
	}
	launched := time.Now().UnixMilli() // token of this session's start windows (park.html?t=…)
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
	// Whatever happens: do not leave start windows with a park page opened by this session hidden
	// behind.
	defer func() {
		if n := wm.KillNewParks(before, "Brave-browser", bridge.ParkTitle()); n > 0 {
			logf("%d zurückgebliebene(s) Startfenster geschlossen", n)
		}
	}()
	// Open the profile: if Brave is already running, this only opens a window of the profile in
	// the existing process (--new-window: otherwise the park page lands as a tab in an open window
	// of the profile, which Brave brings to the front); the extension wakes up and connects. The
	// park page (fixed title) makes i3 hide the window at once.
	launch := func() error {
		park := fmt.Sprintf("chrome-extension://%s/park.html?t=%d", bridge.ExtensionID(), launched)
		args := []string{"--profile-directory=" + o.ProfileDir}
		if len(o.BraveArgs) > 0 {
			args = o.BraveArgs
		}
		cmd := exec.Command(o.BraveBin, append(args, "--new-window", park)...)
		if err := cmd.Start(); err != nil {
			return err
		}
		go func() { _ = cmd.Wait() }() // if it starts the test instance, the instance keeps running
		return nil
	}
	if err := launch(); err != nil {
		return err
	}
	// Only the extension in whose profile this session's park page is open is accepted – other
	// noise profiles with the same extension may sign on as well. Older builds (without profile
	// token) only in order to reload them.
	ours := func(h bridge.Hello) bool { return h.HasPark(launched) }
	h, err := srv.WaitHello(30*time.Second, func(h bridge.Hello) bool {
		return ours(h) || (h.Token == "" && h.Build != bridge.ExtensionBuild)
	})
	if err != nil {
		return err
	}
	if h.Build != bridge.ExtensionBuild {
		logf("Erweiterung veraltet (Build %d, erwartet %d) — lade neu", h.Build, bridge.ExtensionBuild)
		// Close the start window first: after the reload the extension no longer knows it, and it
		// would stay behind as an orphaned window.
		if closeLaunch(srv, launched) == 0 {
			logf("Startfenster vor dem Neuladen nicht gefunden")
		}
		_, _ = srv.Call("reload", nil, 5*time.Second)
		// Open the profile again: the new park page ties the sign-on unambiguously to this profile.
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
					startSearch = false // results page directly, nothing to type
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
		// Shortly after the extension reloaded this occasionally fails ("No tab with id").
		time.Sleep(1500 * time.Millisecond)
		if r, err = srv.Call("open", map[string]any{"url": first, "allow": f.AllowedHosts()}, 45*time.Second); err != nil {
			return err
		}
	}
	s.tab = r["tabId"]
	s.started = true
	win := r["windowId"]
	o.Trace("Startfenster geschlossen: %v", closeLaunch(srv, launched))
	// Clean up leftovers of earlier sessions (empty windows, e.g. after a hard abort).
	if c, err := srv.Call("closeOthers", map[string]any{"since": launched, "orphans": true}, 10*time.Second); err == nil {
		if n, _ := c["closed"].(float64); n > 0 {
			logf("%v verwaiste(s) Fenster geschlossen", n)
		}
	}
	var hidden []int64 // X windows of this session (for emergencies: show them to the user)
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
	if len(o.Harvest) > 0 {
		logf("Suchernte für %s: %d Suche(n)", p.Persona.ID, len(o.Harvest))
		s.harvest(ctx)
		_, _ = srv.Call("close", map[string]any{"windowId": win}, 10*time.Second)
		return nil
	}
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

// tabEvents processes the extension's messages. true: end the session (last tab gone or
// foreign tab in the noise window; show then makes it visible). s.moved: the active tab
// vanished, sias is now in another one.
func (s *session) tabEvents(show func() int) bool {
	o, srv, logf := s.o, s.srv, s.o.Log
	s.moved = false
	for {
		select {
		case ev := <-srv.Events():
			if e := ev["event"]; e == "tabGone" || e == "tabReplaced" {
				// Tabs closed by sias itself report too; only the active one matters.
				if e == "tabReplaced" || ev["tabId"] == s.tab {
					o.Trace("    Erweiterung: %v", ev)
				}
				if e == "tabReplaced" && ev["removed"] == s.tab {
					s.tab = ev["added"]
				}
				// Active tab gone (closed by Brave or the page): switch to an open background tab, otherwise
				// end the session – every further command would go nowhere (11.12.2026: 20 entries onto a
				// dead tab).
				if e == "tabGone" && ev["tabId"] == s.tab {
					if len(s.bg) == 0 {
						logf("Tab der Sitzung geschlossen – Sitzung beendet")
						return true
					}
					s.tab, s.bg = s.bg[0].id, s.bg[1:]
					s.depth, s.tabRoot, s.paging, s.pageRun = 0, 0, 0, false
					s.skipCount, s.moved = true, true // already counted when opened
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

// loop: read, decide, go on – until Steps/Duration are reached (done), the session is stopped
// (err) or foreign reports its end.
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
		z := Timing{Loading: -1}
		top := time.Now()
		if !s.arrived.IsZero() {
			z.Loading = max(top.Sub(s.arrived), 0)
		}
		if !s.readEnd.IsZero() {
			z.Gap = max(top.Sub(s.readEnd)-max(z.Loading, 0), 0)
			s.readEnd = time.Time{}
		}
		page, err := s.page()
		z.ReadIn = time.Since(top)
		if errors.Is(err, bridge.ErrLost) {
			s.summary(start)
			return false, err
		}
		if err != nil {
			// page not readable (load error, blocked by the allow list): new entry.
			o.Trace("[%d] Seite nicht lesbar: %v", step, err)
			if err := s.recover(ctx); err != nil {
				s.summary(start)
				return false, err
			}
			continue
		}
		kind := s.captchaOf(page)
		if kind == "Cloudflare" || kind == "Titel" {
			// A real browser gets through waiting walls ("Just a moment …") by itself after seconds: wait
			// like a human, click nothing (7.4).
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

		// Answer the cookie banner once per host (7.4); then read the page again.
		mark := time.Now()
		if s.consent(page.URL) {
			continue
		}
		z.Banner = time.Since(mark)
		// "Accept or subscribe" for a persona that declines: leave the page, avoid the host for this
		// session (decision 07.12.2026).
		if s.wall {
			s.leaveWall(page.URL)
			o.Trace("    Zustimmen oder Abo – Persona lehnt ab, verlässt die Seite")
			if err := s.recover(ctx); err != nil {
				s.summary(start)
				return false, err
			}
			continue
		}
		// watch a video or read (scroll and dwell)
		// Loading, reading in, the banner check and the video check count towards the reading time:
		// the page is in front all the while (14.12.2026: 30 s banner check before 19 s of reading).
		t0 := s.readingSince(mark)
		view := s.view(page)
		mark = time.Now()
		// If the session ends in the middle of the page, the started part counts (13.12.2026: a page
		// stayed in front for 325 s without a measurement).
		abort := func(err error) {
			z.Total, z.Abort = time.Since(t0), err.Error()
			s.timing(z)
		}
		watched, err := s.watch(ctx, page.URL)
		z.Video = time.Since(mark)
		if err != nil {
			abort(err)
			s.summary(start)
			return false, err
		}
		if !watched && s.wantPlay(page) {
			z.Kind = "spiel"
			if err := s.play(ctx, start); err != nil {
				abort(err)
				s.summary(start)
				return false, err
			}
		} else if watched {
			z.Kind = "video"
			// afterwards scroll briefly below the video (comments, recommendations)
			_, _ = srv.Call("scroll", map[string]any{"tabId": s.tab, "steps": defaults.ScrollVideoMin + s.rng.IntN(defaults.ScrollVideoSpan), "minDelay": behavior.Get().ScrollMinDelayMs, "maxDelay": behavior.Get().ScrollMaxDelayMs}, 60*time.Second)
		} else {
			// Scrolling is part of the reading time: short glances barely scroll, long ones up to seven
			// times.
			d := s.readTime(page, view)
			z.Kind, z.Plan = "lesen", d
			if view {
				z.Kind = "ansicht"
			}
			// If the time is almost up, the persona does not scroll at all (quick click onwards).
			if rest := d - time.Since(t0) - time.Second; rest > defaults.ScrollFrom {
				steps := min(max(int(rest.Seconds()/defaults.ScrollEverySec), 1), defaults.ScrollMaxMin+s.rng.IntN(defaults.ScrollMaxSpan))
				mark = time.Now()
				_, _ = srv.Call("scroll", map[string]any{"tabId": s.tab, "steps": steps, "minDelay": behavior.Get().ScrollMinDelayMs, "maxDelay": behavior.Get().ScrollMaxDelayMs}, 60*time.Second)
				z.Scrolling = time.Since(mark)
			}
			// A good second still passes until the next click (pageClick, new tab).
			d = max(d-time.Since(t0)-time.Second, 300*time.Millisecond)
			if p := s.pause(); p > 0 {
				o.Trace("    Pause: %s", p.Round(time.Second))
				// The calibrated value is the whole gap to the next page, including reading
				// (12.12.2026: 5 min reading + 5 min pause).
				d = max(d, p)
				z.Pause = p
			}
			if o.Duration > 0 {
				// do not linger beyond the end of the session
				d = min(d, max(o.Duration-time.Since(start), 3*time.Second))
			}
			if err := sleep(ctx, d, s.checkStop); err != nil {
				abort(err)
				s.summary(start)
				return false, err
			}
		}
		z.Total = time.Since(t0)
		s.timing(z)
		if foreign() {
			return false, nil
		}

		if s.moved {
			continue // page's links belong to the vanished tab
		}
		s.onResults, s.cur = s.resultPage(page.URL), page.URL

		if next := s.wantPage(page); next != "" && s.turnPage(ctx, next) {
			continue
		}
		// search within the page (mostly the YouTube start page, otherwise occasionally).
		if pu, err := url.Parse(page.URL); err == nil {
			if y := s.rng.Float64(); (searchFirst(pu) && y < behavior.Get().SiteSearchStart) || y < behavior.Get().SiteSearchRate {
				if s.siteSearch(ctx, page) {
					continue
				}
			}
		}
		// Tabs (F-N4): switch to a background tab or rarely reload.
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
		if o.Mix.Hits > 0 && s.resultPage(page.URL) {
			s.afterSearch(ctx, page)
			continue
		}
		x := s.rng.Float64()
		switch {
		case x < o.Mix.Search:
			s.search(ctx)
		case x < o.Mix.Search+o.Mix.Entry || s.depth >= max(1, p.Discovery.MaxDepth):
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

// timing reports the times of a page.
func (s *session) timing(z Timing) {
	s.readEnd = time.Now()
	s.trace("    Zeit: %s", z)
	if s.o.OnTiming != nil {
		s.o.OnTiming(z)
	}
}

func (s *session) summary(start time.Time) {
	s.o.Log("Sitzung beendet nach %s: %d Seiten (%d geblättert), %d Videos, %d Suchen (%d auf Seiten), %d verlassen, %d Captchas, %d Spiele, %d Karten, %d „Zustimmen oder Abo“, Tabs: %d neu, %d im Hintergrund, %d gewechselt, %d neu geladen, %d abgebrochen", time.Since(start).Round(time.Second), s.pages, s.paged, s.videos, s.searches+s.siteSearches, s.siteSearches, s.blocked, s.captchas, s.games, s.maps, s.walls, s.newTabs, s.bgOpened, s.bgSwitched, s.reloads, s.aborted)
}

// closeLaunch closes this session's start window (park page since launched). Shortly after
// the start the extension may not know it yet: retry for up to 3 s. Brave does not let the
// window be closed from outside via i3.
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

// Errors on which the daemon simply skips the session.
var (
	ErrNoBrave = errors.New("Brave läuft nicht")
	ErrNoVirt  = errors.New("virtueller Monitor fehlt")
)

// BraveRunning reports whether Brave is running.
func BraveRunning() bool { return exec.Command("pgrep", "-x", "brave").Run() == nil }

type pageInfo struct {
	safety.Page
	Visibility string
	Links      []link
	Next       string  // <link rel="next"> from the page head (hint only)
	Game       bool    // large play area (canvas/iframe), F-N7
	Challenge  bool    // captcha in a large iframe (DataDome, hCaptcha …), 7.4
	BlockPage  string  // message of a block page ("blocked by network security"), 7.4
	Doc        float64 // performance.timeOrigin: equal = same document (view), 0 = unknown
}

type link struct {
	Href, Text, Rel string
	Place           string // "fuss" (footer), "nav" (header, menu) or empty (content)
}

// page reads the current page. Pages like YouTube load their content later: if there are
// hardly any content links, sias reads again after a short pause.
func (s *session) page() (pageInfo, error) {
	pi, err := s.readPage()
	if err != nil || contentLinks(pi) >= 5 {
		return pi, err
	}
	// Play areas (F-N7) change their size while loading: once detected, the page counts as a game.
	game := pi.Game
	for i := 0; i < 2; i++ {
		time.Sleep(time.Duration(defaults.GameCheckMs+s.rng.IntN(defaults.GameCheckSpanMs)) * time.Millisecond)
		p2, err := s.readPage()
		if err != nil {
			break
		}
		game = game || p2.Game
		pi = p2
		// Still completely empty (games, single-page apps): read a third time.
		if len(p2.Links) > 0 || game {
			break
		}
	}
	pi.Game = game
	return pi, nil
}

// contentLinks counts links with longer text (article, thread, video titles).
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

// parsePage evaluates the extension's answer to "links".
func (s *session) parsePage(lr map[string]any) pageInfo {
	str := func(k string) string { v, _ := lr[k].(string); return v }
	pi := pageInfo{Page: safety.Page{URL: str("url"), Title: str("title"), H1: str("h1"), Rating: str("rating")}, Visibility: str("visibility"), Next: str("next")}
	pi.Game, _ = lr["game"].(bool)
	pi.Game = pi.Game && s.gameContext(pi)
	// Results pages of search engines are never games (Brave Search showed a large area for
	// "io spiele", 07.12.2026).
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
		pi.Links = append(pi.Links, link{Href: h, Text: t, Rel: r, Place: o})
	}
	// Block pages are sparse; a short post about "Access denied" has navigation and links.
	// Exception: bot checks above the content (YouTube) – the page underneath may be full of links.
	if len(pi.Links) >= 10 && !botCheck(pi.BlockPage) {
		pi.BlockPage = ""
	}
	return pi
}

// navigate checks the target and visits it. false: blocked or rate limit.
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

// navigateNew: like navigate, but an entry or a search sometimes opens a new tab once a page
// is already open. In the same tab the visit appears without origin in the history (fresh),
// in a new tab as a link from another page – NewTabEntry keeps both in the same ratio as
// yours (an extension cannot produce typed visits).
func (s *session) navigateNew(target string) bool {
	// Not from a results page: in a new tab it would appear as origin in the history, as if a
	// result had been opened (test 12.12.2026). For you, a search without a result is followed by
	// a typed visit, and that has no origin.
	newTab := s.started && !s.onResults && s.rng.Float64() < s.o.Mix.NewTabEntry
	if s.avoided(target) || s.f.CheckURL(target) != nil {
		return s.navigate(target) // reports the reason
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

// load visits target in the current tab. fresh: without the previous page as origin – entries
// and searches from the address bar. Until 12.12.2026 they appeared in the history as a link
// from the previous page: at least 11 of the 22 "links to other sites" were such visits, and
// an entry after a search counted as an opened result.
func (s *session) load(target string, fresh bool) {
	s.arrived = time.Now()
	_, _ = s.srv.Call("navigate", map[string]any{"tabId": s.tab, "url": target, "fresh": fresh}, 45*time.Second)
}

// recover: pause briefly (like a human in front of an error page), then a new entry. The pause
// keeps repeated errors from causing rapid follow-up visits.
func (s *session) recover(ctx context.Context) error {
	if err := sleep(ctx, time.Duration(defaults.HesitateMs+s.rng.IntN(defaults.HesitateSpanMs))*time.Millisecond, s.checkStop); err != nil {
		return err
	}
	s.entry()
	return nil
}

// entry: new entry via a start page.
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

// resultPage: results page of a search engine (not its start page).
func (s *session) resultPage(raw string) bool {
	u, err := url.Parse(raw)
	return err == nil && s.f.IsSearchHost(u.Hostname()) && u.Query().Get("q") != ""
}

// afterSearch: as for you, only part of the searches lead to a result; often the next search
// follows directly or something entirely different (the answer was already on the results
// page).
func (s *session) afterSearch(ctx context.Context, pg pageInfo) {
	switch {
	case s.rng.Float64() < s.o.Mix.Hits:
		s.follow(ctx, pg)
	case s.rng.Float64() < s.o.Mix.Again:
		s.o.Trace("    sucht gleich weiter")
		s.search(ctx)
	default:
		s.o.Trace("    Antwort gelesen, etwas anderes")
		s.entry()
	}
}

// follow follows a suitable link of the current page, otherwise a new entry.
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
			return // aborted, back on the old page
		}
		s.depth++
		s.o.Trace("    → %s", shortURL(next))
		return
	}
	// No suitable link: search on the site, otherwise a new entry.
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

// take books a visit with the host. If only a little of the minimum gap is missing (quick
// click onwards, background tab on the same host), the persona reads exactly that much longer.
func (s *session) take(ctx context.Context, next string) bool {
	return s.settle(ctx, next) && s.f.Take(next, time.Now()) == nil
}

// settle waits out a short remainder of the minimum gap. false: too long, time window full or
// stopped.
func (s *session) settle(ctx context.Context, next string) bool {
	d, ok := s.f.Wait(next, time.Now())
	if !ok || d > defaults.MaxTakeWait {
		return false
	}
	return d <= 0 || sleep(ctx, d+time.Duration(behavior.Get().ReactionMs+s.rng.IntN(behavior.Get().ReactionSpanMs))*time.Millisecond, s.checkStop) == nil
}

// readingSince: from when the reading time of the current page runs. Your history measures
// from the moment the page appears, i.e. including loading; until 12.12.2026 sias only counted
// from the finished reading in and was thus several seconds too slow per page. At most
// defaults.MaxLoadCredit is credited: a human also waits for a very slow page before reading.
func (s *session) readingSince(now time.Time) time.Time {
	t := s.arrived
	s.arrived = time.Time{}
	if t.IsZero() || t.After(now) {
		return now
	}
	if now.Sub(t) > defaults.MaxLoadCredit {
		return now.Add(-defaults.MaxLoadCredit)
	}
	return t
}

// clickTo follows next by clicking the link. If the page does not change afterwards (click
// swallowed by a router or overlay), sias visits the target directly – otherwise the session
// would get stuck on the same page. false: loading aborted, back on the old page.
func (s *session) clickTo(next string) bool {
	if s.swallows(s.cur) {
		// No click that would go nowhere again; the visit carries the page as origin like a link.
		s.load(next, false)
		return true
	}
	s.arrived = time.Now().Add(defaults.ClickLag)
	cr, err := s.srv.Call("click", map[string]any{"tabId": s.tab, "href": next, "timeout": s.patience()}, 45*time.Second)
	if err == nil && cr["navigated"] == true {
		if cr["loaded"] == false {
			// Loads too long: back, like an impatient human (F-N4, abort while loading).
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

// search searches with one of the persona's search engines: via the address bar (results page
// directly) or typed into the page's search field – in the ratio from your calibration.
func (s *session) search(ctx context.Context) {
	m := s.pickEngine()
	// Directly the next search: wait out the minimum gap, otherwise it would become an entry.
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

// typeSearch types a query on the loaded start page of search engine engine (key from the
// persona) and submits it. If that fails, engine is avoided for the rest of the session.
func (s *session) typeSearch(ctx context.Context, engine string) {
	pg, err := s.page()
	host := ""
	if err == nil {
		if u, e := url.Parse(pg.URL); e == nil {
			host = u.Hostname()
		}
	}
	if err != nil || !s.f.IsSearchHost(host) {
		// e.g. consent page (consent.google.com), blocked by the allow list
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
	keys := typing.Plan(s.rng, q, typing.Default())
	tr, err := s.srv.Call("type", map[string]any{"tabId": s.tab, "keys": keys, "submit": true}, 120*time.Second)
	// The results page only appears now; the clock was still running from the search engine's
	// start page, and the persona left the results after 0 s (12.12.2026).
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
		// Submitted, but still on the start page (Google once did not load further on 07.12.2026)?
		_ = sleep(ctx, 1500*time.Millisecond, s.checkStop)
		if p2, err := s.readPage(); err == nil && searchHome(p2.URL) {
			stuck = true
			s.o.Trace("    Ergebnisseite nicht geladen – direkt aufgerufen")
		}
	}
	if tr["submitted"] == true && !stuck {
		// Submitting is a visit to the search engine of its own: without it the next search
		// sometimes followed after just 2 s (F-X4).
		s.f.Note("https://"+host+"/", sent)
	}
	if tr["submitted"] != true || stuck {
		// No GET search form found or stuck: visit the results page directly.
		path := "/search?q="
		if strings.Contains(host, "duckduckgo") {
			path = "/?q="
		}
		s.navigate("https://" + host + path + url.QueryEscape(q))
	}
}

// OmniboxURL builds the address Brave visits for a search from the address bar (search
// templates from Brave; suggestions in the address bar are off as in your profile).
// Google: q, oq, sourceid, ie in this order – as in your history.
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

// ErrStopped: kill switch or pause during the session.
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

// readTime: time on a page including scrolling, from the calibration; without it dwellTime.
// Articles, threads and book pages a little longer than other pages: the measured median
// covers both, for you deep pages are in front 1.2 times as long as shallow ones (12.12.2026).
//
// View: the page only switched its view (same document). Brave attributes their time to the
// first visit; a full reading time per view turned that into 30–60 s (13.12.2026: sias 58 s,
// you 18 s per page with views). Then the own, short time per view applies.
func (s *session) readTime(pg pageInfo, view bool) time.Duration {
	if a := s.o.Mix.View; view && a.Median > 0 {
		scale := s.o.DwellScale
		if scale <= 0 {
			scale = 1
		}
		sec := a.Median * math.Exp(a.Sigma*s.rng.NormFloat64())
		return time.Duration(min(max(sec, defaults.ReadMin), defaults.ReadMax) * scale * float64(time.Second))
	}
	f := s.dwellFactor(pg)
	kind, k := calibrate.TypePage, defaults.ReadFactorPage
	switch f {
	case defaults.DwellSearch:
		kind, k = calibrate.TypeSearch, 1
	case defaults.DwellHome:
		kind, k = calibrate.TypeStart, 1
	case defaults.DwellArticle:
		k = defaults.ReadFactorArticle
	}
	l := s.o.Mix.ReadTime[kind]
	if l.Median <= 0 {
		return dwellTime(s.rng, s.o.DwellScale*f)
	}
	scale := s.o.DwellScale
	if scale <= 0 {
		scale = 1
	}
	sec := l.Median * k * math.Exp(l.Sigma*s.rng.NormFloat64())
	return time.Duration(min(max(sec, defaults.ReadMin), defaults.ReadMax) * scale * float64(time.Second))
}

// view: page shows the same document as the page read last in this tab, i.e. only a new view
// (click in a web app, address changed by script). Remembers the document.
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

// pause: mostly 0, otherwise a pause of minutes (log-normal around the calibration's median).
func (s *session) pause() time.Duration {
	if s.o.Mix.Pause <= 0 || s.rng.Float64() >= s.o.Mix.Pause {
		return 0
	}
	scale := s.o.DwellScale
	if scale <= 0 {
		scale = 1
	}
	sec := s.o.Mix.PauseSec * math.Exp(defaults.PauseSigma*s.rng.NormFloat64())
	return time.Duration(min(max(sec, calibrate.PauseFrom.Seconds()), defaults.PauseLenMax) * scale * float64(time.Second))
}

// dwellTime: log-normal distribution (defaults.Dwell*) – default without calibration. The dwell
// time of the visits table is distorted by tabs, redirects and reloads and is not used.
func dwellTime(rng *rand.Rand, scale float64) time.Duration {
	if scale <= 0 {
		scale = 1
	}
	sec := math.Exp(math.Log(defaults.DwellMedian) + defaults.DwellSigma*rng.NormFloat64())
	sec = math.Min(math.Max(sec, defaults.DwellMin), defaults.DwellMax) * scale
	return time.Duration(sec * float64(time.Second))
}

// Page types (F-N2): results pages are skimmed, start and overview pages glanced over,
// articles, threads and book pages read (factors: defaults.Dwell*).

// dwellFactor estimates the page type from address and title.
func (s *session) dwellFactor(pg pageInfo) float64 {
	u, err := url.Parse(pg.URL)
	if err != nil {
		return 1
	}
	if s.f != nil && s.f.IsSearchHost(u.Hostname()) {
		return defaults.DwellSearch
	}
	path := strings.Trim(u.Path, "/")
	if path == "" || path == "index.html" || path == "index.php" {
		return defaults.DwellHome
	}
	// deep paths with a meaningful title: article, thread, book page.
	if strings.Count(path, "/") >= 1 && len([]rune(pg.Title)) >= 30 {
		return defaults.DwellArticle
	}
	return 1
}

// pickSeed picks a start page from the area the session is currently in (area), with active
// discovery sometimes an admitted new domain.
func (s *session) pickSeed() string {
	i := s.area(false)
	if h := s.pickDiscovered(i); h != "" {
		return h + "/"
	}
	b := s.p.Areas[i]
	// favourite pages with slow drift (F-D4, F-P3) instead of a uniform distribution.
	var total float64
	ws := make([]float64, len(b.Pages))
	for j, x := range b.Pages {
		if !s.avoided("https://" + x) {
			ws[j] = seedWeight(s.p, b.Name, x, s.now)
		}
		total += ws[j]
	}
	if total == 0 {
		return b.Pages[s.rng.IntN(len(b.Pages))] // all avoided: navigate refuses, next attempt
	}
	r := s.rng.Float64() * total
	for j, w := range ws {
		if r -= w; r <= 0 {
			return b.Pages[j]
		}
	}
	return b.Pages[len(b.Pages)-1]
}

// pickEngine picks a search engine by weight, without those that failed in this session.
func (s *session) pickEngine() string {
	var total float64
	for m, w := range s.p.Persona.SearchEngines {
		if !s.badMach[m] {
			total += w
		}
	}
	if total == 0 {
		return ""
	}
	x := s.rng.Float64() * total
	var last string
	for _, m := range sortedKeys(s.p.Persona.SearchEngines) {
		if s.badMach[m] {
			continue
		}
		last = m
		x -= s.p.Persona.SearchEngines[m]
		if x <= 0 {
			return m
		}
	}
	return last
}

// pickQuery picks a search term: area as in area (only areas with searches), language by the
// persona's language profile (only languages for which the area has terms).
func (s *session) pickQuery() string {
	// The same query twice in one session looks mechanical: up to 8 attempts.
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
	if i < 0 || i >= len(s.p.Areas) || len(s.p.Areas[i].Searches) == 0 {
		i = s.area(true)
	}
	if i < 0 {
		return ""
	}
	s.qArea = i
	b := s.p.Areas[i]
	var lt float64
	langs := sortedKeys(b.Searches)
	for _, l := range langs {
		lt += s.p.Persona.Languages[l] + 0.01
	}
	y := s.rng.Float64() * lt
	lang := langs[len(langs)-1]
	for _, l := range langs {
		y -= s.p.Persona.Languages[l] + 0.01
		if y <= 0 {
			lang = l
			break
		}
	}
	// Multilingual follow-up searches (F-P9): if the search stays in the same area, it sometimes
	// switches language – first Arabic, then the same topic in English – like multilingual people.
	if i == prevArea && lang == prevLang && s.rng.Float64() < behavior.Get().CrossLang {
		if l := s.otherLang(langs, lang); l != "" {
			s.trace("    nachsuchen auf %s statt %s", l, lang)
			lang = l
		}
	}
	s.qLang = lang
	// With a term memory: sometimes a learned term, sometimes varied (F-D2, F-P4).
	if d := s.queryStore(); d != nil {
		now := time.Now()
		if s.rng.Float64() < behavior.Get().LearnedQueryShare {
			if q := d.PickQuery(s.rng, b.Name, lang, now); q != "" {
				return discover.Vary(s.rng, q, lang, behavior.Get().VaryLearned, now)
			}
		}
		if qs := b.Searches[lang]; len(qs) > 0 {
			return discover.Vary(s.rng, qs[s.rng.IntN(len(qs))], lang, behavior.Get().VaryFixed, now)
		}
		return ""
	}
	qs := b.Searches[lang]
	if len(qs) == 0 {
		return ""
	}
	return qs[s.rng.IntN(len(qs))]
}

// otherLang picks another language of the area by the persona's language profile; only
// languages with at least 10 % share, otherwise "".
func (s *session) otherLang(langs []string, cur string) string {
	var cands []string
	var total float64
	for _, l := range langs {
		if w := s.p.Persona.Languages[l]; l != cur && w >= defaults.LangMin {
			cands = append(cands, l)
			total += w
		}
	}
	if len(cands) == 0 {
		return ""
	}
	x := s.rng.Float64() * total
	for _, l := range cands {
		x -= s.p.Persona.Languages[l]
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

// chooseLink picks a visible link the safety filter allows and prefers links whose text or
// URL fits the persona's topics, above all those of the session area topic (index in
// p.Areas; -1 = none). On a search engine's results page only results outside the search
// engine.
func chooseLink(rng *rand.Rand, p *persona.Persona, topic int, f *safety.Filter, pg pageInfo, onSearch bool) string {
	// Topics of the session area count strongly, the persona's other areas weakly.
	type topicWord struct {
		word string
		w    float64
	}
	var topics []topicWord
	for i, b := range p.Areas {
		w := defaults.TopicWeight
		if i == topic {
			w = defaults.TopicWeightSession
		}
		for _, t := range b.Topics {
			if t != "" {
				topics = append(topics, topicWord{strings.ToLower(t), w})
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
		// "…#" is a button, not a target (music.youtube.com, 12.12.2026).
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
		if len(l.Text) > defaults.LinkTitleFrom {
			w += behavior.Get().LinkTitle // article/thread titles rather than icons
		}
		for _, t := range topics {
			if themeHit(lower, t.word) {
				w += t.w
			}
		}
		w *= navWeight(l.Href, pg.URL) * placeWeight(l)
		if !readable(l.Text, p.Persona.Languages) {
			w *= defaults.LinkUnreadable // "Українська" for a German-English persona (07.12.2026)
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

// ProfileDirFor finds the Brave profile folder for the display name.
func ProfileDirFor(profiles map[string]string, name string) (string, error) {
	for dir, n := range profiles {
		if n == name {
			return dir, nil
		}
	}
	return "", fmt.Errorf("Brave-Profil %q nicht gefunden (sias profile create …)", name)
}

// searchHome: start page of a search engine without a query in the address.
func searchHome(raw string) bool {
	u, err := url.Parse(raw)
	if err != nil {
		return false
	}
	p := strings.Trim(u.Path, "/")
	return (p == "" || p == "webhp") && u.Query().Get("q") == ""
}
