// Package calibrate wertet den Brave-Verlauf des Nutzers aus und speichert nur Verteilungen
// (Pflichtenheft F-K1/F-K2): keine URLs, keine Domains, keine Titel.
package calibrate

import (
	"database/sql"
	"fmt"
	"io"
	"math"
	"os"
	"path/filepath"
	"sort"
	"time"

	_ "modernc.org/sqlite"
)

// Visit ist ein einzelner Seitenbesuch, reduziert auf das, was die Kalibrierung braucht.
type Visit struct {
	Time       time.Time
	Duration   time.Duration
	Transition int  // Kern-Übergangstyp (transition & 0xFF)
	Opener     bool // in einem neuen Tab geöffnet (opener_visit gesetzt)
}

// Chromium-Übergangstypen (Kern).
const (
	tLink           = 0
	tTyped          = 1
	tAutoBookmark   = 2
	tAutoSubframe   = 3
	tManualSubframe = 4
	tGenerated      = 5
	tAutoToplevel   = 6
	tFormSubmit     = 7
	tReload         = 8
	tKeyword        = 9
	tKeywordGen     = 10

	qualChainStart     = 0x10000000
	qualClientRedirect = 0x40000000
	qualServerRedirect = 0x80000000
)

// SessionGap trennt Sitzungen.
const SessionGap = 30 * time.Minute

// Stats sind die gespeicherten Verteilungen.
type Stats struct {
	ErzeugtAm           time.Time          `json:"erzeugt_am"`
	Zeitraum            [2]string          `json:"zeitraum"`
	Tage                int                `json:"tage"`
	Besuche             int                `json:"besuche"`
	Sitzungen           int                `json:"sitzungen"`
	Wochenprofil        [7][24]float64     `json:"wochenprofil"` // Anteil der Besuche je Wochentag (0=Mo) x Stunde
	SitzungenProTag     Quantile           `json:"sitzungen_pro_tag"`
	SitzungsdauerMin    Quantile           `json:"sitzungsdauer_min"`
	SeitenProSitzung    Quantile           `json:"seiten_pro_sitzung"`
	VerweildauerSek     Quantile           `json:"verweildauer_sek"`
	AbstandInSitzungSek Quantile           `json:"abstand_in_sitzung_sek"`
	Uebergaenge         map[string]float64 `json:"uebergaenge"` // Anteil link/getippt/lesezeichen/suche/...
	// NeuerTab: Anteil der Link-Besuche, die in einem neuen Tab geöffnet wurden (P4: beim
	// Rauschen fehlten neue Tabs – 38 % der Links ohne Herkunft und ohne Opener, bei dir 4 %).
	NeuerTab float64 `json:"links_neuer_tab"`
}

// Quantile fasst eine Verteilung zusammen.
type Quantile struct {
	P10    float64 `json:"p10"`
	P25    float64 `json:"p25"`
	P50    float64 `json:"p50"`
	P75    float64 `json:"p75"`
	P90    float64 `json:"p90"`
	Mittel float64 `json:"mittel"`
}

// Chromium-Zeitstempel: Mikrosekunden seit 1601-01-01 UTC. Die Differenz zur Unix-Epoche
// passt nicht in time.Duration (max. ~292 Jahre), daher Umrechnung über Unix-Mikrosekunden.
const chromeToUnixUS = int64(11644473600) * 1_000_000

func fromChrome(us int64) time.Time { return time.UnixMicro(us - chromeToUnixUS) }

func toChrome(t time.Time) int64 { return t.UnixMicro() + chromeToUnixUS }

