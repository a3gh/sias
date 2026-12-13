package calibrate

import (
	"database/sql"
	"math"
	"path/filepath"
	"testing"
	"time"
)

func TestComputeSessions(t *testing.T) {
	base := time.Date(2026, 11, 2, 20, 0, 0, 0, time.Local) // Montag 20 Uhr
	vs := []Visit{
		{Time: base, Duration: 30 * time.Second, Transition: tTyped},
		{Time: base.Add(1 * time.Minute), Duration: 60 * time.Second, Transition: tLink},
		{Time: base.Add(3 * time.Minute), Transition: tLink},
		// > 30 min Pause → neue Sitzung
		{Time: base.Add(2 * time.Hour), Transition: tAutoBookmark},
	}
	st := Compute(vs)
	if st.Sitzungen != 2 {
		t.Fatalf("Sitzungen = %d, erwartet 2", st.Sitzungen)
	}
	if st.SeitenProSitzung.Mittel != 2 || st.SeitenProSitzung.P50 != 2 {
		t.Fatalf("Seiten pro Sitzung unplausibel: %+v", st.SeitenProSitzung)
	}
	if got := st.Wochenprofil[0][20]; got != 0.75 {
		t.Fatalf("Wochenprofil Mo 20h = %v, erwartet 0.75", got)
	}
	if st.Uebergaenge["link"] != 0.5 || st.Uebergaenge["getippt"] != 0.25 {
		t.Fatalf("Übergänge falsch: %v", st.Uebergaenge)
	}
	if st.VerweildauerSek.P50 != 45 {
		t.Fatalf("Verweildauer-Median = %v, erwartet 45", st.VerweildauerSek.P50)
	}
}

func TestComputeEmpty(t *testing.T) {
	if st := Compute(nil); st.Besuche != 0 || st.Sitzungen != 0 {
		t.Fatalf("leere Eingabe: %+v", st)
	}
}

func TestChromeTime(t *testing.T) {
	ts := time.Date(2026, 11, 29, 12, 0, 0, 0, time.UTC)
	if got := fromChrome(toChrome(ts)); !got.Equal(ts) {
		t.Fatalf("Rundreise: %v != %v", got, ts)
	}
	// 13 000 000 000 000 000 µs nach 1601 ≈ Mai 2012
	if y := fromChrome(13_000_000_000_000_000).UTC().Year(); y != 2012 {
		t.Fatalf("Jahr %d, erwartet 2012", y)
	}
}

func TestKeepVisit(t *testing.T) {
	for _, c := range []struct {
		tr   uint32
		keep bool
	}{
		{0x30000000 | tLink, true},          // normaler Link
		{0x70000000 | tGenerated, true},     // Adressleisten-Suche (Brave: Client-Redirect mit Kettenanfang)
		{0x70000000 | tLink, false},         // JS-/Meta-Weiterleitung
		{0xA0000000 | tTyped, false},        // Ziel einer Server-Weiterleitung
		{0x60000000 | tGenerated, false},    // Weiterleitungsziel ohne Kettenanfang
		{0x30000000 | tAutoSubframe, false}, // Frame
	} {
		if keepVisit(c.tr) != c.keep {
			t.Errorf("%#x: erwartet %v", c.tr, c.keep)
		}
	}
}

func TestComputeNeuerTab(t *testing.T) {
	base := time.Date(2026, 12, 11, 20, 0, 0, 0, time.Local)
	var vs []Visit
	add := func(n int, h int, opener bool) {
		for i := 0; i < n; i++ {
			vs = append(vs, Visit{Time: base.Add(time.Duration(len(vs)) * time.Second), Transition: tLink, Herkunft: h, Opener: opener})
		}
	}
	add(8, HerkunftGleich, true)
	add(2, HerkunftGleich, false)
	add(1, HerkunftFremd, true)
	add(3, HerkunftFremd, false)
	add(3, HerkunftUnbekannt, false)
	add(5, HerkunftSync, true) // zählt nicht
	add(7, HerkunftAnsicht, false)
	add(2, HerkunftUnklar, false)
	vs = append(vs, Visit{Time: base.Add(time.Hour), Transition: tTyped, Herkunft: HerkunftUnbekannt})
	st := Compute(vs)
	if st.LinksGleich != 10 || st.LinksFremd != 4 || st.LinksOhneHerkunft != 3 || st.LinksAnsicht != 7 {
		t.Fatalf("Anzahlen: %d %d %d", st.LinksGleich, st.LinksFremd, st.LinksOhneHerkunft)
	}
	if st.NeuerTabGleich != 0.8 || st.NeuerTabFremd != 0.25 || st.NeuerTabEinstieg != 0.25 {
		t.Fatalf("Anteile: %v %v %v", st.NeuerTabGleich, st.NeuerTabFremd, st.NeuerTabEinstieg)
	}
}

