// Package persona lädt und prüft Persona-Dateien (personas/*.toml).
package persona

import (
	"fmt"
	"math"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"

	"github.com/BurntSushi/toml"

	"sias/internal/state"
)

type Meta struct {
	ID             string             `toml:"id"`
	Profil         string             `toml:"profil"`
	Avatar         string             `toml:"avatar"`
	Beschreibung   string             `toml:"beschreibung"`
	Sprachen       map[string]float64 `toml:"sprachen"`
	AcceptLanguage string             `toml:"accept_language"`
	Suchmaschinen  map[string]float64 `toml:"suchmaschinen"`
	Erwachsen      float64            `toml:"erwachsen"`
	// Orte: Ortssuchen für Google Maps („Döner in der Nähe“). Maps bezieht „in der Nähe“ auf den
	// Standort der IP-Adresse – so passt die Gegend, ohne dass ein Ort in der Datei steht.
	// Leer = keine Maps-Ausflüge.
	Orte []string `toml:"orte"`
	// Cookies: Antwort auf Cookie-Banner (7.4): "ablehnen" (Standard) oder "akzeptieren".
	Cookies string `toml:"cookies"`
}

type Entdeckung struct {
	Stammseiten  float64 `toml:"stammseiten"`
	NeuImThema   float64 `toml:"neu_im_thema"`
	Abdriften    float64 `toml:"abdriften"`
	MaxTiefe     int     `toml:"max_tiefe"`
	PDF          bool    `toml:"pdf"`
	Blaettern    float64 `toml:"blaettern"`    // mittlere Länge eines Blätter-Laufs in Seiten (0 = Standard 4)
	Themenfilter *bool   `toml:"themenfilter"` // nil = Standard (an)
}

type Bereich struct {
	Name            string              `toml:"name"`
	Art             string              `toml:"art"`
	Gewicht         float64             `toml:"gewicht"`
	Seiten          []string            `toml:"seiten"`
	Suchen          map[string][]string `toml:"suchen"`
	SuchenQuelle    string              `toml:"suchen_quelle"`
	Sprachversionen []string            `toml:"sprachversionen"`
	Schwerpunkte    []string            `toml:"schwerpunkte"`
	Themen          []string            `toml:"themen"`
}

type Persona struct {
	Persona    Meta       `toml:"persona"`
	Entdeckung Entdeckung `toml:"entdeckung"`
	Bereiche   []Bereich  `toml:"bereich"`

	Datei string `toml:"-"`
}

// ThemenfilterAktiv meldet, ob der Themen-/Stichwortfilter gilt (Standard: ja).
func (p *Persona) ThemenfilterAktiv() bool {
	return p.Entdeckung.Themenfilter == nil || *p.Entdeckung.Themenfilter
}

var (
	gueltigeArten    = map[string]bool{"fokus": true, "arbeit": true, "alltag": true, "abschweifung": true}
	gueltigeSprachen = map[string]bool{"de": true, "en": true, "ar": true}
	// Host mit optionalem Pfad, ohne Schema.
	acceptRe = regexp.MustCompile(`^[a-z]{2}(-[A-Z]{2})?(;q=0\.\d+)?(,[a-z]{2}(-[A-Z]{2})?(;q=0\.\d+)?)*$`)
	seitenRe = regexp.MustCompile(`^[a-z0-9]([a-z0-9-]*[a-z0-9])?(\.[a-z0-9]([a-z0-9-]*[a-z0-9])?)+(/\S*)?$`)
)

const toleranz = 0.011

// Load lädt eine einzelne Persona-Datei.
func Load(path string) (*Persona, error) {
	var p Persona
	md, err := toml.DecodeFile(path, &p)
	if err != nil {
		return nil, fmt.Errorf("%s: %w", filepath.Base(path), err)
	}
	if und := md.Undecoded(); len(und) > 0 {
		keys := make([]string, len(und))
		for i, k := range und {
			keys[i] = k.String()
		}
		return nil, fmt.Errorf("%s: unbekannte Felder: %s", filepath.Base(path), strings.Join(keys, ", "))
	}
	p.Datei = path
	return &p, nil
}

