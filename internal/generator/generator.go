// Package generator builds persona drafts from a few answers (F-P6, phase G1: offline, from the
// built-in catalogue). See PERSONA-GENERATOR.md.
//
// A draft is an ordinary persona file. It never becomes active by itself: it is stored as a draft,
// can be looked at and trimmed, and only "accept" moves it to the personas.
package generator

import (
	"crypto/sha256"
	_ "embed"
	"encoding/binary"
	"errors"
	"fmt"
	"math/rand/v2"
	"sort"
	"strings"
	"unicode"

	"github.com/BurntSushi/toml"

	"sias/internal/basis"
	"sias/internal/persona"
)

//go:embed keywords.toml
var keywordsTOML string

//go:embed sensitive.toml
var sensitiveTOML string

//go:embed regions.toml
var regionsTOML string

// region: extra pages per category and place searches per language (regions.toml).
type region struct {
	Places map[string][]string `toml:"places"`
	Pages  map[string][]string `toml:"pages"`
}

var regions = func() map[string]region {
	var f struct {
		Region map[string]region `toml:"region"`
	}
	if _, err := toml.Decode(regionsTOML, &f); err != nil {
		panic("regions.toml: " + err.Error())
	}
	return f.Region
}()

// Regions lists the countries with own data.
func Regions() []string {
	var out []string
	for k := range regions {
		if k != "default" {
			out = append(out, k)
		}
	}
	sort.Strings(out)
	return out
}

// placesPerPersona: how many place searches a draft gets.
const placesPerPersona = 5

// synonyms: category → extra words from keywords.toml (generator only).
var synonyms = func() map[string][]string {
	var f struct {
		Synonyms map[string][]string `toml:"synonyms"`
	}
	if _, err := toml.Decode(keywordsTOML, &f); err != nil {
		panic("keywords.toml: " + err.Error())
	}
	return f.Synonyms
}()

// Shares of the weight (PERSONA-GENERATOR.md 4): your topics, everyday areas, digression.
const (
	topicShare      = 0.6
	everydayShare   = 0.3
	digressionShare = 0.1
	jitter          = 0.15 // ± relative scatter of each weight, fixed per installation
)

// Input: the answers.
type Input struct {
	Keywords  []string           // interests, 1–20
	Languages map[string]float64 // de/en/ar with share; empty = de
	Region    string             // country code, e.g. DE
	Profile   string             // profile name in Brave
	Breadth   int                // number of areas incl. everyday and digression (0 = 5)
}

// Match: a catalogue category and the keywords that point to it.
type Match struct {
	Category string   `json:"category"`
	Keywords []string `json:"keywords"`
}

// Result: the draft and how it came about.
type Result struct {
	Persona   *persona.Persona
	Matches   []Match  // categories used for your topics, best first
	Unmatched []string // keywords without a category (the search harvest, phase G3, will use them)
	Everyday  []string // everyday categories, chosen by your shares if known
	Region    string   // country used ("" = no own data, general place searches)
}

// Seed derives the fixed seed of an installation (decision 4): same installation and same input
// give the same draft, another installation a different one.
func Seed(installationKey string, in Input) [2]uint64 {
	h := sha256.New()
	h.Write([]byte(installationKey))
	kw := append([]string(nil), in.Keywords...)
	for i := range kw {
		kw[i] = strings.ToLower(strings.TrimSpace(kw[i]))
	}
	sort.Strings(kw)
	fmt.Fprintf(h, "\x00%s\x00%s\x00%s\x00%d", strings.Join(kw, "\x01"), strings.ToUpper(in.Region), in.Profile, in.Breadth)
	langs := make([]string, 0, len(in.Languages))
	for l, a := range in.Languages {
		langs = append(langs, fmt.Sprintf("%s=%.3f", l, a))
	}
	sort.Strings(langs)
	h.Write([]byte(strings.Join(langs, ",")))
	s := h.Sum(nil)
	return [2]uint64{binary.LittleEndian.Uint64(s), binary.LittleEndian.Uint64(s[8:])}
}

