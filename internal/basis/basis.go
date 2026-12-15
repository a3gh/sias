// Package basis builds the base persona (spec F-P5): it browses roughly the same topics as
// you, so that "everything outside your topics is noise" is not a separating rule.
//
// Your history only yields shares per catalogue category and per search engine (F-K2).
// Addresses, domains and titles never leave Classify/Read; the persona's pages come
// exclusively from the embedded catalogue.
package basis

import (
	"bytes"
	_ "embed"
	"errors"
	"fmt"
	"math"
	"net"
	"net/url"
	"os"
	"sias/internal/compat"
	"sort"
	"strings"
	"time"
	"unicode"

	"github.com/BurntSushi/toml"

	"sias/internal/calibrate"
	"sias/internal/persona"
)

//go:embed katalog.toml
var catalogTOML []byte

// ID and profile name of the generated persona.
const (
	ID      = "basis"
	Profile = "Alltag"
)

// Category is an entry of the topic catalogue.
type Category struct {
	Name          string              `toml:"name"`
	Kind          string              `toml:"kind" alias:"art"`
	Pages         []string            `toml:"pages" alias:"seiten"`
	DetectDomains []string            `toml:"detect_domains" alias:"erkennung_domains"`
	DetectWords   []string            `toml:"detect_words" alias:"erkennung_woerter"`
	Searches      map[string][]string `toml:"searches" alias:"suchen"`
	Topics        []string            `toml:"topics" alias:"themen"`
}

// Catalog holds all categories and the neutral platforms.
type Catalog struct {
	Neutral    []string   `toml:"neutral"`
	Categories []Category `toml:"category" alias:"kategorie"`

	hosts map[string]int // domain → index of the category
}

// LoadCatalog reads the embedded catalogue.
func LoadCatalog() (*Catalog, error) {
	var k Catalog
	md, err := compat.DecodeTOML(string(catalogTOML), &k)
	if err != nil {
		return nil, fmt.Errorf("katalog.toml: %w", err)
	}
	if both := md.Undecoded(); len(both) > 0 {
		return nil, fmt.Errorf("katalog.toml: unbekannte Felder: %v", both)
	}
	k.hosts = map[string]int{}
	for i, c := range k.Categories {
		for _, s := range c.Pages {
			k.hosts[bareHost(s)] = i
		}
		for _, d := range c.DetectDomains {
			k.hosts[bareHost(d)] = i
		}
	}
	return &k, nil
}

// bareHost: "www.bbc.com/news" → "bbc.com".
func bareHost(s string) string {
	h, _, _ := strings.Cut(s, "/")
	return strings.TrimPrefix(strings.ToLower(h), "www.")
}

// Classification of a visit.
const (
	ignored = -2 // no web page (local, internal), does not count
	other   = -1 // web page, but not assignable to a category
)

// Classify assigns a visit to a category (index) or returns other/ignore. First by host, for
// neutral platforms and unknown hosts by title.
func (k *Catalog) Classify(host, title string) int {
	host = strings.TrimPrefix(strings.ToLower(host), "www.")
	if host == "" || host == "localhost" || net.ParseIP(strings.Trim(host, "[]")) != nil || !strings.Contains(host, ".") {
		return ignored
	}
	if !k.isNeutral(host) {
		for h := host; ; {
			if i, ok := k.hosts[h]; ok {
				return i
			}
			_, rest, found := strings.Cut(h, ".")
			if !found || !strings.Contains(rest, ".") {
				break
			}
			h = rest
		}
	}
	return k.byTitle(title)
}

func (k *Catalog) isNeutral(host string) bool {
	for _, n := range k.Neutral {
		if host == n || strings.HasSuffix(host, "."+n) {
			return true
		}
	}
	return false
}

