package main

import (
	"database/sql"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"

	"sias/internal/brave"
	"sias/internal/bridge"
	"sias/internal/calibrate"
	"sias/internal/persona"
	"sias/internal/service"
	"sias/internal/state"
)

// cmdTraces (P3, adversary G3): what does a program with your rights see of sias? Read-only,
// no network requests. Only traits of sias itself are printed – never processes, windows,
// addresses or titles of the user; from the noise profiles only counts.
func cmdTraces(args []string) error {
	asJSON, _ := jsonFlag(args)
	reveals, neutral := 0, 0
	section := ""
	var results []checkResult
	add := func(status, mark, f string, a ...any) {
		t := fmt.Sprintf(f, a...)
		results = append(results, checkResult{section, status, t})
		if !asJSON {
			fmt.Printf("  %s %s\n", mark, t)
		}
	}
	bad := func(f string, a ...any) { add("reveals", "✗", f, a...); reveals++ }
	ok := func(f string, a ...any) { add("neutral", "✓", f, a...); neutral++ }
	head := func(h string) {
		section = h
		if !asJSON {
			fmt.Println(h)
		}
	}
	tell := func(s string) bool { return strings.Contains(strings.ToLower(s), "sias") }

	head("Prozesse (/proc, eigene)")
	procs := 0
	self := ancestors() // the shell this command runs from names it, of course
	ents, _ := os.ReadDir("/proc")
	for _, e := range ents {
		pid, err := strconv.Atoi(e.Name())
		if err != nil || self[pid] {
			continue
		}
		raw, err := os.ReadFile(filepath.Join("/proc", e.Name(), "cmdline"))
		if err != nil || len(raw) == 0 {
			continue
		}
		cl := strings.ReplaceAll(strings.TrimRight(string(raw), "\x00"), "\x00", " ")
		// Environment: every program with user rights would see SIAS_* variables.
		if env, err := os.ReadFile(filepath.Join("/proc", e.Name(), "environ")); err == nil && strings.Contains(string(env), "SIAS_") {
			comm, _ := os.ReadFile(filepath.Join("/proc", e.Name(), "comm"))
			procs++
			bad("Prozess %s mit SIAS_*-Variable in der Umgebung", strings.TrimSpace(string(comm)))
		}
		comm, _ := os.ReadFile(filepath.Join("/proc", e.Name(), "comm"))
		c := strings.TrimSpace(string(comm))
		switch {
		case tell(c) || tell(cl):
			procs++
			bad("Prozess %s: %s", c, shorten(cl, 110))
		case strings.Contains(cl, bridge.ExtensionID()) || strings.Contains(cl, "park.html"):
			procs++
			bad("Prozess %s mit Kennung der Erweiterung in der Kommandozeile", c)
		}
	}
	if procs == 0 {
		add("hint", "·", "gerade kein Prozess von sias (Messung bei laufender Sitzung aussagekräftiger)")
	}

	head("Dateien und Namen")
	if exe, err := os.Executable(); err == nil {
		if tell(exe) {
			bad("Programm: %s", exe)
		} else {
			ok("Programm: %s", exe)
		}
	}
	if sd, err := state.Dir(); err == nil {
		if tell(sd) {
			bad("Zustand: %s", sd)
		} else {
			ok("Zustand: %s", sd)
		}
	}
	if rt := os.Getenv("XDG_RUNTIME_DIR"); rt != "" {
		if _, err := os.Stat(filepath.Join(rt, "sias")); err == nil {
			bad("Laufzeit (Socket, Sperre): %s", filepath.Join(rt, "sias"))
		}
	}
	if up, err := service.UnitPath(); err == nil {
		if b, err := os.ReadFile(up); err == nil {
			if tell(filepath.Base(up)) {
				bad("Dienst: %s", filepath.Base(up))
			}
			if tell(string(b)) {
				bad("Dienst-Datei nennt sias (Programmpfad, Umgebung)")
			}
		}
	}
	if dd, err := brave.UserDataDir(); err == nil {
		mf := filepath.Join(dd, "NativeMessagingHosts", bridge.HostName()+".json")
		if b, err := os.ReadFile(mf); err == nil {
			var m struct {
				Path string `json:"path"`
			}
			_ = json.Unmarshal(b, &m)
			if tell(m.Path) {
				bad("Native-Messaging-Host %s → %s", bridge.HostName(), m.Path)
			} else {
				ok("Native-Messaging-Host %s → %s", bridge.HostName(), m.Path)
			}
		}
		tracesProfile(dd, bad, ok)
	}
	if b, err := os.ReadFile(i3Config()); err == nil {
		if strings.Contains(string(b), bridge.ParkTitle()) {
			ok("i3-Regel für Fenster „%s“", bridge.ParkTitle())
		}
		if n := strings.Count(strings.ToLower(string(b)), "sias"); n > 0 {
			bad("i3-Konfiguration: %d Erwähnung(en) von sias (Kommentare)", n)
		}
	}
	if out, err := exec.Command("xrandr", "--listmonitors").Output(); err == nil && tell(string(out)) {
		bad("xrandr: Monitor mit sias im Namen")
	}
	if out, err := exec.Command("i3-msg", "-t", "get_workspaces").Output(); err == nil && tell(string(out)) {
		bad("i3: Arbeitsfläche mit sias im Namen")
	}
	if dir, err := filepath.Abs(persona.DirFromEnv()); err == nil {
		if _, err := os.Stat(filepath.Join(filepath.Dir(dir), ".git")); err == nil {
			bad("Quelltext mit Personas und Doku: %s", filepath.Dir(dir))
		}
	}

	head("Protokolle")
	if out, err := exec.Command("journalctl", "--user", "-u", state.ServiceUnit(), "--no-pager", "-o", "cat").Output(); err == nil {
		lines := strings.Split(strings.TrimSpace(string(out)), "\n")
		n, s := 0, 0
		for _, l := range lines {
			if l == "" {
				continue
			}
			n++
			if tell(l) || strings.Contains(l, "Persona") || strings.Contains(l, "Daemon") {
				s++
			}
		}
		if s > 0 {
			bad("Journal: %d von %d Zeilen nennen sias, Daemon oder Persona", s, n)
		} else {
			ok("Journal: %d Zeilen ohne Hinweis auf sias", n)
		}
	}
	for _, h := range []string{".bash_history", ".zsh_history"} {
		home, _ := os.UserHomeDir()
		if b, err := os.ReadFile(filepath.Join(home, h)); err == nil {
			if n := strings.Count(strings.ToLower(string(b)), "sias"); n > 0 {
				bad("%s: %d Erwähnungen von sias", h, n)
			}
		}
	}
	if asJSON {
		return printJSON(struct {
			Reveals int           `json:"reveals"`
			Neutral int           `json:"neutral"`
			Checks  []checkResult `json:"checks"`
		}{reveals, neutral, results})
	}
	fmt.Printf("\n%d Merkmal(e) verraten sias, %d neutral. Grenze laut Pflichtenheft: Wer gezielt nach sias\n", reveals, neutral)
	fmt.Println("sucht, findet es; Ziel ist, dass Rauschen und echtes Surfen in den Profildaten nicht zu trennen sind.")
	return nil
}