// Generate builds a draft. shares: your category shares from the calibration (decision 5; only
// shares, no addresses) – nil picks everyday areas without them.
func Generate(k *basis.Catalog, in Input, seed [2]uint64, shares map[string]float64) (*Result, error) {
	if len(in.Keywords) == 0 || len(in.Keywords) > 20 {
		return nil, errors.New("1 bis 20 Stichworte angeben")
	}
	id := ID(in.Profile)
	if id == "" {
		return nil, errors.New("Profilname fehlt oder enthält keine Buchstaben")
	}
	langs, accept, err := languages(in.Languages, in.Region)
	if err != nil {
		return nil, err
	}
	breadth := in.Breadth
	if breadth == 0 {
		breadth = 5
	}
	if breadth < 3 || breadth > 8 {
		return nil, errors.New("Umfang 3 bis 8 Bereiche")
	}
	rng := rand.New(rand.NewPCG(seed[0], seed[1]))

	// 1. Keywords → categories.
	r := &Result{}
	score := map[int][]string{}
	for _, kw := range in.Keywords {
		kw = strings.TrimSpace(kw)
		if kw == "" {
			continue
		}
		hit := false
		for i, c := range k.Categories {
			if matches(c, kw) {
				score[i] = append(score[i], kw)
				hit = true
			}
		}
		if !hit {
			r.Unmatched = append(r.Unmatched, kw)
		}
	}
	if len(score) == 0 {
		return nil, fmt.Errorf("kein Stichwort passt zum Katalog (%s) – andere oder allgemeinere Stichworte versuchen", strings.Join(r.Unmatched, ", "))
	}
	var topics []int
	for i := range score {
		topics = append(topics, i)
	}
	sort.Slice(topics, func(a, b int) bool {
		if len(score[topics[a]]) != len(score[topics[b]]) {
			return len(score[topics[a]]) > len(score[topics[b]])
		}
		return topics[a] < topics[b]
	})
	maxTopics := max(1, breadth-2) // room for at least one everyday area and the digression
	if len(topics) > maxTopics {
		topics = topics[:maxTopics]
	}
	used := map[int]bool{}
	for _, i := range topics {
		used[i] = true
		r.Matches = append(r.Matches, Match{k.Categories[i].Name, score[i]})
	}

	// 2. Everyday areas: by your shares, otherwise in random order (fixed per installation).
	var everyday []int
	for i, c := range k.Categories {
		if c.Kind == "alltag" && !used[i] {
			everyday = append(everyday, i)
		}
	}
	rng.Shuffle(len(everyday), func(a, b int) { everyday[a], everyday[b] = everyday[b], everyday[a] })
	if len(shares) > 0 {
		sort.SliceStable(everyday, func(a, b int) bool {
			return shares[k.Categories[everyday[a]].Name] > shares[k.Categories[everyday[b]].Name]
		})
	}
	nEveryday := min(len(everyday), max(1, breadth-1-len(topics)))
	everyday = everyday[:nEveryday]

	// 3. Weights with scatter.
	raw := make([]float64, 0, len(topics)+len(everyday))
	sumT := 0
	for _, i := range topics {
		sumT += len(score[i])
	}
	for _, i := range topics {
		raw = append(raw, topicShare*float64(len(score[i]))/float64(sumT))
	}
	sumE := 0.0
	for _, i := range everyday {
		sumE += 1 + shares[k.Categories[i].Name]
	}
	for _, i := range everyday {
		raw = append(raw, everydayShare*(1+shares[k.Categories[i].Name])/sumE)
	}
	for j := range raw {
		raw[j] *= 1 + jitter*(2*rng.Float64()-1)
	}
	w := basis.Normalize(raw, 1-digressionShare)

	// 4. Persona.
	p := &persona.Persona{
		Persona: persona.Meta{
			ID: id, Profile: in.Profile, Avatar: "compass", Languages: langs, AcceptLanguage: accept,
			SearchEngines: basis.DefaultEngines(), // cookies: default "reject"
		},
		Discovery: persona.Discovery{CoreSites: 0.6, NewInTopic: 0.3, DriftAway: 0.1, MaxDepth: 15},
	}
	first := primary(langs)
	reg, ok := regions[strings.ToUpper(strings.TrimSpace(in.Region))]
	if ok {
		r.Region = strings.ToUpper(strings.TrimSpace(in.Region))
	} else {
		reg = regions["default"]
	}
	for j, i := range append(append([]int(nil), topics...), everyday...) {
		c := k.Categories[i]
		a := persona.Area{Name: c.Name, Kind: c.Kind, Weight: w[j], Searches: map[string][]string{},
			Topics: append([]string(nil), c.Topics...)}
		if a.Kind == "alltag" && used[i] {
			a.Kind = "fokus" // one of your topics, even if the catalogue files it as everyday
		}
		a.Pages = append([]string(nil), c.Pages...)
		for _, x := range reg.Pages[c.Name] {
			a.Pages = appendNew(a.Pages, x)
		}
		rng.Shuffle(len(a.Pages), func(x, y int) { a.Pages[x], a.Pages[y] = a.Pages[y], a.Pages[x] })
		for l, qs := range c.Searches {
			if _, ok := langs[l]; ok {
				a.Searches[l] = append([]string(nil), qs...)
			}
		}
		for _, kw := range score[i] {
			lk := strings.ToLower(kw)
			a.Searches[first] = appendNew(a.Searches[first], lk)
			a.Topics = appendNew(a.Topics, lk)
		}
		p.Areas = append(p.Areas, a)
		if !used[i] {
			r.Everyday = append(r.Everyday, c.Name)
		}
	}
	dig := persona.Area{Name: "abschweifung", Kind: "abschweifung", Weight: digressionShare, Topics: []string{},
		Pages:    []string{"de.wikipedia.org/wiki/Spezial:Zufällige_Seite", "en.wikipedia.org/wiki/Special:Random", "www.reddit.com/r/todayilearned"},
		Searches: map[string][]string{}}
	for l, qs := range map[string][]string{"de": {"warum ist der himmel blau", "geschichte des internets"}, "en": {"how do airplanes fly", "history of the printing press"}} {
		if _, ok := langs[l]; ok {
			dig.Searches[l] = qs
		}
	}
	p.Areas = append(p.Areas, dig)
	pl := first
	if _, ok := reg.Places[pl]; !ok {
		pl = "en"
	}
	places := append([]string(nil), reg.Places[pl]...)
	rng.Shuffle(len(places), func(x, y int) { places[x], places[y] = places[y], places[x] })
	p.Persona.Places = places[:min(len(places), placesPerPersona)]
	names := make([]string, 0, len(r.Matches))
	for _, m := range r.Matches {
		names = append(names, m.Category)
	}
	p.Persona.Description = "Entwurf des Generators (F-P6) aus Stichworten: " + strings.Join(names, ", ")
	if errs := p.Validate(); len(errs) > 0 {
		return nil, fmt.Errorf("erzeugter Entwurf ungültig: %v", errs[0])
	}
	r.Persona = p
	return r, nil
}

