// Package drive führt eine Test-Sitzung einer Persona im echten Brave (Stufe S2) aus.
// P0-Prototyp: Link-Folgen nur innerhalb der Startseiten-Domains der Persona, weil die
// Prüfkette für neue Domains (Pflichtenheft F-D7) noch nicht existiert.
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
	"sias/internal/persona"
	"sias/internal/state"
	"sias/internal/wm"
)

type Options struct {
	BraveBin   string
	ProfileDir string // z. B. "Profile 1"
	Steps      int
	DwellScale float64 // 1 = realistisch; < 1 verkürzt Wartezeiten für Tests
	I3Config   string  // Pfad der i3-Konfiguration (Regel für Rausch-Fenster)
	Virt       bool    // Fenster auf den virtuellen Monitor legen statt im Scratchpad lassen
	Log        func(format string, a ...any)
}

// Run führt eine Sitzung aus. Sie endet bei ctx-Abbruch oder Kill-Switch sofort; in jedem Fall
// werden die Fenster der Erweiterung geschlossen.
func Run(ctx context.Context, p *persona.Persona, o Options) error {
	logf := o.Log
	if logf == nil {
		logf = func(string, ...any) {}
	}
	allowed := allowedHosts(p)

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

	if !wm.RuleInstalled(o.I3Config, bridge.ParkTitle) {
		return fmt.Errorf("i3-Regel fehlt in %s (siehe README: Rausch-Fenster)", o.I3Config)
	}
	// Läuft Brave nicht, würde der Aufruf unten Brave selbst starten – mit der Park-Seite in der
	// Kommandozeile des Hauptprozesses, sichtbar für jeden, der die Prozessliste liest.
	if exec.Command("pgrep", "-x", "brave").Run() != nil {
		return errors.New("Brave läuft nicht — Test-Sitzungen nur bei laufendem Brave")
	}
	if o.Virt && !wm.VirtReady() {
		return fmt.Errorf("virtueller Monitor fehlt: Workspace %q liegt nicht auf %q", wm.VirtWorkspace, wm.VirtOutput)
	}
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
	var hidden []int64 // X-Fenster dieser Sitzung (für den Notfall: dem Nutzer zeigen)
	// Profil öffnen: läuft Brave bereits, öffnet dies nur ein Fenster des Profils im bestehenden
	// Prozess (--new-window: sonst landet die Park-Seite als Tab in einem offenen Fenster des
	// Profils, das Brave dabei nach vorn holt); die Erweiterung wacht dabei auf und verbindet sich. Die Park-Seite (fester Titel)
	// lässt i3 das Fenster sofort verstecken und nicht fokussieren.
	park := fmt.Sprintf("chrome-extension://%s/park.html?t=%d", bridge.ExtensionID, launched)
	if err := exec.Command(o.BraveBin, "--profile-directory="+o.ProfileDir, "--new-window", park).Start(); err != nil {
		return err
	}
	build, err := srv.WaitHello(30 * time.Second)
	if err != nil {
		return err
	}
	if build != bridge.ExtensionBuild {
		logf("Erweiterung veraltet (Build %d, erwartet %d) — lade neu", build, bridge.ExtensionBuild)
		// Vorher das Startfenster schließen: nach dem Neuladen kennt die Erweiterung es nicht mehr
		// (Brave ersetzt die Park-Seite dann durch einen leeren Tab).
		_, _ = srv.Call("closeOthers", nil, 5*time.Second)
		_, _ = srv.Call("reload", nil, 5*time.Second)
		if build, err = srv.WaitHello(30 * time.Second); err != nil {
			return fmt.Errorf("nach Neuladen: %w", err)
		}
		if build != bridge.ExtensionBuild {
			return fmt.Errorf("Erweiterung meldet Build %d statt %d — in brave://extensions neu laden", build, bridge.ExtensionBuild)
		}
	}
	logf("Erweiterung verbunden (Build %d)", build)

	start := pickSeed(p)
	r, err := srv.Call("open", map[string]any{"url": "https://" + start}, 45*time.Second)
	if err != nil {
		return err
	}
	tab := r["tabId"]
	win := r["windowId"]
	// Das Startfenster kann der Erweiterung kurz nach dem Start noch unbekannt sein: kurz nachfassen.
	// (Von außen per i3 lässt Brave sich das Fenster nicht schließen.)
	closed := 0.0
	for i := 0; i < 6 && closed == 0; i++ {
		if i > 0 {
			time.Sleep(500 * time.Millisecond)
		}
		if c, err := srv.Call("closeOthers", map[string]any{"since": launched}, 10*time.Second); err == nil {
			closed, _ = c["closed"].(float64)
		}
	}
	logf("Startfenster geschlossen: %v", closed)
	if now, err := wm.Windows(); err == nil {
		hidden = wm.NewIDs(before, now, "Brave-browser")
	}
	if o.Virt {
		logf("Auf virtuellen Monitor gelegt: %d", wm.MoveToVirt(hidden))
	}
	if f := wm.Focused(); f != focus {
		logf("Fokus hatte sich verschoben — zurückgegeben")
		wm.FocusBack(focus)
	}
	foreign := func() bool {
		select {
		case ev := <-srv.Events():
			if ev["event"] == "foreign" {
				n := wm.Show(hidden)
				logf("Fremder Tab im Rausch-Fenster (z. B. externer Link) — Fenster freigegeben und sichtbar gemacht (%d), Sitzung beendet", n)
				return true
			}
		default:
		}
		return false
	}
	logf("Start: %s (geladen: %v)", start, r["loaded"])

	for step := 1; step <= o.Steps; step++ {
		if err := checkStop(ctx); err != nil {
			return err
		}
		if foreign() {
			return nil
		}
		// Lesen: scrollen und verweilen
		dwell := dwellTime(o.DwellScale)
		steps := 2 + rand.IntN(6)
		_, _ = srv.Call("scroll", map[string]any{"tabId": tab, "steps": steps, "minDelay": 600, "maxDelay": 2500}, 60*time.Second)
		if err := sleep(ctx, dwell); err != nil {
			return err
		}
		if foreign() {
			return nil
		}

		lr, err := srv.Call("links", map[string]any{"tabId": tab}, 20*time.Second)
		if err != nil {
			logf("Links lesen fehlgeschlagen: %v", err)
			continue
		}
		logf("    Sichtbarkeit: %v, Fokus: %v", lr["visibility"], lr["focus"])
		next := chooseLink(p, lr, allowed)
		if next == "" {
			seed := pickSeed(p)
			logf("[%d] kein passender Link, neuer Einstieg: %s", step, seed)
			_, _ = srv.Call("navigate", map[string]any{"tabId": tab, "url": "https://" + seed}, 45*time.Second)
			continue
		}
		cr, err := srv.Call("click", map[string]any{"tabId": tab, "href": next}, 45*time.Second)
		if err != nil || cr["clicked"] != true {
			_, _ = srv.Call("navigate", map[string]any{"tabId": tab, "url": next}, 45*time.Second)
		}
		logf("[%d] %s", step, shortURL(next))
	}
	_, _ = srv.Call("close", map[string]any{"windowId": win}, 10*time.Second)
	logf("Sitzung beendet")
	return nil
}