// byTitle: category with the most hits in the title; on a tie the first in the catalogue.
func (k *Catalog) byTitle(title string) int {
	words := normWords(title)
	if len(words) == 0 {
		return other
	}
	joined := " " + strings.Join(words, " ") + " "
	best, bestN := other, 0
	for i, c := range k.Categories {
		n := 0
		for _, w := range c.DetectWords {
			if matchWord(words, joined, w) {
				n++
			}
		}
		if n > bestN {
			best, bestN = i, n
		}
	}
	return best
}

func matchWord(words []string, joined, w string) bool {
	if strings.Contains(w, " ") {
		return strings.Contains(joined, " "+w+" ")
	}
	if p, ok := strings.CutSuffix(w, "*"); ok {
		for _, x := range words {
			if strings.HasPrefix(x, p) {
				return true
			}
		}
		return false
	}
	for _, x := range words {
		if x == w {
			return true
		}
	}
	return false
}

// normWords: lower case; separator is everything except letters, digits, "+", "#" and "-".
func normWords(s string) []string {
	return strings.FieldsFunc(strings.ToLower(s), func(r rune) bool {
		return !unicode.IsLetter(r) && !unicode.IsDigit(r) && r != '+' && r != '#' && r != '-'
	})
}

// Interests are the only results from your history: shares, no addresses.
type Interests struct {
	Shares        map[string]float64 // category → share of the recognised units
	Units         int                // counted units (host, day, category), including other
	Detected      int                // of which assigned to a category
	SearchEngines map[string]int     // search engine of the personas → number of searches
}

// Coverage: share of the units assigned to a category.
func (in Interests) Coverage() float64 {
	if in.Units == 0 {
		return 0
	}
	return float64(in.Detected) / float64(in.Units)
}

// Counter counts visits. Each (host, day, category) counts once, so that a tab with many
// reloads or a long session on one page does not dominate the picture.
type Counter struct {
	k       *Catalog
	seen    map[string]bool
	cats    map[int]int
	total   int
	engines map[string]int

	// Missed counts unassigned hosts, only if set (sias basis -unknown, for display in your
	// own terminal; never stored).
	Missed map[string]int
}

func NewCounter(k *Catalog) *Counter {
	return &Counter{k: k, seen: map[string]bool{}, cats: map[int]int{}, engines: map[string]int{}}
}

// Add counts one visit. Nothing of rawURL or title is stored.
func (c *Counter) Add(t time.Time, rawURL, title string) {
	u, err := url.Parse(rawURL)
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") {
		return
	}
	host := strings.ToLower(u.Hostname())
	if e := engineOf(host, u); e != "" {
		c.engines[e]++
	}
	cat := c.k.Classify(host, title)
	if cat == ignored {
		return
	}
	key := fmt.Sprintf("%s|%s|%d", host, t.Format("2006-01-02"), cat)
	if c.seen[key] {
		return
	}
	c.seen[key] = true
	c.total++
	if cat >= 0 {
		c.cats[cat]++
	} else if c.Missed != nil && !c.k.isNeutral(strings.TrimPrefix(host, "www.")) {
		c.Missed[strings.TrimPrefix(host, "www.")]++
	}
}

// Result returns the shares.
func (c *Counter) Result() Interests {
	in := Interests{Shares: map[string]float64{}, Units: c.total, SearchEngines: map[string]int{}}
	for _, n := range c.cats {
		in.Detected += n
	}
	for i, n := range c.cats {
		in.Shares[c.k.Categories[i].Name] = float64(n) / float64(in.Detected)
	}
	for e, n := range c.engines {
		in.SearchEngines[e] = n
	}
	return in
}

// engineOf detects searches on the search engines the personas use.
func engineOf(host string, u *url.URL) string {
	q := u.Query().Get("q")
	if q == "" {
		return ""
	}
	switch {
	case host == "search.brave.com" && u.Path == "/search":
		return "search.brave.com"
	case (host == "www.google.com" || host == "www.google.de" || host == "google.com" || host == "google.de") && u.Path == "/search":
		return "www.google.com"
	case host == "duckduckgo.com" || host == "html.duckduckgo.com":
		return "duckduckgo.com"
	}
	return ""
}

