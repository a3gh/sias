// Package probe ist der S1-Testaufbau aus Phase P0: Eine separate Brave-Instanz (eigenes,
// temporäres Datenverzeichnis) wird ferngesteuert, um Netzwerk-Fingerprints mit dem echten
// Brave zu vergleichen. Im Betrieb (S2) wird dieser Weg nicht verwendet.
package probe

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"github.com/chromedp/chromedp"

	"sias/internal/brave"
	"sias/internal/state"
)

// DefaultURL liefert TLS-, JA4- und HTTP/2-Fingerprint als JSON.
const DefaultURL = "https://tls.peet.ws/api/all"

// Options steuern den Testlauf.
type Options struct {
	URL     string
	Display string // "xvfb" oder "current"
	Timeout time.Duration
	Keep    bool // Datenverzeichnis behalten
}

// Run startet Brave (S1), ruft URL auf und liefert den Seitentext (Roh-JSON).
func Run(ctx context.Context, o Options) ([]byte, error) {
	bin, err := brave.Binary()
	if err != nil {
		return nil, err
	}
	bdir, err := state.BrowserDir()
	if err != nil {
		return nil, err
	}
	dataDir, err := os.MkdirTemp(bdir, "probe-")
	if err != nil {
		return nil, err
	}
	if !o.Keep {
		defer os.RemoveAll(dataDir)
	}

	display, stop, err := setupDisplay(o.Display)
	if err != nil {
		return nil, err
	}
	defer stop()

	opts := []chromedp.ExecAllocatorOption{
		chromedp.ExecPath(bin),
		chromedp.UserDataDir(dataDir),
		chromedp.NoFirstRun,
		chromedp.NoDefaultBrowserCheck,
		chromedp.Env("DISPLAY=" + display),
		// Bewusst KEINE chromedp-Standardflags (headless, enable-automation,
		// disable-background-networking …): sie verändern das Netzwerkverhalten.
	}
	actx, cancelA := chromedp.NewExecAllocator(ctx, opts...)
	defer cancelA()
	bctx, cancelB := chromedp.NewContext(actx)
	defer cancelB()
	// Erster Aufruf ohne Timeout startet den Browser (ein Timeout hier würde ihn beenden).
	if err := chromedp.Do(bctx); err != nil {
		return nil, fmt.Errorf("Brave starten: %w", err)
	}
	tctx, cancelT := context.WithTimeout(bctx, o.Timeout)
	defer cancelT()

	if err := chromedp.Do(tctx, chromedp.Navigate(o.URL)); err != nil {
		return nil, fmt.Errorf("Aufruf %s: %w", o.URL, err)
	}
	body, err := chromedp.Run(tctx, chromedp.Text("body"))
	if err != nil {
		return nil, fmt.Errorf("Seitentext lesen: %w", err)
	}
	return ExtractJSON([]byte(body))
}

func setupDisplay(mode string) (string, func(), error) {
	switch mode {
	case "current":
		d := os.Getenv("DISPLAY")
		if d == "" {
			return "", nil, errors.New("DISPLAY ist nicht gesetzt")
		}
		return d, func() {}, nil
	case "xvfb", "":
		xvfb, err := exec.LookPath("Xvfb")
		if err != nil {
			return "", nil, errors.New("Xvfb nicht installiert (sudo apt install xvfb) — oder --display current verwenden (Fenster erscheint kurz)")
		}
		for n := 90; n < 110; n++ {
			if _, err := os.Stat(fmt.Sprintf("/tmp/.X11-unix/X%d", n)); err == nil {
				continue
			}
			d := fmt.Sprintf(":%d", n)
			cmd := exec.Command(xvfb, d, "-screen", "0", "1920x1080x24", "-nolisten", "tcp")
			if err := cmd.Start(); err != nil {
				return "", nil, err
			}
			// Warten, bis der Socket existiert.
			sock := fmt.Sprintf("/tmp/.X11-unix/X%d", n)
			for i := 0; i < 50; i++ {
				if _, err := os.Stat(sock); err == nil {
					break
				}
				time.Sleep(100 * time.Millisecond)
			}
			return d, func() { _ = cmd.Process.Kill(); _ = cmd.Wait() }, nil
		}
		return "", nil, errors.New("kein freies X-Display für Xvfb gefunden")
	default:
		return "", nil, fmt.Errorf("unbekannter Display-Modus %q", mode)
	}
}