func checkStop(ctx context.Context) error {
	if ctx.Err() != nil {
		return ctx.Err()
	}
	s, err := state.Load()
	if err != nil {
		return err
	}
	if !s.Active(time.Now()) {
		return errors.New("sias ist aus oder pausiert — Sitzung abgebrochen")
	}
	return nil
}

func sleep(ctx context.Context, d time.Duration) error {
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
			if err := checkStop(ctx); err != nil {
				return err
			}
		}
	}
}

// dwellTime: Log-Normal-Verteilung, Median ~25 s (Kalibrierung ersetzt das in P1).
func dwellTime(scale float64) time.Duration {
	if scale <= 0 {
		scale = 1
	}
	sec := math.Exp(math.Log(25) + 0.9*rand.NormFloat64())
	sec = math.Min(math.Max(sec, 3), 600) * scale
	return time.Duration(sec * float64(time.Second))
}

func allowedHosts(p *persona.Persona) []string {
	var hs []string
	for _, b := range p.Bereiche {
		for _, s := range b.Seiten {
			h := strings.SplitN(s, "/", 2)[0]
			hs = append(hs, strings.TrimPrefix(h, "www."))
		}
	}
	return hs
}

func hostAllowed(h string, allowed []string) bool {
	h = strings.TrimPrefix(strings.ToLower(h), "www.")
	for _, a := range allowed {
		if h == a || strings.HasSuffix(h, "."+a) {
			return true
		}
	}
	return false
}

// pickSeed wählt eine Startseite gewichtet nach Bereich.
func pickSeed(p *persona.Persona) string {
	x := rand.Float64()
	for _, b := range p.Bereiche {
		x -= b.Gewicht
		if x <= 0 && len(b.Seiten) > 0 {
			return b.Seiten[rand.IntN(len(b.Seiten))]
		}
	}
	b := p.Bereiche[0]
	return b.Seiten[rand.IntN(len(b.Seiten))]
}

var skipWords = []string{"login", "logout", "signin", "sign-in", "register", "anmelden", "abmelden", "konto", "account", "cart", "warenkorb", "checkout", "kasse", "subscribe", "abo", "download", "privacy", "datenschutz", "impressum", "cookie"}

// chooseLink wählt einen sichtbaren Link: erlaubte Domain, keine Konto-/Kauf-Links,
// bevorzugt Links, deren Text oder URL zu den Themen der Persona passt.
func chooseLink(p *persona.Persona, lr map[string]any, allowed []string) string {
	links, _ := lr["links"].([]any)
	cur, _ := lr["url"].(string)
	var themen []string
	for _, b := range p.Bereiche {
		themen = append(themen, b.Themen...)
	}
	type cand struct {
		href string
		w    float64
	}
	var cs []cand
	var total float64
	for _, l := range links {
		m, _ := l.(map[string]any)
		href, _ := m["href"].(string)
		text, _ := m["text"].(string)
		u, err := url.Parse(href)
		if err != nil || (u.Scheme != "https" && u.Scheme != "http") || !hostAllowed(u.Host, allowed) {
			continue
		}
		if strings.SplitN(href, "#", 2)[0] == strings.SplitN(cur, "#", 2)[0] {
			continue
		}
		lower := strings.ToLower(href + " " + text)
		skip := false
		for _, w := range skipWords {
			if strings.Contains(lower, w) {
				skip = true
				break
			}
		}
		if skip || len(href) > 300 {
			continue
		}
		w := 1.0
		if len(text) > 15 {
			w += 1 // Artikel-/Thread-Titel eher als Icons
		}
		for _, t := range themen {
			if t != "" && strings.Contains(lower, strings.ToLower(t)) {
				w += 3
			}
		}
		cs = append(cs, cand{href, w})
		total += w
	}
	if len(cs) == 0 {
		return ""
	}
	x := rand.Float64() * total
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
