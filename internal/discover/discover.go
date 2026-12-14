// Package discover manages the discovery of new domains per persona (spec 5.8, F-D1–F-D7):
// candidates from visited pages, offline check, admitted and permanently blocked domains.
//
// Flow: a session only collects hosts of links to foreign domains (Note). Between sessions
// Check tests them against the malware lists, the UT1 categories and block words in the host
// name; those that pass go into Zugelassen and only into the filter from the next session on.
// If an admitted domain fails the content check on a visit (title, age rating), it is blocked
// permanently (Block). Blocked stays blocked.
//
// Only hosts are stored – no paths, link texts or page titles. The file belongs to the noise,
// not to your history; it lives with 0600 in the state directory.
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

// Limits.
const (
	MaxKandidaten    = 2000 // oldest drop out
	MaxZugelassen    = 150  // per persona
	NeuProTag        = 5    // at most this many new domains per persona and day
	MinTreffer       = 2    // seen this often before being checked …
	MinRelevanz      = 1.0  // … or at least this relevant for the persona's topics
	Verblassen       = 60 * 24 * time.Hour
	KandidatAblauf   = 30 * 24 * time.Hour
	MaxErwachsen     = 0.1 // personas above this do not discover (allow list F-X1a missing)
	MaxArabisch      = 0.3 // likewise from this Arabic share on (check step 3 missing)
	ohneThemenfilter = "ohne Themenfilter (F-X1d)"
)

type Kandidat struct {
	Einstieg string    `json:"einstieg,omitempty"` // host as in the link, e.g. with "www."
	Bereich  string    `json:"bereich"`
	Treffer  int       `json:"treffer"`
	Relevanz float64   `json:"relevanz"` // highest observed relevance (F-D3)
	Erstmals time.Time `json:"erstmals"`
	Zuletzt  time.Time `json:"zuletzt"`
}

type Domain struct {
	Einstieg string    `json:"einstieg,omitempty"` // host for entries (as seen in the link)
	Bereich  string    `json:"bereich"`
	Seit     time.Time `json:"seit"`
	Besuche  int       `json:"besuche"`
	Zuletzt  time.Time `json:"zuletzt,omitempty"`
}

type Sperre struct {
	Grund string    `json:"grund"`
	Seit  time.Time `json:"seit"`
}

// Store is a persona's discovery memory.
type Store struct {
	Persona    string               `json:"persona"`
	Kandidaten map[string]*Kandidat `json:"kandidaten"`
	Zugelassen map[string]*Domain   `json:"zugelassen"`
	Gesperrt   map[string]Sperre    `json:"gesperrt"`
	// Begriffe: learned search terms per area (F-D2), see queries.go.
	Begriffe map[string]map[string]*Begriff `json:"begriffe,omitempty"`

	path    string
	changed bool
}

// Eligible reports whether a persona may discover new domains, otherwise the reason.
func Eligible(p *persona.Persona) (bool, string) {
	if p.Persona.Erwachsen > MaxErwachsen {
		return false, fmt.Sprintf("Erwachsenen-Anteil %.0f %%", 100*p.Persona.Erwachsen)
	}
	if !p.ThemenfilterAktiv() {
		return false, ohneThemenfilter
	}
	// Check step 3 (lists of terrorist organisations) is missing; UT1 has a French focus and
	// hardly knows Arabic-language sites. Until then Arabic-speaking personas do not discover.
	if p.Persona.Sprachen["ar"] >= MaxArabisch {
		return false, fmt.Sprintf("arabischsprachig (%.0f %%), Prüfschritt 3 fehlt", 100*p.Persona.Sprachen["ar"])
	}
	return true, ""
}

// Path: <state directory>/entdeckung/<id>.json.
func Path(id string) (string, error) {
	d, err := state.Dir()
	if err != nil {
		return "", err
	}
	return filepath.Join(d, "entdeckung", id+".json"), nil
}

// Load loads a persona's memory (empty if there is none yet).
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
	// Re-determine the language and drop terms the input check now rejects (e.g. bangs like "!g",
	// 07.12.2026): the detection may have improved.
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

// Save writes the memory atomically if something changed. Blocks that are on disk by now
// (e.g. from a parallel 'sias entdeckung pruefen') are never lost: blocked stays blocked.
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

// Note remembers a candidate (host of a link to a foreign domain, without "www.") with the
// host as it stood in the link (einstieg, for later entries), the session's area and the
// link's relevance for the persona's topics.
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

// Visit counts one visit of an admitted domain.
func (s *Store) Visit(host string, now time.Time) {
	if d := s.Zugelassen[host]; d != nil {
		d.Besuche++
		d.Zuletzt = now
		s.changed = true
	}
}

// Block blocks a domain permanently and saves at once: not even a hard abort of the session
// may lose the block.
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

// Hosts: all admitted domains, sorted (for the session's filter).
func (s *Store) Hosts() []string {
	out := make([]string, 0, len(s.Zugelassen))
	for h := range s.Zugelassen {
		out = append(out, h)
	}
	sort.Strings(out)
	return out
}

// Pick chooses an admitted domain for an entry: from bereich, or from all if bereich is
// empty. Less visited ones are slightly preferred. Returns the entry host (as seen in the
// link, otherwise the domain); "" if none fits.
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

// Result of a check.
type Ergebnis struct {
	Geprueft   int
	Zugelassen []string
	Gesperrt   map[string]string // host → reason
	Verblasst  int
}

// Check tests ripe candidates offline (F-D7 steps 1–2 and host name) and admits those that
// pass, at most NeuProTag per day and MaxZugelassen in total. Long unused domains fade (F-D5),
// old candidates expire. If lists are missing, nothing is admitted.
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
	// Most relevant first, then most frequent, then alphabetical (deterministic).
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
	// Only check as many as could be admitted (plus a reserve for hits).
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
			continue // stays a candidate for the next day
		}
		k := s.Kandidaten[h]
		s.Zugelassen[h] = &Domain{Bereich: k.Bereich, Seit: now, Einstieg: k.Einstieg}
		delete(s.Kandidaten, h)
		e.Zugelassen = append(e.Zugelassen, h)
		s.changed = true
	}
	return e, nil
}

// Pruefen is the offline check chain for new domains (F-D7 steps 1–2 and host name): host →
// block reason for each hit. Missing lists are an error (then nothing is admitted).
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