func TestSite(t *testing.T) {
	for in, want := range map[string]string{
		"https://www.example.org/a": "example.org",
		"https://forum.example.org": "forum.example.org",
		"about:blank":               "",
	} {
		if got := Site(in); got != want {
			t.Errorf("Site(%q) = %q, erwartet %q", in, got, want)
		}
	}
}

func TestKarten(t *testing.T) {
	base := time.Date(2026, 12, 11, 20, 0, 0, 0, time.Local)
	at := func(m float64) time.Time { return base.Add(time.Duration(m * float64(time.Minute))) }
	vs := []Visit{
		// Sitzung 1: Ausflug mit 3 Ansichten, andere Seite, nach 5 min ein zweiter mit 2
		{Time: at(0)}, {Time: at(1), Karte: true}, {Time: at(1.1), Karte: true}, {Time: at(1.2), Karte: true},
		{Time: at(2)}, {Time: at(7)}, {Time: at(8), Karte: true}, {Time: at(8.1), Karte: true},
		// Sitzung 2: ohne Maps
		{Time: at(120)}, {Time: at(121)},
	}
	share, q := karten(vs)
	if share != 0.5 {
		t.Fatalf("Anteil = %v, erwartet 0.5", share)
	}
	if q.Mittel != 2.5 {
		t.Fatalf("Ansichten je Ausflug: %+v, erwartet Mittel 2.5", q)
	}
}

// Der Opener allein heißt nicht „neuer Tab“: Maps und andere Web-Apps setzen ihn bei jeder neuen
// Ansicht im selben Tab (12.12.2026: 88 % statt 43 % neue Tabs gemessen).
func TestReadHistoryTabs(t *testing.T) {
	t.Setenv("XDG_RUNTIME_DIR", t.TempDir())
	dir := t.TempDir()
	db, err := sql.Open("sqlite", filepath.Join(dir, "History"))
	if err != nil {
		t.Fatal(err)
	}
	now := time.Now()
	exec := func(q string, a ...any) {
		t.Helper()
		if _, err := db.Exec(q, a...); err != nil {
			t.Fatal(err)
		}
	}
	exec(`CREATE TABLE urls (id INTEGER, url TEXT)`)
	exec(`CREATE TABLE visits (id INTEGER, url INTEGER, visit_time INTEGER, visit_duration INTEGER, transition INTEGER, from_visit INTEGER, opener_visit INTEGER, originator_cache_guid TEXT)`)
	exec(`CREATE TABLE context_annotations (visit_id INTEGER, tab_id INTEGER, total_foreground_duration INTEGER)`)
	exec(`INSERT INTO urls VALUES (1, 'https://a.example/'), (2, 'https://b.example/')`)
	for i, r := range []struct{ url, from, opener, tab int }{
		{1, 0, 0, 10}, // 1: Einstieg
		{1, 0, 1, 10}, // 2: Ansicht im selben Tab
		{1, 0, 1, 11}, // 3: neuer Tab, gleiche Seite
		{2, 0, 1, 12}, // 4: neuer Tab, andere Seite
		{2, 1, 0, 10}, // 5: selber Tab, andere Seite
		{1, 0, 1, -1}, // 6: Tab unbekannt
	} {
		exec(`INSERT INTO visits VALUES (?, ?, ?, 0, 0, ?, ?, '')`, i+1, r.url, toChrome(now.Add(time.Duration(i-10)*time.Second)), r.from, r.opener)
		exec(`INSERT INTO context_annotations VALUES (?, ?, ?)`, i+1, r.tab, 2000000)
	}
	if err := db.Close(); err != nil {
		t.Fatal(err)
	}
	vs, err := ReadHistory(dir, now.Add(-time.Hour))
	if err != nil {
		t.Fatal(err)
	}
	want := []struct {
		h  int
		op bool
	}{{HerkunftUnbekannt, false}, {HerkunftAnsicht, false}, {HerkunftGleich, true}, {HerkunftFremd, true}, {HerkunftFremd, false}, {HerkunftUnklar, false}}
	// Besuch 2 ist eine Ansicht von Besuch 1: Lesezeit zählt dort.
	if len(vs) == len(want) && (vs[0].Vordergrund != 4*time.Second || vs[1].Vordergrund != 0 || vs[0].Typ != TypStart) {
		t.Errorf("Lesezeit: %v %v Typ %d", vs[0].Vordergrund, vs[1].Vordergrund, vs[0].Typ)
	}
	if len(vs) != len(want) {
		t.Fatalf("%d Besuche, erwartet %d", len(vs), len(want))
	}
	for i, w := range want {
		if vs[i].Herkunft != w.h || vs[i].Opener != w.op {
			t.Errorf("Besuch %d: Herkunft %d Opener %v, erwartet %d %v", i+1, vs[i].Herkunft, vs[i].Opener, w.h, w.op)
		}
	}
}

