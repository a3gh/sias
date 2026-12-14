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

	"sias/internal/defaults"
)

// Visit is a single page visit, reduced to what the calibration needs.
type Visit struct {
	Time       time.Time
	Duration   time.Duration
	Transition int // core transition type (transition & 0xFF)
	// Opener: opened in a new tab – opener_visit set AND the opener is in another tab. In the same
	// tab Brave also sets opener_visit for address changes within a page (Maps, web apps):
	// OriginView.
	Opener bool
	// Origin: whether the opener or previous visit was on the same site (only the result of the
	// comparison is kept, no address).
	Origin    int
	MapsShare bool // Google Maps (every map view is a visit of its own)
	// Foreground: time the page was visible in front, including later views within the same
	// page; 0 = unknown. Unlike Duration without time in background tabs.
	Foreground time.Duration
	PageType   int
	// View: for a view within a page, the time on the previous view (gap, from ViewFrom on);
	// 0 = none or unknown.
	View time.Duration
	// Search: new query or the same one again (paging, back); the term itself is not kept.
	// Hits: a result was opened from this results page.
	Search int
	Hits   bool
}

// Search query of a visit.
const (
	SearchNone = iota
	SearchNew
	SearchSame
)

// ViewFrom: shorter gaps between views are address changes by script, not a view anyone
// reads.
const ViewFrom = defaults.ViewFrom

// Page type for the reading time.
const (
	TypePage   = iota
	TypeSearch // results page of a search engine
	TypeStart  // start page
)

// pageType estimates the page type from the address (only the type is kept).
func pageType(raw string) int {
	u, err := url.Parse(raw)
	if err != nil {
		return TypePage
	}
	switch h := strings.TrimPrefix(u.Hostname(), "www."); {
	// Google's intermediate address /url?q=… is not a search but the way to the result.
	case u.Query().Get("q") != "" && (h == "duckduckgo.com" || u.Path == "/search" && (h == "search.brave.com" || h == "bing.com" || strings.HasPrefix(h, "google."))):
		return TypeSearch
	case strings.Trim(u.Path, "/") == "" && u.RawQuery == "":
		return TypeStart
	}
	return TypePage
}

