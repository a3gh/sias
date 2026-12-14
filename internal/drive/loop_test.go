package drive

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"strings"
	"sync"
	"testing"
	"time"

	"sias/internal/bridge"
	"sias/internal/state"
)

// ext emulates the extension: it answers every command over the real socket. No Brave, no
// network; state and socket live in test folders.
type ext struct {
	conn net.Conn
	mu   sync.Mutex
	log  []ruf
	url  map[int]string                     // tab → address
	on   func(x *ext, c ruf) map[string]any // nil = default answer; {"fehler": …} = failed
}

// ruf: a command to the extension.
type ruf struct {
	cmd, ziel string
	tab       int
	fresh     bool // without origin
	create    bool // clickNew with an invisible link
	t         time.Time
}

func (x *ext) send(m map[string]any) {
	b, _ := json.Marshal(m)
	_, _ = x.conn.Write(append(b, '\n'))
}

// seite: answer to "links" – content with six links on the same site.
func seite(url string) map[string]any {
	var ls []any
	for _, n := range []string{"eins", "zwei", "drei", "vier", "fuenf", "sechs"} {
		ls = append(ls, map[string]any{"href": strings.TrimSuffix(url, "/") + "/" + n, "text": "Ein Beitrag mit langem Titel " + n})
	}
	return map[string]any{"url": url, "title": "Testseite", "visibility": "visible", "links": ls}
}

func (x *ext) serve() {
	sc := bufio.NewScanner(x.conn)
	sc.Buffer(make([]byte, 1<<20), 1<<20)
	for sc.Scan() {
		var m map[string]any
		_ = json.Unmarshal(sc.Bytes(), &m)
		c := ruf{t: time.Now()}
		c.cmd, _ = m["cmd"].(string)
		c.ziel, _ = m["href"].(string)
		if c.ziel == "" {
			c.ziel, _ = m["url"].(string)
		}
		tab, _ := m["tabId"].(float64)
		c.tab = int(tab)
		c.fresh, _ = m["fresh"].(bool)
		c.create, _ = m["create"].(bool)
		x.mu.Lock()
		x.log = append(x.log, c)
		x.mu.Unlock()
		var r map[string]any
		if x.on != nil {
			r = x.on(x, c)
		}
		if r == nil {
			switch c.cmd {
			case "links":
				r = seite(x.url[c.tab])
			case "navigate", "click":
				x.url[c.tab] = c.ziel
				r = map[string]any{"clicked": true, "navigated": true, "loaded": true}
			default:
				r = map[string]any{}
			}
		}
		a := map[string]any{"id": m["id"], "ok": r["fehler"] == nil, "error": r["fehler"]}
		for k, v := range r {
			a[k] = v
		}
		x.send(a)
	}
}

// aufrufe: commands that load a page.
func (x *ext) aufrufe() []ruf {
	x.mu.Lock()
	defer x.mu.Unlock()
	var out []ruf
	for _, c := range x.log {
		if c.cmd == "navigate" || c.cmd == "click" || c.cmd == "clickNew" {
			out = append(out, c)
		}
	}
	return out
}

// testSession: session with an emulated extension, tab 1 open on url.
func testSession(t *testing.T, url string, o Options, on func(*ext, ruf) map[string]any) (*session, *ext) {
	t.Helper()
	t.Setenv("XDG_RUNTIME_DIR", t.TempDir())
	t.Setenv("XDG_STATE_HOME", t.TempDir())
	if err := state.Save(state.State{Enabled: true}); err != nil {
		t.Fatal(err)
	}
	srv, err := bridge.Listen()
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(srv.Close)
	sp, _ := bridge.SocketPath()
	conn, err := net.Dial("unix", sp)
	if err != nil {
		t.Fatal(err)
	}
	x := &ext{conn: conn, url: map[int]string{1: url}, on: on}
	x.send(map[string]any{"event": "hello", "build": bridge.ExtensionBuild})
	if _, err := srv.WaitHello(3*time.Second, nil); err != nil {
		t.Fatal(err)
	}
	go x.serve()
	p, f, rng := setup(t)
	o.Rand = rng
	o.DwellScale = 0.001
	o.Log, o.Trace = t.Logf, t.Logf
	s := newSession(o, p, f, srv)
	s.tab, s.started = float64(1), true
	return s, x
}

