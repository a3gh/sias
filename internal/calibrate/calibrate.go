// Package calibrate evaluates the user's Brave history and stores only distributions
// (spec F-K1/F-K2): no URLs, no domains, no titles. Addresses are only compared in memory
// (same/other site); only the result is stored.
package calibrate

import (
	"database/sql"
	"fmt"
	"io"
	"math"
	"net/url"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"

	_ "modernc.org/sqlite"

	"sias/internal/vorgaben"
)

// Visit is a single page visit, reduced to what the calibration needs.
type Visit struct {
	Time       time.Time
	Duration   time.Duration
	Transition int // core transition type (transition & 0xFF)
	// Opener: opened in a new tab – opener_visit set AND the opener is in another tab. In the same
	// tab Brave also sets opener_visit for address changes within a page (Maps, web apps):
	// HerkunftAnsicht.
	Opener bool
	// Herkunft: whether the opener or previous visit was on the same site (only the result of the
	// comparison is kept, no address).
	Herkunft int
	Karte    bool // Google Maps (every map view is a visit of its own)
	// Vordergrund: time the page was visible in front, including later views within the same
	// page; 0 = unknown. Unlike Duration without time in background tabs.
	Vordergrund time.Duration
	Typ         int
	// Ansicht: for a view within a page, the time on the previous view (gap, from AnsichtAb on);
	// 0 = none or unknown.
	Ansicht time.Duration
	// Suche: new query or the same one again (paging, back); the term itself is not kept.
	// Treffer: a result was opened from this results page.
	Suche   int
	Treffer bool
}

// Search query of a visit.
const (
	SucheKeine = iota
	SucheNeu
	SucheGleich
)

// AnsichtAb: shorter gaps between views are address changes by script, not a view anyone
// reads.
const AnsichtAb = vorgaben.AnsichtAb

// Page type for the reading time.
const (
	TypSeite = iota
	TypSuche // results page of a search engine
	TypStart // start page
)

// seitentyp estimates the page type from the address (only the type is kept).
func seitentyp(raw string) int {
	u, err := url.Parse(raw)
	if err != nil {
		return TypSeite
	}
	switch h := strings.TrimPrefix(u.Hostname(), "www."); {
	// Google's intermediate address /url?q=… is not a search but the way to the result.
	case u.Query().Get("q") != "" && (h == "duckduckgo.com" || u.Path == "/search" && (h == "search.brave.com" || h == "bing.com" || strings.HasPrefix(h, "google."))):
		return TypSuche
	case strings.Trim(u.Path, "/") == "" && u.RawQuery == "":
		return TypStart
	}
	return TypSeite
}

// suchbegriff: query of a results page.
func suchbegriff(raw string) string {
	u, err := url.Parse(raw)
	if err != nil {
		return ""
	}
	return u.Query().Get("q")
}

// IsMaps: the address is a Google Maps view.
func IsMaps(raw string) bool {
	u, err := url.Parse(raw)
	if err != nil {
		return false
	}
	h := u.Hostname()
	return (h == "www.google.com" || h == "google.com" || h == "maps.google.com") && strings.HasPrefix(u.Path, "/maps")
}

// Origin of a visit.
const (
	HerkunftUnbekannt = iota // neither previous visit nor opener (or outside the period)
	HerkunftGleich           // opener/previous visit on the same site
	HerkunftFremd            // opener/previous visit on another site
	HerkunftSync             // synced from another device
	HerkunftAnsicht          // new view within the same page (opener in the same tab)
	HerkunftUnklar           // origin known, but tab unknown – does not count
)

// Site: host without "www." – the same comparison as for the noise (same/other site).
func Site(raw string) string {
	u, err := url.Parse(raw)
	if err != nil {
		return ""
	}
	return strings.TrimPrefix(u.Hostname(), "www.")
}

// Chromium transition types (core).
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
	qualChainEnd       = 0x20000000
	qualClientRedirect = 0x40000000
	qualServerRedirect = 0x80000000
)

// SessionGap separates sessions.
const SessionGap = vorgaben.SessionGap

