package extension

import (
	"bytes"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"regexp"
	"sias/internal/identity"
	"sort"
	"strings"
	"testing"

	"sias/internal/bridge"
)

// Extension revision that BUILD belongs to. Brave keeps the old script until sias reloads the
// extension, and sias only does that when the BUILD number changed. On 11.12.2026 it got stuck:
// new tabs and Maps trips were installed but had no effect in the real Brave.
const (
	wantBuild = "40"
	wantHash  = "059cb0756ac0ab87"
)

func TestBuildRaised(t *testing.T) {
	fs, names, err := Raw()
	if err != nil {
		t.Fatal(err)
	}
	m := regexp.MustCompile(`(?m)^const BUILD = (\d+);`).FindSubmatch(fs["background.js"])
	if m == nil {
		t.Fatal("BUILD nicht gefunden")
	}
	if string(m[1]) != fmt.Sprint(bridge.ExtensionBuild) {
		t.Fatalf("BUILD %s in background.js, aber bridge.ExtensionBuild = %d", m[1], bridge.ExtensionBuild)
	}
	names = append([]string(nil), names...)
	sort.Strings(names)
	h := sha256.New()
	for _, n := range names {
		if strings.HasSuffix(n, ".go") {
			continue
		}
		fmt.Fprintf(h, "%s\n%d\n", n, len(fs[n]))
		h.Write(fs[n])
	}
	hash := fmt.Sprintf("%x", h.Sum(nil))[:16]
	if string(m[1]) != wantBuild || hash != wantHash {
		t.Fatalf("Erweiterung geändert: BUILD in background.js erhöhen (jetzt %s, zuletzt %s), dann hier standBuild = %q und standHash = %q eintragen", m[1], wantBuild, m[1], hash)
	}
}

// With the default identity the rendered extension is the one in the repo – an existing
// installation sees no change and needs no reload.
func TestRenderDefaultIsRaw(t *testing.T) {
	raw, names, err := Raw()
	if err != nil {
		t.Fatal(err)
	}
	got, _, err := Render(identity.Default)
	if err != nil {
		t.Fatal(err)
	}
	for _, n := range names {
		if !bytes.Equal(raw[n], got[n]) {
			t.Errorf("%s weicht ab", n)
		}
	}
	if fs, _, _ := Files(); !bytes.Equal(fs["background.js"], raw["background.js"]) {
		t.Error("Files ohne identity.json ist nicht die Fassung im Repo")
	}
}

func TestRenderNewIdentity(t *testing.T) {
	id, err := identity.Generate()
	if err != nil {
		t.Fatal(err)
	}
	fs, _, err := Render(id)
	if err != nil {
		t.Fatal(err)
	}
	d := identity.Default
	for n, b := range fs {
		for _, old := range []string{d.Key, d.HostName, d.Name, d.ExtensionID} {
			if bytes.Contains(b, []byte(old)) {
				t.Errorf("%s enthält noch %q", n, old)
			}
		}
	}
	var m struct{ Name, Description, Key string }
	if err := json.Unmarshal(fs["manifest.json"], &m); err != nil {
		t.Fatal(err)
	}
	if m.Name != id.Name || m.Key != id.Key || m.Description != id.Description {
		t.Fatalf("manifest: %+v", m)
	}
	if !bytes.Contains(fs["background.js"], []byte(`const HOST = "`+id.HostName+`";`)) {
		t.Fatal("HOST nicht ersetzt")
	}
	if !bytes.Contains(fs["park.html"], []byte("<title>"+id.Name+"</title>")) {
		t.Fatal("Titel nicht ersetzt")
	}
}
