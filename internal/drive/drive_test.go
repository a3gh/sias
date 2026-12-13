package drive

import (
	"math/rand/v2"
	"sort"
	"strings"
	"testing"
	"time"

	"sias/internal/calibrate"
	"sias/internal/persona"
	"sias/internal/safety"
	"sias/internal/vorgaben"
)

func setup(t *testing.T) (*persona.Persona, *safety.Filter, *rand.Rand) {
	t.Helper()
	p, err := persona.Load("../../testdata/personas/test.toml")
	if err != nil {
		t.Fatal(err)
	}
	f, err := safety.New(p, "")
	if err != nil {
		t.Fatal(err)
	}
	return p, f, rand.New(rand.NewPCG(1, 1))
}

func TestChooseLinkRespectsFilter(t *testing.T) {
	p, f, rng := setup(t)
	pg := pageInfo{Page: safety.Page{URL: "https://www.reddit.com/r/WebGames/"}, Links: []link{
		{"https://www.reddit.com/login/", "Log In", "", ""},
		{"https://evil.example/game", "Great browsergame", "", ""},
		{"https://www.reddit.com/r/nsfw/", "NSFW stuff", "", ""},
		{"https://www.reddit.com/r/WebGames/comments/1/new_io_game/", "New multiplayer io game", "", ""},
		{"https://www.reddit.com/r/WebGames/#top", "", "", ""},
	}}
	for i := 0; i < 200; i++ {
		got := chooseLink(rng, p, -1, f, pg, false)
		if got != "https://www.reddit.com/r/WebGames/comments/1/new_io_game/" {
			t.Fatalf("unerlaubter Link gewählt: %q", got)
		}
	}
}

func TestChooseLinkSearchResults(t *testing.T) {
	p, f, rng := setup(t)
	pg := pageInfo{Page: safety.Page{URL: "https://search.brave.com/search?q=krunker"}, Links: []link{
		{"https://search.brave.com/images?q=krunker", "Bilder", "", ""},
		{"https://krunker.io/", "Krunker.io – Play now", "", ""},
	}}
	for i := 0; i < 50; i++ {
		if got := chooseLink(rng, p, -1, f, pg, true); got != "https://krunker.io/" {
			t.Fatalf("auf Ergebnisseite gewählt: %q", got)
		}
	}
}

func TestPickQueryAndEngine(t *testing.T) {
	p, f, rng := setup(t)
	s := &session{p: p, f: f, rng: rng, badMach: map[string]bool{}}
	all := map[string]bool{}
	for _, b := range p.Bereiche {
		for _, qs := range b.Suchen {
			for _, q := range qs {
				all[q] = true
			}
		}
	}
	engines := map[string]int{}
	for i := 0; i < 2000; i++ {
		if q := s.pickQuery(); !all[q] {
			t.Fatalf("Suchbegriff %q nicht aus der Persona", q)
		}
		engines[s.pickEngine()]++
	}
	if engines["search.brave.com"] < engines["www.google.com"] || engines["duckduckgo.com"] == 0 {
		t.Errorf("Gewichte der Suchmaschinen nicht eingehalten: %v", engines)
	}
	s.badMach["www.google.com"] = true
	for i := 0; i < 200; i++ {
		if strings.Contains(s.pickEngine(), "google") {
			t.Fatal("gescheiterte Suchmaschine erneut gewählt")
		}
	}
}

func TestMixFromStats(t *testing.T) {
	m := MixFromStats(calibrate.Stats{Besuche: 10, Uebergaenge: map[string]float64{"formular": 0.045, "getippt": 0.055, "lesezeichen": 0.066}})
	if m.Search < 0.04 || m.Search > 0.05 || m.Entry < 0.11 || m.Entry > 0.13 {
		t.Fatalf("Mix unplausibel: %+v", m)
	}
	if m := MixFromStats(calibrate.Stats{Besuche: 10, Uebergaenge: map[string]float64{"formular": 0.9}}); m.Search != 0.15 {
		t.Fatalf("Obergrenze greift nicht: %+v", m)
	}
}

func TestOmnibox(t *testing.T) {
	m := MixFromStats(calibrate.Stats{Besuche: 10, Uebergaenge: map[string]float64{"formular": 0.02, "suche_adressleiste": 0.06}})
	if m.Omnibox != 0.75 {
		t.Fatalf("Anteil Adressleiste %v", m.Omnibox)
	}
	if DefaultMix.Omnibox != 0.5 {
		t.Fatal("Standard")
	}
	if u := OmniboxURL("www.google.com", "krunker settings"); u != "https://www.google.com/search?q=krunker+settings&oq=krunker+settings&sourceid=chrome&ie=UTF-8" {
		t.Fatal(u)
	}
	_, f, _ := setup(t)
	for _, e := range []string{"www.google.com", "search.brave.com", "duckduckgo.com"} {
		if u := OmniboxURL(e, "beste browsergames ohne download"); f.CheckURL(u) != nil {
			t.Errorf("Safety sperrt %s: %v", u, f.CheckURL(u))
		}
	}
}

