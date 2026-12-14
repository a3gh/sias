package discover

import (
	"fmt"
	"math/rand/v2"
	"os"
	"path/filepath"
	"testing"
	"time"

	"sias/internal/persona"
	"sias/internal/testutil"
)

func lists(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	if err := testutil.WriteLists(dir, []string{"mal.example"}, map[string][]string{"adult": {"adult-cat.example"}}); err != nil {
		t.Fatal(err)
	}
	return dir
}

func store(t *testing.T) *Store {
	t.Helper()
	s, err := LoadFile(filepath.Join(t.TempDir(), "x", "jonas.json"), "jonas")
	if err != nil {
		t.Fatal(err)
	}
	return s
}

func TestCheckFlow(t *testing.T) {
	dir := lists(t)
	s := store(t)
	now := time.Date(2026, 12, 7, 12, 0, 0, 0, time.UTC)
	for _, h := range []string{"good.example", "mal.example", "adult-cat.example"} {
		s.Note(h, "", "pc-gaming", 0, now)
		s.Note(h, "", "pc-gaming", 0, now)
	}
	s.Note("once.example", "", "pc-gaming", 0, now)       // once, without relevance: not ripe yet
	s.Note("relevant.example", "", "it-arbeit", 1.5, now) // once, but relevant
	e, err := s.Check(dir, now)
	if err != nil {
		t.Fatal(err)
	}
	if len(e.Admitted) != 2 || s.Admitted["good.example"] == nil || s.Admitted["relevant.example"] == nil {
		t.Errorf("zugelassen %v", e.Admitted)
	}
	if s.Admitted["relevant.example"].Area != "it-arbeit" {
		t.Error("Bereich nicht übernommen")
	}
	if s.Blocked["mal.example"].Reason == "" || s.Blocked["adult-cat.example"].Reason != "UT1-Kategorie adult" {
		t.Errorf("gesperrt %v", s.Blocked)
	}
	if s.Candidates["once.example"] == nil {
		t.Error("unreifer Kandidat verloren")
	}
	// Blocked stays blocked: further finds are ignored.
	s.Note("adult-cat.example", "", "pc-gaming", 5, now)
	if s.Candidates["adult-cat.example"] != nil {
		t.Error("gesperrte Domain wieder Kandidat")
	}
	// Save and load, readable only by you.
	if err := s.Save(); err != nil {
		t.Fatal(err)
	}
	if fi, _ := os.Stat(s.path); fi.Mode().Perm() != 0o600 {
		t.Errorf("Rechte %v", fi.Mode().Perm())
	}
	s2, err := LoadFile(s.path, "jonas")
	if err != nil {
		t.Fatal(err)
	}
	if len(s2.Admitted) != 2 || len(s2.Blocked) != 2 || len(s2.Candidates) != 1 {
		t.Errorf("geladen: %d/%d/%d", len(s2.Admitted), len(s2.Blocked), len(s2.Candidates))
	}
}

func TestQuotaAndFade(t *testing.T) {
	dir := lists(t)
	s := store(t)
	now := time.Date(2026, 12, 7, 12, 0, 0, 0, time.UTC)
	for i := range 12 {
		h := string(rune('a'+i)) + ".example"
		s.Note(h, "", "x", 0, now)
		s.Note(h, "", "x", 0, now)
	}
	e, _ := s.Check(dir, now)
	if len(e.Admitted) != NewPerDay {
		t.Fatalf("%d am ersten Tag zugelassen", len(e.Admitted))
	}
	if e, _ := s.Check(dir, now.Add(time.Hour)); len(e.Admitted) != 0 {
		t.Error("Tageskontingent überschritten")
	}
	if e, _ := s.Check(dir, now.Add(25*time.Hour)); len(e.Admitted) != NewPerDay {
		t.Errorf("am zweiten Tag %d", len(e.Admitted))
	}
	// Unused domains fade (F-D5).
	e, _ = s.Check(dir, now.Add(Fade+48*time.Hour))
	if e.Faded != 2*NewPerDay || len(s.Admitted) != 0 {
		t.Errorf("verblasst %d, übrig %d", e.Faded, len(s.Admitted))
	}
}

