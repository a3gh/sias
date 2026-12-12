// Package klassif prüft Abnahme 10.3 (Geräte-Klassifikator, G3): Lassen sich Rausch-Sitzungen
// von echten allein an dem unterscheiden, was ein Programm mit Nutzerrechten in der History sieht?
// Aus den Profilen werden nur Zahlen je Sitzung gebildet; Adressen und Domains verlassen dieses
// Paket nie (F-K2).
package klassif

import (
	"database/sql"
	"math"
	"net/url"
	"sort"
	"strings"
	"time"

	"sias/internal/calibrate"
)

// Chromium: Mikrosekunden seit 1601-01-01 UTC.
const chromeToUnixUS = int64(11644473600) * 1_000_000

// Übergangstypen und Kennungen (Chromium ui::PageTransition).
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

	qForwardBack    = 0x01000000
	qFromAddressBar = 0x02000000
	qHomePage       = 0x04000000
	qFromAPI        = 0x08000000
	qClientRedirect = 0x40000000
	qServerRedirect = 0x80000000
)

// SessionGap trennt Sitzungen (wie die Kalibrierung).
const SessionGap = calibrate.SessionGap

type besuch struct {
	id, from, opener int64
	t                time.Time
	dur              time.Duration
	tr               uint32
	host, url        string
	omni, ntp, extRf bool
	segment          bool
}

// lesen liest die Besuche eines Profils seit since (ohne Unterrahmen und ohne Besuche, die über
// Sync von einem anderen Gerät stammen). fremd: Anzahl ausgelassener Sync-Besuche.
func lesen(profileDir string, since time.Time) (bs []besuch, fremd int, err error) {
	err = calibrate.WithHistory(profileDir, func(db *sql.DB) error {
		rows, err := db.Query(`SELECT v.id, v.visit_time, v.from_visit, v.transition, v.visit_duration,
			v.incremented_omnibox_typed_score, v.opener_visit, coalesce(v.originator_cache_guid, ''),
			v.consider_for_ntp_most_visited, coalesce(v.external_referrer_url, ''), v.segment_id, coalesce(u.url, '')
			FROM visits v LEFT JOIN urls u ON u.id = v.url WHERE v.visit_time >= ? ORDER BY v.visit_time`,
			since.UnixMicro()+chromeToUnixUS)
		if err != nil {
			return err
		}
		defer rows.Close()
		for rows.Next() {
			var b besuch
			var tt, tr, dur, seg int64
			var guid, ext, raw string
			var omni, ntp sql.NullBool
			if err := rows.Scan(&b.id, &tt, &b.from, &tr, &dur, &omni, &b.opener, &guid, &ntp, &ext, &seg, &raw); err != nil {
				return err
			}
			b.tr = uint32(tr)
			if c := b.tr & 0xFF; c == tAutoSubframe || c == tManualSubframe {
				continue
			}
			if guid != "" {
				fremd++
				continue
			}
			b.t = time.UnixMicro(tt - chromeToUnixUS).Local()
			b.dur = time.Duration(dur) * time.Microsecond
			b.omni, b.ntp, b.extRf, b.segment = omni.Bool, ntp.Bool, ext != "", seg != 0
			b.url = raw
			if u, err := url.Parse(raw); err == nil {
				b.host = strings.TrimPrefix(u.Hostname(), "www.")
			}
			bs = append(bs, b)
		}
		return rows.Err()
	})
	return bs, fremd, err
}

// Sitzung: Merkmale einer Sitzung, in der Reihenfolge von Merkmale.
type Sitzung struct {
	Start time.Time
	X     []float64
}

// Merkmal beschreibt eine Spalte von Sitzung.X.
type Merkmal struct {
	Name   string
	Grenze bool // gehört zur dokumentierten Grenze einer Erweiterung (getippt, Lesezeichen, Adressleiste)
}

// Merkmale: alles, was G3 je Sitzung aus der History ablesen kann. Keine Datums- oder
// Wochentagsmerkmale: Die echte History reicht Monate zurück, das Rauschen nur Tage.
var Merkmale = []Merkmal{
	{"besuche (log)", false},
	{"dauer (log min)", false},
	{"verweildauer median (log s)", false},
	{"verweildauer 0 (anteil)", false},
	{"abstand median (log s)", false},
	{"abstand streuung (cv)", false},
	{"link (anteil)", false},
	{"formular (anteil)", false},
	{"neu laden (anteil)", false},
	{"auto-toplevel (anteil)", false},
	{"zurück/vor (anteil)", false},
	{"startseite (anteil)", false},
	{"von erweiterung (anteil)", false},
	{"weiterleitung (anteil)", false},
	{"mit herkunftsbesuch (anteil)", false},
	{"opener: neuer tab/ansicht (anteil)", false},
	{"kettentiefe max (log)", false},
	{"domains je besuch", false},
	{"adressen je besuch", false},
	{"externer referrer (anteil)", false},
	{"ntp-kandidat (anteil)", false},
	{"segment (anteil)", true}, // Segmente legt Chromium nur für getippte Aufrufe und Lesezeichen an
	{"stunde sin", false},
	{"stunde cos", false},
	{"getippt (anteil)", true},
	{"lesezeichen (anteil)", true},
	{"adressleiste suche (anteil)", true},
	{"aus adressleiste (anteil)", true},
	{"omnibox-score (anteil)", true},
	{"einstieg per eingabe", true},
}