func TestPausen(t *testing.T) {
	base := time.Date(2026, 12, 12, 12, 0, 0, 0, time.Local)
	at := func(sec int) time.Time { return base.Add(time.Duration(sec) * time.Second) }
	share, q := pausen([]Visit{
		{Time: at(0)}, {Time: at(10)},
		{Time: at(310)}, // 300 s: Pause
		{Time: at(610), Herkunft: HerkunftAnsicht}, // keine neue Seite
		{Time: at(910), Transition: tReload},       // keine neue Seite
		{Time: at(915)}, {Time: at(920)},
		{Time: at(920 + 7200)}, // neue Sitzung
	})
	if share != 0.25 || q.P50 != 300 {
		t.Fatalf("Anteil %v, Median %v; erwartet 0.25 und 300", share, q.P50)
	}
}

func TestSuchen(t *testing.T) {
	t.Setenv("XDG_RUNTIME_DIR", t.TempDir())
	dir := t.TempDir()
	db, err := sql.Open("sqlite", filepath.Join(dir, "History"))
	if err != nil {
		t.Fatal(err)
	}
	now := time.Now()
	exec := func(q string, a ...any) {
		t.Helper()
		if _, err := db.Exec(q, a...); err != nil {
			t.Fatal(err)
		}
	}
	exec(`CREATE TABLE urls (id INTEGER, url TEXT)`)
	exec(`CREATE TABLE visits (id INTEGER, url INTEGER, visit_time INTEGER, visit_duration INTEGER, transition INTEGER, from_visit INTEGER, opener_visit INTEGER, originator_cache_guid TEXT)`)
	exec(`CREATE TABLE context_annotations (visit_id INTEGER, tab_id INTEGER, total_foreground_duration INTEGER)`)
	exec(`INSERT INTO urls VALUES (1, 'https://www.google.com/search?q=eins'), (2, 'https://www.google.com/search?q=zwei'),
		(3, 'https://www.google.com/url?q=x'), (4, 'https://a.example/'), (5, 'https://www.google.com/search?q=eins&start=10'), (6, 'https://www.google.com/search?q=drei')`)
	const start, end = qualChainStart, qualChainEnd
	for i, r := range []struct{ url, from, tr int }{
		{1, 0, tGenerated | start | end},         // Suche eins
		{5, 1, tLink | start | end},              // Seite 2 derselben Suche
		{3, 2, tLink | start},                    // Zwischenadresse …
		{4, 3, tLink | end | qualServerRedirect}, // … führt zum Treffer (zählt für eins)
		{2, 0, tGenerated | start | end},         // Suche zwei, kein Treffer
		{6, 5, tFormSubmit | start | end},        // gleich die nächste Suche
		{4, 0, tTyped | start | end},             // etwas anderes
	} {
		exec(`INSERT INTO visits VALUES (?, ?, ?, 0, ?, ?, 0, '')`, i+1, r.url, toChrome(now.Add(time.Duration(i-10)*time.Second)), r.tr, r.from)
		exec(`INSERT INTO context_annotations VALUES (?, 10, 2000000)`, i+1)
	}
	if err := db.Close(); err != nil {
		t.Fatal(err)
	}
	vs, err := ReadHistory(dir, now.Add(-time.Hour))
	if err != nil {
		t.Fatal(err)
	}
	st := Compute(vs)
	if st.SuchenN != 3 || math.Abs(st.SucheTreffer-1.0/3) > 1e-9 || st.SucheErneut != 0.5 {
		t.Fatalf("Suchen %d, Treffer %v, erneut %v; erwartet 3, 1/3, 0.5", st.SuchenN, st.SucheTreffer, st.SucheErneut)
	}
}

