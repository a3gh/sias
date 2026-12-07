package drive

import (
	"errors"
	"math/rand/v2"
	"net/url"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"sias/internal/discover"
	"sias/internal/safety"
)

func TestNotePageAndBlock(t *testing.T) {
	p, f, _ := setup(t)
	dir := t.TempDir()
	ds, err := discover.LoadFile(filepath.Join(dir, "d.json"), p.Persona.ID)
	if err != nil {
		t.Fatal(err)
	}
	now := time.Now()
	ds.Zugelassen["neu.example"] = &discover.Domain{Bereich: p.Bereiche[0].Name, Seit: now}
	f.AddDiscovered(ds.Hosts())
	s := newSession(Options{Rand: rand.New(rand.NewPCG(1, 1)), Discovery: ds, Log: func(string, ...any) {}}, p, f, nil)

	pg := pageInfo{Page: safety.Page{URL: "https://neu.example/start"}, Links: []link{
		{Href: "https://fremd.example/artikel", Text: "Ein Artikel"},
		{Href: "https://fremd.example/anderer", Text: "Noch einer"},
		{Href: "https://neu.example/seite2", Text: "Weiter"},
		{Href: "https://porn-seite.example/", Text: "x"},
	}}
	s.notePage(pg)
	if k := ds.Kandidaten["fremd.example"]; k == nil || k.Treffer != 1 {
		t.Errorf("Kandidat %+v (je Seite einmal)", k)
	}
	if len(ds.Kandidaten) != 1 {
		t.Errorf("Kandidaten %v", ds.Kandidaten)
	}
	if ds.Zugelassen["neu.example"].Besuche != 1 {
		t.Error("Besuch nicht gezählt")
	}

	// Inhaltsprüfung auf der neuen Domain: dauerhaft sperren und sofort aus dem Filter.
	pg.Title = "Hot porn"
	err = f.CheckPage(pg.Page)
	if !s.blockDiscovered(pg, err) {
		t.Fatalf("nicht gesperrt: %v", err)
	}
	if ds.Zugelassen["neu.example"] != nil || ds.Gesperrt["neu.example"].Grund == "" {
		t.Error("Sperre nicht gespeichert")
	}
	if f.CheckURL("https://neu.example/") == nil {
		t.Error("gesperrte Domain weiter im Filter")
	}
	if d, _ := discover.LoadFile(filepath.Join(dir, "d.json"), p.Persona.ID); d.Gesperrt["neu.example"].Grund == "" {
		t.Error("Sperre nicht sofort gespeichert")
	}
	// Ladefehler oder Anmeldeseite sperren nicht.
	if s.blockDiscovered(pg, errors.New("gesperrt: Anmeldeseite")) {
		t.Error("Anmeldeseite sperrt Domain")
	}
}

// Ohne Discovery kommen nur Startseiten der Persona heraus.
func TestPickSeedWithoutDiscovery(t *testing.T) {
	p, f, _ := setup(t)
	a := newSession(Options{Rand: rand.New(rand.NewPCG(3, 3))}, p, f, nil)
	for range 200 {
		if x := a.pickSeed(); areaOf(p, x) < 0 {
			t.Fatalf("%q ist keine Startseite", x)
		}
	}
	s := newSession(Options{Rand: rand.New(rand.NewPCG(3, 3))}, p, f, nil)
	s.notePage(pageInfo{Links: []link{{Href: "https://fremd.example/", Text: "x"}}}) // ohne Discovery: nichts
}

func TestPickSeedDiscovered(t *testing.T) {
	p, f, _ := setup(t)
	ds, _ := discover.LoadFile(filepath.Join(t.TempDir(), "d.json"), p.Persona.ID)
	for _, b := range p.Bereiche {
		ds.Zugelassen["neu-"+b.Name+".example"] = &discover.Domain{Bereich: b.Name, Seit: time.Now()}
	}
	f.AddDiscovered(ds.Hosts())
	s := newSession(Options{Rand: rand.New(rand.NewPCG(9, 9)), Discovery: ds}, p, f, nil)
	n, total := 0, 4000
	for range total {
		seed := s.pickSeed()
		if f.DiscoveredHost(seed[:len(seed)-1]) != "" {
			n++
		}
		if err := f.CheckURL("https://" + seed); err != nil {
			t.Fatalf("Einstieg %s: %v", seed, err)
		}
	}
	want := p.Entdeckung.NeuImThema + p.Entdeckung.Abdriften
	if got := float64(n) / float64(total); got < want-0.05 || got > want+0.05 {
		t.Errorf("Anteil neuer Domains %.2f, erwartet etwa %.2f", got, want)
	}
}

