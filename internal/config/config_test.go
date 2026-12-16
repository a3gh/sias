package config

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// isolate points file, state and environment at empty places.
func isolate(t *testing.T) string {
	t.Helper()
	d := t.TempDir()
	p := filepath.Join(d, "cfg", "config.toml")
	t.Setenv("SIAS_CONFIG", p)
	t.Setenv("XDG_STATE_HOME", filepath.Join(d, "state"))
	t.Setenv("SIAS_BRAVE", "")
	t.Setenv("SIAS_BRAVE_DATA", "")
	return p
}

func TestNoFileIsDefault(t *testing.T) {
	isolate(t)
	l, err := Load()
	if err != nil {
		t.Fatal(err)
	}
	if l.Exists || l.Config != Default() {
		t.Fatalf("ohne Datei: %+v", l)
	}
	for k, o := range l.Origin {
		if o != FromDefault {
			t.Errorf("%s: Herkunft %s", k, o)
		}
	}
}

func TestEveryKeyHasAFieldAndDefaultIsValid(t *testing.T) {
	isolate(t)
	l, err := parse(Template())
	if err != nil {
		t.Fatalf("Vorlage ungültig: %v", err)
	}
	if l.Config != Default() {
		t.Fatalf("Vorlage ändert Werte: %+v", l.Config)
	}
	// Uncommented, the template sets every key to its default – and every key must decode.
	var b strings.Builder
	for _, line := range strings.Split(Template(), "\n") {
		for _, k := range Keys {
			if strings.HasPrefix(line, "# "+k.field()+" = ") {
				line = strings.TrimPrefix(line, "# ")
			}
		}
		b.WriteString(line + "\n")
	}
	l, err = parse(b.String())
	if err != nil {
		t.Fatalf("ausgefüllte Vorlage: %v", err)
	}
	for _, k := range Keys {
		if l.Origin[k.Name] != FromFile {
			t.Errorf("%s wird nicht aus der Datei gelesen", k.Name)
		}
	}
	if l.Config != Default() {
		t.Fatalf("ausgefüllte Vorlage: %+v", l.Config)
	}
}

func TestErrors(t *testing.T) {
	for _, tc := range []struct{ text, want string }{
		{"[budget]\nday_mb = 0\n", "budget.day_mb"},
		{"[guard]\nbattery_factor = 1.5\n", "guard.battery_factor"},
		{"[guard]\nmin_battery = 101\n", "guard.min_battery"},
		{"[browser]\nreal_profil = \"x\"\n", "unbekannte Einstellung browser.real_profil"},
		{"[budgets]\nday_mb = 5\n", "unbekannte Einstellung"},
		{"[budget\n", ""},
	} {
		if _, err := parse(tc.text); err == nil || !strings.Contains(err.Error(), tc.want) {
			t.Errorf("%q: Fehler %v, erwartet %q", tc.text, err, tc.want)
		}
	}
}

