package drive

import (
	"math/rand/v2"
	"net/url"
	"regexp"
	"strconv"
	"strings"
)

// Blättern (F-N8): Foren-Threads, Bücher in Bibliotheken, Artikelserien und Ergebnisseiten
// liest ein Mensch Seite für Seite. Ein Blätter-Lauf hat eine eigene, geometrisch verteilte
// Länge und zählt nicht gegen max_tiefe – sonst bräche ein langer Thread nach wenigen Seiten ab.

// Wahrscheinlichkeiten für den Beginn eines Blätter-Laufs, wenn die Seite eine nächste Seite hat.
const (
	pageStart       = 0.35 // Inhaltsseiten (Thread, Buch, Liste)
	pageStartSearch = 0.08 // Ergebnisseite einer Suchmaschine: selten Seite 2
	pageMean        = 4.0  // mittlere Länge eines Laufs (Seiten)
	pageMax         = 40   // Obergrenze eines Laufs
)

// Linktexte für „nächste Seite“ (de/en/ar), klein geschrieben, ohne Leerraum am Rand.
var nextTexts = map[string]bool{
	"weiter": true, "nächste": true, "nächste seite": true, "vor": true, "vorwärts": true,
	"next": true, "next page": true, "next »": true, "next ›": true, "older posts": true, "older": true,
	"التالي": true, "الصفحة التالية": true, "التالية": true, "التالى": true,
	"›": true, "»": true, "→": true, ">": true, ">>": true,
}

var (
	pageParams = []string{"page", "p", "pg", "seite", "pagenum", "pageno"}
	pathPageRe = regexp.MustCompile(`^(.*?/(?:page|seite|p)[/-]?)(\d+)/?$`)
	pathNumRe  = regexp.MustCompile(`^(.*/)(\d+)/?$`)
)

// nextPage liefert den sichtbaren Link auf die nächste Seite oder "". Reihenfolge:
// rel=next am Link, Link mit der Adresse aus <link rel="next">, eindeutiger Linktext,
// Seitenzahl in Parameter oder Pfad genau um eins erhöht. Nur Links auf demselben Host.
func nextPage(pg pageInfo) string {
	cur, err := url.Parse(pg.URL)
	if err != nil {
		return ""
	}
	sameHost := func(h string) bool {
		u, err := url.Parse(h)
		return err == nil && u.Hostname() == cur.Hostname() && strip(h) != strip(pg.URL)
	}
	for _, l := range pg.Links {
		if sameHost(l.Href) && hasRel(l.Rel, "next") {
			return l.Href
		}
	}
	if pg.Next != "" {
		for _, l := range pg.Links {
			if strip(l.Href) == strip(pg.Next) && sameHost(l.Href) {
				return l.Href
			}
		}
	}
	for _, l := range pg.Links {
		if sameHost(l.Href) && nextTexts[strings.ToLower(strings.Join(strings.Fields(l.Text), " "))] {
			return l.Href
		}
	}
	if want := successor(cur); want != "" {
		for _, l := range pg.Links {
			if sameHost(l.Href) && strip(l.Href) == want {
				return l.Href
			}
		}
	}
	return ""
}

// successor: Adresse der Folgeseite nach Seitenzahl (ohne Fragment), oder "".
func successor(u *url.URL) string {
	q := u.Query()
	for _, k := range pageParams {
		if v := q.Get(k); v != "" {
			n, err := strconv.Atoi(v)
			if err != nil {
				return ""
			}
			q.Set(k, strconv.Itoa(n+1))
			v := *u
			v.RawQuery = q.Encode()
			v.Fragment = ""
			return v.String()
		}
	}
	// Erste Seite ohne Zahl: Folgeseite trägt page=2 bzw. /page/2.
	for _, re := range []*regexp.Regexp{pathPageRe, pathNumRe} {
		if m := re.FindStringSubmatch(u.Path); m != nil {
			n, _ := strconv.Atoi(m[2])
			v := *u
			v.Path = m[1] + strconv.Itoa(n+1)
			if strings.HasSuffix(u.Path, "/") {
				v.Path += "/"
			}
			v.Fragment = ""
			return v.String()
		}
	}
	return ""
}

// runLength: Länge eines Blätter-Laufs, geometrisch mit Mittel mean, mindestens 1.
func runLength(rng *rand.Rand, mean float64) int {
	n := 1
	for n < pageMax && rng.Float64() < 1-1/mean {
		n++
	}
	return n
}

func hasRel(rel, want string) bool {
	for _, r := range strings.Fields(strings.ToLower(rel)) {
		if r == want {
			return true
		}
	}
	return false
}

func strip(h string) string { return strings.SplitN(h, "#", 2)[0] }