const (
	seiteA = "https://www.heise.de/news"
	seiteB = "https://www.reddit.com/r/WebGames"
)

// The active tab vanishes while reading: afterwards sias reads the other tab and only clicks
// links that exist there; the page does not count twice.
func TestTabVerschwindet(t *testing.T) {
	gezaehlt, weg := 0, false
	s, x := testSession(t, seiteA, Options{Steps: 2, OnPage: func() { gezaehlt++ }}, func(x *ext, c ruf) map[string]any {
		if c.cmd == "video" && c.tab == 1 && !weg {
			weg = true
			x.send(map[string]any{"event": "tabGone", "tabId": 1})
		}
		return nil
	})
	x.url[2] = seiteB
	s.bg = []bgTab{{id: float64(2), url: seiteB}}
	done, err := s.loop(context.Background(), func() bool { return s.tabEvents(func() int { return 0 }) })
	if !done || err != nil {
		t.Fatalf("Sitzung: done=%v err=%v", done, err)
	}
	if s.tab != float64(2) {
		t.Errorf("aktiver Tab %v statt 2", s.tab)
	}
	for _, c := range x.aufrufe() {
		if c.tab != 2 || strings.HasPrefix(c.ziel, seiteA) {
			t.Errorf("%s auf Tab %d mit Link %s der verschwundenen Seite", c.cmd, c.tab, c.ziel)
		}
	}
	if gezaehlt != 1 {
		t.Errorf("%d Seiten gezählt statt 1 (der Hintergrund-Tab zählte schon beim Öffnen)", gezaehlt)
	}
}

// If the last tab is gone, the session ends without a further visit.
func TestLetzterTabVerschwindet(t *testing.T) {
	s, x := testSession(t, seiteA, Options{Steps: 5}, func(x *ext, c ruf) map[string]any {
		if c.cmd == "video" {
			x.send(map[string]any{"event": "tabGone", "tabId": 1})
		}
		return nil
	})
	done, err := s.loop(context.Background(), func() bool { return s.tabEvents(func() int { return 0 }) })
	if done || err != nil {
		t.Errorf("Sitzung lief weiter: done=%v err=%v", done, err)
	}
	if n := x.aufrufe(); len(n) != 0 {
		t.Errorf("Aufrufe nach dem letzten Tab: %v", n)
	}
}

// If switching to the new tab fails, the page is loaded anyway: do not visit it again (F-X4).
func TestWechselScheitert(t *testing.T) {
	on := func(x *ext, c ruf) map[string]any {
		switch c.cmd {
		case "clickNew":
			return map[string]any{"tabId": 5}
		case "switchTab":
			return map[string]any{"fehler": "No tab with id: 5"}
		}
		return nil
	}
	s, x := testSession(t, seiteA, Options{Mix: Mix{NeuerTabGleich: 1, NeuerTabFremd: 1, NeuerTabEinstieg: 1}}, on)
	pg, err := s.readPage()
	if err != nil {
		t.Fatal(err)
	}
	s.bg = []bgTab{{id: float64(8)}, {id: float64(9)}} // no extra background tab
	s.follow(context.Background(), pg)
	if n := x.aufrufe(); len(n) != 1 || n[0].cmd != "clickNew" {
		t.Errorf("Link: %v, erwartet genau ein clickNew", n)
	}
	if s.depth != 0 || s.tab != float64(1) {
		t.Errorf("Tiefe %d, Tab %v – sias ist noch auf der alten Seite", s.depth, s.tab)
	}
	if s.navigateNew("https://" + s.p.Bereiche[1].Seiten[0]) {
		t.Error("Einstieg gilt als gelungen")
	}
	if n := x.aufrufe(); len(n) != 2 || n[1].cmd != "clickNew" {
		t.Errorf("Einstieg: %v, erwartet genau ein weiteres clickNew", n)
	}
}

