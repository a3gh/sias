package extension

import (
	"crypto/sha256"
	"fmt"
	"regexp"
	"sort"
	"strings"
	"testing"

	"sias/internal/bridge"
)

// Extension revision that BUILD belongs to. Brave keeps the old script until sias reloads the
// extension, and sias only does that when the BUILD number changed. On 11.12.2026 it got stuck:
// new tabs and Maps trips were installed but had no effect in the real Brave.
const (
	standBuild = "40"
	standHash  = "059cb0756ac0ab87"
)

func TestBuildErhoeht(t *testing.T) {
	fs, names, err := Files()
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
	if string(m[1]) != standBuild || hash != standHash {
		t.Fatalf("Erweiterung geändert: BUILD in background.js erhöhen (jetzt %s, zuletzt %s), dann hier standBuild = %q und standHash = %q eintragen", m[1], standBuild, m[1], hash)
	}
}
