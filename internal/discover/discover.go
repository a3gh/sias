// Package discover manages the discovery of new domains per persona (spec 5.8, F-D1–F-D7):
// candidates from visited pages, offline check, admitted and permanently blocked domains.
//
// Flow: a session only collects hosts of links to foreign domains (Note). Between sessions
// Check tests them against the malware lists, the UT1 categories and block words in the host
// name; those that pass go into Admitted and only into the filter from the next session on.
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
	"sias/internal/compat"
	"sort"
	"strings"
	"time"

	"sias/internal/persona"
	"sias/internal/safety"
	"sias/internal/state"
)

// Limits.
const (
	MaxCandidates   = 2000 // oldest drop out
	MaxAdmitted     = 150  // per persona
	NewPerDay       = 5    // at most this many new domains per persona and day
	MinHits         = 2    // seen this often before being checked …
	MinRelevance    = 1.0  // … or at least this relevant for the persona's topics
	Fade            = 60 * 24 * time.Hour
	CandidateExpiry = 30 * 24 * time.Hour
	MaxAdult        = 0.1 // personas above this do not discover (allow list F-X1a missing)
	MaxArabic       = 0.3 // likewise from this Arabic share on (check step 3 missing)
	noTopicFilter   = "ohne Themenfilter (F-X1d)"
)

type Candidate struct {
	Entry     string    `json:"entry,omitempty" alias:"einstieg"` // host as in the link, e.g. with "www."
	Area      string    `json:"area" alias:"bereich"`
	Hits      int       `json:"hits" alias:"treffer"`
	Relevance float64   `json:"relevance" alias:"relevanz"` // highest observed relevance (F-D3)
	FirstSeen time.Time `json:"first_seen" alias:"erstmals"`
	LastSeen  time.Time `json:"last_seen" alias:"zuletzt"`
}

type Domain struct {
	Entry    string    `json:"entry,omitempty" alias:"einstieg"` // host for entries (as seen in the link)
	Area     string    `json:"area" alias:"bereich"`
	Since    time.Time `json:"since" alias:"seit"`
	Visits   int       `json:"visits" alias:"besuche"`
	LastSeen time.Time `json:"last_seen,omitempty" alias:"zuletzt"`
}

type BlockEntry struct {
	Reason string    `json:"reason" alias:"grund"`
	Since  time.Time `json:"since" alias:"seit"`
}

// Store is a persona's discovery memory.
type Store struct {
	Persona    string                `json:"persona"`
	Candidates map[string]*Candidate `json:"candidates" alias:"kandidaten"`
	Admitted   map[string]*Domain    `json:"admitted" alias:"zugelassen"`
	Blocked    map[string]BlockEntry `json:"blocked" alias:"gesperrt"`
	// Terms: learned search terms per area (F-D2), see queries.go.
	Terms map[string]map[string]*Term `json:"terms,omitempty" alias:"begriffe"`

	path    string
	changed bool
}

// Eligible reports whether a persona may discover new domains, otherwise the reason.
func Eligible(p *persona.Persona) (bool, string) {
	if p.Persona.Adult > MaxAdult {
		return false, fmt.Sprintf("Erwachsenen-Anteil %.0f %%", 100*p.Persona.Adult)
	}
	if !p.TopicFilterActive() {
		return false, noTopicFilter
	}
	// Check step 3 (lists of terrorist organisations) is missing; UT1 has a French focus and
	// hardly knows Arabic-language sites. Until then Arabic-speaking personas do not discover.
	if p.Persona.Languages["ar"] >= MaxArabic {
		return false, fmt.Sprintf("arabischsprachig (%.0f %%), Prüfschritt 3 fehlt", 100*p.Persona.Languages["ar"])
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
		if err := compat.UnmarshalJSON(b, s); err != nil {
			return nil, fmt.Errorf("%s: %w", path, err)
		}
		s.path = path
	}
	if s.Candidates == nil {
		s.Candidates = map[string]*Candidate{}
	}
	if s.Admitted == nil {
		s.Admitted = map[string]*Domain{}
	}
	if s.Blocked == nil {
		s.Blocked = map[string]BlockEntry{}
	}
	if s.Terms == nil {
		s.Terms = map[string]map[string]*Term{}
	}
	// Re-determine the language and drop terms the input check now rejects (e.g. bangs like "!g",
	// 07.12.2026): the detection may have improved.
	for _, m := range s.Terms {
		for q, b := range m {
			if CleanQuery(q) != q {
				delete(m, q)
				s.changed = true
				continue
			}
			b.Lang = Language(q)
		}
	}
	return s, nil
}

