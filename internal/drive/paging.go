package drive

import (
	"math/rand/v2"
	"net/url"
	"regexp"
	"strconv"
	"strings"

	"sias/internal/defaults"
)

// Paging (F-N8): a human reads forum threads, books in libraries, article series and results
// pages page by page. A paging run has its own geometrically distributed length and does not
// count against max_tiefe – otherwise a long thread would break off after a few pages.

// link texts for "next page" (de/en/ar), lower case, without surrounding whitespace.
var nextTexts = map[string]bool{
	"weiter": true, "nächste": true, "nächste seite": true, "vor": true, "vorwärts": true,
	"next": true, "next page": true, "next »": true, "next ›": true, "older posts": true, "older": true,
	"التالي": true, "الصفحة التالية": true, "التالية": true, "التالى": true,
	"›": true, "→": true, ">": true, // "»"/">>" means "last page" in many page bars
}

var (
	pageParams = []string{"page", "p", "pg", "seite", "pagenum", "pageno"}
	pathPageRe = regexp.MustCompile(`^(.*?/(?:page|seite|p)[/-]?)(\d+)/?$`)
	pathNumRe  = regexp.MustCompile(`^(.*/)(\d+)/?$`)
)

// nextPage returns the visible link to the next page or "". Order: rel=next on the link, link
// with the address from <link rel="next">, unambiguous link text, page number in parameter or
// path increased by exactly one. Only links on the same host.
func nextPage(pg pageInfo) string {
	cur, err := url.Parse(pg.URL)
	if err != nil || calendarLike(cur) {
		return ""
	}
	sameHost := func(h string) bool {
		u, err := url.Parse(h)
		return err == nil && u.Hostname() == cur.Hostname() && strip(h) != strip(pg.URL) && !calendarLike(u)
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
			if sameHost(l.Href) && canon(l.Href) == want {
				return l.Href
			}
		}
	}
	return ""
}

// successor: address of the following page by page number in the form of canon, or "".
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
			return canon(v.String())
		}
	}
	// First page without a number: the following page carries page=2 or /page/2.
	for _, re := range []*regexp.Regexp{pathPageRe, pathNumRe} {
		if m := re.FindStringSubmatch(u.Path); m != nil {
			n, _ := strconv.Atoi(m[2])
			v := *u
			v.Path = m[1] + strconv.Itoa(n+1)
			if strings.HasSuffix(u.Path, "/") {
				v.Path += "/"
			}
			return canon(v.String())
		}
	}
	return ""
}

// canon: address without fragment, parameters sorted – pages link parameters in any order.
func canon(h string) string {
	u, err := url.Parse(h)
	if err != nil {
		return h
	}
	u.Fragment = ""
	u.RawFragment = ""
	u.RawQuery = u.Query().Encode()
	return u.String()
}

// Calendars and event lists: "next" leads endlessly into the future there (F-D10).
var (
	calendarWords = []string{"calendar", "kalender", "termine", "events", "veranstaltungen", "agenda"}
	datePathRe    = regexp.MustCompile(`/(19|20)\d\d/(0?[1-9]|1[0-2])(/|$)`)
)

func calendarLike(u *url.URL) bool {
	lp := strings.ToLower(u.Path)
	for _, w := range calendarWords {
		if strings.Contains(lp, w) {
			return true
		}
	}
	for k := range u.Query() {
		switch strings.ToLower(k) {
		case "date", "datum", "month", "monat", "year", "jahr", "day", "week", "woche":
			return true
		}
	}
	return datePathRe.MatchString(lp)
}

// runLength: length of a paging run, geometric with mean mean, at least 1.
func runLength(rng *rand.Rand, mean float64) int {
	n := 1
	for n < defaults.PageMax && rng.Float64() < 1-1/mean {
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