// ReadHistory liest Besuche aus der History-Datei eines Profils. Die Datei wird vorher in ein
// privates Verzeichnis unter $XDG_RUNTIME_DIR (tmpfs) kopiert, weil Brave sie sperrt.
func ReadHistory(profileDir string, since time.Time) ([]Visit, error) {
	var out []Visit
	err := withHistory(profileDir, func(db *sql.DB) error {
		// Nur die Tabelle visits — keine URLs, keine Titel.
		rows, err := db.Query(`SELECT visit_time, visit_duration, transition, opener_visit FROM visits WHERE visit_time >= ? ORDER BY visit_time`, toChrome(since))
		if err != nil {
			return err
		}
		defer rows.Close()
		for rows.Next() {
			var t, d, tr, op int64
			if err := rows.Scan(&t, &d, &tr, &op); err != nil {
				return err
			}
			u := uint32(tr)
			if !keepVisit(u) {
				continue
			}
			out = append(out, Visit{Time: fromChrome(t).Local(), Duration: time.Duration(d) * time.Microsecond, Transition: int(u & 0xFF), Opener: op != 0})
		}
		return rows.Err()
	})
	return out, err
}

// ScanVisits ruft fn für jeden eigenen Besuch seit since mit Adresse und Seitentitel auf
// (Basis-Persona, F-P5). Adressen und Titel verlassen diese Funktion nur in fn; der Aufrufer
// darf daraus nur Verteilungen behalten (F-K2).
func ScanVisits(profileDir string, since time.Time, fn func(t time.Time, rawURL, title string)) error {
	return withHistory(profileDir, func(db *sql.DB) error {
		rows, err := db.Query(`SELECT v.visit_time, v.transition, u.url, u.title FROM visits v JOIN urls u ON u.id = v.url WHERE v.visit_time >= ?`, toChrome(since))
		if err != nil {
			return err
		}
		defer rows.Close()
		for rows.Next() {
			var t, tr int64
			var raw, title sql.NullString
			if err := rows.Scan(&t, &tr, &raw, &title); err != nil {
				return err
			}
			if !keepVisit(uint32(tr)) {
				continue
			}
			fn(fromChrome(t).Local(), raw.String, title.String)
		}
		return rows.Err()
	})
}

// WithHistory: withHistory für andere Pakete (sias spuren).
func WithHistory(profileDir string, fn func(*sql.DB) error) error { return withHistory(profileDir, fn) }

// withHistory kopiert die History-Datei in ein privates Verzeichnis unter $XDG_RUNTIME_DIR
// (tmpfs), öffnet die Kopie nur lesend und löscht sie danach wieder.
func withHistory(profileDir string, fn func(*sql.DB) error) error {
	src := filepath.Join(profileDir, "History")
	tmp, err := os.MkdirTemp(os.Getenv("XDG_RUNTIME_DIR"), "rh-cal-")
	if err != nil {
		return err
	}
	defer os.RemoveAll(tmp)
	dst := filepath.Join(tmp, "History")
	if err := copyFile(src, dst); err != nil {
		return fmt.Errorf("History kopieren: %w", err)
	}
	db, err := sql.Open("sqlite", "file:"+dst+"?mode=ro")
	if err != nil {
		return err
	}
	defer db.Close()
	return fn(db)
}

// keepVisit: nur eigene Navigationen zählen. Weiterleitungsziele (Redirect-Bit ohne
// Kettenanfang) und automatische Weiterleitungen über Links/Meta-Refresh fallen weg. Brave markiert
// Suchen aus der Adressleiste (GENERATED) zusätzlich als Client-Redirect mit Kettenanfang – die
// zählen, sonst fehlte dieser Suchweg in der Kalibrierung ganz.
func keepVisit(u uint32) bool {
	core := int(u & 0xFF)
	if core == tAutoSubframe || core == tManualSubframe {
		return false
	}
	if u&(qualClientRedirect|qualServerRedirect) == 0 {
		return true
	}
	if u&qualChainStart == 0 {
		return false
	}
	switch core {
	case tTyped, tAutoBookmark, tGenerated, tKeyword, tKeywordGen, tFormSubmit:
		return true
	}
	return false
}

