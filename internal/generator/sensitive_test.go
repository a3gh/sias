package generator

import "testing"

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
		"Sportschützen":  "waffen",
		"Cannabis":       "drogen",
		"Tor-Browser":    "politik",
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
		"Transport", "Gunst", "Partyrezepte", "Auswahl", "Glas", "Sticker"} {
		if hits := Sensitive([]string{kw}); len(hits) > 0 {
			t.Errorf("%q warns: %+v", kw, hits)
		}
	}
	h := Sensitive([]string{"Fotografie", "Islam", "Angeln", "Cannabis"})
	if len(h) != 2 || h[0].Topic != "drogen" || h[1].Topic != "religion" || h[1].Keywords[0] != "Islam" {
		t.Errorf("mixed: %+v", h)
	}
}
