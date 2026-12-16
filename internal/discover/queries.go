package discover

import (
	"math/rand/v2"
	"sort"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"sias/internal/behavior"
	"sias/internal/safety"
)

// Growing search terms (spec F-D2). Fixed search lists repeat over weeks and are easy to spot
// as a pattern. So every persona learns new terms from what it reads: from "related searches"
// on results pages and from headings of on-topic pages. When searching, learned terms are
// sometimes varied slightly.
// Every term passes safety.CheckQuery before it is stored.

// Origin of a term.
const (
	SourceRelated = "verwandt"     // the search engine's "related searches"
	SourceHeading = "ueberschrift" // heading of a page that was read
)

// Limits.
const (
	MaxTerms = 60 // per area; the least useful drop out
	TermFade = 60 * 24 * time.Hour
	minWords = 2
	maxWords = 7
	maxChars = 70
)

type Term struct {
	Lang      string    `json:"lang" alias:"sprache"`
	Source    string    `json:"source" alias:"quelle"`
	Seen      int       `json:"seen" alias:"gesehen"`
	Used      int       `json:"used" alias:"genutzt"`
	FirstSeen time.Time `json:"first_seen" alias:"erstmals"`
	LastSeen  time.Time `json:"last_seen" alias:"zuletzt"`
}

// NoteQuery remembers a search term for an area. Unsuitable ones are dropped.
func (s *Store) NoteQuery(area, q, source string, now time.Time) bool {
	q = CleanQuery(q)
	if q == "" || area == "" || area == "-" || safety.CheckQuery(q) != nil {
		return false
	}
	m := s.Terms[area]
	if m == nil {
		m = map[string]*Term{}
		s.Terms[area] = m
	}
	b := m[q]
	if b == nil {
		if len(m) >= MaxTerms {
			evictQuery(m)
		}
		b = &Term{Lang: Language(q), Source: source, FirstSeen: now}
		m[q] = b
	}
	b.Seen++
	b.LastSeen = now
	s.changed = true
	return true
}

// evictQuery removes the least useful term: rarely seen, long ago.
func evictQuery(m map[string]*Term) {
	var worst string
	score := func(b *Term) float64 { return float64(b.Seen+b.Used) + float64(b.LastSeen.Unix())/1e9 }
	for q, b := range m {
		if worst == "" || score(b) < score(m[worst]) || score(b) == score(m[worst]) && q < worst {
			worst = q
		}
	}
	delete(m, worst)
}

// PickQuery picks a learned term of the area in language lang ("" without a matching one),
// preferring less used ones, and counts the use.
func (s *Store) PickQuery(rng *rand.Rand, area, lang string, now time.Time) string {
	m := s.Terms[area]
	var qs []string
	for q, b := range m {
		if b.Lang == lang {
			qs = append(qs, q)
		}
	}
	if len(qs) == 0 {
		return ""
	}
	sort.Strings(qs)
	ws := make([]float64, len(qs))
	var total float64
	for i, q := range qs {
		ws[i] = (1 + 0.5*float64(min(m[q].Seen, 4))) / (1 + float64(m[q].Used))
		total += ws[i]
	}
	x := rng.Float64() * total
	pick := qs[len(qs)-1]
	for i, w := range ws {
		x -= w
		if x <= 0 {
			pick = qs[i]
			break
		}
	}
	m[pick].Used++
	m[pick].LastSeen = now
	s.changed = true
	return pick
}

// FadeQueries lets long unused terms fade (without discovery, F-P4).
func (s *Store) FadeQueries(now time.Time) { s.fadeQueries(now) }

func (s *Store) fadeQueries(now time.Time) {
	for area, m := range s.Terms {
		for q, b := range m {
			if now.Sub(b.LastSeen) > TermFade {
				delete(m, q)
				s.changed = true
			}
		}
		if len(m) == 0 {
			delete(s.Terms, area)
		}
	}
}

// TermCount counts all learned terms.
func (s *Store) TermCount() int {
	n := 0
	for _, m := range s.Terms {
		n += len(m)
	}
	return n
}