// GeneratedFile ist die von 'sias basis' erzeugte Basis-Persona (F-P5). Sie liegt im
// Zustandsverzeichnis, nicht im Repo, weil sie aus deinen Themen entsteht.
func GeneratedFile() (string, error) {
	d, err := state.Dir()
	if err != nil {
		return "", err
	}
	return filepath.Join(d, "basis.toml"), nil
}

// LoadDir lädt alle *.toml eines Verzeichnisses und, falls vorhanden, die erzeugte
// Basis-Persona (GeneratedFile), sortiert nach ID.
func LoadDir(dir string) ([]*Persona, error) {
	files, err := filepath.Glob(filepath.Join(dir, "*.toml"))
	if err != nil {
		return nil, err
	}
	if len(files) == 0 {
		return nil, fmt.Errorf("keine Persona-Dateien in %s", dir)
	}
	if g, err := GeneratedFile(); err == nil {
		if _, err := os.Stat(g); err == nil {
			files = append(files, g)
		}
	}
	var out []*Persona
	for _, f := range files {
		p, err := Load(f)
		if err != nil {
			return nil, err
		}
		out = append(out, p)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Persona.ID < out[j].Persona.ID })
	return out, nil
}

// Validate prüft eine Persona und liefert alle gefundenen Fehler.
func (p *Persona) Validate() []error {
	var errs []error
	add := func(format string, a ...any) { errs = append(errs, fmt.Errorf(format, a...)) }
	m := p.Persona

	if m.ID == "" {
		add("persona.id fehlt")
	}
	if m.Profil == "" {
		add("persona.profil fehlt")
	}
	if len(m.Sprachen) == 0 {
		add("persona.sprachen fehlt")
	}
	for l := range m.Sprachen {
		if !gueltigeSprachen[l] {
			add("persona.sprachen: unbekannte Sprache %q", l)
		}
	}
	if s := sum(m.Sprachen); len(m.Sprachen) > 0 && math.Abs(s-1) > toleranz {
		add("persona.sprachen summiert sich auf %.2f statt 1", s)
	}
	if s := sum(m.Suchmaschinen); len(m.Suchmaschinen) > 0 && math.Abs(s-1) > toleranz {
		add("persona.suchmaschinen summiert sich auf %.2f statt 1", s)
	}
	if m.AcceptLanguage == "" {
		add("persona.accept_language fehlt")
	} else if !acceptRe.MatchString(m.AcceptLanguage) {
		add("persona.accept_language ungültig: %q", m.AcceptLanguage)
	}
	if m.Cookies != "" && m.Cookies != "ablehnen" && m.Cookies != "akzeptieren" {
		add("persona.cookies muss \"ablehnen\" oder \"akzeptieren\" sein")
	}
	if m.Erwachsen < 0 || m.Erwachsen > 1 {
		add("persona.erwachsen muss zwischen 0 und 1 liegen")
	}
	for _, o := range m.Orte {
		if strings.TrimSpace(o) == "" || len(o) > 80 {
			add("persona.orte: leerer oder zu langer Eintrag %q", o)
		}
	}

	e := p.Entdeckung
	if s := e.Stammseiten + e.NeuImThema + e.Abdriften; math.Abs(s-1) > toleranz {
		add("entdeckung: stammseiten+neu_im_thema+abdriften = %.2f statt 1", s)
	}
	if e.Blaettern != 0 && (e.Blaettern < 1 || e.Blaettern > 40) {
		add("entdeckung.blaettern muss zwischen 1 und 40 liegen")
	}
	if e.MaxTiefe <= 0 {
		add("entdeckung.max_tiefe muss > 0 sein")
	}

	if len(p.Bereiche) == 0 {
		add("keine [[bereich]]-Einträge")
	}
	var g float64
	namen := map[string]bool{}
	for _, b := range p.Bereiche {
		g += b.Gewicht
		if b.Name == "" {
			add("bereich ohne name")
		}
		if namen[b.Name] {
			add("bereich %q doppelt", b.Name)
		}
		namen[b.Name] = true
		if !gueltigeArten[b.Art] {
			add("bereich %q: ungültige art %q", b.Name, b.Art)
		}
		if len(b.Seiten) == 0 {
			add("bereich %q: keine seiten", b.Name)
		}
		for _, s := range b.Seiten {
			if !seitenRe.MatchString(s) && !strings.Contains(s, "wikipedia.org/wiki/") {
				add("bereich %q: ungültige seite %q (ohne https://, nur Host[/Pfad])", b.Name, s)
			}
		}
		for l := range b.Suchen {
			if !gueltigeSprachen[l] {
				add("bereich %q: suchen.%s ist keine unterstützte Sprache", b.Name, l)
			}
		}
		if b.SuchenQuelle != "" && b.SuchenQuelle != "plattform-kategorien" {
			add("bereich %q: unbekannte suchen_quelle %q", b.Name, b.SuchenQuelle)
		}
	}
	if len(p.Bereiche) > 0 && math.Abs(g-1) > toleranz {
		add("bereich-Gewichte summieren sich auf %.2f statt 1", g)
	}
	return errs
}

