// Package calibrate wertet den Brave-Verlauf des Nutzers aus und speichert nur Verteilungen
// (Pflichtenheft F-K1/F-K2): keine URLs, keine Domains, keine Titel. Adressen werden nur im
// Speicher verglichen (gleiche/andere Seite), gespeichert wird nur das Ergebnis.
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

// Visit ist ein einzelner Seitenbesuch, reduziert auf das, was die Kalibrierung braucht.
type Visit struct {
	Time       time.Time
	Duration   time.Duration
	Transition int // Kern-Übergangstyp (transition & 0xFF)
	// Opener: in einem neuen Tab geöffnet – opener_visit gesetzt UND der Opener liegt in einem
	// anderen Tab. Im selben Tab setzt Brave opener_visit auch bei Adressänderungen innerhalb
	// einer Seite (Maps, Web-Apps): HerkunftAnsicht.
	Opener bool
	// Herkunft: ob der Opener- bzw. Vorgänger-Besuch auf derselben Seite lag (behalten wird
	// nur das Ergebnis des Vergleichs, keine Adresse).
	Herkunft int
	Karte    bool // Google Maps (jede Kartenansicht ist ein eigener Besuch)
	// Vordergrund: Zeit, in der die Seite sichtbar vorn war, samt späterer Ansichten innerhalb
	// derselben Seite; 0 = unbekannt. Anders als Duration ohne Zeit in Hintergrund-Tabs.
	Vordergrund time.Duration
	Typ         int
	// Ansicht: bei einer Ansicht innerhalb einer Seite die Zeit auf der vorigen Ansicht (Abstand,
	// ab AnsichtAb); 0 = keine oder unbekannt.
	Ansicht time.Duration
	// Suche: neue Anfrage oder dieselbe noch einmal (Blättern, Zurück); der Begriff selbst wird
	// nicht behalten. Treffer: von dieser Ergebnisseite wurde ein Treffer geöffnet.
	Suche   int
	Treffer bool
}

// Suchanfrage eines Besuchs.
const (
	SucheKeine = iota
	SucheNeu
	SucheGleich
)

// AnsichtAb: Kürzere Abstände zwischen Ansichten sind Adressänderungen per Skript, keine
// Ansicht, die jemand liest.
const AnsichtAb = vorgaben.AnsichtAb

// Seitentyp für die Lesezeit.
const (
	TypSeite = iota
	TypSuche // Ergebnisseite einer Suchmaschine
	TypStart // Startseite
)

// seitentyp schätzt den Seitentyp aus der Adresse (behalten wird nur der Typ).
func seitentyp(raw string) int {
	u, err := url.Parse(raw)
	if err != nil {
		return TypSeite
	}
	switch h := strings.TrimPrefix(u.Hostname(), "www."); {
	// Googles Zwischenadresse /url?q=… ist keine Suche, sondern der Weg zum Treffer.
	case u.Query().Get("q") != "" && (h == "duckduckgo.com" || u.Path == "/search" && (h == "search.brave.com" || h == "bing.com" || strings.HasPrefix(h, "google."))):
		return TypSuche
	case strings.Trim(u.Path, "/") == "" && u.RawQuery == "":
		return TypStart
	}
	return TypSeite
}

// suchbegriff: Anfrage einer Ergebnisseite.
func suchbegriff(raw string) string {
	u, err := url.Parse(raw)
	if err != nil {
		return ""
	}
	return u.Query().Get("q")
}

// IsMaps: Adresse ist eine Ansicht von Google Maps.
func IsMaps(raw string) bool {
	u, err := url.Parse(raw)
	if err != nil {
		return false
	}
	h := u.Hostname()
	return (h == "www.google.com" || h == "google.com" || h == "maps.google.com") && strings.HasPrefix(u.Path, "/maps")
}

// Herkunft eines Besuchs.
const (
	HerkunftUnbekannt = iota // weder Vorgänger noch Opener (oder außerhalb des Zeitraums)
	HerkunftGleich           // Opener/Vorgänger auf derselben Seite
	HerkunftFremd            // Opener/Vorgänger auf einer anderen Seite
	HerkunftSync             // von einem anderen Gerät synchronisiert
	HerkunftAnsicht          // neue Ansicht innerhalb derselben Seite (Opener im selben Tab)
	HerkunftUnklar           // Herkunft bekannt, aber Tab unbekannt – zählt nicht
)

// Site: Host ohne „www.“ – derselbe Vergleich wie beim Rauschen (gleiche/andere Seite).
func Site(raw string) string {
	u, err := url.Parse(raw)
	if err != nil {
		return ""
	}
	return strings.TrimPrefix(u.Hostname(), "www.")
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
	qualChainEnd       = 0x20000000
	qualClientRedirect = 0x40000000
	qualServerRedirect = 0x80000000
)

