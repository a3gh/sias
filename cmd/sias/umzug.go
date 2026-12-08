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
	"strconv"
	"strings"

	"sias/extension"
	"sias/internal/brave"
	"sias/internal/bridge"
	"sias/internal/persona"
	"sias/internal/service"
	"sias/internal/state"
)

// Umzug auf neutrale Namen (P3): Programm, Erweiterung, Personas, Zustand, Native-Messaging-Host
// und Dienst heißen danach „reading-helper“ statt „sias“. Ohne -ausfuehren nur ein Probelauf.
// systemctl ruft der Befehl nie auf – die Schritte am Dienst und in Brave macht der Nutzer.
// Nach dem Umzug aktualisiert ein erneuter Aufruf Programm, Erweiterung und Personas.

type umzugInfo struct {
	AltesProgramm string `json:"altes_programm"`
	AlteErw       string `json:"alte_erweiterung"`
}

type umzugPlan struct {
	exe, prog, data, ext, pers string
	oldState, newState         string
	braveDD, testDD            string
	unitOld, unitNew           string
	moved                      bool
	personaSrc                 string
}

func planUmzug() (umzugPlan, error) {
	var p umzugPlan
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

// umzugHindernisse: Was einem Umzug jetzt im Weg steht (leer = frei).
//
// Nach dem Umzug (Aktualisierung) stören laufender Dienst und Host nicht: Programm, Erweiterung
// und Personas werden atomar ersetzt, ein laufender Prozess behält seine alte Datei.
func umzugHindernisse(p umzugPlan, update bool) []string {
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

func cmdUmzug(args []string) error {
	fs := flag.NewFlagSet("umzug", flag.ExitOnError)
	run := fs.Bool("ausfuehren", false, "wirklich umziehen bzw. aktualisieren (sonst nur Probelauf)")
	back := fs.Bool("zurueck", false, "Umzug rückgängig machen")
	_ = fs.Parse(args)
	p, err := planUmzug()
	if err != nil {
		return err
	}
	if *back {
		return umzugZurueck(p, *run)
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
	fmt.Printf("  4. Native-Messaging %s → %s\n", filepath.Join(p.braveDD, "NativeMessagingHosts", bridge.HostName+".json"), p.prog)
	fmt.Printf("  5. Dienst           %s (ohne Persona und SIAS_*-Variable)\n", p.unitNew)
	fmt.Printf("  6. Test-Instanz     neu einrichten (%s)\n", p.testDD)
	if hs := umzugHindernisse(p, p.moved); len(hs) > 0 {
		fmt.Println("\nGeht gerade nicht:")
		for _, h := range hs {
			fmt.Println("  ✗ " + h)
		}
		return errors.New("Vorbedingungen nicht erfüllt")
	}
	if !*run {
		fmt.Println("\nProbelauf – nichts geändert. Ausführen: sias umzug -ausfuehren")
		return nil
	}

	// 1. Programm (atomar)
	if err := copyAtomic(p.exe, p.prog, 0o755); err != nil {
		return fmt.Errorf("Programm: %w", err)
	}
	// 2. Erweiterung und Personas
	if err := extension.Write(p.ext); err != nil {
		return fmt.Errorf("Erweiterung: %w", err)
	}
	if err := copyPersonas(p.personaSrc, p.pers); err != nil {
		return fmt.Errorf("Personas: %w", err)
	}
	// 3. Zustand verschieben, dann Marker (ab hier gilt der neue Name)
	if !p.moved {
		info := umzugInfo{}
		if b, err := os.ReadFile(filepath.Join(p.braveDD, "NativeMessagingHosts", bridge.HostName+".json")); err == nil {
			var m struct{ Path string }
			_ = json.Unmarshal(b, &m)
			info.AltesProgramm = m.Path
		}
		info.AlteErw = filepath.Join(filepath.Dir(filepath.Dir(p.exe)), "extension")
		_ = os.Remove(p.newState) // leer angelegt (z. B. durch einen Aufruf von Dir) – sonst schlägt rename fehl
		if err := os.Rename(p.oldState, p.newState); err != nil {
			return fmt.Errorf("Zustand verschieben: %w", err)
		}
		b, _ := json.MarshalIndent(info, "", "  ")
		if err := os.WriteFile(filepath.Join(p.newState, state.Marker), b, 0o600); err != nil {
			return fmt.Errorf("Marker: %w", err)
		}
	}
	// 4. Native-Messaging-Host auf das neue Programm (erst jetzt: es liegt bereit)
	if _, err := bridge.Install(p.braveDD, p.prog); err != nil {
		return fmt.Errorf("Native-Messaging-Host: %w", err)
	}
	// 5. Unit (systemctl macht der Nutzer)
	if err := os.MkdirAll(filepath.Dir(p.unitNew), 0o755); err != nil {
		return err
	}
	if err := writeAtomic(p.unitNew, []byte(service.Unit(p.prog, "", "")), 0o644); err != nil {
		return fmt.Errorf("Dienst: %w", err)
	}
	// 6. Test-Instanz: ihr Manifest zeigt auf das Programm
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
	fmt.Println("     Bleibt „Reading Helper“ doppelt oder mit altem Pfad stehen: alte entfernen, neue laden.")
	fmt.Println("  c) In " + i3Config() + " die Startzeile ändern auf:")
	fmt.Println("     exec --no-startup-id " + service.StartCmd())
	fmt.Println("  d) Danach wie gewohnt: sias enable (startet " + state.NewName + ".service)")
	fmt.Println("Rückgängig: sias umzug -zurueck -ausfuehren")
	return nil
}

func umzugZurueck(p umzugPlan, run bool) error {
	if !p.moved {
		return errors.New("kein Umzug erfolgt")
	}
	var info umzugInfo
	if b, err := os.ReadFile(filepath.Join(p.newState, state.Marker)); err == nil {
		_ = json.Unmarshal(b, &info)
	}
	fmt.Println("Umzug rückgängig machen:")
	fmt.Printf("  Zustand            %s → %s\n", p.newState, p.oldState)
	fmt.Printf("  Native-Messaging   → %s\n", info.AltesProgramm)
	fmt.Printf("  Dienst             %s entfernen (die alte Unit %s muss wieder da sein)\n", p.unitNew, p.unitOld)
	if hs := umzugHindernisse(p, false); len(hs) > 0 {
		for _, h := range hs {
			fmt.Println("  ✗ " + h)
		}
		return errors.New("Vorbedingungen nicht erfüllt")
	}
	if _, err := os.Stat(p.oldState); err == nil {
		return fmt.Errorf("%s gibt es schon – bitte ansehen", p.oldState)
	}
	if info.AltesProgramm == "" {
		return errors.New("altes Programm unbekannt (Marker unlesbar)")
	}
	if !run {
		fmt.Println("\nProbelauf – nichts geändert. Ausführen: sias umzug -zurueck -ausfuehren")
		return nil
	}
	if err := os.Remove(filepath.Join(p.newState, state.Marker)); err != nil {
		return err
	}
	if err := os.Rename(p.newState, p.oldState); err != nil {
		return err
	}
	if _, err := bridge.Install(p.braveDD, info.AltesProgramm); err != nil {
		return err
	}
	if _, err := os.Stat(filepath.Join(p.oldState, "test-brave")); err == nil {
		_, _ = bridge.Install(filepath.Join(p.oldState, "test-brave"), info.AltesProgramm)
	}
	_ = os.Remove(p.unitNew)
	fmt.Println("Zurück. Jetzt bitte selbst: systemctl --user daemon-reload; Startzeile in " + i3Config() + " wieder auf")
	fmt.Println("  " + service.StartCmd() + "; in Brave die Erweiterung aus")
	fmt.Println("  " + info.AlteErw + " laden. Programm und Daten unter " + p.prog + " und " + p.data + " kannst du löschen.")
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

// copyPersonas kopiert die Persona-Dateien (*.toml) und ersetzt dabei den ganzen Ordner atomar.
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