// ExtractJSON holt das JSON-Objekt aus Seitentext, gespeichertem HTML oder Roh-JSON.
func ExtractJSON(b []byte) ([]byte, error) {
	s := string(b)
	i, j := strings.Index(s, "{"), strings.LastIndex(s, "}")
	if i < 0 || j <= i {
		return nil, errors.New("kein JSON gefunden")
	}
	raw := []byte(s[i : j+1])
	if !json.Valid(raw) {
		return nil, errors.New("ungültiges JSON")
	}
	return raw, nil
}

// Fingerprint sind die für den Vergleich relevanten Merkmale.
type Fingerprint map[string]string

// Felder, die zwischen echtem und gesteuertem Brave identisch sein müssen.
var vergleichsfelder = []struct{ name, path string }{
	{"HTTP-Version", "http_version"},
	{"User-Agent", "user_agent"},
	{"JA4", "tls.ja4"},
	{"JA4_r", "tls.ja4_r"},
	{"PeetPrint", "tls.peetprint_hash"},
	{"HTTP/2 Akamai", "http2.akamai_fingerprint"},
	{"HTTP/2 Akamai-Hash", "http2.akamai_fingerprint_hash"},
}

// Parse extrahiert die Vergleichsmerkmale aus dem JSON des Fingerprint-Dienstes.
func Parse(raw []byte) (Fingerprint, error) {
	var m map[string]any
	if err := json.Unmarshal(raw, &m); err != nil {
		return nil, err
	}
	fp := Fingerprint{}
	for _, f := range vergleichsfelder {
		if v, ok := lookup(m, f.path); ok {
			fp[f.name] = fmt.Sprint(v)
		}
	}
	if h := headerOrder(m); h != "" {
		fp["Header-Reihenfolge"] = h
	}
	if len(fp) == 0 {
		return nil, errors.New("keine bekannten Felder im JSON")
	}
	return fp, nil
}

func lookup(m map[string]any, path string) (any, bool) {
	var cur any = m
	for _, k := range strings.Split(path, ".") {
		mm, ok := cur.(map[string]any)
		if !ok {
			return nil, false
		}
		cur, ok = mm[k]
		if !ok {
			return nil, false
		}
	}
	return cur, true
}

// headerOrder liest die Header-Namen aus dem HEADERS-Frame (HTTP/2) bzw. HTTP/1.
func headerOrder(m map[string]any) string {
	var names []string
	if frames, ok := lookup(m, "http2.sent_frames"); ok {
		if fs, ok := frames.([]any); ok {
			for _, f := range fs {
				fm, _ := f.(map[string]any)
				if fm["frame_type"] != "HEADERS" {
					continue
				}
				hs, _ := fm["headers"].([]any)
				for _, h := range hs {
					hstr := fmt.Sprint(h)
					names = append(names, strings.TrimSpace(strings.SplitN(strings.TrimPrefix(hstr, ":"), ":", 2)[0]))
				}
				break
			}
		}
	}
	if len(names) == 0 {
		if hs, ok := lookup(m, "http1.headers"); ok {
			if arr, ok := hs.([]any); ok {
				for _, h := range arr {
					names = append(names, strings.SplitN(fmt.Sprint(h), ":", 2)[0])
				}
			}
		}
	}
	return strings.Join(names, ", ")
}

// Diff vergleicht zwei Fingerprints und liefert die abweichenden Felder.
type Diff struct {
	Feld, A, B string
}

func Compare(a, b Fingerprint) (gleich []string, diffs []Diff) {
	keys := map[string]bool{}
	for k := range a {
		keys[k] = true
	}
	for k := range b {
		keys[k] = true
	}
	var ks []string
	for k := range keys {
		ks = append(ks, k)
	}
	sort.Strings(ks)
	for _, k := range ks {
		if a[k] == b[k] {
			gleich = append(gleich, k)
		} else {
			diffs = append(diffs, Diff{k, a[k], b[k]})
		}
	}
	return
}

// SaveRaw schreibt Roh-JSON in das Zustandsverzeichnis und liefert den Pfad.
func SaveRaw(raw []byte, name string) (string, error) {
	d, err := state.Dir()
	if err != nil {
		return "", err
	}
	p := filepath.Join(d, "probe", name)
	if err := os.MkdirAll(filepath.Dir(p), 0o700); err != nil {
		return "", err
	}
	return p, os.WriteFile(p, raw, 0o600)
}