// If no new tab opens at all, not even via the invisible link, sias follows the link in the
// same tab – directly, since the site apparently swallows clicks.
func TestKeinNeuerTab(t *testing.T) {
	s, x := testSession(t, seiteA, Options{Mix: Mix{NeuerTabGleich: 1}}, nil)
	pg, _ := s.readPage()
	s.cur = pg.URL
	s.bg = []bgTab{{id: float64(8)}, {id: float64(9)}}
	s.follow(context.Background(), pg)
	n := x.aufrufe()
	if len(n) != 3 || n[0].cmd != "clickNew" || n[0].create || n[1].cmd != "clickNew" || !n[1].create ||
		n[2].cmd != "navigate" || n[2].fresh || n[0].ziel != n[2].ziel || n[1].ziel != n[2].ziel {
		t.Errorf("Aufrufe %v, erwartet clickNew, clickNew mit unsichtbarem Link, dann Aufruf desselben Links", n)
	}
}

// Stop while Maps is loading: the session ends without visiting anything else.
func TestStoppBeiMaps(t *testing.T) {
	var mu sync.Mutex
	gestoppt := false
	halt := errors.New("Wächter")
	s, x := testSession(t, seiteA, Options{Steps: 3, MapsTest: true, Stop: func() error {
		mu.Lock()
		defer mu.Unlock()
		if gestoppt {
			return halt
		}
		return nil
	}}, func(x *ext, c ruf) map[string]any {
		if c.cmd == "navigate" {
			mu.Lock()
			gestoppt = true
			mu.Unlock()
		}
		return nil
	})
	done, err := s.loop(context.Background(), func() bool { return false })
	if done || !errors.Is(err, halt) {
		t.Errorf("Sitzung: done=%v err=%v", done, err)
	}
	if n := x.aufrufe(); len(n) != 1 || !strings.Contains(n[0].ziel, "/maps/") {
		t.Errorf("Aufrufe %v, erwartet nur Maps", n)
	}
}

// After a typed search the next one waits out the minimum gap from the submit and does not
// fail.
func TestSucheNachSuche(t *testing.T) {
	s, x := testSession(t, "https://www.google.com/", Options{Mix: Mix{Omnibox: 1}}, func(x *ext, c ruf) map[string]any {
		if c.cmd == "type" {
			x.url[1] = "https://www.google.com/search?q=test"
			return map[string]any{"found": true, "submitted": true}
		}
		return nil
	})
	s.p.Persona.Suchmaschinen = map[string]float64{"www.google.com": 1}
	s.typeSearch(context.Background(), "www.google.com")
	s.search(context.Background())
	var ab time.Time
	x.mu.Lock()
	for _, c := range x.log {
		if c.cmd == "type" {
			ab = c.t
		}
	}
	x.mu.Unlock()
	n := x.aufrufe()
	if len(n) != 1 || !strings.Contains(n[0].ziel, "/search?q=") {
		t.Fatalf("Aufrufe %v, erwartet genau eine Suche", n)
	}
	if d := n[0].t.Sub(ab); d < 4*time.Second {
		t.Errorf("nächste Suche schon nach %s", d)
	}
}

// Entries come without the previous page as origin, links with it.
func TestEinstiegOhneHerkunft(t *testing.T) {
	s, x := testSession(t, seiteA, Options{Steps: 1}, nil)
	s.o.Mix.NeuerTabEinstieg = 0
	if !s.navigateNew("https://" + s.p.Bereiche[1].Seiten[0]) {
		t.Fatal("Einstieg nicht aufgerufen")
	}
	if a := x.aufrufe(); len(a) != 1 || a[0].cmd != "navigate" || !a[0].fresh {
		t.Errorf("Einstieg mit Herkunft: %+v", a)
	}
	// If the click on a link fails, the origin is kept for the direct visit.
	x.on = func(_ *ext, c ruf) map[string]any {
		if c.cmd == "click" {
			return map[string]any{"clicked": true, "navigated": false}
		}
		return nil
	}
	s.clickTo(seiteA + "/eins")
	if a := x.aufrufe(); len(a) != 3 || a[2].cmd != "navigate" || a[2].fresh {
		t.Errorf("Link ohne Herkunft: %+v", a)
	}
}

