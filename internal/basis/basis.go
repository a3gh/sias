// Package basis erzeugt die Basis-Persona (Pflichtenheft F-P5): Sie surft grob in denselben
// Themengebieten wie du, damit „alles außerhalb deiner Themen ist Rauschen“ keine Trennregel ist.
//
// Aus deinem Verlauf entstehen nur Anteile je Katalog-Kategorie und je Suchmaschine (F-K2).
// Adressen, Domains und Titel verlassen Classify/Read nicht; die Seiten der Persona stammen
// ausschließlich aus dem eingebetteten Katalog.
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
	"sort"
	"strings"
	"time"
	"unicode"

	"github.com/BurntSushi/toml"

	"sias/internal/calibrate"
	"sias/internal/persona"
)

//go:embed katalog.toml
var katalogTOML []byte

// ID und Profilname der erzeugten Persona.
const (
	ID     = "basis"
	Profil = "Alltag"
)

// Kategorie ist ein Eintrag des Themenkatalogs.
type Kategorie struct {
	Name             string              `toml:"name"`
	Art              string              `toml:"art"`
	Seiten           []string            `toml:"seiten"`
	ErkennungDomains []string            `toml:"erkennung_domains"`
	ErkennungWoerter []string            `toml:"erkennung_woerter"`
	Suchen           map[string][]string `toml:"suchen"`
	Themen           []string            `toml:"themen"`
}

// Katalog sind alle Kategorien und die neutralen Plattformen.
type Katalog struct {
	Neutral    []string    `toml:"neutral"`
	Kategorien []Kategorie `toml:"kategorie"`

	hosts map[string]int // Domain → Index der Kategorie
}

// LoadKatalog liest den eingebetteten Katalog.
func LoadKatalog() (*Katalog, error) {
	var k Katalog
	md, err := toml.NewDecoder(bytes.NewReader(katalogTOML)).Decode(&k)
	if err != nil {
		return nil, fmt.Errorf("katalog.toml: %w", err)
	}
	if und := md.Undecoded(); len(und) > 0 {
		return nil, fmt.Errorf("katalog.toml: unbekannte Felder: %v", und)
	}
	k.hosts = map[string]int{}
	for i, c := range k.Kategorien {
		for _, s := range c.Seiten {
			k.hosts[bareHost(s)] = i
		}
		for _, d := range c.ErkennungDomains {
			k.hosts[bareHost(d)] = i
		}
	}
	return &k, nil
}

// bareHost: „www.bbc.com/news“ → „bbc.com“.
func bareHost(s string) string {
	h, _, _ := strings.Cut(s, "/")
	return strings.TrimPrefix(strings.ToLower(h), "www.")
}

// Einordnung eines Besuchs.
const (
	ignorieren = -2 // keine Webseite (lokal, intern), zählt nicht
	sonstige   = -1 // Webseite, aber keiner Kategorie zuzuordnen
)

