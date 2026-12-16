package main

import (
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"runtime/debug"
	"sias/extension"
	"sias/internal/config"
	"sias/internal/identity"
	"sort"
	"strconv"
	"strings"
	"time"

	"sias/internal/brave"
	"sias/internal/bridge"
	"sias/internal/daemon"
	"sias/internal/persona"
	"sias/internal/safety"
	"sias/internal/service"
	"sias/internal/state"
	"sias/internal/typing"
	"sias/internal/wm"
)

// buildRev returns the Git revision and time this binary was built from ("" if unknown,
// e.g. built outside the repo); dirty: with uncommitted changes.
func buildRev() (rev, when string, dirty bool) {
	bi, ok := debug.ReadBuildInfo()
	if !ok {
		return "", "", false
	}
	for _, s := range bi.Settings {
		switch s.Key {
		case "vcs.revision":
			rev = s.Value
		case "vcs.time":
			when = s.Value
		case "vcs.modified":
			dirty = s.Value == "true"
		}
	}
	return rev, when, dirty
}

func cmdVersion() error {
	rev, when, dirty := buildRev()
	if rev == "" {
		fmt.Println("sias (Stand unbekannt)")
		return nil
	}
	d := ""
	if dirty {
		d = " +Änderungen"
	}
	fmt.Printf("sias %s%s (%s)\n", rev, d, when)
	return nil
}

var revRe = regexp.MustCompile(`^sias ([0-9a-f]{40})`)

// binaryRev asks another sias binary for its revision.
func binaryRev(exe string) (string, error) {
	out, err := exec.Command(exe, "version").Output()
	if err != nil {
		return "", err
	}
	m := revRe.FindSubmatch(out)
	if m == nil {
		return "", fmt.Errorf("kein Stand (%s)", strings.TrimSpace(string(out)))
	}
	return string(m[1]), nil
}

// serviceExe reads the program path from the unit (ExecStart="…" run …).
func serviceExe() (string, error) {
	p, err := service.UnitPath()
	if err != nil {
		return "", err
	}
	b, err := os.ReadFile(p)
	if err != nil {
		return "", err
	}
	m := regexp.MustCompile(`(?m)^ExecStart="((?:[^"\\]|\\.)*)"`).FindSubmatch(b)
	if m == nil {
		return "", fmt.Errorf("ExecStart in %s nicht lesbar", p)
	}
	return strings.ReplaceAll(string(m[1]), `\"`, `"`), nil
}

// missingCommits: commits from rev to head in repo dir that change the program (without docs and
// tests). 0 = up to date (also without repo), -1 = rev is no ancestor of head or unknown.
func missingCommits(dir, rev, head string) int {
	if head == "" || rev == head {
		return 0
	}
	if exec.Command("git", "-C", dir, "merge-base", "--is-ancestor", rev, head).Run() != nil {
		return -1
	}
	out, err := exec.Command("git", "-C", dir, "rev-list", "--count", rev+".."+head, "--", ":/", ":(top,exclude)*.md", ":(top,exclude)*_test.go").Output()
	if err != nil {
		return -1
	}
	n, err := strconv.Atoi(strings.TrimSpace(string(out)))
	if err != nil {
		return -1
	}
	return n
}

// cmdSelfTest checks whether everything is ready for operation. Read-only, no network
// requests.
// checkResult is one line of the self test, as -json gives it to programs.
type checkResult struct {
	Section string `json:"section"`
	Status  string `json:"status"` // selftest: ok | problem | hint; traces: reveals | neutral | hint
	Text    string `json:"text"`
}

