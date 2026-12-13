package drive

import (
	"math"
	"math/rand/v2"
	"net/url"
	"testing"
	"time"

	"sias/internal/safety"
	"sias/internal/vorgaben"
)

func TestTopicClusters(t *testing.T) {
	p, f, _ := setup(t)
	share := make([]float64, len(p.Bereiche))
	const sessions, entries = 4000, 12
	inTopic, total := 0, 0
	// Anteile folgen den Gewichten mit Drift (F-P3) zu einem festen Zeitpunkt.
	at := time.Date(2026, 12, 7, 12, 0, 0, 0, time.UTC)
	want := areaWeights(p, at)
	var sum float64
	for _, w := range want {
		sum += w
	}
	for i := 0; i < sessions; i++ {
		rng := rand.New(rand.NewPCG(uint64(i), 7))
		s := newSession(Options{Rand: rng, Now: at}, p, f, nil)
		start := s.topic
		for j := 0; j < entries; j++ {
			a := s.area(false)
			share[a]++
			if a == start {
				inTopic++
			}
			total++
		}
	}
	if r := float64(inTopic) / float64(total); r < 0.6 {
		t.Errorf("nur %.2f der Einstiege im Sitzungsthema", r)
	}
	for i, b := range p.Bereiche {
		got := share[i] / float64(total)
		if math.Abs(got-want[i]/sum) > 0.03 {
			t.Errorf("Bereich %s: Anteil %.3f, Gewicht %.3f", b.Name, got, want[i]/sum)
		}
	}
}

func TestAreaSearchOnlyWithQueries(t *testing.T) {
	p, f, _ := setup(t)
	for i := 0; i < 500; i++ {
		s := newSession(Options{Rand: rand.New(rand.NewPCG(uint64(i), 3))}, p, f, nil)
		if a := s.area(true); a < 0 || len(p.Bereiche[a].Suchen) == 0 {
			t.Fatalf("Suche aus Bereich ohne Suchbegriffe: %d", a)
		}
	}
}

func TestChooseLinkPrefersTopic(t *testing.T) {
	p, f, rng := setup(t)
	var gaming, work int
	for i, b := range p.Bereiche {
		switch b.Name {
		case "browsergames":
			gaming = i
		case "it-arbeit":
			work = i
		}
	}
	tg, tw := p.Bereiche[gaming].Themen[0], p.Bereiche[work].Themen[0]
	pg := pageInfo{Page: safety.Page{URL: "https://www.reddit.com/r/x/"}, Links: []link{
		{"https://www.reddit.com/r/x/a/", "Thread " + tg, "", ""},
		{"https://www.reddit.com/r/x/b/", "Thread " + tw, "", ""},
	}}
	count := func(topic int) int {
		n := 0
		for i := 0; i < 2000; i++ {
			if chooseLink(rng, p, topic, f, pg, false) == "https://www.reddit.com/r/x/a/" {
				n++
			}
		}
		return n
	}
	if a, b := count(gaming), count(work); a <= b+400 {
		t.Errorf("Sitzungsthema wirkt nicht: gaming %d, arbeit %d von 2000", a, b)
	}
}

func TestNextPage(t *testing.T) {
	cases := []struct {
		name string
		pg   pageInfo
		want string
	}{
		{"rel", pageInfo{Page: safety.Page{URL: "https://forum.example/t/1"}, Links: []link{
			{"https://forum.example/t/1?page=9", "9", "", ""},
			{"https://forum.example/t/1?page=2", "", "next", ""},
		}}, "https://forum.example/t/1?page=2"},
		{"kopf", pageInfo{Page: safety.Page{URL: "https://forum.example/t/1"}, Next: "https://forum.example/t/1/page-2", Links: []link{
			{"https://forum.example/t/1/page-2#x", "2", "", ""},
		}}, "https://forum.example/t/1/page-2#x"},
		{"text-ar", pageInfo{Page: safety.Page{URL: "https://shamela.example/book/5/10"}, Links: []link{
			{"https://shamela.example/book/5/9", "السابق", "", ""},
			{"https://shamela.example/book/5/11", " التالي ", "", ""},
		}}, "https://shamela.example/book/5/11"},
		{"param", pageInfo{Page: safety.Page{URL: "https://forum.example/viewtopic?t=4&page=3"}, Links: []link{
			{"https://forum.example/viewtopic?t=4&page=4#p1", "4", "", ""},
		}}, "https://forum.example/viewtopic?t=4&page=4#p1"},
		{"pfad", pageInfo{Page: safety.Page{URL: "https://blog.example/page/2/"}, Links: []link{
			{"https://blog.example/page/3/", "3", "", ""},
		}}, "https://blog.example/page/3/"},
		{"fremder host", pageInfo{Page: safety.Page{URL: "https://a.example/x"}, Links: []link{
			{"https://b.example/x?page=2", "Next", "next", ""},
		}}, ""},
		{"kalender-pfad", pageInfo{Page: safety.Page{URL: "https://stadt.example/kalender/2026/12"}, Links: []link{
			{"https://stadt.example/kalender/2027/01", "›", "next", ""},
		}}, ""},
		{"datum-pfad", pageInfo{Page: safety.Page{URL: "https://verein.example/2026/12/"}, Links: []link{
			{"https://verein.example/2027/1/", "Weiter", "", ""},
		}}, ""},
		{"ziel-kalender", pageInfo{Page: safety.Page{URL: "https://club.example/news"}, Links: []link{
			{"https://club.example/events?month=1", "Next", "", ""},
		}}, ""},
		{"letzte-seite", pageInfo{Page: safety.Page{URL: "https://forum.example/t/9"}, Links: []link{
			{"https://forum.example/t/9?page=50", "»", "", ""},
		}}, ""},
		{"keine", pageInfo{Page: safety.Page{URL: "https://a.example/x"}, Links: []link{
			{"https://a.example/y", "Mehr lesen", "", ""},
		}}, ""},
	}
	for _, c := range cases {
		if got := nextPage(c.pg); got != c.want {
			t.Errorf("%s: %q, erwartet %q", c.name, got, c.want)
		}
	}
}