// Stats are the stored distributions.
type Stats struct {
	ErzeugtAm        time.Time      `json:"erzeugt_am"`
	Zeitraum         [2]string      `json:"zeitraum"`
	Tage             int            `json:"tage"`
	Besuche          int            `json:"besuche"`
	Sitzungen        int            `json:"sitzungen"`
	Wochenprofil     [7][24]float64 `json:"wochenprofil"` // share of visits per weekday (0=Mon) x hour
	SitzungenProTag  Quantile       `json:"sitzungen_pro_tag"`
	SitzungsdauerMin Quantile       `json:"sitzungsdauer_min"`
	// Sessions on this computer (without visits via sync): starts per weekday × hour and time in
	// sessions in hours (plus 5 min lead-in per session). Together with the uptime this gives the
	// start rate per operating hour and the share of uptime in which you browse.
	Starts       [7][24]float64 `json:"sitzungsstarts"`
	InSitzungStd float64        `json:"in_sitzung_std"`
	// Laufzeit: when the computer ran in the same period, in hours per weekday × hour (boot list,
	// internal/uptime); empty = unknown. Set by the caller, not by Compute.
	Laufzeit            [7][24]float64     `json:"laufzeit_std"`
	SeitenProSitzung    Quantile           `json:"seiten_pro_sitzung"`
	VerweildauerSek     Quantile           `json:"verweildauer_sek"`
	AbstandInSitzungSek Quantile           `json:"abstand_in_sitzung_sek"`
	Uebergaenge         map[string]float64 `json:"uebergaenge"` // share link/typed/bookmark/search/...
	// New tabs (P4): share of links opened in a new tab, split into links to the same site and to
	// another one. Einstieg: share of "other site in new tab" among all links to another site in a
	// new tab or without origin – that is how the noise opens entries and searches (an extension
	// cannot produce typed visits).
	NeuerTabGleich   float64 `json:"neuer_tab_gleiche_seite"`
	NeuerTabFremd    float64 `json:"neuer_tab_andere_seite"`
	NeuerTabEinstieg float64 `json:"neuer_tab_einstieg"`
	// number of link visits per origin (synced ones excluded), basis of the shares.
	LinksGleich       int `json:"links_gleiche_seite"`
	LinksFremd        int `json:"links_andere_seite"`
	LinksOhneHerkunft int `json:"links_ohne_herkunft"`
	// LinksAnsicht: new views within a page (no click to a new page, no new tab); they do not
	// count in the shares.
	LinksAnsicht int `json:"links_ansichten"`
	// Lesezeit (P4): foreground time per page in seconds, by page type, from 1 s on (below are
	// transit pages); LesezeitN: number of pages per type.
	LesezeitSuche Quantile `json:"lesezeit_suche_sek"`
	LesezeitStart Quantile `json:"lesezeit_start_sek"`
	LesezeitSeite Quantile `json:"lesezeit_seite_sek"`
	LesezeitN     [3]int   `json:"lesezeit_anzahl"`
	// Ansicht: time per view within a page (web apps), from AnsichtAb on; AnsichtN: count.
	Ansicht  Quantile `json:"ansicht_sek"`
	AnsichtN int      `json:"ansicht_anzahl"`
	// Pausen: share of gaps over PauseAb before a new page (within a session) and their length –
	// another window, a conversation, coffee.
	PausenAnteil float64 `json:"pausen_anteil"`
	// Searches (12.12.2026): share of new queries among the new pages; share with an opened result;
	// share of searches without a result that are directly followed by the next search.
	SuchenN      int      `json:"suchen_anzahl"`
	SuchenAnteil float64  `json:"suchen_anteil"`
	SucheTreffer float64  `json:"suche_treffer"`
	SucheErneut  float64  `json:"suche_erneut"`
	PausenSek    Quantile `json:"pausen_sek"`
	// New pages: without views within a page, reloads, maps, repetitions of the same search and
	// bookmarks (folder opened at once). AbstandNeu: time between two of them.
	NeueSeiten    int      `json:"neue_seiten"`
	AbstandNeuSek Quantile `json:"abstand_neue_seiten_sek"`

	// Maps (P4): share of sessions with Google Maps and views per trip (visits on Maps without a
	// longer interruption).
	KartenSitzungen float64  `json:"karten_sitzungen"`
	KartenAnsichten Quantile `json:"karten_ansichten"`
}

