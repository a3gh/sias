// Package discover verwaltet die Entdeckung neuer Domains je Persona (Pflichtenheft 5.8,
// F-D1–F-D7): Kandidaten aus besuchten Seiten, Offline-Prüfung, zugelassene und dauerhaft
// gesperrte Domains.
//
// Ablauf: Eine Sitzung sammelt nur Hosts von Links auf fremde Domains (Note). Zwischen den
// Sitzungen prüft Check sie gegen die Malware-Listen, die UT1-Kategorien und Sperrwörter im
// Hostnamen; bestandene kommen in Zugelassen und erst ab der nächsten Sitzung in den Filter.
// Fällt eine zugelassene Domain beim Aufruf durch die Inhaltsprüfung (Titel, Altersfreigabe),
// wird sie dauerhaft gesperrt (Block). Gesperrt bleibt gesperrt.
//
// Gespeichert werden nur Hosts – keine Pfade, Linktexte oder Seitentitel. Die Datei gehört zum
// Rauschen, nicht zu deinem Verlauf; sie liegt mit 0600 im Zustandsverzeichnis.
package discover

import (
	"encoding/json"
	"errors"
	"fmt"
	"math/rand/v2"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"sias/internal/persona"
	"sias/internal/safety"
	"sias/internal/state"
)

// Grenzen.
const (
	MaxKandidaten    = 2000 // älteste fallen heraus
	MaxZugelassen    = 150  // je Persona
	NeuProTag        = 5    // höchstens so viele neue Domains je Persona und Tag
	MinTreffer       = 2    // so oft gesehen, bevor geprüft wird …
	MinRelevanz      = 1.0  // … oder mindestens so relevant für die Themen der Persona
	Verblassen       = 60 * 24 * time.Hour
	KandidatAblauf   = 30 * 24 * time.Hour
	MaxErwachsen     = 0.1 // Personas darüber entdecken nicht (Positivliste F-X1a fehlt)
	MaxArabisch      = 0.3 // ebenso ab diesem Arabisch-Anteil (Prüfschritt 3 fehlt)
	ohneThemenfilter = "ohne Themenfilter (F-X1d)"
)

type Kandidat struct {
	Einstieg string    `json:"einstieg,omitempty"` // Host wie im Link, z. B. mit „www.“
	Bereich  string    `json:"bereich"`
	Treffer  int       `json:"treffer"`
	Relevanz float64   `json:"relevanz"` // höchste beobachtete Relevanz (F-D3)
	Erstmals time.Time `json:"erstmals"`
	Zuletzt  time.Time `json:"zuletzt"`
}

type Domain struct {
	Einstieg string    `json:"einstieg,omitempty"` // Host für Einstiege (wie im Link gesehen)
	Bereich  string    `json:"bereich"`
	Seit     time.Time `json:"seit"`
	Besuche  int       `json:"besuche"`
	Zuletzt  time.Time `json:"zuletzt,omitempty"`
}

type Sperre struct {
	Grund string    `json:"grund"`
	Seit  time.Time `json:"seit"`
}

// Store ist das Entdeckungs-Gedächtnis einer Persona.
type Store struct {
	Persona    string               `json:"persona"`
	Kandidaten map[string]*Kandidat `json:"kandidaten"`
	Zugelassen map[string]*Domain   `json:"zugelassen"`
	Gesperrt   map[string]Sperre    `json:"gesperrt"`
	// Begriffe: gelernte Suchbegriffe je Bereich (F-D2), siehe queries.go.
	Begriffe map[string]map[string]*Begriff `json:"begriffe,omitempty"`

	path    string
	changed bool
}

// Eligible meldet, ob eine Persona neue Domains entdecken darf, sonst den Grund.
func Eligible(p *persona.Persona) (bool, string) {
	if p.Persona.Erwachsen > MaxErwachsen {
		return false, fmt.Sprintf("Erwachsenen-Anteil %.0f %%", 100*p.Persona.Erwachsen)
	}
	if !p.ThemenfilterAktiv() {
		return false, ohneThemenfilter
	}
	// Prüfschritt 3 (Listen terroristischer Organisationen) fehlt; UT1 ist französisch geprägt
	// und kennt kaum arabischsprachige Seiten. Bis dahin entdecken arabischsprachige Personas nicht.
	if p.Persona.Sprachen["ar"] >= MaxArabisch {
		return false, fmt.Sprintf("arabischsprachig (%.0f %%), Prüfschritt 3 fehlt", 100*p.Persona.Sprachen["ar"])
	}
	return true, ""
}

// Path: <Zustandsverzeichnis>/entdeckung/<id>.json.
func Path(id string) (string, error) {
	d, err := state.Dir()
	if err != nil {
		return "", err
	}
	return filepath.Join(d, "entdeckung", id+".json"), nil
}

// Load lädt das Gedächtnis einer Persona (leer, wenn es noch keins gibt).
func Load(id string) (*Store, error) {
	path, err := Path(id)
	if err != nil {
		return nil, err
	}
	return LoadFile(path, id)
}