func TestSuccessor(t *testing.T) {
	u, _ := url.Parse("https://x.example/thread/7/page-4")
	if got := successor(u); got != "https://x.example/thread/7/page-5" {
		t.Fatal(got)
	}
	u, _ = url.Parse("https://x.example/v?t=4&page=3#a")
	if got := successor(u); got != canon("https://x.example/v?t=4&page=4") {
		t.Fatal(got)
	}
}

func TestRunLength(t *testing.T) {
	rng := rand.New(rand.NewPCG(1, 2))
	var sum float64
	const n = 20000
	for i := 0; i < n; i++ {
		l := runLength(rng, 4)
		if l < 1 || l > vorgaben.PageMax {
			t.Fatal(l)
		}
		sum += float64(l)
	}
	if m := sum / n; m < 3.7 || m > 4.3 {
		t.Errorf("mittlere Lauflänge %.2f statt 4", m)
	}
}

func TestWantPage(t *testing.T) {
	p, f, _ := setup(t)
	pg := pageInfo{Page: safety.Page{URL: "https://www.reddit.com/r/WebGames/?page=1"}, Links: []link{
		{"https://www.reddit.com/r/WebGames/?page=2", "Next", "", ""},
	}}
	starts, pages := 0, 0
	for i := 0; i < 2000; i++ {
		s := newSession(Options{Rand: rand.New(rand.NewPCG(uint64(i), 9))}, p, f, nil)
		if s.wantPage(pg) == "" {
			continue
		}
		starts++
		pages++
		for s.paging > 0 && s.wantPage(pg) != "" {
			pages++
		}
	}
	if r := float64(starts) / 2000; math.Abs(r-vorgaben.PageStart) > 0.04 {
		t.Errorf("Beginn eines Laufs %.2f statt %.2f", r, vorgaben.PageStart)
	}
	if m := float64(pages) / float64(starts); m < 3.5 || m > 4.5 {
		t.Errorf("mittlere Lauflänge %.2f", m)
	}
	// Ergebnisseiten: selten, immer nur eine Seite.
	sp := pageInfo{Page: safety.Page{URL: "https://search.brave.com/search?q=x"}, Links: []link{
		{"https://search.brave.com/search?q=x&offset=1", "Next", "", ""},
	}}
	s := newSession(Options{Rand: rand.New(rand.NewPCG(5, 5))}, p, f, nil)
	n := 0
	for i := 0; i < 2000; i++ {
		if s.wantPage(sp) != "" {
			n++
			if s.paging != 0 {
				t.Fatal("Lauf auf Ergebnisseite")
			}
		}
	}
	if r := float64(n) / 2000; math.Abs(r-vorgaben.PageStartSearch) > 0.03 {
		t.Errorf("Seite 2 der Ergebnisse %.2f", r)
	}
}

func TestNoRepeatedQuery(t *testing.T) {
	p, f, _ := setup(t)
	s := newSession(Options{Rand: rand.New(rand.NewPCG(4, 4))}, p, f, nil)
	seen := map[string]bool{}
	for i := 0; i < 5; i++ {
		q := s.pickQuery()
		if seen[q] {
			t.Fatalf("Suchbegriff %q wiederholt", q)
		}
		seen[q] = true
	}
}

// Nach dem Ende eines Laufs beginnt auf derselben Folge nicht gleich der nächste (heise ?p=2…18).
func TestWantPageRunEnds(t *testing.T) {
	p, f, _ := setup(t)
	pg := pageInfo{Page: safety.Page{URL: "https://www.reddit.com/r/WebGames/?page=1"}, Links: []link{
		{"https://www.reddit.com/r/WebGames/?page=2", "Next", "", ""},
	}}
	ended := 0
	for i := 0; i < 500; i++ {
		s := newSession(Options{Rand: rand.New(rand.NewPCG(uint64(i), 3))}, p, f, nil)
		if s.wantPage(pg) == "" {
			continue
		}
		for s.paging > 0 {
			s.wantPage(pg)
		}
		ended++
		if s.wantPage(pg) != "" {
			t.Fatalf("Seed %d: nach dem Ende des Laufs gleich weitergeblättert", i)
		}
	}
	if ended == 0 {
		t.Fatal("kein Lauf begonnen")
	}
}
