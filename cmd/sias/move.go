package main

import (
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"sias/internal/compat"
	"strconv"
	"strings"

	"sias/extension"
	"sias/internal/brave"
	"sias/internal/bridge"
	"sias/internal/identity"
	"sias/internal/persona"
	"sias/internal/service"
	"sias/internal/state"
)

// Move to the installation's own name (P3, roadmap step 2): program, extension, personas, state,
// native messaging host and service are then called <name> instead of "sias" (-name, otherwise
// derived from the extension name; installations from before 16.12.2026: "reading-helper").
// Without -apply only a dry run. The command never calls systemctl – the user does the steps on the service and in
// Brave. After the move, running it again updates program, extension and personas.

type moveInfo struct {
	OldProgram string `json:"old_program" alias:"altes_programm"`
	OldExt     string `json:"old_extension" alias:"alte_erweiterung"`
	// Pending: the name was chosen before the move (no "sias" folder); undo goes back to that.
	Pending string `json:"pending,omitempty"`
}

type movePlan struct {
	name                       string // target name of the installation
	oldName                    string // OldName or the pending name before the move
	exe, prog, data, ext, pers string
	oldState, newState         string
	braveDD, testDD            string
	unitOld, unitNew           string
	moved                      bool
	personaSrc                 string
}

// moveName: the target name. After the move the installation keeps its name (Brave knows the
// extension by its folder); before, -name or the name derived from the extension name.
func moveName(want string) (string, error) {
	cur, moved, err := state.Status()
	if err != nil {
		return "", err
	}
	if !moved && cur != state.OldName { // pending: -name may still change it
		if want == "" {
			return cur, nil
		}
		return want, state.CheckName(want)
	}
	if moved {
		if want != "" && want != cur {
			return "", fmt.Errorf("die Installation heißt schon %q; umbenennen geht nicht (Brave kennt die Erweiterung über ihren Ordner)", cur)
		}
		return cur, nil
	}
	if want == "" {
		id, own, err := identity.Load()
		if err != nil || !own {
			return "", errors.New("zuerst die eigene Identität erzeugen: sias setup run identity")
		}
		want = state.Slug(id.Name)
		if err := state.CheckName(want); err != nil {
			return "", fmt.Errorf("aus dem Erweiterungsnamen „%s“ folgt kein brauchbarer Name (%v) – selbst wählen: sias move -name <name>", id.Name, err)
		}
	}
	return want, state.CheckName(want)
}

func planMove(name string) (movePlan, error) {
	p := movePlan{name: name}
	exe, err := os.Executable()
	if err != nil {
		return p, err
	}
	p.exe, _ = filepath.EvalSymlinks(exe)
	if p.prog, err = state.ProgramPathFor(name); err != nil {
		return p, err
	}
	db, err := state.DataBase()
	if err != nil {
		return p, err
	}
	p.data = filepath.Join(db, name)
	p.ext = filepath.Join(p.data, "extension")
	p.pers = filepath.Join(p.data, "personas")
	sb, err := state.StateBase()
	if err != nil {
		return p, err
	}
	cur, moved, err := state.Status()
	if err != nil {
		return p, err
	}
	p.oldName, p.moved = state.OldName, moved
	if !moved {
		p.oldName = cur
	}
	p.oldState, p.newState = filepath.Join(sb, p.oldName), filepath.Join(sb, name)
	if p.braveDD, err = brave.UserDataDir(); err != nil {
		return p, err
	}
	cfg, err := os.UserConfigDir()
	if err != nil {
		return p, err
	}
	p.unitOld = filepath.Join(cfg, "systemd", "user", state.OldName+".service")
	p.unitNew = filepath.Join(cfg, "systemd", "user", name+".service")
	p.testDD = filepath.Join(p.newState, "test-brave")
	src, err := filepath.Abs(persona.DirFromEnv())
	if err != nil {
		return p, err
	}
	p.personaSrc = src
	return p, nil
}