func TestDwellFactor(t *testing.T) {
	p, f, _ := setup(t)
	s := newSession(Options{Rand: rand.New(rand.NewPCG(1, 1))}, p, f, nil)
	var engine string
	for m := range p.Persona.Suchmaschinen {
		engine = m
	}
	cases := []struct {
		url, title string
		want       float64
	}{
		{OmniboxURL(engine, "test"), "test - Suche", vorgaben.DwellSearch},
		{"https://news.example/", "Nachrichten", vorgaben.DwellHome},
		{"https://news.example/politik/2026/haushalt-beschlossen", "Bundestag beschließt den Haushalt für 2027", vorgaben.DwellArticle},
		{"https://news.example/politik", "Politik", 1},
	}
	for _, c := range cases {
		if got := s.dwellFactor(pageInfo{Page: safety.Page{URL: c.url, Title: c.title}}); got != c.want {
			t.Errorf("dwellFactor(%s) = %v, erwartet %v", c.url, got, c.want)
		}
	}
}

// Seitensuche (F-N8): Der Begriff kommt aus dem Bereich, zu dem die Seite gehört.
func TestAreaOfPage(t *testing.T) {
	p, f, _ := setup(t)
	s := newSession(Options{Rand: rand.New(rand.NewPCG(1, 1))}, p, f, nil)
	name := func(i int) string {
		if i < 0 {
			return "-"
		}
		return p.Bereiche[i].Name
	}
	games := areaOf(p, "www.reddit.com/r/incremental_games")
	pcg := areaOf(p, "www.reddit.com/r/pcgaming")
	if games < 0 || pcg < 0 || games == pcg {
		t.Fatal("Fixture passt nicht")
	}
	for raw, want := range map[string]int{
		"https://www.reddit.com/r/incremental_games/":                    games,
		"https://www.reddit.com/r/incremental_games/comments/abc/titel/": games,
		"https://www.reddit.com/r/pcgaming/search/?q=x":                  pcg,
		"https://unbekannt.example/":                                     -1,
	} {
		if got := s.areaOfPage(raw); got != want {
			t.Errorf("areaOfPage(%s) = %s, erwartet %s", raw, name(got), name(want))
		}
	}
	// Seitensuche im Subreddit: nur Begriffe aus dessen Bereich.
	for range 200 {
		s.qFixed = games
		q := s.pickQuery()
		s.qFixed = -1
		if s.qArea != games {
			t.Fatalf("Begriff %q aus %s statt %s", q, name(s.qArea), name(games))
		}
		s.usedQ = nil
	}
}

func TestSearchHome(t *testing.T) {
	for raw, want := range map[string]bool{
		"https://www.google.com/":                     true,
		"https://www.google.com/webhp?hl=de":          true,
		"https://www.google.com/search?q=x":           false,
		"https://duckduckgo.com/?q=x&t=h_":            false,
		"https://duckduckgo.com/":                     true,
		"https://search.brave.com/search?q=io+spiele": false,
	} {
		if got := searchHome(raw); got != want {
			t.Errorf("searchHome(%q) = %v, erwartet %v", raw, got, want)
		}
	}
}

func TestReadTime(t *testing.T) {
	p, f, _ := setup(t)
	st := calibrate.Stats{Besuche: 1000, LesezeitN: [3]int{500, 500, 10},
		LesezeitSeite: calibrate.Quantile{P10: 2, P50: 9, P90: 70},
		LesezeitSuche: calibrate.Quantile{P10: 2, P50: 6, P90: 26},
		LesezeitStart: calibrate.Quantile{P10: 2, P50: 22, P90: 400}}
	m := MixFromStats(st)
	if m.Lesezeit[calibrate.TypStart].Median != 0 {
		t.Fatal("zu wenige Startseiten: Vorgabe erwartet")
	}
	s := newSession(Options{Rand: rand.New(rand.NewPCG(1, 1)), Mix: m, DwellScale: 1}, p, f, nil)
	pg := pageInfo{Page: safety.Page{URL: "https://news.example/politik", Title: "Politik"}}
	var xs []float64
	for i := 0; i < 2001; i++ {
		x := s.readTime(pg, false).Seconds()
		if x < 1.5 || x > 300 {
			t.Fatalf("Lesezeit %v außerhalb der Grenzen", x)
		}
		xs = append(xs, x)
	}
	sort.Float64s(xs)
	if med := xs[1000]; med < 7 || med > 9.5 {
		t.Fatalf("Median %.1f s, erwartet etwa 8", med)
	}
}

