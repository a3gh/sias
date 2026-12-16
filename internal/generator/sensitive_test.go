package generator

import (
	"testing"

	"sias/internal/basis"
)

func TestSensitive(t *testing.T) {
	cases := map[string]string{
		"Kirchenmusik":   "religion",
		"Islam":          "religion",
		"Menschenrechte": "politik",
		"Wahlen":         "politik",
		"Depressionen":   "gesundheit",
		"Kinderwunsch":   "gesundheit",
		"Queer Cinema":   "sexualitaet",
		"non-binary":     "sexualitaet",
		"Coming-out":     "sexualitaet",
		"CSD":            "sexualitaet",
		"Waffenschein":   "waffen",
		"Cannabis":       "drogen",
		"Tor-Browser":    "politik",
		"الإسلام":        "religion",
		"اسلام":          "religion", // without hamza
		"للإسلام":        "religion",
		"حقوق الإنسان":   "politik",
		"والسياسة":       "politik",
		"اكتئاب":         "gesundheit",
		"المخدرات":       "drogen",
	}
	for kw, want := range cases {
		hits := Sensitive([]string{kw})
		if len(hits) != 1 || hits[0].Topic != want {
			t.Errorf("%q: %+v, want %s", kw, hits, want)
		}
	}
	// Harmless keywords must not warn (false alarms make the warning worthless).
	for _, kw := range []string{"Kochen", "Messer schleifen", "Grillen", "Pilze sammeln", "Union Berlin",
		"Game-Demo", "Christbaum", "Video konvertieren", "Gesundheit", "Fitness", "Suchmaschinen",
		"Transport", "Gunst", "Partyrezepte", "Auswahl", "Glas", "Sticker",
		"طبخ", "كرة القدم", "السفر", "مدينة", "بدين", "التصوير"} {
		if hits := Sensitive([]string{kw}); len(hits) > 0 {
			t.Errorf("%q warns: %+v", kw, hits)
		}
	}
	// Paths of harvested pages: harmless ones must not warn either.
	for _, pg := range []string{"chefkoch.de/rezept/waffeln/", "example.com/platform-agnostic", "example.com/database-migrations",
		"example.com/migration-guide/", "pkg.go.dev/std", "example.com/garden/weeds", "example.com/photo-shooting/",
		"example.de/sie-suchten", "example.de/sektempfang", "example.com/trans-fat", "example.com/shooting-stars"} {
		if hits := SensitiveDraft(nil, []string{pg}); len(hits) > 0 {
			t.Errorf("page %q warns: %+v", pg, hits)
		}
	}
	h := Sensitive([]string{"Fotografie", "Islam", "Angeln", "Cannabis"})
	if len(h) != 2 || h[0].Topic != "drogen" || h[1].Topic != "religion" || h[1].Keywords[0] != "Islam" {
		t.Errorf("mixed: %+v", h)
	}
}

// The pages of the catalogue and of regions.toml must not warn: only harvested pages may.
func TestSensitiveCatalog(t *testing.T) {
	k, err := basis.LoadCatalog()
	if err != nil {
		t.Fatal(err)
	}
	var pages []string
	for _, c := range k.Categories {
		pages = append(append(pages, c.Pages...), c.DetectDomains...)
	}
	for _, r := range regions {
		for _, ps := range r.Pages {
			pages = append(pages, ps...)
		}
	}
	if len(pages) < 300 {
		t.Fatalf("only %d pages", len(pages))
	}
	if h := SensitiveDraft(nil, pages); len(h) > 0 {
		t.Errorf("catalogue pages warn: %+v", h)
	}
	h := SensitiveDraft([]string{"Geschichte"}, []string{"www.example.org/forum", "islamportal.example/", "example.net/thema/kirchenmusik"})
	if len(h) != 1 || h[0].Topic != "religion" || len(h[0].Pages) != 2 || len(h[0].Keywords) != 0 {
		t.Errorf("pages: %+v", h)
	}
}