// moveObstacles: what stands in the way of a move right now (empty = free).
//
// After the move (update) a running service and host do not get in the way: program,
// extension and personas are replaced atomically, a running process keeps its old file.
func moveObstacles(p movePlan, update bool) []string {
	var out []string
	if update {
		if brave.RunningFor(p.testDD) {
			out = append(out, "Test-Instanz läuft – erst beenden")
		}
		return out
	}
	units := []string{state.OldName, state.NewName}
	if p.name != state.OldName && p.name != state.NewName {
		units = append(units, p.name)
	}
	for _, u := range units {
		u += ".service"
		b, _ := exec.Command("systemctl", "--user", "is-active", u).Output()
		if s := strings.TrimSpace(string(b)); s == "active" || s == "activating" || s == "deactivating" {
			out = append(out, "Dienst "+u+" läuft – erst: systemctl --user stop "+u)
		}
	}
	self := ancestors()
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
		parts := strings.Split(strings.TrimRight(string(raw), "\x00"), "\x00")
		base := filepath.Base(parts[0])
		if !state.IsOwnProgram(parts[0]) && base != p.name {
			continue
		}
		switch {
		case len(parts) > 1 && (parts[1] == "run" || parts[1] == "drive"):
			out = append(out, fmt.Sprintf("Prozess %d (%s %s) läuft", pid, base, parts[1]))
		case len(parts) > 1 && (strings.HasPrefix(parts[1], "chrome-extension://") || parts[1] == hostArg):
			out = append(out, fmt.Sprintf("Native-Messaging-Host %d läuft (ein Rausch-Profil ist offen) – Fenster des Profils schließen", pid))
		}
	}
	for _, dd := range []string{filepath.Join(p.oldState, "test-brave"), p.testDD} {
		if brave.RunningFor(dd) {
			out = append(out, "Test-Instanz läuft – erst beenden")
		}
	}
	if !p.moved {
		if _, err := os.Stat(p.oldState); err != nil {
			out = append(out, "kein Zustand unter "+p.oldState)
		}
		if es, err := os.ReadDir(p.newState); err == nil && len(es) > 0 && p.newState != p.oldState {
			out = append(out, p.newState+" gibt es schon (nicht leer) – bitte ansehen")
		}
	}
	return out
}

func cmdMove(args []string) error {
	fs := flag.NewFlagSet("umzug", flag.ExitOnError)
	run := fs.Bool("apply", false, "wirklich umziehen bzw. aktualisieren (sonst nur Probelauf)")
	name := fs.String("name", "", "Name der Installation (Programm, Dienst, Ordner); Standard: aus dem Erweiterungsnamen")
	back := fs.Bool("undo", false, "Umzug rückgängig machen")
	alias(fs, "ausfuehren", "apply", "zurueck", "undo")
	asJSON, args := jsonFlag(args)
	_ = fs.Parse(args)
	r := &moveReport{Action: "move", DryRun: !*run, Obstacles: []string{}, Todo: []string{}}
	say, sayf := moveOut(asJSON)
	target, err := moveName(*name)
	if err != nil {
		return r.finish(asJSON, err)
	}
	r.Name = target
	p, err := planMove(target)
	if err != nil {
		return r.finish(asJSON, err)
	}
	if *back {
		r.Action = "undo"
		err := moveBack(p, *run, r, say, sayf)
		return r.finish(asJSON, err)
	}
	what := "Umzug auf den Namen „" + p.name + "“"
	if p.moved {
		what = "Aktualisierung (Umzug ist schon erfolgt)"
		r.Action = "update"
	}
	r.Steps = map[string]string{"program_from": p.exe, "program": p.prog, "extension": p.ext,
		"personas_from": p.personaSrc, "personas": p.pers,
		"host_manifest": filepath.Join(p.braveDD, "NativeMessagingHosts", bridge.HostName()+".json"),
		"unit":          p.unitNew, "test_instance": p.testDD}
	if !p.moved {
		r.Steps["state_from"], r.Steps["state"] = p.oldState, p.newState
	}
	say(what + ":")
	sayf("  1. Programm         %s → %s\n", p.exe, p.prog)
	sayf("  2. Erweiterung      eingebettet → %s\n", p.ext)
	sayf("     Personas         %s → %s\n", p.personaSrc, p.pers)
	if !p.moved {
		sayf("  3. Zustand          %s → %s (verschieben)\n", p.oldState, p.newState)
	}
	sayf("  4. Native-Messaging %s → %s\n", filepath.Join(p.braveDD, "NativeMessagingHosts", bridge.HostName()+".json"), p.prog)
	sayf("  5. Dienst           %s (ohne Persona und SIAS_*-Variable)\n", p.unitNew)
	sayf("  6. Test-Instanz     neu einrichten (%s)\n", p.testDD)
	hs := moveObstacles(p, p.moved)
	if err := needIdentity(); err != nil {
		hs = append(hs, err.Error())
	}
	if len(hs) > 0 {
		r.Obstacles = hs
		say("\nGeht gerade nicht:")
		for _, h := range hs {
			say("  ✗ " + h)
		}
		return r.finish(asJSON, errors.New("Vorbedingungen nicht erfüllt"))
	}
	if !*run {
		say("\nProbelauf – nichts geändert. Ausführen: sias move -apply")
		return r.finish(asJSON, nil)
	}
	return r.finish(asJSON, applyMove(p, r, say))
}