// CleanQuery turns a heading or suggestion into a search term: site name after " - ", " | "
// etc. cut off, punctuation at the edges removed, lower case, 2–7 words, at most 70
// characters. "" if nothing usable remains.
func CleanQuery(s string) string {
	for _, sep := range []string{" | ", " - ", " – ", " — ", " :: ", " · ", " » "} {
		if i := strings.Index(s, sep); i > 0 {
			s = s[:i]
		}
	}
	s = strings.ToLower(strings.Join(strings.Fields(s), " "))
	// Bangs (Brave/DuckDuckGo "!g", "!b" from "search elsewhere") redirect to foreign search engines.
	for _, w := range strings.Fields(s) {
		if strings.HasPrefix(w, "!") && len(w) > 1 {
			return ""
		}
	}
	s = strings.TrimFunc(s, func(r rune) bool { return unicode.IsPunct(r) || unicode.IsSpace(r) || unicode.IsSymbol(r) })
	// Search operators (site:, related:, "…") are hardly typed by a human who is browsing around.
	if strings.ContainsAny(s, ":\"„“”") {
		return ""
	}
	words := strings.Fields(s)
	if len(words) < minWords || len(words) > maxWords || utf8.RuneCountInString(s) > maxChars {
		return ""
	}
	letters := 0
	for _, r := range s {
		if unicode.IsLetter(r) {
			letters++
		}
	}
	if letters < 4 {
		return ""
	}
	return s
}

var deWords = map[string]bool{"der": true, "die": true, "das": true, "und": true, "für": true, "mit": true, "wie": true,
	"ist": true, "ein": true, "eine": true, "nicht": true, "auf": true, "von": true, "im": true, "den": true, "zu": true,
	"bei": true, "was": true, "kann": true, "oder": true, "beste": true, "kaufen": true, "kostenlos": true,
	"spiele": true, "spiel": true, "zweit": true, "freunden": true, "handy": true, "neue": true, "neues": true,
	"heute": true, "gegen": true, "ohne": true, "welche": true, "warum": true, "wann": true, "rezept": true,
	"preis": true, "test": false, "deutsch": true, "deutschland": true, "anleitung": true, "einstellungen": true, "angebote": true, "erfahrungen": true, "vergleich": true}

var enWords = map[string]bool{"the": true, "how": true, "to": true, "best": true, "free": true, "games": true,
	"with": true, "for": true, "what": true, "vs": true, "and": true, "of": true, "is": true, "why": true,
	"guide": true, "review": true, "online": false, "settings": true, "friends": true, "new": true, "play": true}

var deSuffixes = []string{"ung", "ungen", "keit", "heit", "lich", "schaft", "isch", "ieren", "chen"}

// Language estimates the language of a term: Arabic script → ar, German umlauts → de,
// otherwise German signals are weighed against English ones (typical words, endings, "sch");
// tie → en.
func Language(q string) string {
	for _, r := range q {
		if unicode.Is(unicode.Arabic, r) {
			return "ar"
		}
		if strings.ContainsRune("äöüß", r) {
			return "de"
		}
	}
	de, en := 0, 0
	for _, w := range strings.FieldsFunc(strings.ToLower(q), func(r rune) bool { return r == ' ' || r == '-' }) {
		switch {
		case deWords[w]:
			de++
		case enWords[w]:
			en++
		case len(w) > 5 && hasSuffix(w, deSuffixes), strings.Contains(w, "sch") && !strings.HasPrefix(w, "sched") && !strings.HasPrefix(w, "school") && !strings.HasPrefix(w, "schem"):
			de++
		}
	}
	if de > en {
		return "de"
	}
	return "en"
}

func hasSuffix(w string, xs []string) bool {
	for _, x := range xs {
		if strings.HasSuffix(w, x) {
			return true
		}
	}
	return false
}

// Variations, the way people refine a search.
var extras = map[string][]string{
	"de": {"test", "erfahrungen", "anleitung", "vergleich", "forum", "tipps", "kosten"},
	"en": {"review", "reddit", "guide", "vs", "how to", "explained", "tips"},
	"ar": {"شرح", "افضل", "طريقة"},
}

// Vary sometimes varies a term: append an extra word, a year, or drop the last word. With
// probability 1-rate it stays unchanged.
func Vary(rng *rand.Rand, q, lang string, rate float64, now time.Time) string {
	if rng.Float64() >= rate {
		return q
	}
	words := strings.Fields(q)
	switch x := rng.Float64(); {
	case x < behavior.Get().VaryExtra && len(extras[lang]) > 0:
		z := extras[lang][rng.IntN(len(extras[lang]))]
		if !strings.Contains(q, z) && len(words) < maxWords {
			return q + " " + z
		}
	case x < behavior.Get().VaryExtra+behavior.Get().VaryYear && lang != "ar":
		y := now.Format("2006")
		if !strings.Contains(q, y) {
			return q + " " + y
		}
	default:
		if len(words) > minWords+1 {
			return strings.Join(words[:len(words)-1], " ")
		}
	}
	return q
}
