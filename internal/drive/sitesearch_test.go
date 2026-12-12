package drive

import (
	"net/url"
	"testing"

	"sias/internal/safety"
)

func TestSiteSearchURL(t *testing.T) {
	_, f, _ := setup(t)
	cases := map[string]string{
		"https://www.youtube.com/":                    "https://www.youtube.com/results?search_query=krunker+tipps",
		"https://de.wikipedia.org/wiki/Spiel":         "https://de.wikipedia.org/w/index.php?search=krunker+tipps",
		"https://uncharted.fandom.com/wiki/X":         "https://uncharted.fandom.com/wiki/Special:Search?query=krunker+tipps",
		"https://www.reddit.com/r/WebGames/comments/": "https://www.reddit.com/r/WebGames/search/?q=krunker+tipps&restrict_sr=1",
		"https://www.reddit.com/":                     "https://www.reddit.com/search/?q=krunker+tipps",
		"https://www.heise.de/":                       "",
	}
	for in, want := range cases {
		u, _ := url.Parse(in)
		got := siteSearchURL(u, "krunker tipps")
		if got != want {
			t.Errorf("%s → %q, erwartet %q", in, got, want)
		}
		if got != "" && f.CheckURL(got) != nil {
			t.Errorf("Safety sperrt %s: %v", got, f.CheckURL(got))
		}
	}
	yt, _ := url.Parse("https://www.youtube.com/")
	w, _ := url.Parse("https://www.youtube.com/watch?v=1")
	if !searchFirst(yt) || searchFirst(w) {
		t.Error("searchFirst")
	}
}

func TestVariantOf(t *testing.T) {
	cases := []struct {
		a, b string
		want bool
	}{
		{"https://www.reddit.com/r/x/comments/1/a/?tl=it", "https://www.reddit.com/r/x/comments/1/a/", true},
		{"https://www.reddit.com/r/x/comments/1/a/?tl=it", "https://www.reddit.com/r/x/comments/1/a/?tl=de", true},
		{"https://www.youtube.com/watch?v=B", "https://www.youtube.com/watch?v=A", false},
		{"https://www.youtube.com/watch?v=A&t=30s", "https://www.youtube.com/watch?v=A", true},
		{"https://forum.example/t?page=2", "https://forum.example/t", false},
		{"https://a.example/x", "https://b.example/x", false},
	}
	for _, c := range cases {
		if got := variantOf(c.a, c.b); got != c.want {
			t.Errorf("variantOf(%s, %s) = %v", c.a, c.b, got)
		}
	}
	// Auf einer Videoseite bleiben Empfehlungen wählbar, Übersetzungen nicht.
	p, f, rng := setup(t)
	pg := pageInfo{Page: safety.Page{URL: "https://www.youtube.com/watch?v=A"}, Links: []link{
		{"https://www.youtube.com/watch?v=A&t=10s", "Kapitel", "", ""},
		{"https://www.youtube.com/watch?v=B", "Nächstes Video über Browsergames", "", ""},
	}}
	for i := 0; i < 100; i++ {
		if got := chooseLink(rng, p, -1, f, pg, false); got != "https://www.youtube.com/watch?v=B" {
			t.Fatalf("gewählt: %q", got)
		}
	}
}

func TestNavWeight(t *testing.T) {
	cases := []struct {
		href, cur string
		want      float64
	}{
		{"https://www.youtube.com/", "https://www.youtube.com/results?search_query=x", 0.15},
		{"https://www.youtube.com/watch?v=1", "https://www.youtube.com/results?search_query=x", 3},
		{"https://www.reddit.com/r/pcgaming/", "https://www.reddit.com/r/pcgaming/comments/1/x/", 0.3},
		{"https://www.reddit.com/r/pcgaming/comments/2/y/", "https://www.reddit.com/r/pcgaming/", 1},
		{"https://other.example/", "https://www.reddit.com/r/pcgaming/", 1},
	}
	for _, c := range cases {
		if got := navWeight(c.href, c.cur); got != c.want {
			t.Errorf("%s von %s: %v, erwartet %v", c.href, c.cur, got, c.want)
		}
	}
}