// applyMove carries out the move or update planned in p (sias move -apply).
func applyMove(p movePlan, r *moveReport, say func(...any)) error {

	// 1. Program (atomic)
	if err := copyAtomic(p.exe, p.prog, 0o755); err != nil {
		return fmt.Errorf("Programm: %w", err)
	}
	// 2. Extension and personas
	if err := extension.Write(p.ext); err != nil {
		return fmt.Errorf("Erweiterung: %w", err)
	}
	if err := copyPersonas(p.personaSrc, p.pers); err != nil {
		return fmt.Errorf("Personas: %w", err)
	}
	// 3. Move the state, then the marker (from here on the new name applies)
	if !p.moved {
		info := moveInfo{}
		if b, err := os.ReadFile(filepath.Join(p.braveDD, "NativeMessagingHosts", bridge.HostName()+".json")); err == nil {
			var m struct {
				Path string `json:"path"`
			}
			_ = json.Unmarshal(b, &m)
			info.OldProgram = m.Path
		}
		info.OldExt = filepath.Join(filepath.Dir(filepath.Dir(p.exe)), "extension")
		if p.oldName != state.OldName {
			info.Pending = p.name
		}
		if p.oldState != p.newState {
			_ = os.Remove(p.newState) // created empty (e.g. by a call of Dir) – otherwise rename fails
			if err := os.Rename(p.oldState, p.newState); err != nil {
				return fmt.Errorf("Zustand verschieben: %w", err)
			}
		}
		_ = os.Remove(filepath.Join(p.newState, state.PendingFor(p.oldName)))
		b, _ := json.MarshalIndent(info, "", "  ")
		if err := os.WriteFile(filepath.Join(p.newState, state.MarkerFor(p.name)), b, 0o600); err != nil {
			return fmt.Errorf("Marker: %w", err)
		}
	}
	// 4. Native messaging host to the new program (only now: it is in place)
	if _, err := bridge.Install(p.braveDD, p.prog); err != nil {
		return fmt.Errorf("Native-Messaging-Host: %w", err)
	}
	// 5. Unit (the user runs systemctl)
	if err := os.MkdirAll(filepath.Dir(p.unitNew), 0o755); err != nil {
		return err
	}
	if err := writeAtomic(p.unitNew, []byte(service.Unit(p.prog, "", "")), 0o644); err != nil {
		return fmt.Errorf("Dienst: %w", err)
	}
	// 6. Test instance: its manifest points to the program
	if _, err := os.Stat(p.testDD); err == nil {
		if _, err := bridge.Install(p.testDD, p.prog); err != nil {
			return fmt.Errorf("Test-Instanz: %w", err)
		}
	}
	r.Applied = true
	if p.moved {
		say("\nAktualisiert. Die Erweiterung lädt sias beim nächsten Einschalten selbst neu (gleicher Pfad).")
		if service.Active() == "active" {
			r.RestartService = true
			say("Der Dienst läuft noch mit dem alten Programm – neu starten: sias disable && sias enable")
		}
		return nil
	}
	r.Todo = []string{"remove_old_unit", "load_extension", "i3_start_line", "enable"}
	r.OldUnit, r.StartCmd = p.unitOld, service.StartCmd()
	say("\nErledigt. Jetzt bitte selbst:")
	say("  a) Alten Dienst entfernen:  rm " + p.unitOld + " && systemctl --user daemon-reload")
	say("  b) In Brave, Profil „Freizeit“ (und jedes weitere Rausch-Profil): brave://extensions →")
	say("     Entwicklermodus → „Entpackte Erweiterung laden“ → " + p.ext)
	say("     Bleibt „" + bridge.ParkTitle() + "“ doppelt oder mit altem Pfad stehen: alte entfernen, neue laden.")
	say("  c) In " + i3Config() + " die Startzeile ändern auf:")
	say("     exec --no-startup-id " + service.StartCmd())
	say("  d) Danach wie gewohnt: sias enable (startet " + p.name + ".service)")
	say("Rückgängig: sias move -undo -apply")
	return nil
}