func TestPause(t *testing.T) {
	p, f, _ := setup(t)
	s := newSession(Options{Rand: rand.New(rand.NewPCG(1, 1)), Mix: Mix{Pause: 0.1, PauseSek: 270}, DwellScale: 1}, p, f, nil)
	n := 0
	for i := 0; i < 5000; i++ {
		d := s.pause()
		if d == 0 {
			continue
		}
		n++
		if d < calibrate.PauseAb || d > 20*time.Minute {
			t.Fatalf("Pause %v", d)
		}
	}
	if n < 430 || n > 570 {
		t.Fatalf("%d Pausen auf 5000 Seiten, erwartet etwa 500", n)
	}
	s.o.Mix = DefaultMix
	if d := s.pause(); d != 0 {
		t.Fatalf("ohne Kalibrierung Pause %v", d)
	}
}

func TestCanBack(t *testing.T) {
	s := &session{}
	if s.canBack() {
		t.Fatal("Einstieg: kein zurück")
	}
	s.depth = 1 // Link im selben Tab
	if !s.canBack() {
		t.Fatal("nach einem Link geht zurück")
	}
	s.tabRoot, s.depth = s.depth+1, s.depth+1 // Link im neuen Tab
	if s.canBack() {
		t.Fatal("frischer Tab: kein zurück")
	}
	s.depth++
	if !s.canBack() {
		t.Fatal("zweite Seite im neuen Tab: zurück geht")
	}
}

// Die Links müssen vor der Sperrseiten-Regel eingelesen sein (bis 12.12.2026 griff sie nie).
func TestParsePageBlockPage(t *testing.T) {
	p, f, _ := setup(t)
	s := newSession(Options{Rand: rand.New(rand.NewPCG(1, 1))}, p, f, nil)
	answer := func(msg string, links int) map[string]any {
		var ls []any
		for i := 0; i < links; i++ {
			ls = append(ls, map[string]any{"href": "https://news.example/a", "text": "Beitrag"})
		}
		return map[string]any{"url": "https://news.example/x", "title": "x", "blockpage": msg, "links": ls}
	}
	if pi := s.parsePage(answer("Access denied", 2)); pi.BlockPage == "" {
		t.Error("karge Sperrseite nicht erkannt")
	}
	if pi := s.parsePage(answer("Access denied", 12)); pi.BlockPage != "" || len(pi.Links) != 12 {
		t.Errorf("Beitrag mit Links gilt als Sperrseite (%q, %d Links)", pi.BlockPage, len(pi.Links))
	}
	if pi := s.parsePage(answer("confirm you're not a bot", 40)); pi.BlockPage == "" {
		t.Error("Bot-Prüfung über dem Inhalt nicht erkannt")
	}
}

func TestChooseLinkSkipsButtons(t *testing.T) {
	p, f, _ := setup(t)
	pg := pageInfo{Links: []link{{Href: "https://www.youtube.com/#", Text: "Mehr anzeigen und weiter"}}}
	pg.URL = "https://www.youtube.com/@kanal"
	rng := rand.New(rand.NewPCG(1, 1))
	if got := chooseLink(rng, p, 0, f, pg, false); got != "" {
		t.Errorf("Schaltfläche gewählt: %s", got)
	}
	pg.Links[0].Href = "https://www.youtube.com/@anderer"
	if chooseLink(rng, p, 0, f, pg, false) == "" {
		t.Error("gewöhnlicher Link nicht gewählt")
	}
}

func TestReadingSince(t *testing.T) {
	now := time.Now()
	s := &session{}
	if got := s.readingSince(now); !got.Equal(now) {
		t.Error("ohne Angabe ab jetzt")
	}
	s.arrived = now.Add(-3 * time.Second)
	if got := s.readingSince(now); now.Sub(got) != 3*time.Second {
		t.Errorf("Laden nicht angerechnet: %v", now.Sub(got))
	}
	if !s.arrived.IsZero() {
		t.Error("Wert gilt nur für eine Seite")
	}
	s.arrived = now.Add(-time.Minute)
	if got := s.readingSince(now); now.Sub(got) != vorgaben.MaxLoadCredit {
		t.Errorf("zu viel angerechnet: %v", now.Sub(got))
	}
}