// Classify ordnet einen Besuch einer Kategorie zu (Index) oder liefert sonstige/ignorieren.
// Erst über den Host, bei neutralen Plattformen und unbekannten Hosts über den Titel.
func (k *Katalog) Classify(host, title string) int {
	host = strings.TrimPrefix(strings.ToLower(host), "www.")
	if host == "" || host == "localhost" || net.ParseIP(strings.Trim(host, "[]")) != nil || !strings.Contains(host, ".") {
		return ignorieren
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

func (k *Katalog) isNeutral(host string) bool {
	for _, n := range k.Neutral {
		if host == n || strings.HasSuffix(host, "."+n) {
			return true
		}
	}
	return false
}

// byTitle: Kategorie mit den meisten Treffern im Titel; bei Gleichstand die erste im Katalog.
func (k *Katalog) byTitle(title string) int {
	words := normWords(title)
	if len(words) == 0 {
		return sonstige
	}
	joined := " " + strings.Join(words, " ") + " "
	best, bestN := sonstige, 0
	for i, c := range k.Kategorien {
		n := 0
		for _, w := range c.ErkennungWoerter {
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

// normWords: Kleinbuchstaben; Trenner ist alles außer Buchstaben, Ziffern, „+“, „#“ und „-“.
func normWords(s string) []string {
	return strings.FieldsFunc(strings.ToLower(s), func(r rune) bool {
		return !unicode.IsLetter(r) && !unicode.IsDigit(r) && r != '+' && r != '#' && r != '-'
	})
}

// Interessen sind die einzigen Ergebnisse aus deinem Verlauf: Anteile, keine Adressen.
type Interessen struct {
	Anteile       map[string]float64 // Kategorie → Anteil an den erkannten Einheiten
	Einheiten     int                // gezählte Einheiten (Host, Tag, Kategorie), inkl. sonstige
	Erkannt       int                // davon einer Kategorie zugeordnet
	Suchmaschinen map[string]int     // Suchmaschine der Personas → Zahl der Suchen
}

// Abdeckung: Anteil der Einheiten, die einer Kategorie zugeordnet sind.
func (in Interessen) Abdeckung() float64 {
	if in.Einheiten == 0 {
		return 0
	}
	return float64(in.Erkannt) / float64(in.Einheiten)
}

// Counter zählt Besuche. Gezählt wird je (Host, Tag, Kategorie) einmal, damit ein Tab mit vielen
// Neuladungen oder eine lange Sitzung auf einer Seite das Bild nicht bestimmt.
type Counter struct {
	k       *Katalog
	seen    map[string]bool
	cats    map[int]int
	total   int
	engines map[string]int

	// Missed zählt nicht zugeordnete Hosts, nur wenn gesetzt (sias basis -unbekannte, zur Anzeige
	// im eigenen Terminal; wird nie gespeichert).
	Missed map[string]int
}

func NewCounter(k *Katalog) *Counter {
	return &Counter{k: k, seen: map[string]bool{}, cats: map[int]int{}, engines: map[string]int{}}
}

// Add zählt einen Besuch. Nichts von rawURL oder title wird gespeichert.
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
	if cat == ignorieren {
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

// Result liefert die Anteile.
func (c *Counter) Result() Interessen {
	in := Interessen{Anteile: map[string]float64{}, Einheiten: c.total, Suchmaschinen: map[string]int{}}
	for _, n := range c.cats {
		in.Erkannt += n
	}
	for i, n := range c.cats {
		in.Anteile[c.k.Kategorien[i].Name] = float64(n) / float64(in.Erkannt)
	}
	for e, n := range c.engines {
		in.Suchmaschinen[e] = n
	}
	return in
}

// engineOf erkennt Suchen bei den Suchmaschinen, die die Personas nutzen.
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

// Read wertet den Verlauf eines Profils seit since aus.
func Read(k *Katalog, profileDir string, since time.Time) (Interessen, error) {
	c := NewCounter(k)
	if err := calibrate.ScanVisits(profileDir, since, c.Add); err != nil {
		return Interessen{}, err
	}
	return c.Result(), nil
}

// Unbekannte liefert die n häufigsten Hosts ohne Kategorie (Zahl der Tage), damit du sehen
// kannst, welche deiner Themen der Katalog nicht kennt. Nur zur Anzeige, nichts wird gespeichert.
func Unbekannte(k *Katalog, profileDir string, since time.Time, n int) ([]string, []int, error) {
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
	tage := make([]int, len(hosts))
	for i, h := range hosts {
		tage[i] = c.Missed[h]
	}
	return hosts, tage, nil
}

// Auswahl der Kategorien.
const (
	minAnteil     = 0.04 // seltener als 4 % der erkannten Einheiten: nicht aufnehmen
	maxBereiche   = 6
	minGewicht    = 0.06
	maxGewicht    = 0.35
	abschweifung  = 0.08
	MinEinheiten  = 30 // darunter ist der Verlauf zu dünn für eine Aussage
	minSuchen     = 10
	defaultSprach = "de-DE,de,en-US,en"
)

var defaultEngines = map[string]float64{"search.brave.com": 0.6, "www.google.com": 0.35, "duckduckgo.com": 0.05}

// Build erzeugt die Basis-Persona aus deinen Interessen und deiner Spracheinstellung
// (intl.accept_languages deines Profils, z. B. „de-DE,de,en-US,en“; leer = Standard).
// Gleiche Kategorien ergeben dieselben Seitenlisten.
func Build(k *Katalog, in Interessen, langs string) (*persona.Persona, error) {
	if in.Erkannt < MinEinheiten {
		return nil, fmt.Errorf("zu wenig erkannte Themen im Verlauf (%d von mindestens %d)", in.Erkannt, MinEinheiten)
	}
	type kv struct {
		i int
		a float64
	}
	var sel []kv
	for i, c := range k.Kategorien {
		if a := in.Anteile[c.Name]; a >= minAnteil {
			sel = append(sel, kv{i, a})
		}
	}
	if len(sel) == 0 {
		return nil, errors.New("keine Kategorie erreicht den Mindestanteil")
	}
	sort.SliceStable(sel, func(a, b int) bool { return sel[a].a > sel[b].a })
	if len(sel) > maxBereiche {
		sel = sel[:maxBereiche]
	}
	raw := make([]float64, len(sel))
	for j, s := range sel {
		raw[j] = s.a
	}
	w := weights(raw, 1-abschweifung)

	sprachen, accept := languages(langs)
	p := &persona.Persona{
		Persona: persona.Meta{
			ID:             ID,
			Profil:         Profil,
			Avatar:         "compass",
			Sprachen:       sprachen,
			AcceptLanguage: accept,
			Suchmaschinen:  engines(in.Suchmaschinen),
		},
		Entdeckung: persona.Entdeckung{Stammseiten: 0.6, NeuImThema: 0.3, Abdriften: 0.1, MaxTiefe: 15},
	}
	var namen []string
	for j, s := range sel {
		c := k.Kategorien[s.i]
		namen = append(namen, c.Name)
		su := map[string][]string{}
		for l, qs := range c.Suchen {
			if _, ok := sprachen[l]; ok {
				su[l] = append([]string(nil), qs...)
			}
		}
		p.Bereiche = append(p.Bereiche, persona.Bereich{
			Name: c.Name, Art: c.Art, Gewicht: w[j],
			Seiten: append([]string(nil), c.Seiten...), Suchen: su,
			Themen: append([]string(nil), c.Themen...),
		})
	}
	p.Bereiche = append(p.Bereiche, persona.Bereich{
		Name: "abschweifung", Art: "abschweifung", Gewicht: abschweifung,
		Seiten: []string{"de.wikipedia.org/wiki/Spezial:Zufällige_Seite", "en.wikipedia.org/wiki/Special:Random", "www.reddit.com/r/todayilearned"},
		Suchen: map[string][]string{"de": {"warum ist der himmel blau", "geschichte des internets"}, "en": {"how do airplanes fly", "history of the printing press"}},
		Themen: []string{},
	})
	for l := range p.Bereiche[len(p.Bereiche)-1].Suchen {
		if _, ok := sprachen[l]; !ok {
			delete(p.Bereiche[len(p.Bereiche)-1].Suchen, l)
		}
	}
	p.Persona.Beschreibung = "Automatisch aus deinen Themen erzeugt (F-P5): " + strings.Join(namen, ", ")
	if errs := p.Validate(); len(errs) > 0 {
		return nil, fmt.Errorf("erzeugte Persona ungültig: %v", errs)
	}
	return p, nil
}

// KatalogPersona fasst alle Kategorien zu einer Persona zusammen, damit 'sias blocklists check'
// den ganzen Katalog prüft und nicht nur die gerade gewählten Kategorien.
func KatalogPersona(k *Katalog) *persona.Persona {
	p := &persona.Persona{
		Persona: persona.Meta{ID: "basis-katalog", Profil: "-", Sprachen: map[string]float64{"de": 0.5, "en": 0.5},
			AcceptLanguage: "de-DE,de;q=0.9,en;q=0.8", Suchmaschinen: engines(nil)},
		Entdeckung: persona.Entdeckung{Stammseiten: 0.6, NeuImThema: 0.3, Abdriften: 0.1, MaxTiefe: 15},
	}
	w := make([]float64, len(k.Kategorien))
	for i := range w {
		w[i] = 1
	}
	w = weightsPlain(w, 1)
	for i, c := range k.Kategorien {
		p.Bereiche = append(p.Bereiche, persona.Bereich{Name: c.Name, Art: c.Art, Gewicht: w[i],
			Seiten: c.Seiten, Suchen: c.Suchen, Themen: c.Themen})
	}
	return p
}

// weights verteilt total proportional zu raw, jedes Gewicht in [minGewicht, maxGewicht]
// (die Obergrenze steigt, wenn wenige Bereiche sie sonst unerfüllbar machten), auf zwei Stellen
// gerundet, Summe genau total.
func weights(raw []float64, total float64) []float64 {
	w := proportional(raw, total)
	if len(w) > 1 {
		hi := math.Max(maxGewicht, total/float64(len(w)))
		for range 5 {
			s := 0.0
			for i := range w {
				w[i] = math.Max(minGewicht, math.Min(hi, w[i]))
				s += w[i]
			}
			for i := range w {
				w[i] *= total / s
			}
		}
	}
	return round2(w, total)
}

// weightsPlain verteilt total proportional zu raw, ohne Grenzen, gerundet wie weights.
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

// round2 rundet auf zwei Stellen und gibt den Rundungsrest dem größten Gewicht.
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

// languages: Sprachanteile (nur de/en/ar) und Accept-Language mit Gewichten aus der
// Spracheinstellung deines Profils, damit der Header der Basis-Persona deinem gleicht.
func languages(langs string) (map[string]float64, string) {
	if strings.TrimSpace(langs) == "" {
		langs = defaultSprach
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
		return languages(defaultSprach)
	}
	shares := map[int][]float64{1: {1}, 2: {0.7, 0.3}, 3: {0.6, 0.3, 0.1}}[len(base)]
	sprachen := map[string]float64{}
	for i, b := range base {
		sprachen[b] = shares[i]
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
	return sprachen, strings.Join(acc, ",")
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

// engines: Anteile deiner Suchmaschinen; zu wenige Suchen → Standardmischung.
func engines(n map[string]int) map[string]float64 {
	total := 0
	for _, x := range n {
		total += x
	}
	if total < minSuchen {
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

// Write speichert die Persona als TOML (nur für dich lesbar).
func Write(p *persona.Persona, path string, in Interessen) error {
	var b bytes.Buffer
	fmt.Fprintf(&b, "# Basis-Persona (F-P5), erzeugt von 'sias basis' am %s.\n", time.Now().Format("2006-01-02"))
	fmt.Fprintf(&b, "# Aus deinem Verlauf stammen nur die Anteile der Kategorien (Abdeckung %.0f %%);\n", 100*in.Abdeckung())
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