// Quantile summarises a distribution.
type Quantile struct {
	P10    float64 `json:"p10"`
	P25    float64 `json:"p25"`
	P50    float64 `json:"p50"`
	P75    float64 `json:"p75"`
	P90    float64 `json:"p90"`
	Mittel float64 `json:"mittel"`
}

// Chromium timestamp: microseconds since 1601-01-01 UTC. The difference to the Unix epoch does
// not fit into time.Duration (max. ~292 years), hence the conversion via Unix microseconds.
const chromeToUnixUS = int64(11644473600) * 1_000_000

func fromChrome(us int64) time.Time { return time.UnixMicro(us - chromeToUnixUS) }

func toChrome(t time.Time) int64 { return t.UnixMicro() + chromeToUnixUS }

// ReadHistory reads visits from a profile's history file. The file is first copied to a
// private directory under $XDG_RUNTIME_DIR (tmpfs), because Brave locks it.
func ReadHistory(profileDir string, since time.Time) ([]Visit, error) {
	var out []Visit
	err := withHistory(profileDir, func(db *sql.DB) error {
		// Addresses only for the same/other site comparison: the host per visit stays in memory,
		// only the result (origin) is kept. No titles.
		rows, err := db.Query(`SELECT v.id, v.visit_time, v.visit_duration, v.transition, v.from_visit, v.opener_visit,
			v.originator_cache_guid != '', COALESCE(u.url, ''), COALESCE(a.tab_id, -1), COALESCE(a.total_foreground_duration, -1)
			FROM visits v LEFT JOIN urls u ON u.id = v.url
			LEFT JOIN context_annotations a ON a.visit_id = v.id
			WHERE v.visit_time >= ? ORDER BY v.visit_time`,
			toChrome(since.Add(-24*time.Hour)))
		if err != nil {
			return err
		}
		defer rows.Close()
		site := map[int64]string{}
		tabs := map[int64]int64{}
		such := map[int64]int{}       // visit → position in out of the search it came from (results page, redirect)
		letzte := -1                  // position of the last new search in out
		lastQ := ""                   // last query, only for comparison
		doc := map[int64]int{}        // visit → position of its page in out (for views within it)
		grenze := map[int]time.Time{} // page (position in out) → start of its last view
		for rows.Next() {
			var id, t, d, tr, fv, op, tab, fg int64
			var sync bool
			var raw string
			if err := rows.Scan(&id, &t, &d, &tr, &fv, &op, &sync, &raw, &tab, &fg); err != nil {
				return err
			}
			here := Site(raw)
			site[id] = here
			tabs[id] = tab
			u := uint32(tr)
			src := op
			if src == 0 {
				src = fv
			}
			istSuche := seitentyp(raw) == TypSuche
			if i, ok := such[src]; ok && !istSuche {
				// result, also via intermediate addresses of the search engine (/url?q=…).
				if here != site[src] || !strings.Contains(here, "google.") {
					out[i].Treffer = true
				}
				if u&qualChainEnd == 0 || strings.Contains(here, "google.") {
					such[id] = i
				}
			}
			if !keepVisit(u) || fromChrome(t).Before(since) {
				continue
			}
			v := Visit{Time: fromChrome(t).Local(), Duration: time.Duration(d) * time.Microsecond, Transition: int(u & 0xFF), Karte: IsMaps(raw)}
			from, ok := site[src]
			switch {
			case sync:
				v.Herkunft = HerkunftSync
			case src == 0 || !ok:
				v.Herkunft = HerkunftUnbekannt
			case tab <= 0 || tabs[src] <= 0:
				v.Herkunft = HerkunftUnklar
			case op != 0 && tab == tabs[op]:
				v.Herkunft = HerkunftAnsicht
			case from == here:
				v.Herkunft = HerkunftGleich
			default:
				v.Herkunft = HerkunftFremd
			}
			v.Opener = op != 0 && (v.Herkunft == HerkunftGleich || v.Herkunft == HerkunftFremd)
			if istSuche && !sync {
				q := strings.ToLower(strings.TrimSpace(suchbegriff(raw)))
				if v.Suche = SucheGleich; q != lastQ {
					v.Suche, lastQ = SucheNeu, q
					such[id] = len(out)
				} else if i, ok := such[src]; ok {
					such[id] = i
				} else if letzte >= 0 {
					such[id] = letzte
				}
				if v.Suche == SucheNeu {
					letzte = len(out)
				}
			}
			if fg > 0 && !sync && !v.Karte {
				v.Vordergrund, v.Typ = time.Duration(fg)*time.Microsecond, seitentyp(raw)
			}
			if i, ok := doc[op]; ok && v.Herkunft == HerkunftAnsicht {
				doc[id] = i
				out[i].Vordergrund += v.Vordergrund
				v.Vordergrund = 0
				// Time per view: gap between two views. The page's reading time keeps all views (Brave
				// attributes them to the first visit): many pages change their address by themselves after
				// seconds; measured up to the first view, the start page would drop from 22 s to 7 s
				// (13.12.2026). Address changes below AnsichtAb do not count.
				if g, ok := grenze[i]; !ok {
					if v.Time.Sub(out[i].Time) >= AnsichtAb {
						grenze[i] = v.Time
					}
				} else if gap := v.Time.Sub(g); gap >= AnsichtAb {
					v.Ansicht = gap
					grenze[i] = v.Time
				}
			} else {
				doc[id] = len(out)
			}
			out = append(out, v)
		}
		return rows.Err()
	})
	return out, err
}