func TestLearnQueries(t *testing.T) {
	p, f, _ := setup(t)
	ds, _ := discover.LoadFile(filepath.Join(t.TempDir(), "d.json"), p.Persona.ID)
	s := newSession(Options{Rand: rand.New(rand.NewPCG(1, 1)), Discovery: ds, Log: func(string, ...any) {}}, p, f, nil)
	s.qArea = 0
	area := p.Bereiche[0].Name
	var engine string
	for m := range p.Persona.Suchmaschinen {
		engine = m
	}
	cur := OmniboxURL(engine, "erste suche hier")
	related, _ := url.Parse(OmniboxURL(engine, "zweite ähnliche suche"))
	other, _ := url.Parse(OmniboxURL(engine, "hot porn videos"))
	s.notePage(pageInfo{Page: safety.Page{URL: cur}, Links: []link{
		{Href: cur + "&tbm=isch", Text: "Bilder"}, // gleiche Suche
		{Href: related.String(), Text: "zweite ähnliche suche"},
		{Href: other.String(), Text: "x"}, // gefiltert
		{Href: "https://fremd.example/?q=nicht+von+der+suchmaschine"},
	}})
	if ds.Begriffe[area]["zweite ähnliche suche"] == nil || ds.AnzahlBegriffe() != 1 {
		t.Errorf("Begriffe %v", ds.Begriffe)
	}
	// Überschrift einer themennahen Seite.
	s.topic = 0
	thema := p.Bereiche[0].Themen[0]
	s.notePage(pageInfo{Page: safety.Page{URL: "https://" + p.Bereiche[0].Seiten[0] + "/x", H1: "Neues über " + thema + " heute – Seite"}})
	if ds.Begriffe[area]["neues über "+strings.ToLower(thema)+" heute"] == nil {
		t.Errorf("Überschrift nicht gelernt: %v", ds.Begriffe[area])
	}
	// Gelernte Begriffe werden gesucht.
	found := false
	for range 300 {
		q := s.pickQueryOnce()
		found = found || strings.HasPrefix(q, "zweite ähnliche") || strings.HasPrefix(q, "neues über")
	}
	if !found {
		t.Error("gelernte Begriffe nie gesucht")
	}
}

// Ohne Entdeckung (F-P4): Begriffe werden gelernt und gesucht, Kandidaten für neue Domains nie.
func TestLearnQueriesWithoutDiscovery(t *testing.T) {
	p, f, _ := setup(t)
	qs, _ := discover.LoadFile(filepath.Join(t.TempDir(), "d.json"), p.Persona.ID)
	s := newSession(Options{Rand: rand.New(rand.NewPCG(1, 1)), Queries: qs, Log: func(string, ...any) {}}, p, f, nil)
	s.qArea = 0
	area := p.Bereiche[0].Name
	var engine string
	for m := range p.Persona.Suchmaschinen {
		engine = m
	}
	cur := OmniboxURL(engine, "erste suche hier")
	related, _ := url.Parse(OmniboxURL(engine, "zweite ähnliche suche"))
	s.notePage(pageInfo{Page: safety.Page{URL: cur}, Links: []link{
		{Href: related.String(), Text: "zweite ähnliche suche"},
		{Href: "https://fremd.example/artikel", Text: "Ein Artikel über etwas"},
	}})
	if qs.Begriffe[area]["zweite ähnliche suche"] == nil {
		t.Errorf("Begriff nicht gelernt: %v", qs.Begriffe)
	}
	if len(qs.Kandidaten) != 0 {
		t.Errorf("Kandidaten ohne Entdeckung: %v", qs.Kandidaten)
	}
	if h := s.pickDiscovered(0); h != "" {
		t.Errorf("neue Domain ohne Entdeckung: %s", h)
	}
	found := false
	for range 300 {
		found = found || strings.HasPrefix(s.pickQueryOnce(), "zweite ähnliche")
	}
	if !found {
		t.Error("gelernter Begriff nie gesucht")
	}
}

func TestHomePage(t *testing.T) {
	for raw, want := range map[string]bool{
		"https://www.computerbase.de/":              true,
		"https://www.computerbase.de":               true,
		"https://www.zeit.de/index":                 false,
		"https://www.heise.de/de/":                  true,
		"https://www.computerbase.de/2026-12/test/": false,
		"https://www.computerbase.de/?utm_source=x": true,
	} {
		if got := homePage(raw); got != want {
			t.Errorf("homePage(%q) = %v, erwartet %v", raw, got, want)
		}
	}
}