// query: query of a results page.
func query(raw string) string {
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
	OriginUnknown = iota // neither previous visit nor opener (or outside the period)
	OriginSame           // opener/previous visit on the same site
	OriginOther          // opener/previous visit on another site
	OriginSync           // synced from another device
	OriginView           // new view within the same page (opener in the same tab)
	OriginUnclear        // origin known, but tab unknown – does not count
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
const SessionGap = defaults.SessionGap

// Stats are the stored distributions.
type Stats struct {
	CreatedAt          time.Time      `json:"created_at" alias:"erzeugt_am"`
	Period             [2]string      `json:"period" alias:"zeitraum"`
	Days               int            `json:"days" alias:"tage"`
	Visits             int            `json:"visits" alias:"besuche"`
	Sessions           int            `json:"sessions" alias:"sitzungen"`
	WeekProfile        [7][24]float64 `json:"week_profile" alias:"wochenprofil"` // share of visits per weekday (0=Mon) x hour
	SessionsPerDay     Quantile       `json:"sessions_per_day" alias:"sitzungen_pro_tag"`
	SessionDurationMin Quantile       `json:"session_duration_min" alias:"sitzungsdauer_min"`
	// Sessions on this computer (without visits via sync): starts per weekday × hour and time in
	// sessions in hours (plus 5 min lead-in per session). Together with the uptime this gives the
	// start rate per operating hour and the share of uptime in which you browse.
	Starts         [7][24]float64 `json:"session_starts" alias:"sitzungsstarts"`
	InSessionHours float64        `json:"in_session_hours" alias:"in_sitzung_std"`
	// Uptime: when the computer ran in the same period, in hours per weekday × hour (boot list,
	// internal/uptime); empty = unknown. Set by the caller, not by Compute.
	Uptime          [7][24]float64     `json:"uptime_hours" alias:"laufzeit_std"`
	PagesPerSession Quantile           `json:"pages_per_session" alias:"seiten_pro_sitzung"`
	DwellSec        Quantile           `json:"dwell_sec" alias:"verweildauer_sek"`
	GapInSessionSec Quantile           `json:"gap_in_session_sec" alias:"abstand_in_sitzung_sek"`
	Transitions     map[string]float64 `json:"transitions" alias:"uebergaenge"` // share link/typed/bookmark/search/...
	// New tabs (P4): share of links opened in a new tab, split into links to the same site and to
	// another one. Entry: share of "other site in new tab" among all links to another site in a
	// new tab or without origin – that is how the noise opens entries and searches (an extension
	// cannot produce typed visits).
	NewTabSame  float64 `json:"new_tab_same_page" alias:"neuer_tab_gleiche_seite"`
	NewTabOther float64 `json:"new_tab_other_page" alias:"neuer_tab_andere_seite"`
	NewTabEntry float64 `json:"new_tab_entry" alias:"neuer_tab_einstieg"`
	// number of link visits per origin (synced ones excluded), basis of the shares.
	LinksSame     int `json:"links_same_page" alias:"links_gleiche_seite"`
	LinksOther    int `json:"links_other_page" alias:"links_andere_seite"`
	LinksNoOrigin int `json:"links_no_origin" alias:"links_ohne_herkunft"`
	// LinksView: new views within a page (no click to a new page, no new tab); they do not
	// count in the shares.
	LinksView int `json:"links_views" alias:"links_ansichten"`
	// ReadTime (P4): foreground time per page in seconds, by page type, from 1 s on (below are
	// transit pages); ReadTimeN: number of pages per type.
	ReadTimeSearch Quantile `json:"read_time_search_sec" alias:"lesezeit_suche_sek"`
	ReadTimeStart  Quantile `json:"read_time_start_sec" alias:"lesezeit_start_sek"`
	ReadTimePage   Quantile `json:"read_time_page_sec" alias:"lesezeit_seite_sek"`
	ReadTimeN      [3]int   `json:"read_time_count" alias:"lesezeit_anzahl"`
	// View: time per view within a page (web apps), from ViewFrom on; ViewN: count.
	View  Quantile `json:"view_sec" alias:"ansicht_sek"`
	ViewN int      `json:"view_count" alias:"ansicht_anzahl"`
	// Pausen: share of gaps over PauseFrom before a new page (within a session) and their length –
	// another window, a conversation, coffee.
	PausesShare float64 `json:"pause_share" alias:"pausen_anteil"`
	// Searches (12.12.2026): share of new queries among the new pages; share with an opened result;
	// share of searches without a result that are directly followed by the next search.
	SearchN     int      `json:"search_count" alias:"suchen_anzahl"`
	SearchShare float64  `json:"search_share" alias:"suchen_anteil"`
	SearchHit   float64  `json:"search_hits" alias:"suche_treffer"`
	SearchAgain float64  `json:"search_again" alias:"suche_erneut"`
	PausesSec   Quantile `json:"pause_sec" alias:"pausen_sek"`
	// New pages: without views within a page, reloads, maps, repetitions of the same search and
	// bookmarks (folder opened at once). AbstandNeu: time between two of them.
	NewPages  int      `json:"new_pages" alias:"neue_seiten"`
	GapNewSec Quantile `json:"gap_new_pages_sec" alias:"abstand_neue_seiten_sek"`

	// Maps (P4): share of sessions with Google Maps and views per trip (visits on Maps without a
	// longer interruption).
	MapSessions float64  `json:"map_sessions" alias:"karten_sitzungen"`
	MapViews    Quantile `json:"map_views" alias:"karten_ansichten"`
}

// Quantile summarises a distribution.
type Quantile struct {
	P10  float64 `json:"p10"`
	P25  float64 `json:"p25"`
	P50  float64 `json:"p50"`
	P75  float64 `json:"p75"`
	P90  float64 `json:"p90"`
	Mean float64 `json:"mean" alias:"mittel"`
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
		search := map[int64]int{}    // visit → position in out of the search it came from (results page, redirect)
		lastOne := -1                // position of the last new search in out
		lastQ := ""                  // last query, only for comparison
		doc := map[int64]int{}       // visit → position of its page in out (for views within it)
		limit := map[int]time.Time{} // page (position in out) → start of its last view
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
			isSearch := pageType(raw) == TypeSearch
			if i, ok := search[src]; ok && !isSearch {
				// result, also via intermediate addresses of the search engine (/url?q=…).
				if here != site[src] || !strings.Contains(here, "google.") {
					out[i].Hits = true
				}
				if u&qualChainEnd == 0 || strings.Contains(here, "google.") {
					search[id] = i
				}
			}
			if !keepVisit(u) || fromChrome(t).Before(since) {
				continue
			}
			v := Visit{Time: fromChrome(t).Local(), Duration: time.Duration(d) * time.Microsecond, Transition: int(u & 0xFF), MapsShare: IsMaps(raw)}
			from, ok := site[src]
			switch {
			case sync:
				v.Origin = OriginSync
			case src == 0 || !ok:
				v.Origin = OriginUnknown
			case tab <= 0 || tabs[src] <= 0:
				v.Origin = OriginUnclear
			case op != 0 && tab == tabs[op]:
				v.Origin = OriginView
			case from == here:
				v.Origin = OriginSame
			default:
				v.Origin = OriginOther
			}
			v.Opener = op != 0 && (v.Origin == OriginSame || v.Origin == OriginOther)
			if isSearch && !sync {
				q := strings.ToLower(strings.TrimSpace(query(raw)))
				if v.Search = SearchSame; q != lastQ {
					v.Search, lastQ = SearchNew, q
					search[id] = len(out)
				} else if i, ok := search[src]; ok {
					search[id] = i
				} else if lastOne >= 0 {
					search[id] = lastOne
				}
				if v.Search == SearchNew {
					lastOne = len(out)
				}
			}
			if fg > 0 && !sync && !v.MapsShare {
				v.Foreground, v.PageType = time.Duration(fg)*time.Microsecond, pageType(raw)
			}
			if i, ok := doc[op]; ok && v.Origin == OriginView {
				doc[id] = i
				out[i].Foreground += v.Foreground
				v.Foreground = 0
				// Time per view: gap between two views. The page's reading time keeps all views (Brave
				// attributes them to the first visit): many pages change their address by themselves after
				// seconds; measured up to the first view, the start page would drop from 22 s to 7 s
				// (13.12.2026). Address changes below ViewFrom do not count.
				if g, ok := limit[i]; !ok {
					if v.Time.Sub(out[i].Time) >= ViewFrom {
						limit[i] = v.Time
					}
				} else if gap := v.Time.Sub(g); gap >= ViewFrom {
					v.View = gap
					limit[i] = v.Time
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

// ScanVisitsWithRedirects like ScanVisits, but with all entries of redirects (only
// embedded frames are missing): check pages (captchas, Cloudflare) are almost always
// redirects (sias captchas, acceptance 10.7).
func ScanVisitsWithRedirects(profileDir string, since time.Time, fn func(t time.Time, rawURL, title string)) error {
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

// WithHistory: withHistory for other packages (sias traces).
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

// localSessions: sessions only from visits on this computer (sync from the phone excluded):
// starts per weekday × hour and time in sessions including 5 min lead-in, in hours.
func localSessions(vs []Visit) (starts [7][24]float64, std float64) {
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
		if v.Origin == OriginSync {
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
	st := Stats{CreatedAt: time.Now(), Visits: len(vs), Transitions: map[string]float64{}}
	if len(vs) == 0 {
		return st
	}
	sort.Slice(vs, func(i, j int) bool { return vs[i].Time.Before(vs[j].Time) })
	first, last := vs[0].Time, vs[len(vs)-1].Time
	st.Period = [2]string{first.Format("2006-01-02"), last.Format("2006-01-02")}
	st.Days = int(last.Sub(first).Hours()/24) + 1

	// weekly profile
	for _, v := range vs {
		wd := (int(v.Time.Weekday()) + 6) % 7 // Mon=0
		st.WeekProfile[wd][v.Time.Hour()]++
	}
	for d := range st.WeekProfile {
		for h := range st.WeekProfile[d] {
			st.WeekProfile[d][h] /= float64(len(vs))
		}
	}

	// sessions
	var duration, pages, gapsSec []float64
	perDay := map[string]float64{}
	start, prev, n := vs[0].Time, vs[0].Time, 1
	flush := func() {
		duration = append(duration, prev.Sub(start).Minutes())
		pages = append(pages, float64(n))
		perDay[start.Format("2006-01-02")]++
	}
	for _, v := range vs[1:] {
		gap := v.Time.Sub(prev)
		if gap > SessionGap {
			flush()
			start, n = v.Time, 0
		} else {
			gapsSec = append(gapsSec, gap.Seconds())
		}
		prev = v.Time
		n++
	}
	flush()
	st.Sessions = len(duration)
	st.Starts, st.InSessionHours = localSessions(vs)

	days := make([]float64, 0, st.Days)
	for d := 0; d < st.Days; d++ {
		days = append(days, perDay[first.AddDate(0, 0, d).Format("2006-01-02")])
	}

	var dwell []float64
	for _, v := range vs {
		if v.Duration > 0 && v.Duration < 2*time.Hour {
			dwell = append(dwell, v.Duration.Seconds())
		}
	}

	st.MapSessions, st.MapViews = mapsStats(vs)
	st.search(vs)
	st.PausesShare, st.PausesSec = pauses(vs)
	st.NewPages, st.GapNewSec = newPages(vs)
	var reads [3][]float64
	for _, v := range vs {
		if v.Foreground >= time.Second && v.Foreground < 2*time.Hour && v.Transition != tReload {
			reads[v.PageType] = append(reads[v.PageType], v.Foreground.Seconds())
		}
	}
	st.ReadTimePage, st.ReadTimeSearch, st.ReadTimeStart = quantile(reads[TypePage]), quantile(reads[TypeSearch]), quantile(reads[TypeStart])
	for i := range reads {
		st.ReadTimeN[i] = len(reads[i])
	}
	var view []float64
	for _, v := range vs {
		if v.View > 0 && v.View < 2*time.Hour {
			view = append(view, v.View.Seconds())
		}
	}
	st.View, st.ViewN = quantile(view), len(view)
	st.SessionsPerDay = quantile(days)
	st.SessionDurationMin = quantile(duration)
	st.PagesPerSession = quantile(pages)
	st.DwellSec = quantile(dwell)
	st.GapInSessionSec = quantile(gapsSec)

	newSame, newOther := 0, 0
	for _, v := range vs {
		st.Transitions[transitionName(v.Transition)]++
		if v.Transition != tLink {
			continue
		}
		switch v.Origin {
		case OriginSame:
			st.LinksSame++
			if v.Opener {
				newSame++
			}
		case OriginOther:
			st.LinksOther++
			if v.Opener {
				newOther++
			}
		case OriginUnknown:
			st.LinksNoOrigin++
		case OriginView:
			st.LinksView++
		}
	}
	if st.LinksSame > 0 {
		st.NewTabSame = float64(newSame) / float64(st.LinksSame)
	}
	if st.LinksOther > 0 {
		st.NewTabOther = float64(newOther) / float64(st.LinksOther)
	}
	if n := newOther + st.LinksNoOrigin; n > 0 {
		st.NewTabEntry = float64(newOther) / float64(n)
	}
	for k := range st.Transitions {
		st.Transitions[k] /= float64(len(vs))
	}
	return st
}

// newPage: views, reloads, maps, the same search again and bookmarks (folder opened at
// once) are not new pages.
func (v *Visit) newPage() bool {
	return v.Origin != OriginSync && (v.Origin != OriginView || v.Search == SearchNew) && v.Transition != tReload &&
		!v.MapsShare && v.Search != SearchSame && v.Transition != tAutoBookmark
}

// Sessions splits time-sorted visits at gaps over SessionGap; sessions with fewer than minB
// visits are dropped (as with the classifier).
func Sessions(vs []Visit, minB int) [][]Visit {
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

// newPages: number of new pages and the gap between them within a session.
func newPages(vs []Visit) (int, Quantile) {
	n := 0
	var gaps []float64
	var last time.Time
	for i := range vs {
		if !vs[i].newPage() {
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

// search: share of new searches among the new pages and what follows a search.
func (st *Stats) search(vs []Visit) {
	n, hits, without, again, pages := 0, 0, 0, 0, 0
	var open *Visit // last search without a result
	for i := range vs {
		v := &vs[i]
		if !v.newPage() {
			continue
		}
		pages++
		if open != nil && v.Search == SearchNew && v.Time.Sub(open.Time) <= SessionGap {
			again++
		}
		open = nil
		if v.Search != SearchNew {
			continue
		}
		n++
		if v.Hits {
			hits++
		} else {
			without++
			open = v
		}
	}
	st.SearchN = n
	if n > 0 {
		st.SearchShare, st.SearchHit = float64(n)/float64(pages), float64(hits)/float64(n)
	}
	if without > 0 {
		st.SearchAgain = float64(again) / float64(without)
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
	return Quantile{P10: r(at(.1)), P25: r(at(.25)), P50: r(at(.5)), P75: r(at(.75)), P90: r(at(.9)), Mean: r(sum / float64(len(s)))}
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

// PauseFrom: from this gap on, the time before a new page counts as a pause.
const PauseFrom = defaults.PauseFrom

// pauses measures the gaps before new pages; new views and reloads end a pause but do not
// count as a new page (Maps and pages that reload themselves).
func pauses(vs []Visit) (float64, Quantile) {
	n, long := 0, []float64(nil)
	for i := 1; i < len(vs); i++ {
		v := vs[i]
		gap := v.Time.Sub(vs[i-1].Time)
		if gap > SessionGap || v.Origin == OriginView || v.Transition == tReload {
			continue
		}
		n++
		if gap > PauseFrom {
			long = append(long, gap.Seconds())
		}
	}
	if n == 0 {
		return 0, Quantile{}
	}
	return float64(len(long)) / float64(n), quantile(long)
}

// mapsStats: share of sessions with Maps and views per trip. A trip ends when more than 2 min of
// other pages lie in between or no map view came for 10 min.
func mapsStats(vs []Visit) (float64, Quantile) {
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
		if v.MapsShare {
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