// Read evaluates a profile's history since since.
func Read(k *Catalog, profileDir string, since time.Time) (Interests, error) {
	c := NewCounter(k)
	if err := calibrate.ScanVisits(profileDir, since, c.Add); err != nil {
		return Interests{}, err
	}
	return c.Result(), nil
}

// Unknown returns the n most frequent hosts without a category (number of days), so you
// can see which of your topics the catalogue does not know. Display only, nothing is stored.
func Unknown(k *Catalog, profileDir string, since time.Time, n int) ([]string, []int, error) {
	c := NewCounter(k)
	c.Missed = map[string]int{}
	if err := calibrate.ScanVisits(profileDir, since, c.Add); err != nil {
		return nil, nil, err
	}
	hosts := make([]string, 0, len(c.Missed))
	for h := range c.Missed {
		hosts = append(hosts, h)
	}
	sort.Slice(hosts, func(i, j int) bool {
		a, b := c.Missed[hosts[i]], c.Missed[hosts[j]]
		return a > b || a == b && hosts[i] < hosts[j]
	})
	if len(hosts) > n {
		hosts = hosts[:n]
	}
	days := make([]int, len(hosts))
	for i, h := range hosts {
		days[i] = c.Missed[h]
	}
	return hosts, days, nil
}

// Selection of the categories.
const (
	minShare    = 0.04 // less than 4 % of the recognised units: do not include
	maxAreas    = 6
	minWeight   = 0.06
	maxWeight   = 0.35
	digression  = 0.08
	MinUnits    = 30 // below this the history is too thin to say anything
	minSearches = 10
	defaultLang = "de-DE,de,en-US,en"
)

var defaultEngines = map[string]float64{"search.brave.com": 0.6, "www.google.com": 0.35, "duckduckgo.com": 0.05}

// Build generates the base persona from your interests and your language setting
// (intl.accept_languages of your profile, e.g. "de-DE,de,en-US,en"; empty = default).
// The same categories yield the same page lists.
func Build(k *Catalog, in Interests, langs string) (*persona.Persona, error) {
	if in.Detected < MinUnits {
		return nil, fmt.Errorf("zu wenig erkannte Themen im Verlauf (%d von mindestens %d)", in.Detected, MinUnits)
	}
	type kv struct {
		i int
		a float64
	}
	var sel []kv
	for i, c := range k.Categories {
		if a := in.Shares[c.Name]; a >= minShare {
			sel = append(sel, kv{i, a})
		}
	}
	if len(sel) == 0 {
		return nil, errors.New("keine Kategorie erreicht den Mindestanteil")
	}
	sort.SliceStable(sel, func(a, b int) bool { return sel[a].a > sel[b].a })
	if len(sel) > maxAreas {
		sel = sel[:maxAreas]
	}
	raw := make([]float64, len(sel))
	for j, s := range sel {
		raw[j] = s.a
	}
	w := weights(raw, 1-digression)

	languages, accept := languages(langs)
	p := &persona.Persona{
		Persona: persona.Meta{
			ID:             ID,
			Profile:        Profile,
			Avatar:         "compass",
			Languages:      languages,
			AcceptLanguage: accept,
			SearchEngines:  engines(in.SearchEngines),
		},
		Discovery: persona.Discovery{CoreSites: 0.6, NewInTopic: 0.3, DriftAway: 0.1, MaxDepth: 15},
	}
	var nameList []string
	for j, s := range sel {
		c := k.Categories[s.i]
		nameList = append(nameList, c.Name)
		su := map[string][]string{}
		for l, qs := range c.Searches {
			if _, ok := languages[l]; ok {
				su[l] = append([]string(nil), qs...)
			}
		}
		p.Areas = append(p.Areas, persona.Area{
			Name: c.Name, Kind: c.Kind, Weight: w[j],
			Pages: append([]string(nil), c.Pages...), Searches: su,
			Topics: append([]string(nil), c.Topics...),
		})
	}
	p.Areas = append(p.Areas, persona.Area{
		Name: "abschweifung", Kind: "abschweifung", Weight: digression,
		Pages:    []string{"de.wikipedia.org/wiki/Spezial:Zufällige_Seite", "en.wikipedia.org/wiki/Special:Random", "www.reddit.com/r/todayilearned"},
		Searches: map[string][]string{"de": {"warum ist der himmel blau", "geschichte des internets"}, "en": {"how do airplanes fly", "history of the printing press"}},
		Topics:   []string{},
	})
	for l := range p.Areas[len(p.Areas)-1].Searches {
		if _, ok := languages[l]; !ok {
			delete(p.Areas[len(p.Areas)-1].Searches, l)
		}
	}
	p.Persona.Description = "Automatisch aus deinen Themen erzeugt (F-P5): " + strings.Join(nameList, ", ")
	if errs := p.Validate(); len(errs) > 0 {
		return nil, fmt.Errorf("erzeugte Persona ungültig: %v", errs)
	}
	return p, nil
}