func cmdSelfTest(args []string) error {
	fs := flag.NewFlagSet("selftest", flag.ContinueOnError)
	asJSON := fs.Bool("json", false, "maschinenlesbar ausgeben")
	if err := fs.Parse(args); err != nil {
		return err
	}
	fault := 0
	section := ""
	var results []checkResult
	add := func(status, mark, f string, a ...any) {
		t := fmt.Sprintf(f, a...)
		results = append(results, checkResult{section, status, t})
		if !*asJSON {
			fmt.Printf("  %s %s\n", mark, t)
		}
	}
	ok := func(f string, a ...any) { add("ok", "✓", f, a...) }
	bad := func(f string, a ...any) { add("problem", "✗", f, a...); fault++ }
	hint := func(f string, a ...any) { add("hint", "·", f, a...) }
	head := func(s string) {
		section = s
		if !*asJSON {
			fmt.Println(s)
		}
	}

	dir, err := filepath.Abs(persona.DirFromEnv())
	if err != nil {
		return err
	}
	st, err := state.Load()
	if err != nil {
		return err
	}

	head("Programm")
	srcHead := ""
	// Source revision only from the sias repo – after the move the personas live outside, and a
	// Git repo above them (say the home directory) would have a foreign revision.
	if out, err := exec.Command("git", "-C", filepath.Dir(dir), "rev-parse", "--show-toplevel", "HEAD").Output(); err == nil {
		if ls := strings.Fields(string(out)); len(ls) == 2 {
			if fi, err := os.Stat(filepath.Join(ls[0], "cmd", "sias")); err == nil && fi.IsDir() {
				srcHead = ls[1]
			}
		}
	}
	open := false // commits not installed yet
	rebuild := func(exe string) string { return "go build -o " + exe + " ./cmd/sias, dann Dienst neu starten" }
	if state.Moved() {
		rebuild = func(string) string {
			return "go build -o bin/sias ./cmd/sias && bin/sias move -apply, dann Dienst neu starten"
		}
	}
	if exe, err := serviceExe(); err != nil {
		bad("Dienst nicht eingerichtet: sias service install")
	} else if rev, err := binaryRev(exe); err != nil {
		bad("Dienst-Programm %s ist veraltet (Stand nicht lesbar) – %s", exe, rebuild(exe))
	} else if n := missingCommits(filepath.Dir(dir), rev, srcHead); n > 0 {
		open = true
		hint("Dienst-Programm läuft auf Stand %s, %d Commit(s) seitdem noch nicht installiert – %s", rev[:7], n, rebuild(exe))
	} else if n < 0 {
		bad("Dienst-Programm ist veraltet (%s, Quellstand %s) – %s", rev[:7], srcHead[:7], rebuild(exe))
	} else {
		ok("Dienst-Programm %s auf Stand %s", exe, rev[:7])
	}
	// Name of the installation: only an unclear one or an own name gets a line (older
	// installations keep their output).
	if n, moved, err := state.Status(); err != nil {
		bad("Name der Installation unklar: %v", err)
	} else if !moved && n != state.OldName {
		hint("Installation „%s“ vorgemerkt, Umzug fehlt – sias move -apply", n)
	} else if n != state.OldName && n != state.NewName {
		ok("Installation „%s“", n)
	}
	switch l, err := config.Load(); {
	case err != nil:
		bad("Konfiguration fehlerhaft, der Dienst startet keine Sitzungen: %v", err)
	case l.Exists:
		ok("Konfiguration %s gültig", l.Path)
	default:
		ok("keine Konfigurationsdatei, Standardwerte")
	}
	// Identity: without identity.json the built-in one applies (no line, as before).
	if id, exists, err := identity.Load(); err != nil {
		bad("Identität fehlerhaft, die Erweiterung findet sias nicht: %v", err)
	} else if exists {
		ok("Identität: Erweiterung „%s“ (%s), Host %s", id.Name, id.ExtensionID, id.HostName)
	}
	if dd, err := brave.UserDataDir(); err == nil {
		mf := filepath.Join(dd, "NativeMessagingHosts", bridge.HostName()+".json")
		var m struct {
			Path string `json:"path"`
		}
		if b, err := os.ReadFile(mf); err != nil {
			bad("Native-Messaging-Host fehlt: sias bridge install")
		} else if json.Unmarshal(b, &m) != nil || m.Path == "" {
			bad("Native-Messaging-Host unlesbar: sias bridge install")
		} else if fi, err := os.Stat(m.Path); err != nil || fi.Mode()&0o111 == 0 {
			bad("Native-Messaging-Host zeigt auf %s, das fehlt – sias bridge install", m.Path)
		} else {
			ok("Native-Messaging-Host → %s", m.Path)
		}
	}

	if state.Moved() {
		if d, err := state.DataDir(); err == nil {
			if extension.Matches(filepath.Join(d, "extension")) {
				ok("Erweiterung in %s passt zum Programm", filepath.Join(d, "extension"))
			} else if open {
				hint("Erweiterung in %s: neuere Fassung noch nicht installiert", filepath.Join(d, "extension"))
			} else {
				bad("Erweiterung in %s veraltet – sias move -apply", filepath.Join(d, "extension"))
			}
		}
	}

	// What Brave really loaded in the noise profiles (11.12.2026: files new, script old).
	if fs, _, err := extension.Files(); err == nil {
		if dd, err := brave.UserDataDir(); err == nil {
			names := map[string]bool{}
			if ps, err := persona.LoadDir(dir); err == nil {
				for _, p := range ps {
					names[p.Persona.Profile] = true
				}
			}
			profs, _, _ := brave.Profiles(dd)
			want := fmt.Sprint(bridge.ExtensionBuild)
			for _, d := range brave.NoiseDirs(dd, profs, names, bridge.ExtensionID()) {
				switch build, same := brave.LoadedWorker(dd, d, fs["background.js"]); {
				case build == "":
					hint("Erweiterung in %s: geladenes Skript nicht feststellbar", d)
				case same:
					ok("Erweiterung in %s: Build %s geladen", d, build)
				case build != want:
					hint("Erweiterung in %s: noch Build %s geladen – sias lädt Build %s bei der nächsten Sitzung", d, build, want)
				default:
					bad("Erweiterung in %s: altes Skript trotz gleicher Build-Nummer %s – BUILD erhöhen oder in brave://extensions neu laden", d, build)
				}
				// A popup exception left behind by clickNew is visible to G3 (also in sias traces).
				switch n, err := popupExceptions(filepath.Join(dd, d)); {
				case err != nil:
					hint("Popup-Ausnahmen in %s nicht lesbar", d)
				case n > 0:
					bad("%d Popup-Ausnahme(n) in %s stehen geblieben – bei beendetem Brave im Profil unter brave://settings/content/popups entfernen", n, d)
				default:
					ok("keine Popup-Ausnahmen in %s", d)
				}
			}
		}
	}

	head("Personas")
	ps, err := persona.LoadDir(dir)
	if err != nil {
		bad("%v", err)
	} else {
		n := 0
		for _, p := range ps {
			for _, e := range p.Validate() {
				bad("%s: %v", p.Persona.ID, e)
				n++
			}
		}
		for _, e := range persona.ValidateSet(ps) {
			bad("%v", e)
			n++
		}
		if n == 0 {
			ok("%d Persona-Dateien gültig", len(ps))
		}
		// The personas the daemon actually uses.
		active := map[string]bool{}
		for id, w := range st.Weights {
			if w > 0 {
				active[id] = true
			}
		}
		if len(active) == 0 {
			id := st.Persona
			if id == "" {
				id = "jonas"
			}
			active[id] = true
		}
		var ids []string
		for id := range active {
			ids = append(ids, id)
		}
		sort.Strings(ids)
		for _, id := range ids {
			var p *persona.Persona
			for _, q := range ps {
				if q.Persona.ID == id {
					p = q
				}
			}
			switch {
			case p == nil:
				bad("aktive Persona %s gibt es nicht", id)
			default:
				if _, err := daemon.Eligible(p); err != nil {
					bad("aktive Persona %s: %v", id, err)
					var ne *daemon.NoExtensionError
					if errors.As(err, &ne) {
						for _, h := range extensionHints(ne) {
							hint("%s", h)
						}
					}
				} else {
					ok("aktive Persona %s bereit", id)
				}
			}
		}
	}

	head("Umgebung")
	ok("Tastaturlayout für Tippfehler: %s (input.keyboard)", typing.Layout())
	ok("Fenstermanager-Adapter: %s, virtueller Monitor über xrandr (X11)", wm.ManagerName())
	if wm.RuleInstalled(i3Config(), bridge.ParkTitle()) {
		ok("i3-Regel für Rausch-Fenster vorhanden")
	} else {
		bad("i3-Regel fehlt in %s (README: Rausch-Fenster)", i3Config())
	}
	if cal, err := daemon.LoadCalibration(); err != nil {
		bad("keine Kalibrierung: sias calibrate")
	} else if age := time.Since(cal.CreatedAt); age > 2*daemon.RecalibrateAfter {
		hint("Kalibrierung %d Tage alt (der Daemon erneuert sie wöchentlich)", int(age.Hours()/24))
	} else {
		ok("Kalibrierung vom %s", cal.CreatedAt.Format("2006-01-02"))
	}
	if sd, err := state.Dir(); err == nil {
		bl := filepath.Join(sd, "blocklists")
		if age, has := safety.Age(bl); !has {
			bad("Sperrlisten fehlen: sias blocklists update")
		} else if age > 2*safety.UpdateAfter {
			hint("Sperrlisten %d Tage alt (der Daemon erneuert sie wöchentlich)", int(age.Hours()/24))
		} else {
			ok("Sperrlisten aktuell")
		}
		if st.Discovery {
			if _, has := safety.UT1Age(bl); !has {
				bad("Entdeckung an, aber UT1-Listen fehlen: sias blocklists update")
			} else {
				ok("Entdeckung an, UT1-Listen vorhanden")
			}
		}
	}
	if *asJSON {
		b, err := json.MarshalIndent(struct {
			Problems int           `json:"problems"`
			Checks   []checkResult `json:"checks"`
		}{fault, results}, "", "  ")
		if err != nil {
			return err
		}
		fmt.Println(string(b))
	} else {
		fmt.Println()
	}
	if fault > 0 {
		return fmt.Errorf("%d Problem(e)", fault)
	}
	if !*asJSON {
		fmt.Println("Alles bereit.")
	}
	return nil
}