// matches: does keyword kw point to category c? Compared word by word with the category name,
// its topics, its title words, the dictionary (keywords.toml; "*" = word start) and the names of
// its domains. Without "*" whole words count, plus simple plural endings.
func matches(c basis.Category, kw string) bool {
	words := fields(kw)
	if len(words) == 0 {
		return false
	}
	vocab := append(append([]string{}, strings.Split(c.Name, "-")...), c.Topics...)
	vocab = append(vocab, c.DetectWords...)
	vocab = append(vocab, synonyms[c.Name]...)
	for _, d := range append(append([]string{}, c.Pages...), c.DetectDomains...) {
		h, _, _ := strings.Cut(strings.TrimPrefix(d, "www."), "/")
		if i := strings.Index(h, "."); i > 0 {
			vocab = append(vocab, h[:i])
		}
	}
	return matchVocab(words, vocab, func(v string) bool { return isSynonym(c.Name, v) })
}

// matchVocab: does one entry of vocab occur in words (the keyword split by fields)? "*" at the end
// = start of word; entries of several words (also "3d-druck") must appear in this order; short
// entries (under 3 letters, without digit or "*") only count if listed(v).
func matchVocab(words, vocab []string, listed func(string) bool) bool {
	words = arabicForms(words)
	joined := " " + strings.Join(words, " ") + " "
	for _, v := range vocab {
		v = arNorm.Replace(strings.ToLower(v))
		prefix := strings.HasSuffix(v, "*")
		v = strings.TrimSuffix(v, "*")
		if fv := fields(v); len(fv) > 1 {
			if p := " " + strings.Join(fv, " "); strings.Contains(joined, p+" ") || prefix && strings.Contains(joined, p) {
				return true
			}
			continue
		}
		if len([]rune(v)) < 2 || len([]rune(v)) < 3 && !(prefix || strings.ContainsAny(v, "0123456789")) && !listed(v) {
			continue
		}
		for _, w := range words {
			if w == v || prefix && strings.HasPrefix(w, v) || plural(w, v) {
				return true
			}
		}
	}
	return false
}

// arNorm unifies spellings that are often typed differently in Arabic (hamza forms of alif, tā'
// marbūṭa, alif maqṣūra). Other scripts are not touched.
var arNorm = strings.NewReplacer("أ", "ا", "إ", "ا", "آ", "ا", "ة", "ه", "ى", "ي")