// CatalogPersona merges all categories into one persona, so that 'sias blocklists check'
// checks the whole catalogue and not only the currently selected categories.
func CatalogPersona(k *Catalog) *persona.Persona {
	p := &persona.Persona{
		Persona: persona.Meta{ID: "basis-katalog", Profile: "-", Languages: map[string]float64{"de": 0.5, "en": 0.5},
			AcceptLanguage: "de-DE,de;q=0.9,en;q=0.8", SearchEngines: engines(nil)},
		Discovery: persona.Discovery{CoreSites: 0.6, NewInTopic: 0.3, DriftAway: 0.1, MaxDepth: 15},
	}
	w := make([]float64, len(k.Categories))
	for i := range w {
		w[i] = 1
	}
	w = weightsPlain(w, 1)
	for i, c := range k.Categories {
		p.Areas = append(p.Areas, persona.Area{Name: c.Name, Kind: c.Kind, Weight: w[i],
			Pages: c.Pages, Searches: c.Searches, Topics: c.Topics})
	}
	return p
}

// weights distributes total proportionally to raw, each weight in [minWeight, maxWeight]
// (the upper limit rises if few areas would otherwise make it unsatisfiable), rounded to two
// places, sum exactly total.
func weights(raw []float64, total float64) []float64 {
	w := proportional(raw, total)
	if len(w) > 1 {
		hi := math.Max(maxWeight, total/float64(len(w)))
		for range 5 {
			s := 0.0
			for i := range w {
				w[i] = math.Max(minWeight, math.Min(hi, w[i]))
				s += w[i]
			}
			for i := range w {
				w[i] *= total / s
			}
		}
	}
	return round2(w, total)
}

// weightsPlain distributes total proportionally to raw, without limits, rounded like weights.
func weightsPlain(raw []float64, total float64) []float64 {
	return round2(proportional(raw, total), total)
}

func proportional(raw []float64, total float64) []float64 {
	w := make([]float64, len(raw))
	var s float64
	for _, x := range raw {
		s += x
	}
	for i, x := range raw {
		w[i] = x / s * total
	}
	return w
}

// round2 rounds to two places and gives the rounding remainder to the largest weight.
func round2(w []float64, total float64) []float64 {
	cents := int(math.Round(total * 100))
	sum, big := 0, 0
	for i := range w {
		w[i] = math.Round(w[i]*100) / 100
		sum += int(math.Round(w[i] * 100))
		if w[i] > w[big] {
			big = i
		}
	}
	w[big] = float64(int(math.Round(w[big]*100))+cents-sum) / 100
	return w
}

