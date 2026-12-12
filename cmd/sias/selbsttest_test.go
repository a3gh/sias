package main

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

// fehlend zählt nur Commits, die das Programm ändern.
func TestFehlend(t *testing.T) {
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
	alt := commit("a.go")
	doku := commit("README.md")
	test := commit("internal/x_test.go")
	neu := commit("internal/b.go")
	sub := filepath.Join(d, "internal") // wie der Aufruf aus einem Unterordner
	for _, c := range []struct {
		rev, head string
		want      int
	}{{alt, alt, 0}, {alt, "", 0}, {alt, doku, 0}, {alt, test, 0}, {alt, neu, 1}, {neu, alt, -1}, {strings.Repeat("a", 40), neu, -1}} {
		if got := fehlend(sub, c.rev, c.head); got != c.want {
			t.Errorf("fehlend(%.7s, %.7s) = %d, erwartet %d", c.rev, c.head, got, c.want)
		}
	}
}