// Sitzungen teilt Besuche (zeitlich sortiert) an Lücken über SessionGap und bildet Merkmale.
// Sitzungen mit weniger als minBesuche fallen weg.
func Sitzungen(bs []besuch, minBesuche int) []Sitzung {
	sort.SliceStable(bs, func(i, j int) bool { return bs[i].t.Before(bs[j].t) })
	var out []Sitzung
	for i := 0; i < len(bs); {
		j := i + 1
		for j < len(bs) && bs[j].t.Sub(bs[j-1].t) <= SessionGap {
			j++
		}
		if j-i >= minBesuche {
			out = append(out, Sitzung{Start: bs[i].t, X: merkmale(bs[i:j])})
		}
		i = j
	}
	return out
}

func merkmale(s []besuch) []float64 {
	n := float64(len(s))
	anteil := func(f func(b besuch) bool) float64 {
		c := 0
		for _, b := range s {
			if f(b) {
				c++
			}
		}
		return float64(c) / n
	}
	core := func(b besuch) int { return int(b.tr & 0xFF) }
	var verweil, abstand []float64
	for i, b := range s {
		if b.dur > 0 && b.dur < 2*time.Hour {
			verweil = append(verweil, b.dur.Seconds())
		}
		if i > 0 {
			abstand = append(abstand, b.t.Sub(s[i-1].t).Seconds())
		}
	}
	depth := map[int64]int{}
	maxD := 0
	hosts, urls := map[string]bool{}, map[string]bool{}
	for _, b := range s {
		d := 0
		if p, ok := depth[b.from]; ok && b.from != 0 {
			d = p + 1
		}
		depth[b.id] = d
		if d > maxD {
			maxD = d
		}
		hosts[b.host] = true
		urls[b.url] = true
	}
	h := float64(s[0].t.Hour()) + float64(s[0].t.Minute())/60
	first := core(s[0])
	return []float64{
		math.Log(n),
		math.Log1p(s[len(s)-1].t.Sub(s[0].t).Minutes()),
		math.Log1p(median(verweil)),
		anteil(func(b besuch) bool { return b.dur == 0 }),
		math.Log1p(median(abstand)),
		cv(abstand),
		anteil(func(b besuch) bool { return core(b) == tLink }),
		anteil(func(b besuch) bool { return core(b) == tFormSubmit }),
		anteil(func(b besuch) bool { return core(b) == tReload }),
		anteil(func(b besuch) bool { return core(b) == tAutoToplevel }),
		anteil(func(b besuch) bool { return b.tr&qForwardBack != 0 }),
		anteil(func(b besuch) bool { return b.tr&qHomePage != 0 }),
		anteil(func(b besuch) bool { return b.tr&qFromAPI != 0 }),
		anteil(func(b besuch) bool { return b.tr&(qClientRedirect|qServerRedirect) != 0 }),
		anteil(func(b besuch) bool { return b.from != 0 }),
		anteil(func(b besuch) bool { return b.opener != 0 }),
		math.Log1p(float64(maxD)),
		float64(len(hosts)) / n,
		float64(len(urls)) / n,
		anteil(func(b besuch) bool { return b.extRf }),
		anteil(func(b besuch) bool { return b.ntp }),
		anteil(func(b besuch) bool { return b.segment }),
		math.Sin(2 * math.Pi * h / 24),
		math.Cos(2 * math.Pi * h / 24),
		anteil(func(b besuch) bool { return core(b) == tTyped }),
		anteil(func(b besuch) bool { return core(b) == tAutoBookmark }),
		anteil(func(b besuch) bool { c := core(b); return c == tGenerated || c == tKeyword || c == tKeywordGen }),
		anteil(func(b besuch) bool { return b.tr&qFromAddressBar != 0 }),
		anteil(func(b besuch) bool { return b.omni }),
		b2f(first == tTyped || first == tAutoBookmark || first == tGenerated || first == tKeyword || first == tKeywordGen),
	}
}

func b2f(b bool) float64 {
	if b {
		return 1
	}
	return 0
}

func median(xs []float64) float64 {
	if len(xs) == 0 {
		return 0
	}
	c := append([]float64(nil), xs...)
	sort.Float64s(c)
	if len(c)%2 == 1 {
		return c[len(c)/2]
	}
	return (c[len(c)/2-1] + c[len(c)/2]) / 2
}

func cv(xs []float64) float64 {
	if len(xs) < 2 {
		return 0
	}
	m := 0.0
	for _, x := range xs {
		m += x
	}
	m /= float64(len(xs))
	if m == 0 {
		return 0
	}
	v := 0.0
	for _, x := range xs {
		v += (x - m) * (x - m)
	}
	return math.Sqrt(v/float64(len(xs))) / m
}

// ProfilSitzungen: Sitzungen eines Profils seit since, mit mindestens minBesuche Besuchen.
// fremd: über Sync von anderen Geräten stammende Besuche (ausgelassen).
func ProfilSitzungen(profileDir string, since time.Time, minBesuche int) ([]Sitzung, int, error) {
	bs, fremd, err := lesen(profileDir, since)
	if err != nil {
		return nil, 0, err
	}
	return Sitzungen(bs, minBesuche), fremd, nil
}

// BesucheSeit zählt alle Besuche eines Profils seit t (Abnahme 10.4: nach dem Kill darf keiner
// dazukommen).
func BesucheSeit(profileDir string, t time.Time) (int, error) {
	n := 0
	err := calibrate.WithHistory(profileDir, func(db *sql.DB) error {
		return db.QueryRow(`SELECT count(*) FROM visits WHERE visit_time >= ?`, t.UnixMicro()+chromeToUnixUS).Scan(&n)
	})
	return n, err
}
