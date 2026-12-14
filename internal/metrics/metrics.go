// Package metrics collects samples during operation for acceptance 10.5 (bandwidth and memory
// over 7 operating days, spec 7.1/7.2) and evaluates them. Measurement is local only (/proc,
// the daemon's counters) – no extra network traffic.
package metrics

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"sias/internal/compat"
	"sort"
	"strconv"
	"strings"
	"time"

	"sias/internal/budget"
)

// Sample interval and retention.
const (
	Interval  = time.Minute
	Retention = 30 * 24 * time.Hour
)

// Probe: one sample.
type Probe struct {
	T          time.Time `json:"t"`
	Session    bool      `json:"session" alias:"sitzung"`
	DaemonKB   int64     `json:"daemon_kb"` // RSS of the daemon
	BravePSS   int64     `json:"brave_pss_kb"`
	BraveN     int       `json:"brave_n"`
	Load1      float64   `json:"last1"`
	DayBytes   int64     `json:"day_bytes" alias:"tag_bytes"`     // estimated data volume today (budget)
	MonthBytes int64     `json:"month_bytes" alias:"monat_bytes"` // estimated data volume this month
}

// Dir: storage under the state folder.
func Dir(stateDir string) string { return filepath.Join(stateDir, "messung") }

// Collect writes a sample every minute until ctx ends. sitzung reports whether a session is
// running.
func Collect(ctx context.Context, stateDir string, session func() bool) {
	d := Dir(stateDir)
	_ = os.MkdirAll(d, 0o700)
	cleanup(d, time.Now())
	t := time.NewTicker(Interval)
	defer t.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case now := <-t.C:
			p := Probe{T: now, Session: session(), DaemonKB: selfRSS(), Load1: last1()}
			p.BravePSS, p.BraveN = bravePSS(stateDir)
			if u, err := budget.Load(stateDir); err == nil {
				day, month := u.Today(now)
				p.DayBytes, p.MonthBytes = day<<20, month<<20
			}
			_ = appendLine(d, p.T, p)
			if now.Hour() == 0 && now.Minute() == 0 {
				cleanup(d, now)
			}
		}
	}
}

func fileFor(d string, t time.Time) string { return filepath.Join(d, t.Format("2006-01-02")+".jsonl") }

func appendLine(d string, t time.Time, p any) error {
	f, err := os.OpenFile(fileFor(d, t), os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0o600)
	if err != nil {
		return err
	}
	b, _ := json.Marshal(p)
	_, err = f.Write(append(b, '\n'))
	if cerr := f.Close(); err == nil {
		err = cerr
	}
	return err
}

// PageTimeDir: times per page from real sessions (drive.Timing), numbers only.
func PageTimeDir(stateDir string) string { return filepath.Join(stateDir, "seitenzeit") }

// PageTime appends a page's times to the day's file.
func PageTime(stateDir string, now time.Time, z any) error {
	d := PageTimeDir(stateDir)
	if err := os.MkdirAll(d, 0o700); err != nil {
		return err
	}
	if _, err := os.Stat(fileFor(d, now)); os.IsNotExist(err) {
		cleanup(d, now)
	}
	return appendLine(d, now, map[string]any{"t": now.Format(time.RFC3339), "timing": z})
}

func cleanup(d string, now time.Time) {
	es, _ := os.ReadDir(d)
	for _, e := range es {
		t, err := time.ParseInLocation("2006-01-02.jsonl", e.Name(), time.Local)
		if err == nil && now.Sub(t) > Retention {
			_ = os.Remove(filepath.Join(d, e.Name()))
		}
	}
}

// Read reads all samples since since, sorted by time.
func Read(stateDir string, since time.Time) ([]Probe, error) {
	es, err := os.ReadDir(Dir(stateDir))
	if err != nil {
		if os.IsNotExist(err) {
			return nil, nil
		}
		return nil, err
	}
	var out []Probe
	for _, e := range es {
		if !strings.HasSuffix(e.Name(), ".jsonl") {
			continue
		}
		b, err := os.ReadFile(filepath.Join(Dir(stateDir), e.Name()))
		if err != nil {
			return nil, err
		}
		sc := bufio.NewScanner(bytes.NewReader(b))
		for sc.Scan() {
			var p Probe
			if compat.UnmarshalJSON(sc.Bytes(), &p) == nil && !p.T.Before(since) {
				out = append(out, p)
			}
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].T.Before(out[j].T) })
	return out, nil
}

// ---------- /proc ----------

func selfRSS() int64 {
	b, err := os.ReadFile("/proc/self/status")
	if err != nil {
		return 0
	}
	return kbField(b, "VmRSS:")
}

func kbField(b []byte, key string) int64 {
	for _, l := range strings.Split(string(b), "\n") {
		if strings.HasPrefix(l, key) {
			f := strings.Fields(l[len(key):])
			if len(f) > 0 {
				n, _ := strconv.ParseInt(f[0], 10, 64)
				return n
			}
		}
	}
	return 0
}

// bravePSS: sum of the proportional memory of all Brave processes of your real Brave (without
// the test instance and sias's S1 browser). PSS counts shared pages proportionally, so the sum
// is the real usage.
func bravePSS(stateDir string) (int64, int) {
	own := [][]byte{[]byte(filepath.Join(stateDir, "test-brave")), []byte(filepath.Join(stateDir, "browser"))}
	es, err := os.ReadDir("/proc")
	if err != nil {
		return 0, 0
	}
	var sum int64
	n := 0
	for _, e := range es {
		if _, err := strconv.Atoi(e.Name()); err != nil {
			continue
		}
		comm, err := os.ReadFile(filepath.Join("/proc", e.Name(), "comm"))
		if err != nil || strings.TrimSpace(string(comm)) != "brave" {
			continue
		}
		cl, _ := os.ReadFile(filepath.Join("/proc", e.Name(), "cmdline"))
		if bytes.Contains(cl, own[0]) || bytes.Contains(cl, own[1]) {
			continue
		}
		b, err := os.ReadFile(filepath.Join("/proc", e.Name(), "smaps_rollup"))
		if err != nil {
			continue
		}
		sum += kbField(b, "Pss:")
		n++
	}
	return sum, n
}

func last1() float64 {
	b, err := os.ReadFile("/proc/loadavg")
	if err != nil {
		return 0
	}
	f := strings.Fields(string(b))
	if len(f) == 0 {
		return 0
	}
	v, _ := strconv.ParseFloat(f[0], 64)
	return v
}
