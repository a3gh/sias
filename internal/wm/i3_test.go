package wm

import (
	"os"
	"path/filepath"
	"testing"
)

func TestRuleTitle(t *testing.T) {
	if got := TitleRegex("Reading Helper"); got != "^Reading Helper" {
		t.Fatalf("Standardtitel verändert: %q", got)
	}
	if got := TitleRegex("Q.T. Notes!"); got != `^Q\.T\. Notes!` {
		t.Fatalf("%q", got)
	}
	f := filepath.Join(t.TempDir(), "config")
	for _, title := range []string{"Reading Helper", "Q.T. Notes"} {
		os.WriteFile(f, []byte("# x\n"+RuleSnippet(title)+"\n"), 0o600)
		if !RuleInstalled(f, title) {
			t.Errorf("%q: Regel aus RuleSnippet nicht erkannt", title)
		}
	}
	os.WriteFile(f, []byte(`for_window [class="Brave-browser" title="^Reading Helper"] move scratchpad
no_focus [class="Brave-browser" title="^Reading Helper"]
`), 0o600)
	if !RuleInstalled(f, "Reading Helper") {
		t.Error("bestehende Regel nicht erkannt")
	}
}
