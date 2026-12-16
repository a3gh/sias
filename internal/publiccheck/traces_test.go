package publiccheck

import (
	"bufio"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
)

// privatePaths are still in the working tree but do not belong to the public repo (they hold the
// developer's own decisions, measurements and personas). They are skipped; with SIAS_PUBLIC=1
// (check of the tree that is about to be published) their mere presence is an error.
var privatePaths = []string{
	"PFLICHTENHEFT.md",
	"OPEN-SOURCE.md",
	"PERSONA-GENERATOR.md",
	"personas/",
}

// Generic rules: they name no concrete value, so the test itself leaks nothing.
var (
	homePath = regexp.MustCompile(`/home/([A-Za-z0-9._-]+)/`)
	email    = regexp.MustCompile(`[A-Za-z0-9._%+-]+@([A-Za-z0-9-]+\.)+[a-z]{2,}`)
	// Only in prose (docs, persona files): concrete monitor outputs and measured values.
	output    = regexp.MustCompile(`\b(HDMI-A-\d|eDP-?\d*|DisplayPort-\d|DP-\d)\b`)
	developer = regexp.MustCompile(`(?i)beim Entwickler|on the developer's`)
)

// Placeholders used in tests and examples.
var homeOK = map[string]bool{"u": true, "x": true, "user": true, "you": true, "name": true}

func emailOK(m string) bool {
	d := m[strings.LastIndex(m, "@")+1:]
	return strings.HasPrefix(d, "example.") || strings.Contains(d, "noreply")
}

func TestNoTraces(t *testing.T) {
	root := repoRoot(t)
	public := os.Getenv("SIAS_PUBLIC") == "1"
	deny := denyList(t)
	err := filepath.WalkDir(root, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		rel, _ := filepath.Rel(root, path)
		rel = filepath.ToSlash(rel)
		if d.IsDir() {
			switch d.Name() {
			case ".git", "bin":
				return filepath.SkipDir
			}
			if isPrivate(rel + "/") {
				if public {
					t.Errorf("%s/: privater Ordner im öffentlichen Baum", rel)
				}
				return filepath.SkipDir
			}
			return nil
		}
		if isPrivate(rel) {
			if public {
				t.Errorf("%s: private Datei im öffentlichen Baum", rel)
			}
			return nil
		}
		if !d.Type().IsRegular() || binary(rel) {
			return nil
		}
		b, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		prose := strings.HasSuffix(rel, ".md") || strings.HasSuffix(rel, ".toml") || strings.HasSuffix(rel, ".txt")
		sc := bufio.NewScanner(strings.NewReader(string(b)))
		sc.Buffer(make([]byte, 1<<20), 1<<20)
		for n := 1; sc.Scan(); n++ {
			check(func(msg string) { t.Errorf("%s:%d: %s", rel, n, msg) }, sc.Text(), prose, deny)
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
}

// check reports traces in one line. Messages name the rule, never the matched value, so test
// output (CI logs) does not repeat what it found.
func check(report func(string), line string, prose bool, deny []*regexp.Regexp) {
	for _, m := range homePath.FindAllStringSubmatch(line, -1) {
		if !homeOK[m[1]] {
			report("Heimatverzeichnis mit echtem Namen (Platzhalter /home/u/ verwenden)")
		}
	}
	for _, loc := range email.FindAllStringIndex(line, -1) {
		if strings.Contains(lastField(line[:loc[0]]), "://") {
			continue // user:pw@host in a URL
		}
		if !emailOK(line[loc[0]:loc[1]]) {
			report("E-Mail-Adresse (nur example.org verwenden)")
		}
	}
	if prose {
		if output.MatchString(line) {
			report("konkreter Monitor-Ausgang (Platzhalter <ausgang> verwenden)")
		}
		if developer.MatchString(line) {
			report("Messwert des Entwicklers")
		}
	}
	for i, re := range deny {
		if re.MatchString(line) {
			report(fmt.Sprintf("Eintrag %d der Verbotsliste", i+1))
		}
	}
}

func lastField(s string) string {
	if i := strings.LastIndexAny(s, " \t\"'`("); i >= 0 {
		return s[i+1:]
	}
	return s
}

func isPrivate(rel string) bool {
	for _, p := range privatePaths {
		if rel == p || (strings.HasSuffix(p, "/") && strings.HasPrefix(rel, p)) {
			return true
		}
	}
	return false
}

func binary(rel string) bool {
	switch strings.ToLower(filepath.Ext(rel)) {
	case ".png", ".jpg", ".ico", ".gz", ".zip", ".pem", ".crx":
		return true
	}
	return false
}

// denyList reads concrete values (one regular expression per line, # comments) from the file in
// SIAS_TRACES_DENY. The list itself is private; without it only the generic rules run (CI).
func denyList(t *testing.T) []*regexp.Regexp {
	f := os.Getenv("SIAS_TRACES_DENY")
	if f == "" {
		t.Log("SIAS_TRACES_DENY nicht gesetzt – nur allgemeine Regeln")
		return nil
	}
	b, err := os.ReadFile(f)
	if err != nil {
		t.Fatalf("Verbotsliste: %v", err)
	}
	var out []*regexp.Regexp
	for _, l := range strings.Split(string(b), "\n") {
		l = strings.TrimSpace(l)
		if l == "" || strings.HasPrefix(l, "#") {
			continue
		}
		re, err := regexp.Compile(l)
		if err != nil {
			t.Fatalf("Verbotsliste, Eintrag %d: %v", len(out)+1, err)
		}
		out = append(out, re)
	}
	return out
}

func repoRoot(t *testing.T) string {
	dir, _ := os.Getwd()
	for {
		if _, err := os.Stat(filepath.Join(dir, "go.mod")); err == nil {
			return dir
		}
		up := filepath.Dir(dir)
		if up == dir {
			t.Fatal("go.mod nicht gefunden")
		}
		dir = up
	}
}

func TestRules(t *testing.T) {
	deny := []*regexp.Regexp{regexp.MustCompile(`secret-name`)}
	for _, c := range []struct {
		line  string
		prose bool
		fails bool
	}{
		{"see /home/u/.config", false, false},
		{"see /ho" + "me/jdoe/.config", false, true},
		{"mail me: a@example.org", false, false},
		{"mail me: jdoe" + "@mail.test", false, true},
		{`"https://user:pw@www.reddit.com/"`, false, false},
		{"output HDMI-A-0", true, true},
		{"output HDMI-A-0", false, false},
		{"43 % beim Entwickler", true, true},
		{"x := \"secret-name\"", false, true},
		{"nothing here", true, false},
	} {
		n := 0
		check(func(string) { n++ }, c.line, c.prose, deny)
		if (n > 0) != c.fails {
			t.Errorf("%q (prose %v): %d Treffer, erwartet Treffer %v", c.line, c.prose, n, c.fails)
		}
	}
}