// ValidateSet prüft personenübergreifende Regeln (eindeutige IDs und Profilnamen).
func ValidateSet(ps []*Persona) []error {
	var errs []error
	ids, profile := map[string]string{}, map[string]string{}
	for _, p := range ps {
		f := filepath.Base(p.Datei)
		if o, ok := ids[p.Persona.ID]; ok {
			errs = append(errs, fmt.Errorf("id %q doppelt (%s, %s)", p.Persona.ID, o, f))
		}
		ids[p.Persona.ID] = f
		if o, ok := profile[p.Persona.Profil]; ok {
			errs = append(errs, fmt.Errorf("profil %q doppelt (%s, %s)", p.Persona.Profil, o, f))
		}
		profile[p.Persona.Profil] = f
	}
	return errs
}

// BraveLanguages: accept_language im Format der Brave-Einstellung (ohne Gewichte), z. B.
// „de-DE,de;q=0.9,en;q=0.8“ → „de-DE,de,en“.
func (p *Persona) BraveLanguages() string {
	var out []string
	for _, part := range strings.Split(p.Persona.AcceptLanguage, ",") {
		tag, _, _ := strings.Cut(strings.TrimSpace(part), ";")
		if tag = strings.TrimSpace(tag); tag != "" {
			out = append(out, tag)
		}
	}
	return strings.Join(out, ",")
}

// AnzahlSeiten zählt alle Startseiten.
func (p *Persona) AnzahlSeiten() int {
	n := 0
	for _, b := range p.Bereiche {
		n += len(b.Seiten)
	}
	return n
}

// DirFromEnv liefert das Persona-Verzeichnis: $SIAS_PERSONAS oder ./personas.
func DirFromEnv() string {
	if d := os.Getenv("SIAS_PERSONAS"); d != "" {
		return d
	}
	// Im Repo (Entwicklung) die Personas des Arbeitsverzeichnisses; der Dienst läuft im
	// Home-Verzeichnis und liest nach dem Umzug die installierten – ohne SIAS_*-Variable, die ein
	// Programm mit Nutzerrechten in /proc/<pid>/environ sähe (P3).
	if fi, err := os.Stat("personas"); err == nil && fi.IsDir() {
		return "personas"
	}
	if d, err := state.DataDir(); err == nil {
		return filepath.Join(d, "personas")
	}
	return "personas"
}

func sum(m map[string]float64) float64 {
	var s float64
	for _, v := range m {
		s += v
	}
	return s
}
