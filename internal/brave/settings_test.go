package brave

import (
	"bytes"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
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
		"profile":{"cookie_controls_mode":1,"name":"Personal","content_settings":{"exceptions":{
			"fingerprintingV2":{"*,*":{"last_modified":"1","setting":3}},
			"braveShields":{"example.org,*":{"setting":2}},
			"cookies":{"*,https://example.org/*":{"setting":2}}}}},
		"extensions":{"settings":{
			"aaa":{"location":1,"manifest":{"name":"uBlock"}},
			"web":{"location":5,"manifest":{"name":"Web Store"}}}}}`)
	n := parse(t, `{"brave":{"debounce":{"enabled":false}},"profile":{"cookie_controls_mode":1.0,"name":"Freizeit","content_settings":{"exceptions":{
			"trackers":{"*,*":{"setting":1}}}}},
		"enable_do_not_track":true,
		"extensions":{"settings":{"sias":{"location":4}}}}`)
	d := compare(u, n)
	keys := map[string]bool{}
	for _, x := range d {
		keys[x.Key] = true
	}
	if len(d) != 5 || !keys["Shields fingerprintingV2 *,*"] || !keys["Shields trackers *,*"] || !keys["brave.de_amp.enabled"] || !keys["enable_do_not_track"] || !keys["aaa (uBlock)"] {
		t.Fatalf("Abweichungen: %v", d)
	}
	if !applySettings(u, n) {
		t.Fatal("nichts übernommen")
	}
	if get(n, "brave.de_amp.enabled") != false || get(n, "enable_do_not_track") != nil {
		t.Fatalf("falsch übernommen: %v", n)
	}
	if fmt.Sprint(get(n, "profile.content_settings.exceptions.fingerprintingV2")) != "map[*,*:map[last_modified:1 setting:3]]" ||
		len(get(n, "profile.content_settings.exceptions.trackers").(map[string]any)) != 0 ||
		get(n, "profile.content_settings.exceptions.braveShields") != nil {
		t.Fatalf("Shields falsch übernommen: %v", get(n, "profile.content_settings"))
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
	if UserDir(profs, "Profile 1", []string{"Profile 1"}, "") != "Default" {
		t.Fatal("Rausch-Profil als Nutzerprofil")
	}
	if UserDir(profs, "Profile 2", []string{"Profile 1"}, "") != "Default" {
		t.Fatal("Default hat Vorrang vor einem weiteren eigenen Profil")
	}
	noDefault := []Profile{{Dir: "Profile 1"}, {Dir: "Profile 2"}, {Dir: "Profile 3"}}
	if UserDir(noDefault, "Profile 3", []string{"Profile 1"}, "") != "Profile 3" {
		t.Fatal("ohne Default: zuletzt genutztes ignoriert")
	}
	if UserDir(noDefault, "Profile 1", []string{"Profile 1"}, "") != "Profile 2" {
		t.Fatal("ohne Default: Rausch-Profil als Nutzerprofil")
	}
	// Eingestelltes Profil (sias profiles echt) vor Default; ein Rausch-Profil oder ein fehlender
	// Ordner zählt nicht.
	if UserDir(profs, "Profile 1", []string{"Profile 1"}, "Profile 2") != "Profile 2" {
		t.Fatal("eingestelltes Profil übergangen")
	}
	if UserDir(profs, "Profile 1", []string{"Profile 1"}, "Profile 1") != "Default" {
		t.Fatal("Rausch-Profil als eingestelltes Profil")
	}
	if UserDir(profs, "Profile 1", []string{"Profile 1"}, "Profile 9") != "Default" {
		t.Fatal("fehlendes eingestelltes Profil")
	}
	if RealProfile("") != "Default" || RealProfile("Profile 2") != "Profile 2" {
		t.Fatal("RealProfile")
	}
}

func TestNoiseDirs(t *testing.T) {
	dd := t.TempDir()
	write := func(dir, prefs string) {
		if err := os.MkdirAll(filepath.Join(dd, dir), 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(dd, dir, "Preferences"), []byte(prefs), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	write("Profile 1", `{"extensions":{"settings":{"abc":{"disable_reasons":1}}}}`)
	write("Profile 2", `{"extensions":{"settings":{"xyz":{}}}}`)
	write("Profile 3", `{"extensions":{"settings":{"abc":{}}}}`)
	profs := []Profile{{Dir: "Profile 1", Name: "Freizeit"}, {Dir: "Profile 2", Name: "Lesen"}, {Dir: "Profile 3", Name: "Eigenes"}}
	got := NoiseDirs(dd, profs, map[string]bool{"Freizeit": true, "Lesen": true}, "abc")
	if len(got) != 1 || got[0] != "Profile 1" {
		t.Fatalf("Rausch-Profile = %v, erwartet nur Profile 1 (Name und Erweiterung, auch deaktiviert)", got)
	}
}

func TestSetLanguages(t *testing.T) {
	dd := t.TempDir()
	dir := filepath.Join(dd, "Profile 1")
	if err := os.MkdirAll(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	prefs := filepath.Join(dir, "Preferences")
	if err := os.WriteFile(prefs, []byte(`{"intl":{"selected_languages":"en-US,en"},"x":12345678901234567890}`), 0o600); err != nil {
		t.Fatal(err)
	}
	d, err := CompareLanguages(dd, "Profile 1", "ar,de-DE,de,en")
	if err != nil || len(d) != 2 {
		t.Fatalf("Abweichungen %v, %v", d, err)
	}
	if n, err := SetLanguages(dd, map[string]string{"Profile 1": "ar,de-DE,de,en"}); n != 1 || err != nil {
		t.Fatalf("SetLanguages %d, %v", n, err)
	}
	if d, _ := CompareLanguages(dd, "Profile 1", "ar,de-DE,de,en"); len(d) != 0 {
		t.Fatalf("danach noch %v", d)
	}
	b, _ := os.ReadFile(prefs)
	if !strings.Contains(string(b), "12345678901234567890") {
		t.Fatalf("andere Werte verändert: %s", b)
	}
	if n, _ := SetLanguages(dd, map[string]string{"Profile 1": "ar,de-DE,de,en"}); n != 0 {
		t.Fatal("unveränderte Datei erneut geschrieben")
	}
}

func TestHasExtension(t *testing.T) {
	dd := t.TempDir()
	for dir, prefs := range map[string]string{
		"a": `{"extensions":{"settings":{"x":{"location":4}}}}`,
		"b": `{"extensions":{"settings":{"x":{"location":4,"disable_reasons":[1]}}}}`,
		"c": `{"extensions":{"settings":{"x":{"location":4,"disable_reasons":0}}}}`,
		"d": `{}`,
	} {
		_ = os.MkdirAll(filepath.Join(dd, dir), 0o700)
		_ = os.WriteFile(filepath.Join(dd, dir, "Preferences"), []byte(prefs), 0o600)
	}
	for dir, want := range map[string]bool{"a": true, "b": false, "c": true, "d": false} {
		if got := HasExtension(dd, dir, "x"); got != want {
			t.Errorf("%s: %v", dir, got)
		}
	}
}
