// Package messung sammelt während des Betriebs Stichproben für Abnahme 10.5 (Bandbreite und
// Arbeitsspeicher über 7 Betriebstage, Pflichtenheft 7.1/7.2) und wertet sie aus. Gemessen wird
// nur lokal (/proc, Zähler des Daemons) – kein zusätzlicher Netzverkehr.
package messung

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"time"

	"sias/internal/budget"
)

// Takt der Stichproben und Aufbewahrung.
const (
	Takt         = time.Minute
	Aufbewahrung = 30 * 24 * time.Hour
)

// Probe: eine Stichprobe.
type Probe struct {
	T         time.Time `json:"t"`
	Sitzung   bool      `json:"sitzung"`
	DaemonKB  int64     `json:"daemon_kb"` // RSS des Daemons
	BravePSS  int64     `json:"brave_pss_kb"`
	BraveN    int       `json:"brave_n"`
	Last1     float64   `json:"last1"`
	TagBytes  int64     `json:"tag_bytes"`   // geschätztes Datenvolumen heute (budget)
	MonatByte int64     `json:"monat_bytes"` // geschätztes Datenvolumen im Monat
}

// Dir: Ablage unter dem Zustandsordner.
func Dir(stateDir string) string { return filepath.Join(stateDir, "messung") }

// Sammeln schreibt bis ctx endet jede Minute eine Probe. sitzung meldet, ob gerade eine Sitzung
// läuft.
func Sammeln(ctx context.Context, stateDir string, sitzung func() bool) {
	d := Dir(stateDir)
	_ = os.MkdirAll(d, 0o700)
	aufraeumen(d, time.Now())
	t := time.NewTicker(Takt)
	defer t.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case now := <-t.C:
			p := Probe{T: now, Sitzung: sitzung(), DaemonKB: selfRSS(), Last1: last1()}
			p.BravePSS, p.BraveN = bravePSS(stateDir)
			if u, err := budget.Load(stateDir); err == nil {
				day, month := u.Today(now)
				p.TagBytes, p.MonatByte = day<<20, month<<20
			}
			_ = anhaengen(d, p.T, p)
			if now.Hour() == 0 && now.Minute() == 0 {
				aufraeumen(d, now)
			}
		}
	}
}

func datei(d string, t time.Time) string { return filepath.Join(d, t.Format("2006-01-02")+".jsonl") }

func anhaengen(d string, t time.Time, p any) error {
	f, err := os.OpenFile(datei(d, t), os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0o600)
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

// SeitenzeitDir: Zeiten je Seite aus echten Sitzungen (drive.Zeit), nur Zahlen.
func SeitenzeitDir(stateDir string) string { return filepath.Join(stateDir, "seitenzeit") }

// Seitenzeit hängt die Zeiten einer Seite an die Datei des Tages an.
func Seitenzeit(stateDir string, now time.Time, z any) error {
	d := SeitenzeitDir(stateDir)
	if err := os.MkdirAll(d, 0o700); err != nil {
		return err
	}
	if _, err := os.Stat(datei(d, now)); os.IsNotExist(err) {
		aufraeumen(d, now)
	}
	return anhaengen(d, now, map[string]any{"t": now.Format(time.RFC3339), "zeit": z})
}

func aufraeumen(d string, now time.Time) {
	es, _ := os.ReadDir(d)
	for _, e := range es {
		t, err := time.ParseInLocation("2006-01-02.jsonl", e.Name(), time.Local)
		if err == nil && now.Sub(t) > Aufbewahrung {
			_ = os.Remove(filepath.Join(d, e.Name()))
		}
	}
}

// Lesen liest alle Proben ab since, zeitlich sortiert.
func Lesen(stateDir string, since time.Time) ([]Probe, error) {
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
			if json.Unmarshal(sc.Bytes(), &p) == nil && !p.T.Before(since) {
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

// bravePSS: Summe des proportionalen Speichers aller Brave-Prozesse deines echten Brave (ohne
// Test-Instanz und S1-Browser von sias). PSS zählt geteilte Seiten anteilig, die Summe ist also
// der wirkliche Verbrauch.
func bravePSS(stateDir string) (int64, int) {
	eigene := [][]byte{[]byte(filepath.Join(stateDir, "test-brave")), []byte(filepath.Join(stateDir, "browser"))}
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
		if bytes.Contains(cl, eigene[0]) || bytes.Contains(cl, eigene[1]) {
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
