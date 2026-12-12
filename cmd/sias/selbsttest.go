package main

import (
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"runtime/debug"
	"sias/extension"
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
	"sias/internal/wm"
)

// buildRev liefert Git-Stand und Zeit, aus denen dieses Binary gebaut wurde ("" wenn unbekannt,
// z. B. außerhalb des Repos gebaut); dirty: mit nicht committeten Änderungen.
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

// binaryRev fragt ein anderes sias-Binary nach seinem Stand.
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

// serviceExe liest den Programmpfad aus der Unit (ExecStart="…" run …).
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

// fehlend: Commits von rev bis head im Repo dir, die das Programm ändern (ohne Doku und Tests).
// 0 = auf dem Stand (auch ohne Repo), -1 = rev ist kein Vorgänger von head oder unbekannt.
func fehlend(dir, rev, head string) int {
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

// cmdSelbsttest prüft, ob alles für den Betrieb bereit ist. Nur lesend, keine Netzanfragen.
func cmdSelbsttest() error {
	fehler := 0
	ok := func(f string, a ...any) { fmt.Printf("  ✓ "+f+"\n", a...) }
	bad := func(f string, a ...any) { fmt.Printf("  ✗ "+f+"\n", a...); fehler++ }
	hint := func(f string, a ...any) { fmt.Printf("  · "+f+"\n", a...) }

	dir, err := filepath.Abs(persona.DirFromEnv())
	if err != nil {
		return err
	}
	st, err := state.Load()
	if err != nil {
		return err
	}

	fmt.Println("Programm")
	head := ""
	// Quellstand nur aus dem sias-Repo – nach dem Umzug liegen die Personas außerhalb, und ein
	// Git-Repo darüber (etwa das Home-Verzeichnis) hätte einen fremden Stand.
	if out, err := exec.Command("git", "-C", filepath.Dir(dir), "rev-parse", "--show-toplevel", "HEAD").Output(); err == nil {
		if ls := strings.Fields(string(out)); len(ls) == 2 {
			if fi, err := os.Stat(filepath.Join(ls[0], "cmd", "sias")); err == nil && fi.IsDir() {
				head = ls[1]
			}
		}
	}
	offen := false // Commits, die noch nicht installiert sind
	rebuild := func(exe string) string { return "go build -o " + exe + " ./cmd/sias, dann Dienst neu starten" }
	if state.Moved() {
		rebuild = func(string) string {
			return "go build -o bin/sias ./cmd/sias && bin/sias umzug -ausfuehren, dann Dienst neu starten"
		}
	}
	if exe, err := serviceExe(); err != nil {
		bad("Dienst nicht eingerichtet: sias service install")
	} else if rev, err := binaryRev(exe); err != nil {
		bad("Dienst-Programm %s ist veraltet (Stand nicht lesbar) – %s", exe, rebuild(exe))
	} else if n := fehlend(filepath.Dir(dir), rev, head); n > 0 {
		offen = true
		hint("Dienst-Programm läuft auf Stand %s, %d Commit(s) seitdem noch nicht installiert – %s", rev[:7], n, rebuild(exe))
	} else if n < 0 {
		bad("Dienst-Programm ist veraltet (%s, Quellstand %s) – %s", rev[:7], head[:7], rebuild(exe))
	} else {
		ok("Dienst-Programm %s auf Stand %s", exe, rev[:7])
	}
	if dd, err := brave.UserDataDir(); err == nil {
		mf := filepath.Join(dd, "NativeMessagingHosts", bridge.HostName+".json")
		var m struct{ Path string }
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
			} else if offen {
				hint("Erweiterung in %s: neuere Fassung noch nicht installiert", filepath.Join(d, "extension"))
			} else {
				bad("Erweiterung in %s veraltet – sias umzug -ausfuehren", filepath.Join(d, "extension"))
			}
		}
	}

	// Was Brave in den Rausch-Profilen wirklich geladen hat (11.12.2026: Dateien neu, Skript alt).
	if fs, _, err := extension.Files(); err == nil {
		if dd, err := brave.UserDataDir(); err == nil {
			names := map[string]bool{}
			if ps, err := persona.LoadDir(dir); err == nil {
				for _, p := range ps {
					names[p.Persona.Profil] = true
				}
			}
			profs, _, _ := brave.Profiles(dd)
			want := fmt.Sprint(bridge.ExtensionBuild)
			for _, d := range brave.NoiseDirs(dd, profs, names, bridge.ExtensionID) {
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
			}
		}
	}

	fmt.Println("Personas")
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
		// Die Personas, die der Daemon tatsächlich nutzt.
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
				} else {
					ok("aktive Persona %s bereit", id)
				}
			}
		}
	}

	fmt.Println("Umgebung")
	if wm.RuleInstalled(i3Config(), bridge.ParkTitle) {
		ok("i3-Regel für Rausch-Fenster vorhanden")
	} else {
		bad("i3-Regel fehlt in %s (README: Rausch-Fenster)", i3Config())
	}
	if cal, err := daemon.LoadCalibration(); err != nil {
		bad("keine Kalibrierung: sias calibrate")
	} else if age := time.Since(cal.ErzeugtAm); age > 2*daemon.RecalibrateAfter {
		hint("Kalibrierung %d Tage alt (der Daemon erneuert sie wöchentlich)", int(age.Hours()/24))
	} else {
		ok("Kalibrierung vom %s", cal.ErzeugtAm.Format("2006-01-02"))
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
		if st.Entdeckung {
			if _, has := safety.UT1Age(bl); !has {
				bad("Entdeckung an, aber UT1-Listen fehlen: sias blocklists update")
			} else {
				ok("Entdeckung an, UT1-Listen vorhanden")
			}
		}
	}
	fmt.Println()
	if fehler > 0 {
		return fmt.Errorf("%d Problem(e)", fehler)
	}
	fmt.Println("Alles bereit.")
	return nil
}