func moveBack(p movePlan, run bool, r *moveReport, say func(...any), sayf func(string, ...any)) error {
	if !p.moved {
		return errors.New("kein Umzug erfolgt")
	}
	if _, err := os.Stat(filepath.Join(p.newState, reidFile)); err == nil {
		return errors.New("die Installation wurde umgestellt – zuerst sias reidentify -undo")
	}
	var info moveInfo
	if b, err := os.ReadFile(filepath.Join(p.newState, state.MarkerFor(p.name))); err == nil {
		_ = compat.UnmarshalJSON(b, &info)
	}
	// Name chosen before the move: the state stays where it is and becomes pending again.
	if info.Pending != "" {
		p.oldState = p.newState
	}
	r.Steps = map[string]string{"state_from": p.newState, "state": p.oldState, "program": info.OldProgram,
		"unit_removed": p.unitNew, "unit": p.unitOld}
	say("Umzug rückgängig machen:")
	sayf("  Zustand            %s → %s\n", p.newState, p.oldState)
	sayf("  Native-Messaging   → %s\n", info.OldProgram)
	sayf("  Dienst             %s entfernen (die alte Unit %s muss wieder da sein)\n", p.unitNew, p.unitOld)
	if hs := moveObstacles(p, false); len(hs) > 0 {
		r.Obstacles = hs
		for _, h := range hs {
			say("  ✗ " + h)
		}
		return errors.New("Vorbedingungen nicht erfüllt")
	}
	if _, err := os.Stat(p.oldState); err == nil && p.oldState != p.newState {
		return fmt.Errorf("%s gibt es schon – bitte ansehen", p.oldState)
	}
	if info.OldProgram == "" {
		return errors.New("altes Programm unbekannt (Marker unlesbar)")
	}
	if !run {
		say("\nProbelauf – nichts geändert. Ausführen: sias move -undo -apply")
		return nil
	}
	if err := os.Remove(filepath.Join(p.newState, state.MarkerFor(p.name))); err != nil {
		return err
	}
	if info.Pending != "" {
		if err := os.WriteFile(filepath.Join(p.newState, state.PendingFor(p.name)), nil, 0o600); err != nil {
			return err
		}
	} else if err := os.Rename(p.newState, p.oldState); err != nil {
		return err
	}
	if _, err := bridge.Install(p.braveDD, info.OldProgram); err != nil {
		return err
	}
	if _, err := os.Stat(filepath.Join(p.oldState, "test-brave")); err == nil {
		_, _ = bridge.Install(filepath.Join(p.oldState, "test-brave"), info.OldProgram)
	}
	_ = os.Remove(p.unitNew)
	r.Applied = true
	r.Todo = []string{"daemon_reload", "i3_start_line", "load_extension", "delete_new_files"}
	r.StartCmd, r.OldExtension = service.StartCmd(), info.OldExt
	say("Zurück. Jetzt bitte selbst: systemctl --user daemon-reload; Startzeile in " + i3Config() + " wieder auf")
	say("  " + service.StartCmd() + "; in Brave die Erweiterung aus")
	say("  " + info.OldExt + " laden. Programm und Daten unter " + p.prog + " und " + p.data + " kannst du löschen.")
	return nil
}

