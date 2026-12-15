package drive

import "testing"

func TestSeedVerdict(t *testing.T) {
	for st, want := range map[string]string{
		"ok (42 Links)": "ok", "ok (12 Links, weitergeleitet auf x.de)": "ok",
		"FEHLERSEITE (nicht erreichbar …)": "hard", `SPERRSEITE ("Access denied")`: "hard",
		"LEER (kein Titel, keine Links)": "hard", "vom Filter gesperrt: x": "hard",
		"ZUSTIMMEN ODER ABO – …": "hard", "CAPTCHA (cloudflare, nach 12 s noch da)": "soft",
		"KAUM LINKS (3) – …": "soft", "Rate-Limit – übersprungen": "soft", "Fehler: timeout": "soft",
	} {
		if got := SeedVerdict(st); got != want {
			t.Errorf("%q: %s statt %s", st, got, want)
		}
	}
}