// Every page read reports its times.
func TestZeitJeSeite(t *testing.T) {
	var zs []Zeit
	s, _ := testSession(t, seiteA, Options{Steps: 2, OnZeit: func(z Zeit) { zs = append(zs, z) }}, nil)
	s.o.Mix = DefaultMix
	if _, err := s.loop(context.Background(), func() bool { return false }); err != nil {
		t.Fatal(err)
	}
	if len(zs) != 2 || zs[0].Art != "lesen" || zs[0].Plan <= 0 || zs[0].Gesamt <= 0 || zs[0].Laden != -1 || zs[0].Weg != 0 {
		t.Fatalf("Zeiten: %+v", zs)
	}
	if zs[1].Laden < 0 {
		t.Errorf("zweite Seite ohne Ladezeit: %+v", zs[1])
	}
	b, _ := json.Marshal(zs[1])
	var z Zeit
	if err := json.Unmarshal(b, &z); err != nil || z.Art != zs[1].Art || z.Gesamt.Round(100*time.Millisecond) != zs[1].Gesamt.Round(100*time.Millisecond) {
		t.Errorf("JSON hin und zurück: %s → %+v (%v)", b, z, err)
	}
}

// If the session is stopped while reading, the page reports its time with a reason.
func TestZeitBeiAbbruch(t *testing.T) {
	var zs []Zeit
	stopp := errors.New("Nutzer nicht mehr aktiv")
	s, _ := testSession(t, seiteA, Options{Steps: 3, OnZeit: func(z Zeit) { zs = append(zs, z) }}, nil)
	s.o.Mix = DefaultMix
	s.o.DwellScale = 1
	n := 0
	s.o.Stop = func() error { // only stop while reading (check every 2 s in sleep)
		if n++; n > 1 {
			return stopp
		}
		return nil
	}
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	if _, err := s.loop(ctx, func() bool { return false }); !errors.Is(err, stopp) {
		t.Fatalf("Fehler %v", err)
	}
	if len(zs) != 1 || zs[0].Abbruch != stopp.Error() || zs[0].Gesamt < time.Second {
		t.Errorf("Zeiten: %+v", zs)
	}
}

// After a search without a result the next entry never comes in a new tab: the results page
// would otherwise appear as origin in the history, as with an opened result.
func TestNachSucheKeinNeuerTab(t *testing.T) {
	s, x := testSession(t, "https://duckduckgo.com/?q=test", Options{Steps: 1}, nil)
	s.o.Mix.NeuerTabEinstieg = 1
	s.onResults = true
	for i := 0; i < 5; i++ {
		s.entry()
	}
	for _, c := range x.aufrufe() {
		if c.cmd == "clickNew" || !c.fresh {
			t.Errorf("Einstieg nach Suche: %+v", c)
		}
	}
	if len(x.aufrufe()) == 0 {
		t.Error("kein Einstieg")
	}
}

// If a site swallows clicks, sias directly tries the invisible link there or visits directly,
// instead of waiting up to 10 s every time.
func TestKlickVerschluckt(t *testing.T) {
	s, x := testSession(t, seiteB, Options{Steps: 1}, func(x *ext, c ruf) map[string]any {
		switch {
		case c.cmd == "clickNew" && c.create:
			return map[string]any{"tabId": float64(7)}
		case c.cmd == "click":
			return map[string]any{"clicked": true, "navigated": false}
		}
		return nil
	})
	s.cur = seiteB
	if ok, _ := s.openNewTab(seiteB+"/eins", true); !ok {
		t.Fatal("neuer Tab nicht geöffnet")
	}
	var cmds []string
	for _, c := range x.aufrufe() {
		cmds = append(cmds, fmt.Sprintf("%s/%v", c.cmd, c.create))
	}
	if strings.Join(cmds, " ") != "clickNew/false clickNew/true" {
		t.Errorf("Aufrufe %v", cmds)
	}
	s.clickTo(seiteB + "/zwei")
	if a := x.aufrufe(); len(a) != 3 || a[2].cmd != "navigate" || a[2].fresh {
		t.Errorf("nach verschlucktem Klick: %+v", a[2:])
	}
	if ok, _ := s.openNewTab(seiteB+"/drei", true); !ok {
		t.Fatal("neuer Tab nicht geöffnet")
	}
	if a := x.aufrufe(); len(a) != 4 || !a[3].create {
		t.Errorf("dritter Aufruf: %+v", a[3:])
	}
}