func TestCheckWithoutLists(t *testing.T) {
	s := store(t)
	now := time.Now()
	s.Note("good.example", "", "x", 3, now)
	if _, err := s.Check(t.TempDir(), now); err == nil {
		t.Error("ohne Listen kein Fehler")
	}
	if len(s.Admitted) != 0 {
		t.Error("ohne Listen zugelassen")
	}
}

func TestPick(t *testing.T) {
	s := store(t)
	now := time.Now()
	s.Admitted["a.example"] = &Domain{Area: "x", Since: now}
	s.Admitted["b.example"] = &Domain{Area: "y", Since: now}
	rng := rand.New(rand.NewPCG(1, 2))
	for range 20 {
		if h := s.Pick(rng, "x"); h != "a.example" {
			t.Fatalf("Pick(x) = %q", h)
		}
	}
	if s.Pick(rng, "z") != "" {
		t.Error("Pick ohne passenden Bereich")
	}
	if s.Pick(rng, "") == "" {
		t.Error("Pick ohne Bereich")
	}
}

func TestEligible(t *testing.T) {
	for id, want := range map[string]bool{"test": true, "erwachsen": false, "ohne-themenfilter": false, "arabisch": false} {
		p, err := persona.Load("../../testdata/personas/" + id + ".toml")
		if err != nil {
			t.Fatal(err)
		}
		if ok, why := Eligible(p); ok != want {
			t.Errorf("%s: %v (%s)", id, ok, why)
		}
	}
}

func TestMaxKandidaten(t *testing.T) {
	s := store(t)
	now := time.Now()
	for i := range MaxCandidates + 10 {
		s.Note(fmt.Sprintf("h%d.example", i), "", "x", 0, now.Add(time.Duration(i)*time.Second))
	}
	if len(s.Candidates) != MaxCandidates {
		t.Errorf("%d Kandidaten", len(s.Candidates))
	}
}

// A block is on disk at once and survives saving an older state.
func TestBlockPersists(t *testing.T) {
	s := store(t)
	now := time.Now()
	s.Admitted["neu.example"] = &Domain{Area: "x", Since: now}
	s.changed = true
	if err := s.Save(); err != nil {
		t.Fatal(err)
	}
	old, err := LoadFile(s.path, "jonas") // e.g. a parallel 'sias entdeckung pruefen'
	if err != nil {
		t.Fatal(err)
	}
	if err := s.Block("neu.example", "Inhaltsprüfung", now); err != nil {
		t.Fatal(err)
	}
	if d, _ := LoadFile(s.path, "jonas"); d.Blocked["neu.example"].Reason == "" {
		t.Fatal("Sperre nicht sofort gespeichert")
	}
	old.Note("anderes.example", "", "x", 0, now)
	if err := old.Save(); err != nil {
		t.Fatal(err)
	}
	d, _ := LoadFile(s.path, "jonas")
	if d.Blocked["neu.example"].Reason == "" || d.Admitted["neu.example"] != nil {
		t.Error("älterer Stand hat die Sperre überschrieben")
	}
	if d.Candidates["anderes.example"] == nil {
		t.Error("Änderung des älteren Standes verloren")
	}
}

func TestEntryHost(t *testing.T) {
	dir := lists(t)
	s := store(t)
	now := time.Now()
	s.Note("good.example", "www.good.example", "x", 2, now)
	s.Note("other.example", "evil.example", "x", 2, now) // does not fit the domain: dropped
	if _, err := s.Check(dir, now); err != nil {
		t.Fatal(err)
	}
	rng := rand.New(rand.NewPCG(1, 1))
	got := map[string]bool{}
	for range 50 {
		got[s.Pick(rng, "x")] = true
	}
	if !got["www.good.example"] || !got["other.example"] || len(got) != 2 {
		t.Errorf("Einstiege %v", got)
	}
}