func LoadFile(path, id string) (*Store, error) {
	s := &Store{Persona: id, path: path}
	b, err := os.ReadFile(path)
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		return nil, err
	}
	if err == nil {
		if err := json.Unmarshal(b, s); err != nil {
			return nil, fmt.Errorf("%s: %w", path, err)
		}
		s.path = path
	}
	if s.Kandidaten == nil {
		s.Kandidaten = map[string]*Kandidat{}
	}
	if s.Zugelassen == nil {
		s.Zugelassen = map[string]*Domain{}
	}
	if s.Gesperrt == nil {
		s.Gesperrt = map[string]Sperre{}
	}
	if s.Begriffe == nil {
		s.Begriffe = map[string]map[string]*Begriff{}
	}
	// Sprache neu bestimmen und Begriffe verwerfen, die die Eingangsprüfung inzwischen ablehnt
	// (z. B. Bangs wie „!g“, 07.12.2026): Die Erkennung kann sich verbessert haben.
	for _, m := range s.Begriffe {
		for q, b := range m {
			if CleanQuery(q) != q {
				delete(m, q)
				s.changed = true
				continue
			}
			b.Sprache = Language(q)
		}
	}
	return s, nil
}

// Save schreibt das Gedächtnis atomar, wenn sich etwas geändert hat. Sperren, die inzwischen
// auf der Platte stehen (z. B. von einem parallelen 'sias entdeckung pruefen'), gehen dabei nie
// verloren: Gesperrt bleibt gesperrt.
func (s *Store) Save() error {
	if !s.changed {
		return nil
	}
	if disk, err := LoadFile(s.path, s.Persona); err == nil {
		for h, sp := range disk.Gesperrt {
			if _, ok := s.Gesperrt[h]; !ok {
				s.Gesperrt[h] = sp
				delete(s.Zugelassen, h)
				delete(s.Kandidaten, h)
			}
		}
	}
	if err := os.MkdirAll(filepath.Dir(s.path), 0o700); err != nil {
		return err
	}
	b, err := json.MarshalIndent(s, "", "  ")
	if err != nil {
		return err
	}
	tmp := s.path + ".tmp"
	if err := os.WriteFile(tmp, b, 0o600); err != nil {
		return err
	}
	if err := os.Rename(tmp, s.path); err != nil {
		return err
	}
	s.changed = false
	return nil
}

// Note merkt einen Kandidaten (Host eines Links auf eine fremde Domain, ohne „www.“) mit dem
// Host, wie er im Link stand (einstieg, für spätere Einstiege), dem Bereich der Sitzung und der
// Relevanz des Links für die Themen der Persona.
func (s *Store) Note(host, einstieg, bereich string, relevanz float64, now time.Time) {
	if host == "" {
		return
	}
	if _, ok := s.Gesperrt[host]; ok {
		return
	}
	if _, ok := s.Zugelassen[host]; ok {
		return
	}
	k := s.Kandidaten[host]
	if k == nil {
		if len(s.Kandidaten) >= MaxKandidaten {
			s.evictOldest()
		}
		k = &Kandidat{Bereich: bereich, Erstmals: now}
		s.Kandidaten[host] = k
	}
	k.Treffer++
	k.Zuletzt = now
	if einstieg == host || strings.HasSuffix(einstieg, "."+host) {
		k.Einstieg = einstieg
	}
	if relevanz > k.Relevanz {
		k.Relevanz, k.Bereich = relevanz, bereich
	}
	s.changed = true
}

func (s *Store) evictOldest() {
	var oldest string
	for h, k := range s.Kandidaten {
		if oldest == "" || k.Zuletzt.Before(s.Kandidaten[oldest].Zuletzt) || k.Zuletzt.Equal(s.Kandidaten[oldest].Zuletzt) && h < oldest {
			oldest = h
		}
	}
	delete(s.Kandidaten, oldest)
}

// Visit zählt einen Aufruf einer zugelassenen Domain.
func (s *Store) Visit(host string, now time.Time) {
	if d := s.Zugelassen[host]; d != nil {
		d.Besuche++
		d.Zuletzt = now
		s.changed = true
	}
}

// Block sperrt eine Domain dauerhaft und speichert sofort: Auch ein harter Abbruch der Sitzung
// darf die Sperre nicht verlieren.
func (s *Store) Block(host, grund string, now time.Time) error {
	s.block(host, grund, now)
	return s.Save()
}

func (s *Store) block(host, grund string, now time.Time) {
	delete(s.Kandidaten, host)
	delete(s.Zugelassen, host)
	s.Gesperrt[host] = Sperre{Grund: grund, Seit: now}
	s.changed = true
}

// Hosts: alle zugelassenen Domains, sortiert (für den Filter der Sitzung).
func (s *Store) Hosts() []string {
	out := make([]string, 0, len(s.Zugelassen))
	for h := range s.Zugelassen {
		out = append(out, h)
	}
	sort.Strings(out)
	return out
}