// Save writes the memory atomically if something changed. Blocks that are on disk by now
// (e.g. from a parallel 'sias discovery check') are never lost: blocked stays blocked.
func (s *Store) Save() error {
	if !s.changed {
		return nil
	}
	if disk, err := LoadFile(s.path, s.Persona); err == nil {
		for h, sp := range disk.Blocked {
			if _, ok := s.Blocked[h]; !ok {
				s.Blocked[h] = sp
				delete(s.Admitted, h)
				delete(s.Candidates, h)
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
func (s *Store) Note(host, entryAs, area string, relevance float64, now time.Time) {
	if host == "" {
		return
	}
	if _, ok := s.Blocked[host]; ok {
		return
	}
	if _, ok := s.Admitted[host]; ok {
		return
	}
	k := s.Candidates[host]
	if k == nil {
		if len(s.Candidates) >= MaxCandidates {
			s.evictOldest()
		}
		k = &Candidate{Area: area, FirstSeen: now}
		s.Candidates[host] = k
	}
	k.Hits++
	k.LastSeen = now
	if entryAs == host || strings.HasSuffix(entryAs, "."+host) {
		k.Entry = entryAs
	}
	if relevance > k.Relevance {
		k.Relevance, k.Area = relevance, area
	}
	s.changed = true
}

func (s *Store) evictOldest() {
	var oldest string
	for h, k := range s.Candidates {
		if oldest == "" || k.LastSeen.Before(s.Candidates[oldest].LastSeen) || k.LastSeen.Equal(s.Candidates[oldest].LastSeen) && h < oldest {
			oldest = h
		}
	}
	delete(s.Candidates, oldest)
}

// Visit counts one visit of an admitted domain.
func (s *Store) Visit(host string, now time.Time) {
	if d := s.Admitted[host]; d != nil {
		d.Visits++
		d.LastSeen = now
		s.changed = true
	}
}

// Block blocks a domain permanently and saves at once: not even a hard abort of the session
// may lose the block.
func (s *Store) Block(host, reason string, now time.Time) error {
	s.block(host, reason, now)
	return s.Save()
}

func (s *Store) block(host, reason string, now time.Time) {
	delete(s.Candidates, host)
	delete(s.Admitted, host)
	s.Blocked[host] = BlockEntry{Reason: reason, Since: now}
	s.changed = true
}

// Hosts: all admitted domains, sorted (for the session's filter).
func (s *Store) Hosts() []string {
	out := make([]string, 0, len(s.Admitted))
	for h := range s.Admitted {
		out = append(out, h)
	}
	sort.Strings(out)
	return out
}

// Pick chooses an admitted domain for an entry: from bereich, or from all if bereich is
// empty. Less visited ones are slightly preferred. Returns the entry host (as seen in the
// link, otherwise the domain); "" if none fits.
func (s *Store) Pick(rng *rand.Rand, area string) string {
	var hs []string
	var ws []float64
	var total float64
	for _, h := range s.Hosts() {
		d := s.Admitted[h]
		if area != "" && d.Area != area {
			continue
		}
		w := 1 / (1 + 0.2*float64(d.Visits))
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
	if e := s.Admitted[h].Entry; e != "" {
		return e
	}
	return h
}

// Result of a check.
type Outcome struct {
	Checked  int
	Admitted []string
	Blocked  map[string]string // host → reason
	Faded    int
}

// Check tests ripe candidates offline (F-D7 steps 1–2 and host name) and admits those that
// pass, at most NewPerDay per day and MaxAdmitted in total. Long unused domains fade (F-D5),
// old candidates expire. If lists are missing, nothing is admitted.
func (s *Store) Check(blocklistDir string, now time.Time) (Outcome, error) {
	e := Outcome{Blocked: map[string]string{}}
	for h, d := range s.Admitted {
		last := d.LastSeen
		if last.IsZero() {
			last = d.Since
		}
		if now.Sub(last) > Fade {
			delete(s.Admitted, h)
			e.Faded++
			s.changed = true
		}
	}
	for h, k := range s.Candidates {
		if now.Sub(k.LastSeen) > CandidateExpiry {
			delete(s.Candidates, h)
			s.changed = true
		}
	}
	s.fadeQueries(now)
	var ripe []string
	for h, k := range s.Candidates {
		if k.Hits >= MinHits || k.Relevance >= MinRelevance {
			ripe = append(ripe, h)
		}
	}
	// Most relevant first, then most frequent, then alphabetical (deterministic).
	sort.Slice(ripe, func(i, j int) bool {
		a, b := s.Candidates[ripe[i]], s.Candidates[ripe[j]]
		if a.Relevance != b.Relevance {
			return a.Relevance > b.Relevance
		}
		if a.Hits != b.Hits {
			return a.Hits > b.Hits
		}
		return ripe[i] < ripe[j]
	})
	quota := NewPerDay - s.admittedSince(now.Add(-24*time.Hour))
	if room := MaxAdmitted - len(s.Admitted); room < quota {
		quota = room
	}
	if quota <= 0 || len(ripe) == 0 {
		return e, nil
	}
	// Only check as many as could be admitted (plus a reserve for hits).
	if n := 4 * quota; len(ripe) > n {
		ripe = ripe[:n]
	}
	reasons, err := CheckChain(blocklistDir, ripe)
	if err != nil {
		return e, err
	}
	for _, h := range ripe {
		e.Checked++
		if reason := reasons[h]; reason != "" {
			s.block(h, reason, now)
			e.Blocked[h] = reason
			continue
		}
		if len(e.Admitted) >= quota {
			continue // stays a candidate for the next day
		}
		k := s.Candidates[h]
		s.Admitted[h] = &Domain{Area: k.Area, Since: now, Entry: k.Entry}
		delete(s.Candidates, h)
		e.Admitted = append(e.Admitted, h)
		s.changed = true
	}
	return e, nil
}

// CheckChain is the offline check chain for new domains (F-D7 steps 1–2 and host name): host →
// block reason for each hit. Missing lists are an error (then nothing is admitted).
func CheckChain(blocklistDir string, hosts []string) (map[string]string, error) {
	malware, err := safety.BlockedBy(blocklistDir, hosts)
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
		case malware[h] != "":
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
	for _, d := range s.Admitted {
		if d.Since.After(t) {
			n++
		}
	}
	return n
}