// languages: language shares (de/en/ar only) and Accept-Language with weights from your
// profile's language setting, so that the base persona's header matches yours.
func languages(langs string) (map[string]float64, string) {
	if strings.TrimSpace(langs) == "" {
		langs = defaultLang
	}
	var tags, base []string
	seen := map[string]bool{}
	for _, t := range strings.Split(langs, ",") {
		t = strings.TrimSpace(t)
		if !validTag(t) {
			continue
		}
		tags = append(tags, t)
		b, _, _ := strings.Cut(t, "-")
		if (b == "de" || b == "en" || b == "ar") && !seen[b] {
			seen[b] = true
			base = append(base, b)
		}
	}
	if len(base) == 0 {
		return languages(defaultLang)
	}
	shares := map[int][]float64{1: {1}, 2: {0.7, 0.3}, 3: {0.6, 0.3, 0.1}}[len(base)]
	languages := map[string]float64{}
	for i, b := range base {
		languages[b] = shares[i]
	}
	var acc []string
	for i, t := range tags {
		if i == 0 {
			acc = append(acc, t)
			continue
		}
		q := math.Max(0.1, 1-0.1*float64(i))
		acc = append(acc, fmt.Sprintf("%s;q=%.1f", t, q))
	}
	return languages, strings.Join(acc, ",")
}

func validTag(t string) bool {
	b, r, hasR := strings.Cut(t, "-")
	if len(b) != 2 || strings.ToLower(b) != b || !isASCIIAlpha(b) {
		return false
	}
	return !hasR || (len(r) == 2 && strings.ToUpper(r) == r && isASCIIAlpha(r))
}

func isASCIIAlpha(s string) bool {
	for _, r := range s {
		if (r < 'a' || r > 'z') && (r < 'A' || r > 'Z') {
			return false
		}
	}
	return true
}

// engines: shares of your search engines; too few searches → default mix.
func engines(n map[string]int) map[string]float64 {
	total := 0
	for _, x := range n {
		total += x
	}
	if total < minSearches {
		out := map[string]float64{}
		for k, v := range defaultEngines {
			out[k] = v
		}
		return out
	}
	var keys []string
	var raw []float64
	for _, k := range []string{"search.brave.com", "www.google.com", "duckduckgo.com"} {
		if a := float64(n[k]) / float64(total); a >= 0.02 {
			keys = append(keys, k)
			raw = append(raw, a)
		}
	}
	out := map[string]float64{}
	raw = weightsPlain(raw, 1)
	for i, k := range keys {
		out[k] = raw[i]
	}
	return out
}

// Write saves the persona as TOML (readable only by you).
func Write(p *persona.Persona, path string, in Interests) error {
	var b bytes.Buffer
	fmt.Fprintf(&b, "# Basis-Persona (F-P5), erzeugt von 'sias basis' am %s.\n", time.Now().Format("2006-01-02"))
	fmt.Fprintf(&b, "# Aus deinem Verlauf stammen nur die Anteile der Kategorien (Abdeckung %.0f %%);\n", 100*in.Coverage())
	fmt.Fprintln(&b, "# alle Seiten kommen aus dem Katalog in sias. Wird bei der Neukalibrierung neu erzeugt.")
	fmt.Fprintln(&b)
	if err := toml.NewEncoder(&b).Encode(p); err != nil {
		return err
	}
	tmp := path + ".tmp"
	if err := os.WriteFile(tmp, b.Bytes(), 0o600); err != nil {
		return err
	}
	return os.Rename(tmp, path)
}

// Languages: language shares and Accept-Language for a language setting like "de-DE,de,en"
// (exported for the persona generator).
func Languages(langs string) (map[string]float64, string) { return languages(langs) }

// DefaultEngines: the default search engine mix.
func DefaultEngines() map[string]float64 { return engines(nil) }

// Normalize distributes total proportionally to raw, rounded to two places, sum exactly total.
func Normalize(raw []float64, total float64) []float64 { return weightsPlain(raw, total) }