func writeAtomic(dst string, b []byte, mode os.FileMode) error {
	tmp := dst + ".tmp"
	if err := os.WriteFile(tmp, b, mode); err != nil {
		return err
	}
	return os.Rename(tmp, dst)
}

func copyAtomic(src, dst string, mode os.FileMode) error {
	if err := os.MkdirAll(filepath.Dir(dst), 0o700); err != nil {
		return err
	}
	in, err := os.Open(src)
	if err != nil {
		return err
	}
	defer in.Close()
	tmp := dst + ".tmp"
	out, err := os.OpenFile(tmp, os.O_CREATE|os.O_TRUNC|os.O_WRONLY, mode)
	if err != nil {
		return err
	}
	if _, err := io.Copy(out, in); err != nil {
		out.Close()
		return err
	}
	if err := out.Close(); err != nil {
		return err
	}
	return os.Rename(tmp, dst)
}

// copyPersonas copies the persona files (*.toml), replacing the whole folder atomically.
func copyPersonas(src, dst string) error {
	es, err := os.ReadDir(src)
	if err != nil {
		return err
	}
	tmp := dst + ".neu"
	_ = os.RemoveAll(tmp)
	if err := os.MkdirAll(tmp, 0o700); err != nil {
		return err
	}
	n := 0
	for _, e := range es {
		if e.IsDir() || !strings.HasSuffix(e.Name(), ".toml") {
			continue
		}
		b, err := os.ReadFile(filepath.Join(src, e.Name()))
		if err != nil {
			return err
		}
		if err := os.WriteFile(filepath.Join(tmp, e.Name()), b, 0o600); err != nil {
			return err
		}
		n++
	}
	if n == 0 {
		return fmt.Errorf("keine Persona-Dateien in %s", src)
	}
	old := dst + ".alt"
	_ = os.RemoveAll(old)
	if _, err := os.Stat(dst); err == nil {
		if err := os.Rename(dst, old); err != nil {
			return err
		}
	}
	if err := os.Rename(tmp, dst); err != nil {
		return err
	}
	return os.RemoveAll(old)
}

// moveReport: sias move -json. Steps are the paths involved (keys in English); Todo lists what
// the user still has to do by hand, in order (the text form explains each step).
type moveReport struct {
	Action         string            `json:"action"`         // move | update | undo
	Name           string            `json:"name,omitempty"` // name of the installation
	DryRun         bool              `json:"dry_run"`
	Applied        bool              `json:"applied"`
	Steps          map[string]string `json:"steps"`
	Obstacles      []string          `json:"obstacles"`
	RestartService bool              `json:"restart_service,omitempty"`
	Todo           []string          `json:"todo"`
	OldUnit        string            `json:"old_unit,omitempty"`
	StartCmd       string            `json:"start_cmd,omitempty"`
	OldExtension   string            `json:"old_extension,omitempty"`
	Error          string            `json:"error,omitempty"`
}

// finish prints the report in JSON mode (also when err is set, so a UI sees how far it got)
// and passes err on.
func (r *moveReport) finish(asJSON bool, err error) error {
	if !asJSON {
		return err
	}
	if err != nil {
		r.Error = err.Error()
	}
	if perr := printJSON(r); perr != nil {
		return perr
	}
	return err
}

// moveOut: the printers of sias move; silent in JSON mode.
func moveOut(asJSON bool) (func(...any), func(string, ...any)) {
	if asJSON {
		return func(...any) {}, func(string, ...any) {}
	}
	return func(a ...any) { fmt.Println(a...) }, func(f string, a ...any) { fmt.Printf(f, a...) }
}
