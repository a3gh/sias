package discover

import (
	"fmt"
	"math/rand/v2"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestCleanQuery(t *testing.T) {
	cases := map[string]string{
		"Steam Deck OLED im Test – ComputerBase":     "steam deck oled im test",
		"  PipeWire | ArchWiki ":                     "", // ein Wort ist zu wenig
		"Wie funktioniert ein Wärmepumpen-Trockner?": "wie funktioniert ein wärmepumpen-trockner",
		"Startseite":                 "",
		"site:heise.de linux kernel": "",
		"\"exakte phrase\" suchen":   "",
		"a b":                        "",
		strings.Repeat("wort ", 9):   "",
		"شرح صحيح البخاري - المكتبة الشاملة": "شرح صحيح البخاري",
		"io spiele !g":               "",
		"best io games 2026 !mojeek": "",
		"!b io spiele":               "",
	}
	for in, want := range cases {
		if got := CleanQuery(in); got != want {
			t.Errorf("CleanQuery(%q) = %q, erwartet %q", in, got, want)
		}
	}
}

func TestLanguage(t *testing.T) {
	for q, want := range map[string]string{
		"steam deck oled im test": "de", "größe der welt": "de", "best laptop for linux": "en",
		"شرح صحيح البخاري": "ar", "was ist ein etf": "de",
		// aus einem Test vom 07.12.2026
		"multiplayer spiele kostenlos": "de", "multiplayer-spiele handy kostenlos": "de",
		"multiplayer game online": "en", "multiplayer games": "en", "pc gamer": "en",
		"grafikkarte 1440p empfehlung": "de", "steam sale angebote": "de",
		"proton compatibility 2026": "en", "json schema validation": "en", "how to fix schedule": "en",
		"tischtennis verein": "de",
	} {
		if got := Language(q); got != want {
			t.Errorf("Language(%q) = %s, erwartet %s", q, got, want)
		}
	}
}

func TestNoteQueryFilters(t *testing.T) {
	s := store(t)
	now := time.Now()
	ok := map[string]bool{
		"bester gaming laptop 2026":    true,
		"hot porn videos":              false, // Erwachsenenwort
		"steam login probleme":         false, // Aktionswort
		"www.example.com öffnen":       false, // Adresse
		"bestellnummer 4711 0815 2342": false, // Zahlenkolonne
		"startseite":                   false, // ein Wort
	}
	for q, want := range ok {
		if got := s.NoteQuery("pc-gaming", q, QuelleVerwandt, now); got != want {
			t.Errorf("NoteQuery(%q) = %v", q, got)
		}
	}
	if s.NoteQuery("-", "guter begriff hier", QuelleVerwandt, now) {
		t.Error("Begriff ohne Bereich gespeichert")
	}
	if s.AnzahlBegriffe() != 1 {
		t.Errorf("%d Begriffe", s.AnzahlBegriffe())
	}
}

func TestPickQueryAndLimits(t *testing.T) {
	s := store(t)
	now := time.Now()
	for i := range MaxBegriffe + 15 {
		s.NoteQuery("x", fmt.Sprintf("begriff nummer %c%c", 'a'+i%26, 'a'+i/26), QuelleUeberschrift, now.Add(time.Duration(i)*time.Second))
	}
	if n := len(s.Begriffe["x"]); n != MaxBegriffe {
		t.Errorf("%d Begriffe im Bereich", n)
	}
	s.NoteQuery("x", "größe der welt messen", QuelleUeberschrift, now)
	rng := rand.New(rand.NewPCG(1, 1))
	if q := s.PickQuery(rng, "x", "de", now); q != "größe der welt messen" {
		t.Errorf("PickQuery(de) = %q", q)
	}
	if s.PickQuery(rng, "x", "ar", now) != "" || s.PickQuery(rng, "y", "en", now) != "" {
		t.Error("PickQuery ohne passende Begriffe")
	}
	// Ungenutzt verblassen.
	s.fadeQueries(now.Add(BegriffVerblassen + 24*time.Hour))
	if s.AnzahlBegriffe() != 0 {
		t.Errorf("%d nicht verblasst", s.AnzahlBegriffe())
	}
}

func TestVary(t *testing.T) {
	rng := rand.New(rand.NewPCG(2, 2))
	now := time.Date(2026, 12, 7, 0, 0, 0, 0, time.UTC)
	same, changed := 0, 0
	for range 2000 {
		q := Vary(rng, "linux wlan treiber installieren", "de", 0.25, now)
		if q == "linux wlan treiber installieren" {
			same++
			continue
		}
		changed++
		if len(strings.Fields(q)) < 3 {
			t.Fatalf("zu kurz: %q", q)
		}
	}
	if r := float64(changed) / 2000; r < 0.18 || r > 0.27 {
		t.Errorf("Anteil abgewandelt %.2f", r)
	}
}

func TestLoadDropsRejectedQueries(t *testing.T) {
	path := filepath.Join(t.TempDir(), "x.json")
	raw := `{"persona":"x","begriffe":{"a":{"io spiele !g":{"sprache":"de"},"io spiele shooter":{"sprache":"de"}}}}`
	if err := os.WriteFile(path, []byte(raw), 0o600); err != nil {
		t.Fatal(err)
	}
	s, err := LoadFile(path, "x")
	if err != nil {
		t.Fatal(err)
	}
	if _, ok := s.Begriffe["a"]["io spiele !g"]; ok {
		t.Error("Bang beim Laden nicht verworfen")
	}
	if _, ok := s.Begriffe["a"]["io spiele shooter"]; !ok {
		t.Error("gültiger Begriff verworfen")
	}
}
