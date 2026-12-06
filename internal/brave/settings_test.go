package brave

import (
	"bytes"
	"encoding/json"
	"testing"
)

func parse(t *testing.T, s string) map[string]any {
	t.Helper()
	d := json.NewDecoder(bytes.NewReader([]byte(s)))
	d.UseNumber()
	var m map[string]any
	if err := d.Decode(&m); err != nil {
		t.Fatal(err)
	}
	return m
}

func TestCompareAndApply(t *testing.T) {
	u := parse(t, `{"brave":{"de_amp":{"enabled":false},"debounce":{"enabled":false}},
		"profile":{"cookie_controls_mode":1,"name":"Personal"},
		"extensions":{"settings":{
			"aaa":{"location":1,"manifest":{"name":"uBlock"}},
			"web":{"location":5,"manifest":{"name":"Web Store"}}}}}`)
	n := parse(t, `{"brave":{"debounce":{"enabled":false}},"profile":{"cookie_controls_mode":1.0,"name":"Freizeit"},
		"enable_do_not_track":true,
		"extensions":{"settings":{"sias":{"location":4}}}}`)
	d := compare(u, n)
	keys := map[string]bool{}
	for _, x := range d {
		keys[x.Key] = true
	}
	if len(d) != 3 || !keys["brave.de_amp.enabled"] || !keys["enable_do_not_track"] || !keys["aaa (uBlock)"] {
		t.Fatalf("Abweichungen: %v", d)
	}
	if !applySettings(u, n) {
		t.Fatal("nichts übernommen")
	}
	if get(n, "brave.de_amp.enabled") != false || get(n, "enable_do_not_track") != nil {
		t.Fatalf("falsch übernommen: %v", n)
	}
	if get(n, "profile.name") != "Freizeit" || get(n, "extensions.settings.sias") == nil {
		t.Fatal("fremde Einstellungen verändert")
	}
	if d := compare(u, n); len(d) != 1 || !d[0].Extension {
		t.Fatalf("nach Übernahme noch: %v", d)
	}
	if applySettings(u, n) {
		t.Fatal("zweite Übernahme ändert erneut")
	}
}

func TestUserDir(t *testing.T) {
	profs := []Profile{{Dir: "Profile 1"}, {Dir: "Default"}, {Dir: "Profile 2"}}
	if UserDir(profs, "Profile 1", []string{"Profile 1"}) != "Default" {
		t.Fatal("Rausch-Profil als Nutzerprofil")
	}
	if UserDir(profs, "Profile 2", []string{"Profile 1"}) != "Profile 2" {
		t.Fatal("zuletzt genutztes ignoriert")
	}
}