// ScanVisits calls fn for every own visit since since with address and page title
// (base persona, F-P5). Addresses and titles leave this function only in fn; the caller may
// keep only distributions from them (F-K2).
func ScanVisits(profileDir string, since time.Time, fn func(t time.Time, rawURL, title string)) error {
	return scanVisits(profileDir, since, keepVisit, fn)
}

// ScanVisitsMitWeiterleitungen like ScanVisits, but with all entries of redirects (only
// embedded frames are missing): check pages (captchas, Cloudflare) are almost always
// redirects (sias captchas, acceptance 10.7).
func ScanVisitsMitWeiterleitungen(profileDir string, since time.Time, fn func(t time.Time, rawURL, title string)) error {
	return scanVisits(profileDir, since, func(u uint32) bool {
		core := int(u & 0xFF)
		return core != tAutoSubframe && core != tManualSubframe
	}, fn)
}

func scanVisits(profileDir string, since time.Time, keep func(uint32) bool, fn func(t time.Time, rawURL, title string)) error {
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
			if !keep(uint32(tr)) {
				continue
			}
			fn(fromChrome(t).Local(), raw.String, title.String)
		}
		return rows.Err()
	})
}

// WithHistory: withHistory for other packages (sias spuren).
func WithHistory(profileDir string, fn func(*sql.DB) error) error { return withHistory(profileDir, fn) }

// withHistory copies the history file to a private directory under $XDG_RUNTIME_DIR
// (tmpfs), opens the copy read-only and deletes it afterwards.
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

// keepVisit: only own navigations count. Redirect targets (redirect bit without chain start)
// and automatic redirects via links/meta refresh are dropped. Brave additionally marks searches
// from the address bar (GENERATED) as client redirect with chain start – those count,
// otherwise this search path would be missing from the calibration entirely.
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

// lokaleSitzungen: sessions only from visits on this computer (sync from the phone excluded):
// starts per weekday × hour and time in sessions including 5 min lead-in, in hours.
func lokaleSitzungen(vs []Visit) (starts [7][24]float64, std float64) {
	var start, prev time.Time
	flush := func() {
		if start.IsZero() {
			return
		}
		t := start.Local()
		starts[(int(t.Weekday())+6)%7][t.Hour()]++
		std += (prev.Sub(start) + 5*time.Minute).Hours()
	}
	for _, v := range vs {
		if v.Herkunft == HerkunftSync {
			continue
		}
		if start.IsZero() || v.Time.Sub(prev) > SessionGap {
			flush()
			start = v.Time
		}
		prev = v.Time
	}
	flush()
	return
}

