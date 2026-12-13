package safety_test

import (
	"errors"
	"os"
	"path/filepath"
	"testing"
	"time"

	"sias/internal/persona"
	"sias/internal/safety"
	"sias/internal/testutil"
)

func lists(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	err := testutil.WriteLists(dir, []string{"mal.example"}, map[string][]string{
		"adult":    {"adult-cat.example"},
		"agressif": {"hate.example"},
		"shopping": {"shop.example"}, // keine Sperrkategorie
	})
	if err != nil {
		t.Fatal(err)
	}
	return dir
}

func TestCategoryHits(t *testing.T) {
	dir := lists(t)
	hits, err := safety.CategoryHits(dir, []string{"adult-cat.example", "sub.hate.example", "shop.example", "fine.example"})
	if err != nil {
		t.Fatal(err)
	}
	want := map[string]string{"adult-cat.example": "adult", "sub.hate.example": "agressif"}
	if len(hits) != len(want) {
		t.Errorf("Treffer %v", hits)
	}
	for h, c := range want {
		if hits[h] != c {
			t.Errorf("%s: %q statt %q", h, hits[h], c)
		}
	}
	// Fehlt das Archiv, gibt es kein Ergebnis (nichts wird zugelassen).
	if _, err := safety.CategoryHits(t.TempDir(), []string{"x.example"}); err == nil {
		t.Error("fehlendes Archiv ohne Fehler")
	}
}

func TestCategoryHitsMissingCategory(t *testing.T) {
	dir := t.TempDir()
	if err := testutil.WriteLists(dir, nil, nil); err != nil {
		t.Fatal(err)
	}
	// Archiv ohne eine der Kategorien: Fehler statt stiller Lücke.
	saved := safety.UT1Kategorien
	safety.UT1Kategorien = append(append([]string(nil), saved...), "gibt-es-nicht")
	defer func() { safety.UT1Kategorien = saved }()
	if _, err := safety.CategoryHits(dir, []string{"x.example"}); err == nil {
		t.Error("fehlende Kategorie ohne Fehler")
	}
}

func jonas(t *testing.T, dir string) *safety.Filter {
	t.Helper()
	p, err := persona.Load("../../testdata/personas/test.toml")
	if err != nil {
		t.Fatal(err)
	}
	f, err := safety.New(p, dir)
	if err != nil {
		t.Fatal(err)
	}
	return f
}

func TestCandidate(t *testing.T) {
	f := jonas(t, lists(t))
	cases := []struct{ href, text, want string }{
		{"https://www.neues-forum.example/thread/42", "Spannender Thread", "neues-forum.example"},
		{"https://poki.com/de/g/x", "Spiel", ""},         // schon erlaubt
		{"https://mal.example/", "Malware", ""},          // Sperrliste
		{"https://hot-porn.example/", "Video", ""},       // Wort im Host
		{"https://shop2.example/checkout", "Kasse", ""},  // Aktionslink
		{"https://ok.example/", "kostenlos porn", ""},    // Linktext
		{"https://192.168.0.1/", "Router", ""},           // IP
		{"ftp://files.example/", "Datei", ""},            // Schema
		{"https://dl.example/setup.exe", "Download", ""}, // Datei
	}
	for _, c := range cases {
		if got := f.Candidate(c.href, c.text, ""); got != c.want {
			t.Errorf("Candidate(%q) = %q, erwartet %q", c.href, got, c.want)
		}
	}
	// Kandidaten selbst sind nicht aufrufbar.
	if err := f.CheckURL("https://www.neues-forum.example/thread/42"); err == nil {
		t.Error("Kandidat ohne Prüfung aufrufbar")
	}
}

func TestAddDiscovered(t *testing.T) {
	f := jonas(t, lists(t))
	f.AddDiscovered([]string{"neu.example", "mal.example"})
	if err := f.CheckURL("https://blog.neu.example/artikel"); err != nil {
		t.Errorf("zugelassene Domain: %v", err)
	}
	if err := f.CheckURL("https://mal.example/"); err == nil {
		t.Error("Domain auf der Sperrliste zugelassen")
	}
	if f.DiscoveredHost("blog.neu.example") != "neu.example" || f.DiscoveredHost("poki.com") != "" {
		t.Error("DiscoveredHost")
	}
	// Strengeres Rate-Limit für neue Domains.
	now := time.Now()
	if err := f.Take("https://neu.example/a", now); err != nil {
		t.Fatal(err)
	}
	if err := f.Take("https://neu.example/b", now.Add(10*time.Second)); err == nil {
		t.Error("zweiter Aufruf nach 10 s erlaubt")
	}
	if err := f.Take("https://poki.com/a", now.Add(10*time.Second)); err != nil {
		t.Errorf("Startseite: %v", err)
	}
	found := false
	for _, h := range f.AllowedHosts() {
		found = found || h == "neu.example"
	}
	if !found {
		t.Error("neue Domain fehlt in der Regel für die Erweiterung")
	}
	f.RemoveDiscovered("neu.example")
	if err := f.CheckURL("https://neu.example/"); err == nil {
		t.Error("gesperrte Domain weiter erlaubt")
	}
}

func TestContentBlock(t *testing.T) {
	f := jonas(t, "")
	err := f.CheckPage(safety.Page{URL: "https://poki.com/x", Title: "Hot porn videos"})
	if !errors.Is(err, safety.ErrContent) || !errors.Is(err, safety.ErrBlocked) {
		t.Errorf("Inhaltssperre: %v", err)
	}
	err = f.CheckPage(safety.Page{URL: "https://poki.com/login", Title: "Anmelden"})
	if err == nil || errors.Is(err, safety.ErrContent) {
		t.Errorf("Anmeldeseite ist keine Inhaltssperre: %v", err)
	}
}

func TestUT1Age(t *testing.T) {
	dir := lists(t)
	if _, ok := safety.UT1Age(dir); !ok {
		t.Error("UT1Age")
	}
	_ = os.Remove(filepath.Join(dir, safety.UT1.Name))
	if _, ok := safety.UT1Age(dir); ok {
		t.Error("UT1Age ohne Datei")
	}
}