func TestSetKeepsComments(t *testing.T) {
	p := isolate(t)
	start := "# meine Notiz\n[budget]\n# Tag\nday_mb = 500 # knapp\n\n[guard]\nmin_battery = 40\n"
	if err := os.MkdirAll(filepath.Dir(p), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(p, []byte(start), 0o600); err != nil {
		t.Fatal(err)
	}
	steps := []struct {
		key  string
		val  *string
		want string
	}{
		{"budget.day_mb", ptr("800"), "# meine Notiz\n[budget]\n# Tag\nday_mb = 800\n\n[guard]\nmin_battery = 40\n"},
		{"budget.month_mb", ptr("9000"), "# meine Notiz\n[budget]\n# Tag\nday_mb = 800\nmonth_mb = 9000\n\n[guard]\nmin_battery = 40\n"},
		{"browser.real_profile", ptr(`Profile "3"`), "# meine Notiz\n[budget]\n# Tag\nday_mb = 800\nmonth_mb = 9000\n\n[guard]\nmin_battery = 40\n\n[browser]\nreal_profile = \"Profile \\\"3\\\"\"\n"},
		{"guard.min_battery", nil, "# meine Notiz\n[budget]\n# Tag\nday_mb = 800\nmonth_mb = 9000\n\n[guard]\n\n[browser]\nreal_profile = \"Profile \\\"3\\\"\"\n"},
		{"guard.battery_factor", ptr("0,25"), "# meine Notiz\n[budget]\n# Tag\nday_mb = 800\nmonth_mb = 9000\n\n[guard]\nbattery_factor = 0.25\n\n[browser]\nreal_profile = \"Profile \\\"3\\\"\"\n"},
	}
	for _, s := range steps {
		var err error
		if s.val == nil {
			err = Unset(s.key)
		} else {
			err = Set(s.key, *s.val)
		}
		if err != nil {
			t.Fatalf("%s: %v", s.key, err)
		}
		b, _ := os.ReadFile(p)
		if string(b) != s.want {
			t.Fatalf("nach %s:\n%s\nerwartet:\n%s", s.key, b, s.want)
		}
	}
	l, err := Load()
	if err != nil {
		t.Fatal(err)
	}
	if l.Browser.RealProfile != `Profile "3"` || l.Budget.DayMB != 800 || l.Guard.MinBattery != Default().Guard.MinBattery {
		t.Fatalf("gelesen: %+v", l.Config)
	}
}

func TestSetRejects(t *testing.T) {
	p := isolate(t)
	for _, c := range [][2]string{{"budget.day_mb", "viel"}, {"budget.day_mb", "-1"}, {"guard.load", "1"}} {
		if err := Set(c[0], c[1]); err == nil {
			t.Errorf("%s = %s angenommen", c[0], c[1])
		}
	}
	if _, err := os.Stat(p); err == nil {
		t.Fatal("abgelehnte Werte haben die Datei angelegt")
	}
	// A broken file is not touched.
	os.MkdirAll(filepath.Dir(p), 0o700)
	os.WriteFile(p, []byte("[budget\n"), 0o600)
	if err := Set("budget.day_mb", "5"); err == nil {
		t.Fatal("fehlerhafte Datei überschrieben")
	}
	if b, _ := os.ReadFile(p); string(b) != "[budget\n" {
		t.Fatalf("Datei geändert: %q", b)
	}
}

func TestPrecedence(t *testing.T) {
	p := isolate(t)
	sd := filepath.Join(os.Getenv("XDG_STATE_HOME"), "sias")
	os.MkdirAll(sd, 0o700)
	os.WriteFile(filepath.Join(sd, "state.json"), []byte(`{"echtes_profil":"Profile 7","budget_day_mb":123}`), 0o600)
	l, err := Load()
	if err != nil {
		t.Fatal(err)
	}
	if l.Browser.RealProfile != "Profile 7" || l.Origin["browser.real_profile"] != FromState || l.Budget.DayMB != 123 {
		t.Fatalf("Zustand nicht übernommen: %+v %v", l.Config, l.Origin)
	}
	os.MkdirAll(filepath.Dir(p), 0o700)
	os.WriteFile(p, []byte("[browser]\nreal_profile = \"Profile 2\"\ndata_dir = \"/a\"\n"), 0o600)
	t.Setenv("SIAS_BRAVE_DATA", "/b")
	l, err = Load()
	if err != nil {
		t.Fatal(err)
	}
	if l.Browser.RealProfile != "Profile 2" || l.Origin["browser.real_profile"] != FromFile {
		t.Fatalf("Datei vor Zustand: %+v", l.Config)
	}
	if l.Browser.DataDir != "/b" || l.Origin["browser.data_dir"] != FromEnv {
		t.Fatalf("Umgebung vor Datei: %+v", l.Config)
	}
	if l.Budget.DayMB != 123 || l.Origin["budget.day_mb"] != FromState {
		t.Fatalf("Budget aus dem Zustand: %+v", l.Config)
	}
}

func ptr(s string) *string { return &s }

func TestBrokenFileKeepsDefaultsAndEnv(t *testing.T) {
	p := isolate(t)
	os.MkdirAll(filepath.Dir(p), 0o700)
	os.WriteFile(p, []byte("[budget]\nday_mb = -5\n"), 0o600)
	t.Setenv("SIAS_BRAVE_DATA", "/x")
	l, err := Load()
	if err == nil {
		t.Fatal("kein Fehler")
	}
	if l.Budget != Default().Budget || l.Browser.DataDir != "/x" || l.Origin["budget.day_mb"] != FromDefault {
		t.Fatalf("Rückfall: %+v %v", l.Config, l.Origin)
	}
	bak, err := Reset()
	if err != nil || bak == "" {
		t.Fatalf("Reset: %q %v", bak, err)
	}
	if b, _ := os.ReadFile(bak); string(b) != "[budget]\nday_mb = -5\n" {
		t.Fatalf("Sicherung: %q", b)
	}
	if _, err := Load(); err != nil {
		t.Fatal(err)
	}
	if bak, err := Reset(); bak != "" || err != nil {
		t.Fatalf("Reset ohne Datei: %q %v", bak, err)
	}
}

func TestParseSize(t *testing.T) {
	if w, h, err := ParseSize(" 1440X900 "); err != nil || w != 1440 || h != 900 {
		t.Errorf("1440x900: %d %d %v", w, h, err)
	}
	for _, s := range []string{"", "1440", "640x480", "5000x3000", "axb"} {
		if _, _, err := ParseSize(s); err == nil {
			t.Errorf("%q accepted", s)
		}
	}
}
