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
	"sias/internal/persona"
	"sias/internal/service"
	"sias/internal/state"
)

// Move to neutral names (P3): program, extension, personas, state, native messaging host and
// service are then called "reading-helper" instead of "sias". Without -apply only a dry
// run. The command never calls systemctl – the user does the steps on the service and in
// Brave. After the move, running it again updates program, extension and personas.

type moveInfo struct {
	OldProgram string `json:"old_program" alias:"altes_programm"`
	OldExt     string `json:"old_extension" alias:"alte_erweiterung"`
}

type movePlan struct {
	exe, prog, data, ext, pers string
	oldState, newState         string
	braveDD, testDD            string
	unitOld, unitNew           string
	moved                      bool
	personaSrc                 string
}

func planMove() (movePlan, error) {
	var p movePlan
	exe, err := os.Executable()
	if err != nil {
		return p, err
	}
	p.exe, _ = filepath.EvalSymlinks(exe)
	if p.prog, err = state.ProgramPath(); err != nil {
		return p, err
	}
	db, err := state.DataBase()
	if err != nil {
		return p, err
	}
	p.data = filepath.Join(db, state.NewName)
	p.ext = filepath.Join(p.data, "extension")
	p.pers = filepath.Join(p.data, "personas")
	sb, err := state.StateBase()
	if err != nil {
		return p, err
	}
	p.oldState, p.newState = filepath.Join(sb, state.OldName), filepath.Join(sb, state.NewName)
	p.moved = state.Moved()
	if p.braveDD, err = brave.UserDataDir(); err != nil {
		return p, err
	}
	cfg, err := os.UserConfigDir()
	if err != nil {
		return p, err
	}
	p.unitOld = filepath.Join(cfg, "systemd", "user", state.OldName+".service")
	p.unitNew = filepath.Join(cfg, "systemd", "user", state.NewName+".service")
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
	for _, u := range []string{state.OldName + ".service", state.NewName + ".service"} {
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
		if base != state.OldName && base != state.NewName {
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
		if es, err := os.ReadDir(p.newState); err == nil && len(es) > 0 {
			out = append(out, p.newState+" gibt es schon (nicht leer) – bitte ansehen")
		}
	}
	return out
}

func cmdMove(args []string) error {
	fs := flag.NewFlagSet("umzug", flag.ExitOnError)
	run := fs.Bool("apply", false, "wirklich umziehen bzw. aktualisieren (sonst nur Probelauf)")
	back := fs.Bool("undo", false, "Umzug rückgängig machen")
	alias(fs, "ausfuehren", "apply", "zurueck", "undo")
	_ = fs.Parse(args)
	p, err := planMove()
	if err != nil {
		return err
	}
	if *back {
		return moveBack(p, *run)
	}
	what := "Umzug auf neutrale Namen"
	if p.moved {
		what = "Aktualisierung (Umzug ist schon erfolgt)"
	}
	fmt.Println(what + ":")
	fmt.Printf("  1. Programm         %s → %s\n", p.exe, p.prog)
	fmt.Printf("  2. Erweiterung      eingebettet → %s\n", p.ext)
	fmt.Printf("     Personas         %s → %s\n", p.personaSrc, p.pers)
	if !p.moved {
		fmt.Printf("  3. Zustand          %s → %s (verschieben)\n", p.oldState, p.newState)
	}
	fmt.Printf("  4. Native-Messaging %s → %s\n", filepath.Join(p.braveDD, "NativeMessagingHosts", bridge.HostName()+".json"), p.prog)
	fmt.Printf("  5. Dienst           %s (ohne Persona und SIAS_*-Variable)\n", p.unitNew)
	fmt.Printf("  6. Test-Instanz     neu einrichten (%s)\n", p.testDD)
	hs := moveObstacles(p, p.moved)
	if err := needIdentity(); err != nil {
		hs = append(hs, err.Error())
	}
	if len(hs) > 0 {
		fmt.Println("\nGeht gerade nicht:")
		for _, h := range hs {
			fmt.Println("  ✗ " + h)
		}
		return errors.New("Vorbedingungen nicht erfüllt")
	}
	if !*run {
		fmt.Println("\nProbelauf – nichts geändert. Ausführen: sias move -apply")
		return nil
	}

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
		_ = os.Remove(p.newState) // created empty (e.g. by a call of Dir) – otherwise rename fails
		if err := os.Rename(p.oldState, p.newState); err != nil {
			return fmt.Errorf("Zustand verschieben: %w", err)
		}
		b, _ := json.MarshalIndent(info, "", "  ")
		if err := os.WriteFile(filepath.Join(p.newState, state.Marker), b, 0o600); err != nil {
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
	if p.moved {
		fmt.Println("\nAktualisiert. Die Erweiterung lädt sias beim nächsten Einschalten selbst neu (gleicher Pfad).")
		if service.Active() == "active" {
			fmt.Println("Der Dienst läuft noch mit dem alten Programm – neu starten: sias disable && sias enable")
		}
		return nil
	}
	fmt.Println("\nErledigt. Jetzt bitte selbst:")
	fmt.Println("  a) Alten Dienst entfernen:  rm " + p.unitOld + " && systemctl --user daemon-reload")
	fmt.Println("  b) In Brave, Profil „Freizeit“ (und jedes weitere Rausch-Profil): brave://extensions →")
	fmt.Println("     Entwicklermodus → „Entpackte Erweiterung laden“ → " + p.ext)
	fmt.Println("     Bleibt „" + bridge.ParkTitle() + "“ doppelt oder mit altem Pfad stehen: alte entfernen, neue laden.")
	fmt.Println("  c) In " + i3Config() + " die Startzeile ändern auf:")
	fmt.Println("     exec --no-startup-id " + service.StartCmd())
	fmt.Println("  d) Danach wie gewohnt: sias enable (startet " + state.NewName + ".service)")
	fmt.Println("Rückgängig: sias move -undo -apply")
	return nil
}

func moveBack(p movePlan, run bool) error {
	if !p.moved {
		return errors.New("kein Umzug erfolgt")
	}
	var info moveInfo
	if b, err := os.ReadFile(filepath.Join(p.newState, state.Marker)); err == nil {
		_ = compat.UnmarshalJSON(b, &info)
	}
	fmt.Println("Umzug rückgängig machen:")
	fmt.Printf("  Zustand            %s → %s\n", p.newState, p.oldState)
	fmt.Printf("  Native-Messaging   → %s\n", info.OldProgram)
	fmt.Printf("  Dienst             %s entfernen (die alte Unit %s muss wieder da sein)\n", p.unitNew, p.unitOld)
	if hs := moveObstacles(p, false); len(hs) > 0 {
		for _, h := range hs {
			fmt.Println("  ✗ " + h)
		}
		return errors.New("Vorbedingungen nicht erfüllt")
	}
	if _, err := os.Stat(p.oldState); err == nil {
		return fmt.Errorf("%s gibt es schon – bitte ansehen", p.oldState)
	}
	if info.OldProgram == "" {
		return errors.New("altes Programm unbekannt (Marker unlesbar)")
	}
	if !run {
		fmt.Println("\nProbelauf – nichts geändert. Ausführen: sias move -undo -apply")
		return nil
	}
	if err := os.Remove(filepath.Join(p.newState, state.Marker)); err != nil {
		return err
	}
	if err := os.Rename(p.newState, p.oldState); err != nil {
		return err
	}
	if _, err := bridge.Install(p.braveDD, info.OldProgram); err != nil {
		return err
	}
	if _, err := os.Stat(filepath.Join(p.oldState, "test-brave")); err == nil {
		_, _ = bridge.Install(filepath.Join(p.oldState, "test-brave"), info.OldProgram)
	}
	_ = os.Remove(p.unitNew)
	fmt.Println("Zurück. Jetzt bitte selbst: systemctl --user daemon-reload; Startzeile in " + i3Config() + " wieder auf")
	fmt.Println("  " + service.StartCmd() + "; in Brave die Erweiterung aus")
	fmt.Println("  " + info.OldExt + " laden. Programm und Daten unter " + p.prog + " und " + p.data + " kannst du löschen.")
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