// Compute berechnet die Verteilungen aus sortierten Besuchen.
func Compute(vs []Visit) Stats {
	st := Stats{ErzeugtAm: time.Now(), Besuche: len(vs), Uebergaenge: map[string]float64{}}
	if len(vs) == 0 {
		return st
	}
	sort.Slice(vs, func(i, j int) bool { return vs[i].Time.Before(vs[j].Time) })
	first, last := vs[0].Time, vs[len(vs)-1].Time
	st.Zeitraum = [2]string{first.Format("2006-01-02"), last.Format("2006-01-02")}
	st.Tage = int(last.Sub(first).Hours()/24) + 1

	// Wochenprofil
	for _, v := range vs {
		wd := (int(v.Time.Weekday()) + 6) % 7 // Mo=0
		st.Wochenprofil[wd][v.Time.Hour()]++
	}
	for d := range st.Wochenprofil {
		for h := range st.Wochenprofil[d] {
			st.Wochenprofil[d][h] /= float64(len(vs))
		}
	}

	// Sitzungen
	var dauer, seiten, abstand []float64
	proTag := map[string]float64{}
	start, prev, n := vs[0].Time, vs[0].Time, 1
	flush := func() {
		dauer = append(dauer, prev.Sub(start).Minutes())
		seiten = append(seiten, float64(n))
		proTag[start.Format("2006-01-02")]++
	}
	for _, v := range vs[1:] {
		gap := v.Time.Sub(prev)
		if gap > SessionGap {
			flush()
			start, n = v.Time, 0
		} else {
			abstand = append(abstand, gap.Seconds())
		}
		prev = v.Time
		n++
	}
	flush()
	st.Sitzungen = len(dauer)

	tage := make([]float64, 0, st.Tage)
	for d := 0; d < st.Tage; d++ {
		tage = append(tage, proTag[first.AddDate(0, 0, d).Format("2006-01-02")])
	}

	var verweil []float64
	for _, v := range vs {
		if v.Duration > 0 && v.Duration < 2*time.Hour {
			verweil = append(verweil, v.Duration.Seconds())
		}
	}

	st.SitzungenProTag = quantile(tage)
	st.SitzungsdauerMin = quantile(dauer)
	st.SeitenProSitzung = quantile(seiten)
	st.VerweildauerSek = quantile(verweil)
	st.AbstandInSitzungSek = quantile(abstand)

	links, neu := 0, 0
	for _, v := range vs {
		st.Uebergaenge[transitionName(v.Transition)]++
		if v.Transition == tLink {
			links++
			if v.Opener {
				neu++
			}
		}
	}
	if links > 0 {
		st.NeuerTab = float64(neu) / float64(links)
	}
	for k := range st.Uebergaenge {
		st.Uebergaenge[k] /= float64(len(vs))
	}
	return st
}

func transitionName(t int) string {
	switch t {
	case tLink:
		return "link"
	case tTyped:
		return "getippt"
	case tAutoBookmark:
		return "lesezeichen"
	case tGenerated, tKeyword, tKeywordGen:
		return "suche_adressleiste"
	case tAutoToplevel:
		return "automatisch"
	case tFormSubmit:
		return "formular"
	case tReload:
		return "neu_laden"
	default:
		return "sonstige"
	}
}

func quantile(xs []float64) Quantile {
	if len(xs) == 0 {
		return Quantile{}
	}
	s := append([]float64(nil), xs...)
	sort.Float64s(s)
	at := func(p float64) float64 {
		i := p * float64(len(s)-1)
		lo := int(math.Floor(i))
		hi := int(math.Ceil(i))
		return s[lo] + (s[hi]-s[lo])*(i-float64(lo))
	}
	var sum float64
	for _, x := range s {
		sum += x
	}
	r := func(x float64) float64 { return math.Round(x*100) / 100 }
	return Quantile{P10: r(at(.1)), P25: r(at(.25)), P50: r(at(.5)), P75: r(at(.75)), P90: r(at(.9)), Mittel: r(sum / float64(len(s)))}
}

func copyFile(src, dst string) error {
	in, err := os.Open(src)
	if err != nil {
		return err
	}
	defer in.Close()
	out, err := os.OpenFile(dst, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0o600)
	if err != nil {
		return err
	}
	if _, err := io.Copy(out, in); err != nil {
		out.Close()
		return err
	}
	return out.Close()
}