// popupExceptions counts the popup exceptions in the Preferences of profile folder dir. The popup
// permission of clickNew (new tab like Ctrl+click) lasts only seconds; if it stays (crash in the
// middle of a click), it shows in the profile's settings.
func popupExceptions(dir string) (int, error) {
	b, err := os.ReadFile(filepath.Join(dir, "Preferences"))
	if err != nil {
		return 0, err
	}
	var m struct {
		Profile struct {
			ContentSettings struct {
				Exceptions struct {
					Popups map[string]json.RawMessage `json:"popups"`
				} `json:"exceptions"`
			} `json:"content_settings"`
		} `json:"profile"`
	}
	if err := json.Unmarshal(b, &m); err != nil {
		return 0, err
	}
	return len(m.Profile.ContentSettings.Exceptions.Popups), nil
}

// tracesProfile checks the noise profiles: path of the extension and history traits (numbers only).
func tracesProfile(dd string, bad, ok func(string, ...any)) {
	ps, err := persona.LoadDir(persona.DirFromEnv())
	if err != nil {
		return
	}
	profs, _, err := brave.Profiles(dd)
	if err != nil {
		return
	}
	names := map[string]bool{}
	for _, p := range ps {
		names[p.Persona.Profile] = true
	}
	noise := map[string]bool{}
	for _, d := range brave.NoiseDirs(dd, profs, names, bridge.ExtensionID()) {
		noise[d] = true
	}
	for _, pr := range profs {
		if !noise[pr.Dir] {
			continue
		}
		dir := filepath.Join(dd, pr.Dir)
		for _, fn := range []string{"Secure Preferences", "Preferences"} {
			b, err := os.ReadFile(filepath.Join(dir, fn))
			if err != nil {
				continue
			}
			var m struct {
				Extensions struct {
					Settings map[string]struct {
						Path string `json:"path"`
					} `json:"settings"`
				} `json:"extensions"`
			}
			if json.Unmarshal(b, &m) == nil {
				if e, has := m.Extensions.Settings[bridge.ExtensionID()]; has && e.Path != "" {
					if strings.Contains(strings.ToLower(e.Path), "sias") {
						bad("Profil „%s“: Erweiterung „%s“ entpackt aus %s", pr.Name, bridge.ParkTitle(), e.Path)
					} else {
						ok("Profil „%s“: Erweiterung aus %s", pr.Name, e.Path)
					}
					break
				}
			}
		}
		if n, err := popupExceptions(dir); err == nil {
			if n > 0 {
				bad("Profil „%s“: %d Popup-Ausnahme(n) in den Einstellungen", pr.Name, n)
			} else {
				ok("Profil „%s“: keine Popup-Ausnahmen", pr.Name)
			}
		}
		_ = calibrate.WithHistory(dir, func(db *sql.DB) error {
			var n, ext, api int
			_ = db.QueryRow(`select count(*) from visits`).Scan(&n)
			_ = db.QueryRow(`select count(*) from visits v join urls u on u.id=v.url where u.url like 'chrome-extension:%'`).Scan(&ext)
			_ = db.QueryRow(`select count(*) from visits where (transition & 134217728) != 0`).Scan(&api)
			if n == 0 {
				return nil
			}
			if ext > 0 {
				bad("Profil „%s“: %d Besuche von Seiten der Erweiterung in der History", pr.Name, ext)
			}
			if pct := 100 * api / n; pct > 2 {
				bad("Profil „%s“: %d %% der Besuche mit Kennung „von einer Erweiterung“ (echtes Profil: ~0 %%)", pr.Name, pct)
			} else {
				ok("Profil „%s“: Besuche ohne Kennung „von einer Erweiterung“ (%d %%)", pr.Name, pct)
			}
			var typed int
			_ = db.QueryRow(`select count(*) from visits where (transition & 255) in (1, 2, 5)`).Scan(&typed)
			if typed == 0 {
				bad("Profil „%s“: keine getippten Aufrufe, Lesezeichen oder Suchen aus der Adressleiste (Grenze einer Erweiterung)", pr.Name)
			}
			return nil
		})
	}
}

func shorten(s string, n int) string {
	if len([]rune(s)) <= n {
		return s
	}
	return string([]rune(s)[:n]) + "…"
}

// ancestors: this process and all its parents.
func ancestors() map[int]bool {
	out := map[int]bool{}
	for pid := os.Getpid(); pid > 1 && !out[pid]; {
		out[pid] = true
		b, err := os.ReadFile(filepath.Join("/proc", strconv.Itoa(pid), "stat"))
		if err != nil {
			break
		}
		// field 4 after the name in parentheses
		f := strings.Fields(string(b[strings.LastIndexByte(string(b), ')')+1:]))
		if len(f) < 2 {
			break
		}
		pid, _ = strconv.Atoi(f[1])
	}
	return out
}