// SessionGap trennt Sitzungen.
const SessionGap = vorgaben.SessionGap

// Stats sind die gespeicherten Verteilungen.
type Stats struct {
	ErzeugtAm        time.Time      `json:"erzeugt_am"`
	Zeitraum         [2]string      `json:"zeitraum"`
	Tage             int            `json:"tage"`
	Besuche          int            `json:"besuche"`
	Sitzungen        int            `json:"sitzungen"`
	Wochenprofil     [7][24]float64 `json:"wochenprofil"` // Anteil der Besuche je Wochentag (0=Mo) x Stunde
	SitzungenProTag  Quantile       `json:"sitzungen_pro_tag"`
	SitzungsdauerMin Quantile       `json:"sitzungsdauer_min"`
	// Sitzungen an diesem Rechner (ohne Besuche per Sync): Starts je Wochentag × Stunde und Zeit in
	// Sitzungen in Stunden (je Sitzung 5 min Anlauf dazu). Mit Laufzeit ergibt das die Startrate
	// je Betriebsstunde und den Anteil der Laufzeit, in der du surfst.
	Starts       [7][24]float64 `json:"sitzungsstarts"`
	InSitzungStd float64        `json:"in_sitzung_std"`
	// Laufzeit: wann der Rechner im selben Zeitraum lief, in Stunden je Wochentag × Stunde (Bootliste,
	// internal/uptime); leer = unbekannt. Setzt der Aufrufer, nicht Compute.
	Laufzeit            [7][24]float64     `json:"laufzeit_std"`
	SeitenProSitzung    Quantile           `json:"seiten_pro_sitzung"`
	VerweildauerSek     Quantile           `json:"verweildauer_sek"`
	AbstandInSitzungSek Quantile           `json:"abstand_in_sitzung_sek"`
	Uebergaenge         map[string]float64 `json:"uebergaenge"` // Anteil link/getippt/lesezeichen/suche/...
	// Neue Tabs (P4): Anteil der Links in einem neuen Tab, getrennt nach Links auf derselben
	// Seite und auf eine andere. Einstieg: Anteil „andere Seite im neuen Tab“ an allen Links
	// zu einer anderen Seite im neuen Tab oder ohne Herkunft – so öffnet das Rauschen Einstiege
	// und Suchen (getippte Aufrufe kann eine Erweiterung nicht erzeugen).
	NeuerTabGleich   float64 `json:"neuer_tab_gleiche_seite"`
	NeuerTabFremd    float64 `json:"neuer_tab_andere_seite"`
	NeuerTabEinstieg float64 `json:"neuer_tab_einstieg"`
	// Anzahl der Link-Besuche je Herkunft (synchronisierte ausgenommen), Grundlage der Anteile.
	LinksGleich       int `json:"links_gleiche_seite"`
	LinksFremd        int `json:"links_andere_seite"`
	LinksOhneHerkunft int `json:"links_ohne_herkunft"`
	// LinksAnsicht: neue Ansichten innerhalb einer Seite (kein Klick auf eine neue Seite, kein
	// neuer Tab); zählen nicht in die Anteile.
	LinksAnsicht int `json:"links_ansichten"`
	// Lesezeit (P4): Vordergrundzeit je Seite in Sekunden, nach Seitentyp, ab 1 s (darunter sind
	// es Durchgangsseiten); LesezeitN: Anzahl der Seiten je Typ.
	LesezeitSuche Quantile `json:"lesezeit_suche_sek"`
	LesezeitStart Quantile `json:"lesezeit_start_sek"`
	LesezeitSeite Quantile `json:"lesezeit_seite_sek"`
	LesezeitN     [3]int   `json:"lesezeit_anzahl"`
	// Ansicht: Zeit je Ansicht innerhalb einer Seite (Web-Apps), ab AnsichtAb; AnsichtN: Anzahl.
	Ansicht  Quantile `json:"ansicht_sek"`
	AnsichtN int      `json:"ansicht_anzahl"`
	// Pausen: Anteil der Abstände über PauseAb vor einer neuen Seite (innerhalb einer Sitzung) und
	// deren Länge – anderes Fenster, Gespräch, Kaffee.
	PausenAnteil float64 `json:"pausen_anteil"`
	// Suchen (12.12.2026): Anteil neuer Anfragen an den neuen Seiten; Anteil mit geöffnetem
	// Treffer; Anteil der Suchen ohne Treffer, auf die gleich die nächste Suche folgt.
	SuchenN      int      `json:"suchen_anzahl"`
	SuchenAnteil float64  `json:"suchen_anteil"`
	SucheTreffer float64  `json:"suche_treffer"`
	SucheErneut  float64  `json:"suche_erneut"`
	PausenSek    Quantile `json:"pausen_sek"`
	// Neue Seiten: ohne Ansichten innerhalb einer Seite, Neuladen, Karten, Wiederholungen derselben
	// Suche und Lesezeichen (Ordner auf einmal geöffnet). AbstandNeu: Zeit zwischen zwei davon.
	NeueSeiten    int      `json:"neue_seiten"`
	AbstandNeuSek Quantile `json:"abstand_neue_seiten_sek"`

	// Maps (P4): Anteil der Sitzungen mit Google Maps und Ansichten je Ausflug (Besuche auf Maps
	// ohne längere Unterbrechung).
	KartenSitzungen float64  `json:"karten_sitzungen"`
	KartenAnsichten Quantile `json:"karten_ansichten"`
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
		// Adressen nur für den Vergleich gleiche/andere Seite: der Host je Besuch bleibt im
		// Speicher, behalten wird nur das Ergebnis (Herkunft). Keine Titel.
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
		such := map[int64]int{}       // Besuch → Stelle der Suche in out, von der er stammt (Ergebnisseite, Weiterleitung)
		letzte := -1                  // Stelle der letzten neuen Suche in out
		lastQ := ""                   // letzte Anfrage, nur zum Vergleich
		doc := map[int64]int{}        // Besuch → Stelle seiner Seite in out (für Ansichten innerhalb)
		grenze := map[int]time.Time{} // Seite (Stelle in out) → Beginn ihrer letzten Ansicht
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
				// Treffer, auch über Zwischenadressen der Suchmaschine (/url?q=…).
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
				// Zeit je Ansicht: Abstand zwischen zwei Ansichten. Die Lesezeit der Seite behält
				// alle Ansichten (Brave rechnet sie dem ersten Besuch zu): Viele Seiten ändern ihre
				// Adresse nach Sekunden von selbst; bis zur ersten Ansicht gemessen fiele die
				// Startseite von 22 s auf 7 s (13.12.2026). Adressänderungen unter AnsichtAb zählen nicht.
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

// ScanVisits ruft fn für jeden eigenen Besuch seit since mit Adresse und Seitentitel auf
// (Basis-Persona, F-P5). Adressen und Titel verlassen diese Funktion nur in fn; der Aufrufer
// darf daraus nur Verteilungen behalten (F-K2).
func ScanVisits(profileDir string, since time.Time, fn func(t time.Time, rawURL, title string)) error {
	return scanVisits(profileDir, since, keepVisit, fn)
}

// ScanVisitsMitWeiterleitungen wie ScanVisits, aber mit allen Einträgen von Weiterleitungen (nur
// eingebettete Frames fehlen): Prüfseiten (Captchas, Cloudflare) sind fast immer Weiterleitungen
// (sias captchas, Abnahme 10.7).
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

// lokaleSitzungen: Sitzungen nur aus Besuchen an diesem Rechner (Sync vom Handy ausgenommen):
// Starts je Wochentag × Stunde und Zeit in Sitzungen samt 5 min Anlauf, in Stunden.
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

// neueSeite: Ansichten, Neuladen, Karten, dieselbe Suche noch einmal und Lesezeichen (Ordner auf
// einmal geöffnet) sind keine neuen Seiten.
func (v *Visit) neueSeite() bool {
	return v.Herkunft != HerkunftSync && (v.Herkunft != HerkunftAnsicht || v.Suche == SucheNeu) && v.Transition != tReload &&
		!v.Karte && v.Suche != SucheGleich && v.Transition != tAutoBookmark
}

// Sitzungen teilt zeitlich sortierte Besuche an Lücken über SessionGap; Sitzungen mit weniger als
// minB Besuchen fallen weg (wie beim Klassifikator).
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

// neueSeiten: Anzahl neuer Seiten und Abstand zwischen ihnen innerhalb einer Sitzung.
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

// suchen: Anteil neuer Suchen an den neuen Seiten und was nach einer Suche kommt.
func (st *Stats) suchen(vs []Visit) {
	n, treffer, ohne, erneut, seiten := 0, 0, 0, 0, 0
	var offen *Visit // letzte Suche ohne Treffer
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

// PauseAb: ab diesem Abstand gilt die Zeit vor einer neuen Seite als Pause.
const PauseAb = vorgaben.PauseAb

// pausen misst die Abstände vor neuen Seiten; neue Ansichten und Neuladen beenden eine Pause,
// zählen aber nicht als neue Seite (Maps und sich selbst ladende Seiten).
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

// karten: Anteil der Sitzungen mit Maps und Ansichten je Ausflug. Ein Ausflug endet, wenn
// mehr als 2 min andere Seiten dazwischenliegen oder 10 min keine Kartenansicht kam.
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
