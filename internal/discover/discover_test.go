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
	s.Note("once.example", "", "pc-gaming", 0, now)       // einmal, ohne Relevanz: noch nicht reif
	s.Note("relevant.example", "", "it-arbeit", 1.5, now) // einmal, aber relevant
	e, err := s.Check(dir, now)
	if err != nil {
		t.Fatal(err)
	}
	if len(e.Zugelassen) != 2 || s.Zugelassen["good.example"] == nil || s.Zugelassen["relevant.example"] == nil {
		t.Errorf("zugelassen %v", e.Zugelassen)
	}
	if s.Zugelassen["relevant.example"].Bereich != "it-arbeit" {
		t.Error("Bereich nicht übernommen")
	}
	if s.Gesperrt["mal.example"].Grund == "" || s.Gesperrt["adult-cat.example"].Grund != "UT1-Kategorie adult" {
		t.Errorf("gesperrt %v", s.Gesperrt)
	}
	if s.Kandidaten["once.example"] == nil {
		t.Error("unreifer Kandidat verloren")
	}
	// Gesperrt bleibt gesperrt: weitere Funde werden ignoriert.
	s.Note("adult-cat.example", "", "pc-gaming", 5, now)
	if s.Kandidaten["adult-cat.example"] != nil {
		t.Error("gesperrte Domain wieder Kandidat")
	}
	// Speichern und Laden, nur für dich lesbar.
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
	if len(s2.Zugelassen) != 2 || len(s2.Gesperrt) != 2 || len(s2.Kandidaten) != 1 {
		t.Errorf("geladen: %d/%d/%d", len(s2.Zugelassen), len(s2.Gesperrt), len(s2.Kandidaten))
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
	if len(e.Zugelassen) != NeuProTag {
		t.Fatalf("%d am ersten Tag zugelassen", len(e.Zugelassen))
	}
	if e, _ := s.Check(dir, now.Add(time.Hour)); len(e.Zugelassen) != 0 {
		t.Error("Tageskontingent überschritten")
	}
	if e, _ := s.Check(dir, now.Add(25*time.Hour)); len(e.Zugelassen) != NeuProTag {
		t.Errorf("am zweiten Tag %d", len(e.Zugelassen))
	}
	// Ungenutzte Domains verblassen (F-D5).
	e, _ = s.Check(dir, now.Add(Verblassen+48*time.Hour))
	if e.Verblasst != 2*NeuProTag || len(s.Zugelassen) != 0 {
		t.Errorf("verblasst %d, übrig %d", e.Verblasst, len(s.Zugelassen))
	}
}

func TestCheckWithoutLists(t *testing.T) {
	s := store(t)
	now := time.Now()
	s.Note("good.example", "", "x", 3, now)
	if _, err := s.Check(t.TempDir(), now); err == nil {
		t.Error("ohne Listen kein Fehler")
	}
	if len(s.Zugelassen) != 0 {
		t.Error("ohne Listen zugelassen")
	}
}

func TestPick(t *testing.T) {
	s := store(t)
	now := time.Now()
	s.Zugelassen["a.example"] = &Domain{Bereich: "x", Seit: now}
	s.Zugelassen["b.example"] = &Domain{Bereich: "y", Seit: now}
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
	for id, want := range map[string]bool{"jonas": true, "frank": true, "familie": true, "ahmad": false, "elias": false, "karim": false, "nico": false, "rana": false} {
		p, err := persona.Load("../../personas/" + id + ".toml")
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
	for i := range MaxKandidaten + 10 {
		s.Note(fmt.Sprintf("h%d.example", i), "", "x", 0, now.Add(time.Duration(i)*time.Second))
	}
	if len(s.Kandidaten) != MaxKandidaten {
		t.Errorf("%d Kandidaten", len(s.Kandidaten))
	}
}

// Eine Sperre steht sofort auf der Platte und überlebt das Speichern eines älteren Standes.
func TestBlockPersists(t *testing.T) {
	s := store(t)
	now := time.Now()
	s.Zugelassen["neu.example"] = &Domain{Bereich: "x", Seit: now}
	s.changed = true
	if err := s.Save(); err != nil {
		t.Fatal(err)
	}
	old, err := LoadFile(s.path, "jonas") // z. B. paralleles 'sias entdeckung pruefen'
	if err != nil {
		t.Fatal(err)
	}
	if err := s.Block("neu.example", "Inhaltsprüfung", now); err != nil {
		t.Fatal(err)
	}
	if d, _ := LoadFile(s.path, "jonas"); d.Gesperrt["neu.example"].Grund == "" {
		t.Fatal("Sperre nicht sofort gespeichert")
	}
	old.Note("anderes.example", "", "x", 0, now)
	if err := old.Save(); err != nil {
		t.Fatal(err)
	}
	d, _ := LoadFile(s.path, "jonas")
	if d.Gesperrt["neu.example"].Grund == "" || d.Zugelassen["neu.example"] != nil {
		t.Error("älterer Stand hat die Sperre überschrieben")
	}
	if d.Kandidaten["anderes.example"] == nil {
		t.Error("Änderung des älteren Standes verloren")
	}
}

func TestEntryHost(t *testing.T) {
	dir := lists(t)
	s := store(t)
	now := time.Now()
	s.Note("good.example", "www.good.example", "x", 2, now)
	s.Note("other.example", "evil.example", "x", 2, now) // passt nicht zur Domain: verworfen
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