// Pick wählt eine zugelassene Domain für einen Einstieg: aus bereich, oder aus allen, wenn
// bereich leer ist. Seltener Besuchte etwas bevorzugt. Rückgabe ist der Einstiegs-Host (wie im
// Link gesehen, sonst die Domain); "" wenn keine passt.
func (s *Store) Pick(rng *rand.Rand, bereich string) string {
	var hs []string
	var ws []float64
	var total float64
	for _, h := range s.Hosts() {
		d := s.Zugelassen[h]
		if bereich != "" && d.Bereich != bereich {
			continue
		}
		w := 1 / (1 + 0.2*float64(d.Besuche))
		hs = append(hs, h)
		ws = append(ws, w)
		total += w
	}
	if len(hs) == 0 {
		return ""
	}
	x := rng.Float64() * total
	for i, w := range ws {
		x -= w
		if x <= 0 {
			return s.entryHost(hs[i])
		}
	}
	return s.entryHost(hs[len(hs)-1])
}

func (s *Store) entryHost(h string) string {
	if e := s.Zugelassen[h].Einstieg; e != "" {
		return e
	}
	return h
}

// Ergebnis einer Prüfung.
type Ergebnis struct {
	Geprueft   int
	Zugelassen []string
	Gesperrt   map[string]string // Host → Grund
	Verblasst  int
}

// Check prüft reife Kandidaten offline (F-D7 Schritte 1–2 und Hostname) und lässt bestandene zu,
// höchstens NeuProTag je Tag und MaxZugelassen insgesamt. Lange ungenutzte Domains verblassen
// (F-D5), alte Kandidaten verfallen. Fehlen Listen, wird nichts zugelassen.
func (s *Store) Check(blocklistDir string, now time.Time) (Ergebnis, error) {
	e := Ergebnis{Gesperrt: map[string]string{}}
	for h, d := range s.Zugelassen {
		last := d.Zuletzt
		if last.IsZero() {
			last = d.Seit
		}
		if now.Sub(last) > Verblassen {
			delete(s.Zugelassen, h)
			e.Verblasst++
			s.changed = true
		}
	}
	for h, k := range s.Kandidaten {
		if now.Sub(k.Zuletzt) > KandidatAblauf {
			delete(s.Kandidaten, h)
			s.changed = true
		}
	}
	s.fadeQueries(now)
	var reif []string
	for h, k := range s.Kandidaten {
		if k.Treffer >= MinTreffer || k.Relevanz >= MinRelevanz {
			reif = append(reif, h)
		}
	}
	// Relevanteste zuerst, dann häufigste, dann alphabetisch (deterministisch).
	sort.Slice(reif, func(i, j int) bool {
		a, b := s.Kandidaten[reif[i]], s.Kandidaten[reif[j]]
		if a.Relevanz != b.Relevanz {
			return a.Relevanz > b.Relevanz
		}
		if a.Treffer != b.Treffer {
			return a.Treffer > b.Treffer
		}
		return reif[i] < reif[j]
	})
	quota := NeuProTag - s.admittedSince(now.Add(-24*time.Hour))
	if room := MaxZugelassen - len(s.Zugelassen); room < quota {
		quota = room
	}
	if quota <= 0 || len(reif) == 0 {
		return e, nil
	}
	// Nur so viele prüfen, wie zugelassen werden könnten (plus Reserve für Treffer).
	if n := 4 * quota; len(reif) > n {
		reif = reif[:n]
	}
	gruende, err := Pruefen(blocklistDir, reif)
	if err != nil {
		return e, err
	}
	for _, h := range reif {
		e.Geprueft++
		if grund := gruende[h]; grund != "" {
			s.block(h, grund, now)
			e.Gesperrt[h] = grund
			continue
		}
		if len(e.Zugelassen) >= quota {
			continue // bleibt Kandidat für den nächsten Tag
		}
		k := s.Kandidaten[h]
		s.Zugelassen[h] = &Domain{Bereich: k.Bereich, Seit: now, Einstieg: k.Einstieg}
		delete(s.Kandidaten, h)
		e.Zugelassen = append(e.Zugelassen, h)
		s.changed = true
	}
	return e, nil
}

// Pruefen ist die Offline-Prüfkette für neue Domains (F-D7 Schritte 1–2 und Hostname): Host →
// Sperrgrund für jeden Treffer. Fehlen Listen, ist das ein Fehler (dann wird nichts zugelassen).
func Pruefen(blocklistDir string, hosts []string) (map[string]string, error) {
	mal, err := safety.BlockedBy(blocklistDir, hosts)
	if err != nil {
		return nil, err
	}
	cat, err := safety.CategoryHits(blocklistDir, hosts)
	if err != nil {
		return nil, err
	}
	out := map[string]string{}
	for _, h := range hosts {
		switch {
		case mal[h] != "":
			out[h] = "Sperrliste Malware/Phishing"
		case cat[h] != "":
			out[h] = "UT1-Kategorie " + cat[h]
		default:
			if g := safety.HostWords(h); g != "" {
				out[h] = g
			}
		}
	}
	return out, nil
}

func (s *Store) admittedSince(t time.Time) int {
	n := 0
	for _, d := range s.Zugelassen {
		if d.Seit.After(t) {
			n++
		}
	}
	return n
}
