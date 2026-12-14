package main

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

// missingCommits only counts commits that change the program.
func TestMissingCommits(t *testing.T) {
	d := t.TempDir()
	git := func(args ...string) string {
		t.Helper()
		cmd := exec.Command("git", append([]string{"-C", d, "-c", "user.name=t", "-c", "user.email=t@example.org", "-c", "commit.gpgsign=false"}, args...)...)
		out, err := cmd.CombinedOutput()
		if err != nil {
			t.Fatalf("git %v: %v %s", args, err, out)
		}
		return strings.TrimSpace(string(out))
	}
	commit := func(name string) string {
		t.Helper()
		p := filepath.Join(d, name)
		_ = os.MkdirAll(filepath.Dir(p), 0o755)
		if err := os.WriteFile(p, []byte(name), 0o644); err != nil {
			t.Fatal(err)
		}
		git("add", "-A")
		git("commit", "-qm", name)
		return git("rev-parse", "HEAD")
	}
	git("init", "-q")
	old := commit("a.go")
	docs := commit("README.md")
	test := commit("internal/x_test.go")
	fresh := commit("internal/b.go")
	sub := filepath.Join(d, "internal") // like a call from a subfolder
	for _, c := range []struct {
		rev, head string
		want      int
	}{{old, old, 0}, {old, "", 0}, {old, docs, 0}, {old, test, 0}, {old, fresh, 1}, {fresh, old, -1}, {strings.Repeat("a", 40), fresh, -1}} {
		if got := missingCommits(sub, c.rev, c.head); got != c.want {
			t.Errorf("fehlend(%.7s, %.7s) = %d, erwartet %d", c.rev, c.head, got, c.want)
		}
	}
}

// popupExceptions counts the popup exceptions in Preferences (selbsttest and spuren).
func TestPopupExceptions(t *testing.T) {
	dir := t.TempDir()
	if _, err := popupExceptions(dir); err == nil {
		t.Error("fehlende Preferences ohne Fehler")
	}
	for want, prefs := range map[int]string{
		0: `{"profile":{"content_settings":{"exceptions":{}}}}`,
		2: `{"profile":{"content_settings":{"exceptions":{"popups":{"https://a.example:443,*":{"setting":1},"https://b.example:443,*":{"setting":1}}}}}}`,
	} {
		if err := os.WriteFile(filepath.Join(dir, "Preferences"), []byte(prefs), 0o600); err != nil {
			t.Fatal(err)
		}
		if n, err := popupExceptions(dir); err != nil || n != want {
			t.Errorf("%d erwartet: %d, %v", want, n, err)
		}
	}
}