// Compute computes the distributions from sorted visits.
func Compute(vs []Visit) Stats {
	st := Stats{ErzeugtAm: time.Now(), Besuche: len(vs), Uebergaenge: map[string]float64{}}
	if len(vs) == 0 {
		return st
	}
	sort.Slice(vs, func(i, j int) bool { return vs[i].Time.Before(vs[j].Time) })
	first, last := vs[0].Time, vs[len(vs)-1].Time
	st.Zeitraum = [2]string{first.Format("2006-01-02"), last.Format("2006-01-02")}
	st.Tage = int(last.Sub(first).Hours()/24) + 1

	// weekly profile
	for _, v := range vs {
		wd := (int(v.Time.Weekday()) + 6) % 7 // Mon=0
		st.Wochenprofil[wd][v.Time.Hour()]++
	}
	for d := range st.Wochenprofil {
		for h := range st.Wochenprofil[d] {
			st.Wochenprofil[d][h] /= float64(len(vs))
		}
	}

	// sessions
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
	st.Starts, st.InSitzungStd = lokaleSitzungen(vs)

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

	st.KartenSitzungen, st.KartenAnsichten = karten(vs)
	st.suchen(vs)
	st.PausenAnteil, st.PausenSek = pausen(vs)
	st.NeueSeiten, st.AbstandNeuSek = neueSeiten(vs)
	var lese [3][]float64
	for _, v := range vs {
		if v.Vordergrund >= time.Second && v.Vordergrund < 2*time.Hour && v.Transition != tReload {
			lese[v.Typ] = append(lese[v.Typ], v.Vordergrund.Seconds())
		}
	}
	st.LesezeitSeite, st.LesezeitSuche, st.LesezeitStart = quantile(lese[TypSeite]), quantile(lese[TypSuche]), quantile(lese[TypStart])
	for i := range lese {
		st.LesezeitN[i] = len(lese[i])
	}
	var ansicht []float64
	for _, v := range vs {
		if v.Ansicht > 0 && v.Ansicht < 2*time.Hour {
			ansicht = append(ansicht, v.Ansicht.Seconds())
		}
	}
	st.Ansicht, st.AnsichtN = quantile(ansicht), len(ansicht)
	st.SitzungenProTag = quantile(tage)
	st.SitzungsdauerMin = quantile(dauer)
	st.SeitenProSitzung = quantile(seiten)
	st.VerweildauerSek = quantile(verweil)
	st.AbstandInSitzungSek = quantile(abstand)

	neuGleich, neuFremd := 0, 0
	for _, v := range vs {
		st.Uebergaenge[transitionName(v.Transition)]++
		if v.Transition != tLink {
			continue
		}
		switch v.Herkunft {
		case HerkunftGleich:
			st.LinksGleich++
			if v.Opener {
				neuGleich++
			}
		case HerkunftFremd:
			st.LinksFremd++
			if v.Opener {
				neuFremd++
			}
		case HerkunftUnbekannt:
			st.LinksOhneHerkunft++
		case HerkunftAnsicht:
			st.LinksAnsicht++
		}
	}
	if st.LinksGleich > 0 {
		st.NeuerTabGleich = float64(neuGleich) / float64(st.LinksGleich)
	}
	if st.LinksFremd > 0 {
		st.NeuerTabFremd = float64(neuFremd) / float64(st.LinksFremd)
	}
	if n := neuFremd + st.LinksOhneHerkunft; n > 0 {
		st.NeuerTabEinstieg = float64(neuFremd) / float64(n)
	}
	for k := range st.Uebergaenge {
		st.Uebergaenge[k] /= float64(len(vs))
	}
	return st
}

