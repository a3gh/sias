package discover

import (
	"math/rand/v2"
	"sort"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"sias/internal/safety"
	"sias/internal/vorgaben"
)

// Wachsende Suchbegriffe (Pflichtenheft F-D2). Feste Suchlisten wiederholen sich über Wochen und
// sind leicht als Muster erkennbar. Deshalb lernt jede Persona neue Begriffe aus dem, was sie
// liest: aus „Ähnliche Suchanfragen“ auf Ergebnisseiten und aus Überschriften themennaher
// Seiten. Beim Suchen werden gelernte Begriffe manchmal leicht abgewandelt.
// Jeder Begriff durchläuft safety.CheckQuery, bevor er gespeichert wird.

// Herkunft eines Begriffs.
const (
	QuelleVerwandt     = "verwandt"     // „Ähnliche Suchanfragen“ der Suchmaschine
	QuelleUeberschrift = "ueberschrift" // Überschrift einer gelesenen Seite
)

// Grenzen.
const (
	MaxBegriffe       = 60 // je Bereich; die am wenigsten nützlichen fallen heraus
	BegriffVerblassen = 60 * 24 * time.Hour
	minWoerter        = 2
	maxWoerter        = 7
	maxZeichen        = 70
)

type Begriff struct {
	Sprache  string    `json:"sprache"`
	Quelle   string    `json:"quelle"`
	Gesehen  int       `json:"gesehen"`
	Genutzt  int       `json:"genutzt"`
	Erstmals time.Time `json:"erstmals"`
	Zuletzt  time.Time `json:"zuletzt"`
}

// NoteQuery merkt einen Suchbegriff für einen Bereich. Ungeeignete werden verworfen.
func (s *Store) NoteQuery(bereich, q, quelle string, now time.Time) bool {
	q = CleanQuery(q)
	if q == "" || bereich == "" || bereich == "-" || safety.CheckQuery(q) != nil {
		return false
	}
	m := s.Begriffe[bereich]
	if m == nil {
		m = map[string]*Begriff{}
		s.Begriffe[bereich] = m
	}
	b := m[q]
	if b == nil {
		if len(m) >= MaxBegriffe {
			evictQuery(m)
		}
		b = &Begriff{Sprache: Language(q), Quelle: quelle, Erstmals: now}
		m[q] = b
	}
	b.Gesehen++
	b.Zuletzt = now
	s.changed = true
	return true
}

// evictQuery entfernt den am wenigsten nützlichen Begriff: selten gesehen, lange her.
func evictQuery(m map[string]*Begriff) {
	var worst string
	score := func(b *Begriff) float64 { return float64(b.Gesehen+b.Genutzt) + float64(b.Zuletzt.Unix())/1e9 }
	for q, b := range m {
		if worst == "" || score(b) < score(m[worst]) || score(b) == score(m[worst]) && q < worst {
			worst = q
		}
	}
	delete(m, worst)
}

// PickQuery wählt einen gelernten Begriff des Bereichs in der Sprache lang ("" ohne passenden),
// seltener genutzte bevorzugt, und zählt die Nutzung.
func (s *Store) PickQuery(rng *rand.Rand, bereich, lang string, now time.Time) string {
	m := s.Begriffe[bereich]
	var qs []string
	for q, b := range m {
		if b.Sprache == lang {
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
		ws[i] = (1 + 0.5*float64(min(m[q].Gesehen, 4))) / (1 + float64(m[q].Genutzt))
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
	m[pick].Genutzt++
	m[pick].Zuletzt = now
	s.changed = true
	return pick
}

// FadeQueries lässt lange ungenutzte Begriffe verblassen (ohne Entdeckung, F-P4).
func (s *Store) FadeQueries(now time.Time) { s.fadeQueries(now) }

func (s *Store) fadeQueries(now time.Time) {
	for bereich, m := range s.Begriffe {
		for q, b := range m {
			if now.Sub(b.Zuletzt) > BegriffVerblassen {
				delete(m, q)
				s.changed = true
			}
		}
		if len(m) == 0 {
			delete(s.Begriffe, bereich)
		}
	}
}

// AnzahlBegriffe zählt alle gelernten Begriffe.
func (s *Store) AnzahlBegriffe() int {
	n := 0
	for _, m := range s.Begriffe {
		n += len(m)
	}
	return n
}

// CleanQuery macht aus einer Überschrift oder einem Vorschlag einen Suchbegriff: Seitenname nach
// „ - “, „ | “ usw. ab, Satzzeichen am Rand weg, Kleinbuchstaben, 2–7 Wörter, höchstens 70
// Zeichen. "" wenn nichts Brauchbares bleibt.
func CleanQuery(s string) string {
	for _, sep := range []string{" | ", " - ", " – ", " — ", " :: ", " · ", " » "} {
		if i := strings.Index(s, sep); i > 0 {
			s = s[:i]
		}
	}
	s = strings.ToLower(strings.Join(strings.Fields(s), " "))
	// Bangs (Brave/DuckDuckGo „!g“, „!b“ aus „Woanders suchen“) leiten auf fremde Suchmaschinen um.
	for _, w := range strings.Fields(s) {
		if strings.HasPrefix(w, "!") && len(w) > 1 {
			return ""
		}
	}
	s = strings.TrimFunc(s, func(r rune) bool { return unicode.IsPunct(r) || unicode.IsSpace(r) || unicode.IsSymbol(r) })
	// Suchoperatoren (site:, related:, „…“) tippt kaum ein Mensch, der stöbert.
	if strings.ContainsAny(s, ":\"„“”") {
		return ""
	}
	words := strings.Fields(s)
	if len(words) < minWoerter || len(words) > maxWoerter || utf8.RuneCountInString(s) > maxZeichen {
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

// Language schätzt die Sprache eines Begriffs: arabische Schrift → ar, deutsche Umlaute → de,
// sonst wiegen deutsche gegen englische Signale (typische Wörter, Endungen, „sch“) ab;
// Gleichstand → en.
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

// Abwandlungen, wie Menschen eine Suche nachschärfen.
var zusaetze = map[string][]string{
	"de": {"test", "erfahrungen", "anleitung", "vergleich", "forum", "tipps", "kosten"},
	"en": {"review", "reddit", "guide", "vs", "how to", "explained", "tips"},
	"ar": {"شرح", "افضل", "طريقة"},
}

// Vary wandelt einen Begriff manchmal ab: Zusatzwort anhängen, Jahreszahl, oder das letzte Wort
// weglassen. Mit Wahrscheinlichkeit 1-rate bleibt er unverändert.
func Vary(rng *rand.Rand, q, lang string, rate float64, now time.Time) string {
	if rng.Float64() >= rate {
		return q
	}
	words := strings.Fields(q)
	switch x := rng.Float64(); {
	case x < vorgaben.VaryZusatz && len(zusaetze[lang]) > 0:
		z := zusaetze[lang][rng.IntN(len(zusaetze[lang]))]
		if !strings.Contains(q, z) && len(words) < maxWoerter {
			return q + " " + z
		}
	case x < vorgaben.VaryZusatz+vorgaben.VaryJahr && lang != "ar":
		y := now.Format("2006")
		if !strings.Contains(q, y) {
			return q + " " + y
		}
	default:
		if len(words) > minWoerter+1 {
			return strings.Join(words[:len(words)-1], " ")
		}
	}
	return q
}
