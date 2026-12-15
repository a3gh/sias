package generator

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"sias/internal/discover"
	"sias/internal/persona"
)

// Search harvest (phase G3, decision 1): the keywords are searched in the test instance; the results
// pages bring domains and related searches of this installation's own.

// Query: one search of the harvest.
type Query struct{ Keyword, Query string }

// Harvested: what the results page of one search showed (hosts in order of appearance).
type Harvested struct {
	Keyword string
	Hosts   []string
	Texts   []string // per host: link text and path (lower case); empty = unknown, host is not taken
	Related []string
}

// platforms: big platforms whose domain says nothing about a topic, besides the catalogue's neutral
// list – results there are not taken as start pages.
var platforms = []string{"pinterest.com", "pinterest.de", "imdb.com", "twitch.tv", "github.com", "amazon.de",
	"amazon.com", "ebay.de", "ebay.com", "linkedin.com", "tripadvisor.com", "tripadvisor.de", "wikidata.org",
	"spotify.com", "apple.com", "threads.net", "bsky.app", "vk.com", "telegram.org", "t.me",
	// dictionaries: every keyword is in them, they say nothing about an interest
	"leo.org", "duden.de", "dwds.de", "cambridge.org", "linguee.de", "linguee.com", "pons.com", "dict.cc",
	"wiktionary.org", "openthesaurus.de", "collinsdictionary.com", "merriam-webster.com", "langenscheidt.com"}

// relevant: does the result (link text and path) name the keyword? Compared by word stems of at
// least 4 letters (the first 5), so "grillen" also finds "grilling" and "grill-rezepte".
func relevant(kw, text string) bool {
	text = strings.ToLower(text)
	for _, w := range fields(kw) {
		r := []rune(w)
		if len(r) < 3 {
			continue
		}
		if len(r) > 5 {
			r = r[:5]
		}
		if strings.Contains(text, string(r)) {
			return true
		}
	}
	return false
}

// HarvestReport: what the harvest added.
type HarvestReport struct {
	Added    map[string][]string `json:"added"`     // area → new pages
	NewAreas []string            `json:"new_areas"` // areas created for keywords without a category
	Skipped  []string            `json:"skipped"`   // keywords without enough usable results
	Blocked  int                 `json:"blocked"`   // result hosts rejected by the check chain
}

const (
	addPerMatched = 4 // new pages per keyword that already has a catalogue area
	pagesPerNew   = 8 // pages of an area created from the harvest
	minPagesNew   = 3 // fewer usable results: no area for that keyword
	relatedPerKw  = 3 // related searches taken per keyword
)

// Queries: the searches for keywords kws. Keywords without a catalogue area get a second search,
// they need all their pages from the harvest.
func Queries(p *persona.Persona, kws []string) []Query {
	lang := primary(p.Persona.Languages)
	extra := map[string]string{"de": "forum", "en": "forum", "ar": "منتدى"}[lang]
	var out []Query
	for _, kw := range kws {
		kw = strings.TrimSpace(kw)
		if kw == "" {
			continue
		}
		out = append(out, Query{kw, strings.ToLower(kw)})
		if areaOf(p, kw) < 0 && extra != "" {
			out = append(out, Query{kw, strings.ToLower(kw) + " " + extra})
		}
	}
	return out
}

// areaOf: index of the area a keyword belongs to (Generate adds it to the area's topics), -1 = none.
func areaOf(p *persona.Persona, kw string) int {
	lk := strings.ToLower(strings.TrimSpace(kw))
	for i, a := range p.Areas {
		if a.Kind == "abschweifung" {
			continue
		}
		for _, t := range a.Topics {
			if t == lk {
				return i
			}
		}
	}
	return -1
}