// arPrefixes: the article, alone or with a conjunction or preposition written together with it
// ("الإسلام", "والسياسة", "للإسلام"). Single letters are not stripped: "بدين" (fat) would become
// "دين" (religion).
var arPrefixes = []string{"وال", "بال", "فال", "كال", "لل", "ال"}

// arabicForms normalises Arabic words and adds each one without its prefix (at least 2 letters
// remain), so that "الإسلام" finds "إسلام". The added forms come after the words, so phrases
// still match in the original order.
func arabicForms(words []string) []string {
	out := make([]string, 0, len(words))
	var extra []string
	for _, w := range words {
		w = arNorm.Replace(w)
		out = append(out, w)
		if !unicode.Is(unicode.Arabic, []rune(w)[0]) {
			continue
		}
		for _, p := range arPrefixes {
			if r := strings.TrimPrefix(w, p); r != w && len([]rune(r)) >= 2 {
				extra = append(extra, r)
			}
		}
	}
	return append(out, extra...)
}

func fields(s string) []string {
	return strings.FieldsFunc(strings.ToLower(s), func(r rune) bool {
		return !unicode.IsLetter(r) && !unicode.IsDigit(r) && r != '+'
	})
}

// ID: persona ID from the profile name ("Mia K." → "mia-k").
func ID(profile string) string {
	repl := strings.NewReplacer("ä", "ae", "ö", "oe", "ü", "ue", "ß", "ss")
	var b strings.Builder
	dash := false
	for _, r := range repl.Replace(strings.ToLower(profile)) {
		switch {
		case r >= 'a' && r <= 'z' || r >= '0' && r <= '9':
			b.WriteRune(r)
			dash = false
		case b.Len() > 0 && !dash:
			b.WriteByte('-')
			dash = true
		}
	}
	return strings.Trim(b.String(), "-")
}

// languages: shares (de/en/ar, normalised) and Accept-Language, region on the first language.
func languages(in map[string]float64, region string) (map[string]float64, string, error) {
	if len(in) == 0 {
		in = map[string]float64{"de": 1}
	}
	type kv struct {
		l string
		a float64
	}
	var xs []kv
	for l, a := range in {
		if l != "de" && l != "en" && l != "ar" {
			return nil, "", fmt.Errorf("Sprache %q: möglich sind de, en, ar", l)
		}
		if a <= 0 {
			return nil, "", fmt.Errorf("Sprache %s: Anteil muss größer als 0 sein", l)
		}
		xs = append(xs, kv{l, a})
	}
	sort.Slice(xs, func(i, j int) bool { return xs[i].a > xs[j].a || xs[i].a == xs[j].a && xs[i].l < xs[j].l })
	raw := make([]float64, len(xs))
	for i, x := range xs {
		raw[i] = x.a
	}
	raw = basis.Normalize(raw, 1)
	out := map[string]float64{}
	tags := []string{}
	region = strings.ToUpper(strings.TrimSpace(region))
	for i, x := range xs {
		out[x.l] = raw[i]
		if i == 0 && len(region) == 2 && region[0] >= 'A' && region[0] <= 'Z' && region[1] >= 'A' && region[1] <= 'Z' {
			tags = append(tags, x.l+"-"+region)
		}
		tags = append(tags, x.l)
	}
	acc := tags[0]
	for i, t := range tags[1:] {
		acc += fmt.Sprintf(",%s;q=%.1f", t, max(0.1, 0.9-0.1*float64(i)))
	}
	return out, acc, nil
}

func primary(langs map[string]float64) string {
	best, a := "", -1.0
	for l, x := range langs {
		if x > a || x == a && l < best {
			best, a = l, x
		}
	}
	return best
}

func appendNew(xs []string, s string) []string {
	for _, x := range xs {
		if x == s {
			return xs
		}
	}
	return append(xs, s)
}

func normalize(raw []float64) []float64 { return basis.Normalize(raw, 1) }

func normalizeTo(raw []float64, total float64) []float64 { return basis.Normalize(raw, total) }

// isSynonym: short words (2 letters) count only if the dictionary lists them on purpose ("vw", "f1").
func isSynonym(cat, v string) bool {
	for _, x := range synonyms[cat] {
		if strings.TrimSuffix(strings.ToLower(x), "*") == v {
			return true
		}
	}
	return false
}

// plural: w is v with a plural ending ("rezepte", "serien", "games").
func plural(w, v string) bool {
	if len([]rune(v)) < 4 || !strings.HasPrefix(w, v) {
		return false
	}
	switch w[len(v):] {
	case "s", "e", "n", "en", "er", "es":
		return true
	}
	return false
}