// Sitzungen trennen sich an Lücken über 30 min; der Abstand zählt nur zwischen neuen Seiten.
func TestSitzungen(t *testing.T) {
	t0 := time.Date(2026, 12, 12, 16, 0, 0, 0, time.Local)
	at := func(sek int, h int) Visit {
		return Visit{Time: t0.Add(time.Duration(sek) * time.Second), Herkunft: h}
	}
	vs := []Visit{
		at(0, HerkunftUnbekannt), at(5, HerkunftAnsicht), at(20, HerkunftFremd), at(30, HerkunftGleich),
		at(7200, HerkunftUnbekannt), // einzelner Besuch: keine Sitzung
		at(20000, HerkunftUnbekannt), at(20008, HerkunftFremd),
	}
	ss := Sitzungen(vs, 2)
	if len(ss) != 2 || len(ss[0]) != 4 || len(ss[1]) != 2 {
		t.Fatalf("Sitzungen: %v", ss)
	}
	st := Compute(ss[0])
	if st.Sitzungen != 1 || st.NeueSeiten != 3 || st.AbstandNeuSek.P50 != 15 {
		t.Errorf("erste Sitzung: %d Sitzungen, %d neue Seiten, Abstand %v", st.Sitzungen, st.NeueSeiten, st.AbstandNeuSek)
	}
	// Über alle Besuche: die Lücken zwischen den Sitzungen zählen nicht als Abstand.
	if st := Compute(vs); st.NeueSeiten != 6 || st.AbstandNeuSek.P90 > 20 {
		t.Errorf("zusammen: %d neue Seiten, Abstand %v", st.NeueSeiten, st.AbstandNeuSek)
	}
	if Sitzungen(nil, 2) != nil {
		t.Error("ohne Besuche keine Sitzung")
	}
}

// Ansichten (13.12.2026): Jede Ansicht zählt bis zur nächsten; Adressänderungen unter AnsichtAb
// zählen nicht. Die Seite behält ihre ganze Vordergrundzeit.
func TestReadHistoryAnsichten(t *testing.T) {
	t.Setenv("XDG_RUNTIME_DIR", t.TempDir())
	dir := t.TempDir()
	db, err := sql.Open("sqlite", filepath.Join(dir, "History"))
	if err != nil {
		t.Fatal(err)
	}
	now := time.Now().Add(-time.Hour)
	exec := func(q string, a ...any) {
		t.Helper()
		if _, err := db.Exec(q, a...); err != nil {
			t.Fatal(err)
		}
	}
	exec(`CREATE TABLE urls (id INTEGER, url TEXT)`)
	exec(`CREATE TABLE visits (id INTEGER, url INTEGER, visit_time INTEGER, visit_duration INTEGER, transition INTEGER, from_visit INTEGER, opener_visit INTEGER, originator_cache_guid TEXT)`)
	exec(`CREATE TABLE context_annotations (visit_id INTEGER, tab_id INTEGER, total_foreground_duration INTEGER)`)
	exec(`INSERT INTO urls VALUES (1, 'https://a.example/x/y')`)
	// Seite mit 40 s vorn; Ansichten nach 0,3 s (Skript), 5 s, 12 s, 12,4 s (Skript) und 20 s.
	for i, r := range []struct {
		ms     int
		opener int
		fg     int64
	}{{0, 0, 40_000_000}, {300, 1, -1}, {5000, 1, -1}, {12000, 1, -1}, {12400, 1, -1}, {20000, 1, -1}} {
		exec(`INSERT INTO visits VALUES (?, 1, ?, 0, 0, 0, ?, '')`, i+1, toChrome(now.Add(time.Duration(r.ms)*time.Millisecond)), r.opener)
		exec(`INSERT INTO context_annotations VALUES (?, 7, ?)`, i+1, r.fg)
	}
	if err := db.Close(); err != nil {
		t.Fatal(err)
	}
	vs, err := ReadHistory(dir, now.Add(-time.Hour))
	if err != nil {
		t.Fatal(err)
	}
	if len(vs) != 6 {
		t.Fatalf("%d Besuche, erwartet 6", len(vs))
	}
	if vs[0].Vordergrund != 40*time.Second {
		t.Errorf("Seite: %v, erwartet 40s", vs[0].Vordergrund)
	}
	var got []time.Duration
	for _, v := range vs {
		got = append(got, v.Ansicht)
	}
	want := []time.Duration{0, 0, 0, 7 * time.Second, 0, 8 * time.Second}
	for i := range want {
		if got[i] != want[i] {
			t.Fatalf("Ansichten: %v, erwartet %v", got, want)
		}
	}
}