// If the document stays the same (web app), the new address is only a view: a short time of
// its own instead of a full reading time (13.12.2026). Without a document token everything
// stays a page.
func TestAnsichtKurz(t *testing.T) {
	for _, gleich := range []bool{true, false} {
		var zs []Zeit
		n := 0.0
		s, _ := testSession(t, seiteA, Options{Steps: 3, OnZeit: func(z Zeit) { zs = append(zs, z) }}, func(x *ext, c ruf) map[string]any {
			if c.cmd != "links" {
				return nil
			}
			r := seite(x.url[c.tab])
			if n++; gleich {
				r["doc"] = 1234.5
			} else {
				r["doc"] = n
			}
			return r
		})
		s.o.Mix = DefaultMix
		s.o.Mix.Treffer, s.o.Mix.Search, s.o.Mix.Entry = 0, 0, 0
		s.o.Mix.Ansicht = Lesezeit{Median: 2, Sigma: 0.6}
		if _, err := s.loop(context.Background(), func() bool { return false }); err != nil {
			t.Fatal(err)
		}
		var arten []string
		for _, z := range zs {
			arten = append(arten, z.Art)
			if z.Art == "ansicht" && z.Plan > 300*time.Millisecond*5 {
				t.Errorf("Ansicht mit Plan %v", z.Plan)
			}
		}
		want := "lesen ansicht ansicht"
		if !gleich {
			want = "lesen lesen lesen"
		}
		if got := strings.Join(arten, " "); got != want {
			t.Errorf("gleiches Dokument %v: %s, erwartet %s", gleich, got, want)
		}
	}
}

// After a trip to Google Maps the time of the map moves does not count as loading the map
// page (13.12.2026: 91 s "loading"), and the reading time starts after the last move.
func TestMapsNichtAlsLaden(t *testing.T) {
	var zs []Zeit
	s, x := testSession(t, seiteA, Options{Steps: 2, MapsTest: true, OnZeit: func(z Zeit) { zs = append(zs, z) }}, nil)
	s.o.Mix = DefaultMix
	s.o.Mix.KarteAnsichten = 3
	t0 := time.Now()
	if _, err := s.loop(context.Background(), func() bool { return false }); err != nil {
		t.Fatal(err)
	}
	if n := x.aufrufe(); len(n) < 1 || !strings.Contains(n[len(n)-1].ziel, "/maps/") {
		t.Fatalf("kein Ausflug zu Maps: %v", n)
	}
	if len(zs) != 2 {
		t.Fatalf("Zeiten: %+v", zs)
	}
	if time.Since(t0) < 3*time.Second {
		t.Fatalf("Ausflug zu kurz für den Test (%s)", time.Since(t0))
	}
	if zs[1].Laden > time.Second {
		t.Errorf("Kartenbewegungen als Laden gezählt: %s", zs[1].Laden)
	}
}

// The banner check counts towards the reading time, and a hanging check ends after
// consentTimeout (14.12.2026: 30 s check, then a full reading time on top).
func TestBannerZaehltZurLesezeit(t *testing.T) {
	langsam := func(d time.Duration) func(*ext, ruf) map[string]any {
		return func(x *ext, c ruf) map[string]any {
			if c.cmd == "consent" {
				time.Sleep(d)
			}
			return nil
		}
	}
	var zs []Zeit
	s, _ := testSession(t, seiteA, Options{Steps: 1, OnZeit: func(z Zeit) { zs = append(zs, z) }}, langsam(time.Second))
	if _, err := s.loop(context.Background(), func() bool { return false }); err != nil {
		t.Fatal(err)
	}
	if len(zs) != 1 || zs[0].Banner < time.Second {
		t.Fatalf("Zeiten: %+v", zs)
	}
	if zs[0].Gesamt < zs[0].Banner {
		t.Errorf("Banner-Prüfung nicht in der Lesezeit: gesamt %s, Banner %s", zs[0].Gesamt, zs[0].Banner)
	}

	old := consentTimeout
	consentTimeout = 200 * time.Millisecond
	t.Cleanup(func() { consentTimeout = old })
	zs = nil
	s, _ = testSession(t, seiteA, Options{Steps: 1, OnZeit: func(z Zeit) { zs = append(zs, z) }}, langsam(time.Second))
	if _, err := s.loop(context.Background(), func() bool { return false }); err != nil {
		t.Fatal(err)
	}
	if len(zs) != 1 || zs[0].Banner > 600*time.Millisecond {
		t.Errorf("hängende Banner-Prüfung nicht begrenzt: %+v", zs)
	}
}