// neueSeite: views, reloads, maps, the same search again and bookmarks (folder opened at
// once) are not new pages.
func (v *Visit) neueSeite() bool {
	return v.Herkunft != HerkunftSync && (v.Herkunft != HerkunftAnsicht || v.Suche == SucheNeu) && v.Transition != tReload &&
		!v.Karte && v.Suche != SucheGleich && v.Transition != tAutoBookmark
}

// Sitzungen splits time-sorted visits at gaps over SessionGap; sessions with fewer than minB
// visits are dropped (as with the classifier).
func Sitzungen(vs []Visit, minB int) [][]Visit {
	var out [][]Visit
	a := 0
	for i := 1; i <= len(vs); i++ {
		if i < len(vs) && vs[i].Time.Sub(vs[i-1].Time) <= SessionGap {
			continue
		}
		if i-a >= minB {
			out = append(out, vs[a:i:i])
		}
		a = i
	}
	return out
}

// neueSeiten: number of new pages and the gap between them within a session.
func neueSeiten(vs []Visit) (int, Quantile) {
	n := 0
	var gaps []float64
	var last time.Time
	for i := range vs {
		if !vs[i].neueSeite() {
			continue
		}
		if g := vs[i].Time.Sub(last); n > 0 && g <= SessionGap {
			gaps = append(gaps, g.Seconds())
		}
		last = vs[i].Time
		n++
	}
	return n, quantile(gaps)
}

// suchen: share of new searches among the new pages and what follows a search.
func (st *Stats) suchen(vs []Visit) {
	n, treffer, ohne, erneut, seiten := 0, 0, 0, 0, 0
	var offen *Visit // last search without a result
	for i := range vs {
		v := &vs[i]
		if !v.neueSeite() {
			continue
		}
		seiten++
		if offen != nil && v.Suche == SucheNeu && v.Time.Sub(offen.Time) <= SessionGap {
			erneut++
		}
		offen = nil
		if v.Suche != SucheNeu {
			continue
		}
		n++
		if v.Treffer {
			treffer++
		} else {
			ohne++
			offen = v
		}
	}
	st.SuchenN = n
	if n > 0 {
		st.SuchenAnteil, st.SucheTreffer = float64(n)/float64(seiten), float64(treffer)/float64(n)
	}
	if ohne > 0 {
		st.SucheErneut = float64(erneut) / float64(ohne)
	}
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

// PauseAb: from this gap on, the time before a new page counts as a pause.
const PauseAb = vorgaben.PauseAb

// pausen measures the gaps before new pages; new views and reloads end a pause but do not
// count as a new page (Maps and pages that reload themselves).
func pausen(vs []Visit) (float64, Quantile) {
	n, long := 0, []float64(nil)
	for i := 1; i < len(vs); i++ {
		v := vs[i]
		gap := v.Time.Sub(vs[i-1].Time)
		if gap > SessionGap || v.Herkunft == HerkunftAnsicht || v.Transition == tReload {
			continue
		}
		n++
		if gap > PauseAb {
			long = append(long, gap.Seconds())
		}
	}
	if n == 0 {
		return 0, Quantile{}
	}
	return float64(len(long)) / float64(n), quantile(long)
}

// karten: share of sessions with Maps and views per trip. A trip ends when more than 2 min of
// other pages lie in between or no map view came for 10 min.
func karten(vs []Visit) (float64, Quantile) {
	var trips []float64
	sessions, withMaps := 0, 0
	run, inSession := 0, false
	var last, prev time.Time
	flush := func() {
		if run > 0 {
			trips = append(trips, float64(run))
		}
		run = 0
	}
	for i, v := range vs {
		if i == 0 || v.Time.Sub(prev) > SessionGap {
			flush()
			sessions++
			inSession = false
		}
		prev = v.Time
		if v.Karte {
			if run > 0 && v.Time.Sub(last) > 10*time.Minute {
				flush()
			}
			if !inSession {
				withMaps++
				inSession = true
			}
			run++
			last = v.Time
		} else if run > 0 && v.Time.Sub(last) > 2*time.Minute {
			flush()
		}
	}
	flush()
	if sessions == 0 {
		return 0, Quantile{}
	}
	return float64(withMaps) / float64(sessions), quantile(trips)
}