// Merge adds the harvest to p. blocked: host → reason from the check chain (discover.CheckChain);
// neutral: platforms whose domain says nothing about a topic (catalogue), not taken as pages.
func Merge(p *persona.Persona, kws []string, res []Harvested, blocked map[string]string, neutral []string) (HarvestReport, error) {
	rep := HarvestReport{Added: map[string][]string{}, NewAreas: []string{}, Skipped: []string{}}
	have := map[string]bool{}
	for _, a := range p.Areas {
		for _, x := range a.Pages {
			h, _, _ := strings.Cut(x, "/")
			have[strings.TrimPrefix(h, "www.")] = true
		}
	}
	isNeutral := func(h string) bool {
		for _, n := range append(append([]string{}, neutral...), platforms...) {
			if h == n || strings.HasSuffix(h, "."+n) {
				return true
			}
		}
		return false
	}
	countedBlock := map[string]bool{}
	lang := primary(p.Persona.Languages)
	for _, kw := range kws {
		kw = strings.TrimSpace(kw)
		var hosts, related []string
		for _, r := range res {
			if r.Keyword != kw {
				continue
			}
			for j, h := range r.Hosts {
				h = strings.TrimPrefix(strings.ToLower(h), "www.")
				if j >= len(r.Texts) || !relevant(kw, r.Texts[j]) {
					continue
				}
				if _, bad := blocked[h]; bad {
					if !countedBlock[h] {
						countedBlock[h] = true
						rep.Blocked++
					}
					continue
				}
				if !have[h] && !isNeutral(h) && validHost(h) {
					hosts = appendNew(hosts, h)
				}
			}
			for _, q := range r.Related {
				if c := discover.CleanQuery(q); c != "" && len(related) < relatedPerKw {
					related = appendNew(related, c)
				}
			}
		}
		i := areaOf(p, kw)
		if i < 0 {
			if len(hosts) < minPagesNew {
				rep.Skipped = append(rep.Skipped, kw)
				continue
			}
			name := ID(kw)
			for areaIndex(p, name) >= 0 {
				name += "-2"
			}
			a := persona.Area{Name: name, Kind: "fokus", Topics: fields(kw),
				Searches: map[string][]string{lang: append([]string{strings.ToLower(kw)}, related...)}}
			a.Pages = hosts[:min(len(hosts), pagesPerNew)]
			p.Areas = append(p.Areas, a)
			rep.NewAreas = append(rep.NewAreas, name)
			rep.Added[name] = a.Pages
		} else {
			add := hosts[:min(len(hosts), addPerMatched)]
			p.Areas[i].Pages = append(p.Areas[i].Pages, add...)
			for _, q := range related {
				if p.Areas[i].Searches == nil {
					p.Areas[i].Searches = map[string][]string{}
				}
				p.Areas[i].Searches[lang] = appendNew(p.Areas[i].Searches[lang], q)
			}
			if len(add) > 0 {
				rep.Added[p.Areas[i].Name] = add
			}
		}
		for _, h := range hosts {
			have[h] = true
		}
	}
	reweigh(p)
	if errs := p.Validate(); len(errs) > 0 {
		return rep, fmt.Errorf("Entwurf nach der Suchernte ungültig: %v", errs[0])
	}
	return rep, nil
}

func areaIndex(p *persona.Persona, name string) int {
	for i, a := range p.Areas {
		if a.Name == name {
			return i
		}
	}
	return -1
}

// reweigh: new areas (weight 0) get the mean of the topic areas; the topic areas together keep their
// previous share, so everyday areas and digression stay as they were.
func reweigh(p *persona.Persona) {
	topic := func(a persona.Area) bool { return a.Kind != "alltag" && a.Kind != "abschweifung" }
	sum, n := 0.0, 0
	for _, a := range p.Areas {
		if topic(a) && a.Weight > 0 {
			sum += a.Weight
			n++
		}
	}
	if n == 0 {
		sum = topicShare // only new areas: they get the usual topic share …
		rest := 0.0
		for _, a := range p.Areas {
			rest += a.Weight
		}
		if rest > 0 { // … and the others give way proportionally
			for i := range p.Areas {
				p.Areas[i].Weight *= (1 - sum) / rest
			}
		}
	}
	mean := sum / float64(max(n, 1))
	var idx []int
	var raw []float64
	for i, a := range p.Areas {
		if !topic(a) {
			continue
		}
		w := a.Weight
		if w == 0 {
			w = mean
		}
		idx = append(idx, i)
		raw = append(raw, w)
	}
	if len(raw) == 0 {
		return
	}
	w := normalizeTo(raw, sum)
	for j, i := range idx {
		p.Areas[i].Weight = w[j]
	}
	// Rounding: the sum of all weights exactly 1 again.
	all := make([]float64, len(p.Areas))
	for i, a := range p.Areas {
		all[i] = a.Weight
	}
	all = normalize(all)
	for i := range p.Areas {
		p.Areas[i].Weight = all[i]
	}
}

// validHost: a host the persona format accepts as a page.
func validHost(h string) bool {
	if !strings.Contains(h, ".") || len(h) > 100 {
		return false
	}
	for _, r := range h {
		if !(r >= 'a' && r <= 'z' || r >= '0' && r <= '9' || r == '-' || r == '.') {
			return false
		}
	}
	return !strings.HasPrefix(h, "-") && !strings.HasSuffix(h, ".")
}

// SaveInput / LoadInput keep the answers next to the draft (<id>.input.json), so that the harvest
// can run again later.
func (d Drafts) SaveInput(id string, in Input) error {
	if id != ID(id) {
		return fmt.Errorf("ungültige ID %q", id)
	}
	b, err := json.MarshalIndent(in, "", "  ")
	if err != nil {
		return err
	}
	return os.WriteFile(filepath.Join(d.Dir, id+".input.json"), b, 0o600)
}

func (d Drafts) LoadInput(id string) (Input, error) {
	var in Input
	b, err := os.ReadFile(filepath.Join(d.Dir, id+".input.json"))
	if errors.Is(err, os.ErrNotExist) {
		return in, fmt.Errorf("Eingaben zu %q fehlen (Entwurf älter als die Suchernte)", id)
	}
	if err != nil {
		return in, err
	}
	return in, json.Unmarshal(b, &in)
}
