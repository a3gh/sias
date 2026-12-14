// Package probe is the S1 test setup from phase P0: a separate Brave instance (own temporary
// data directory) is remote-controlled to compare network fingerprints with the real Brave.
// In operation (S2) this path is not used.
package probe

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"github.com/chromedp/chromedp"

	"sias/internal/brave"
	"sias/internal/state"
	"sias/internal/xvfb"
)

// DefaultURL returns TLS, JA4 and HTTP/2 fingerprint as JSON.
const DefaultURL = "https://tls.peet.ws/api/all"

// Options control the test run.
type Options struct {
	URL     string
	Display string // "xvfb" or "current"
	Timeout time.Duration
	Keep    bool // keep the data directory
}

// Run starts Brave (S1), visits URL and returns the page text (raw JSON).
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

	display, stop, err := xvfb.Setup(o.Display)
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
		// Deliberately NO chromedp default flags (headless, enable-automation,
		// disable-background-networking …): they change the network behaviour.
	}
	actx, cancelA := chromedp.NewExecAllocator(ctx, opts...)
	defer cancelA()
	bctx, cancelB := chromedp.NewContext(actx)
	defer cancelB()
	// The first call without a timeout starts the browser (a timeout here would end it).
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

// ExtractJSON gets the JSON object from page text, saved HTML or raw JSON.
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

// Fingerprint holds the features relevant for the comparison.
type Fingerprint map[string]string

// Fields that must be identical between the real and the controlled Brave.
var vergleichsfelder = []struct{ name, path string }{
	{"HTTP-Version", "http_version"},
	{"User-Agent", "user_agent"},
	{"JA4", "tls.ja4"},
	{"JA4_r", "tls.ja4_r"},
	{"PeetPrint", "tls.peetprint_hash"},
	{"HTTP/2 Akamai", "http2.akamai_fingerprint"},
	{"HTTP/2 Akamai-Hash", "http2.akamai_fingerprint_hash"},
}

// Parse extracts the comparison features from the fingerprint service's JSON.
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

// headerOrder reads the header names from the HEADERS frame (HTTP/2) or HTTP/1.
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

// Diff compares two fingerprints and returns the differing fields.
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

// SaveRaw writes raw JSON into the state directory and returns the path.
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
