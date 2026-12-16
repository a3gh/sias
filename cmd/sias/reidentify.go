package main

// sias reidentify: an existing installation gets a new identity (extension key and ID, host name,
// extension name) and a new installation name in one step (OPEN-SOURCE.md 9.2, step 2: "change an
// existing installation"). Afterwards nothing on the computer carries the old names – installations
// from before 16.12.2026 lose every special case of "reading-helper" (marker, monitor names and
// size, default behaviour values). Like sias move it never calls systemctl; the user (or whoever
// they ask) reloads the units, loads the new extension in Brave and starts the service.

import (
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	"sias/extension"
	"sias/internal/brave"
	"sias/internal/bridge"
	"sias/internal/identity"
	"sias/internal/service"
	"sias/internal/state"
	"sias/internal/wm"
)

// reidFile: in the state folder after a change; it only names the backup folder, which holds
// everything about the old names (undo.json and copies) – delete that folder once the new
// identity works, and nothing on the computer knows the old names any more.
const reidFile = "reidentified.json"

// reidUndo: the file in the backup folder that sias reidentify -undo reads.
const reidUndo = "undo.json"

type reidPointer struct {
	Backup string `json:"backup"` // relative to the state folder
}

type reidInfo struct {
	From        string             `json:"from"`                   // previous installation name
	OldMarker   *string            `json:"old_marker,omitempty"`   // content of the previous marker, byte for byte
	OldIdentity *identity.Identity `json:"old_identity,omitempty"` // nil: there was no identity.json
	OldTitle    string             `json:"old_title"`              // park window title before
	OldStart    string             `json:"old_start"`              // i3 start command before
	OldExt      string             `json:"old_extension"`          // where Brave loaded the old extension
	Backup      string             `json:"backup"`                 // folder (in the state folder) with copies
	I3Changed   int                `json:"i3_changed"`             // lines replaced in the i3 configuration
}

// reidPaths: the places of one installation name.
type reidPaths struct {
	name                         string
	state, data, lib, prog, conf string
	unit, runtime                string
}

func reidPathsFor(n string) (reidPaths, error) {
	p := reidPaths{name: n}
	sb, err := state.StateBase()
	if err != nil {
		return p, err
	}
	db, err := state.DataBase()
	if err != nil {
		return p, err
	}
	if p.prog, err = state.ProgramPathFor(n); err != nil {
		return p, err
	}
	cfg, err := os.UserConfigDir()
	if err != nil {
		return p, err
	}
	p.state, p.data, p.lib = filepath.Join(sb, n), filepath.Join(db, n), filepath.Dir(p.prog)
	p.conf = filepath.Join(cfg, n)
	p.unit = filepath.Join(cfg, "systemd", "user", n+".service")
	if rt := os.Getenv("XDG_RUNTIME_DIR"); rt != "" {
		p.runtime = filepath.Join(rt, n)
	}
	return p, nil
}

func (p reidPaths) dirs() []string { return []string{p.state, p.data, p.lib, p.conf} }

type reidPlan struct {
	from, to       reidPaths
	oldID, newID   identity.Identity
	ownID          bool
	braveDD, exe   string
	i3             string
	extNamePending bool // the extension name is drawn when it runs
}

func planReid(extName, name string) (reidPlan, error) {
	var r reidPlan
	cur, moved, err := state.Status()
	if err != nil {
		return r, err
	}
	if !moved {
		return r, errors.New("die Installation ist noch nicht umgezogen – dort genügt sias setup (Name und Identität sind noch frei)")
	}
	if r.from, err = reidPathsFor(cur); err != nil {
		return r, err
	}
	if r.oldID, r.ownID, err = identity.Load(); err != nil {
		return r, err
	}
	if r.newID, err = identity.Generate(); err != nil {
		return r, err
	}
	r.extNamePending = extName == ""
	if extName != "" {
		if err := identity.CheckName(extName); err != nil {
			return r, err
		}
		r.newID.Name = extName
	}
	if name == "" {
		name = state.Slug(r.newID.Name)
	}
	if err := state.CheckName(name); err != nil {
		return r, fmt.Errorf("Name der Installation „%s“: %v – selbst wählen: -name <name>", name, err)
	}
	if name == cur {
		return r, fmt.Errorf("die Installation heißt schon %q", name)
	}
	if r.to, err = reidPathsFor(name); err != nil {
		return r, err
	}
	if r.braveDD, err = brave.UserDataDir(); err != nil {
		return r, err
	}
	exe, err := os.Executable()
	if err != nil {
		return r, err
	}
	r.exe, _ = filepath.EvalSymlinks(exe)
	r.i3 = i3Config()
	return r, nil
}

// reidObstacles: what stands in the way (empty = free).
func reidObstacles(r reidPlan) []string {
	mp := movePlan{name: r.from.name, oldName: r.from.name, oldState: r.from.state, newState: r.from.state,
		testDD: filepath.Join(r.from.state, "test-brave"), moved: true}
	out := moveObstacles(mp, false)
	if service.ActiveUnit(r.from.name+".service") != "" {
		out = append(out, "Dienst "+r.from.name+".service läuft – erst: systemctl --user stop "+r.from.name+".service")
	}
	for _, d := range append(r.to.dirs(), r.to.unit) {
		if _, err := os.Stat(d); err == nil {
			out = append(out, d+" gibt es schon – bitte ansehen")
		}
	}
	return dedupe(out)
}

func dedupe(xs []string) []string {
	seen := map[string]bool{}
	out := []string{}
	for _, x := range xs {
		if !seen[x] {
			seen[x] = true
			out = append(out, x)
		}
	}
	return out
}

func cmdReidentify(args []string) error {
	fs := flag.NewFlagSet("reidentify", flag.ExitOnError)
	run := fs.Bool("apply", false, "wirklich umstellen (sonst nur Probelauf)")
	back := fs.Bool("undo", false, "Umstellung rückgängig machen")
	extName := fs.String("ext-name", "", "Name der neuen Erweiterung (Standard: aus dem Vorrat gezogen)")
	name := fs.String("name", "", "Name der Installation (Standard: aus dem Erweiterungsnamen)")
	alias(fs, "ausfuehren", "apply", "zurueck", "undo")
	asJSON, args := jsonFlag(args)
	_ = fs.Parse(args)
	rep := &moveReport{Action: "reidentify", DryRun: !*run, Obstacles: []string{}, Todo: []string{}}
	say, sayf := moveOut(asJSON)
	if *back {
		rep.Action = "reidentify_undo"
		return rep.finish(asJSON, reidBack(*run, rep, say))
	}
	r, err := planReid(*extName, *name)
	if err != nil {
		return rep.finish(asJSON, err)
	}
	newName := "„" + r.to.name + "“"
	extShown := "„" + r.newID.Name + "“"
	if r.extNamePending {
		newName, extShown = "aus dem Erweiterungsnamen", "beim Ausführen gezogen"
	} else {
		rep.Name = r.to.name
	}
	rep.Steps = map[string]string{"from": r.from.name, "state_from": r.from.state, "data_from": r.from.data,
		"program_from": r.from.prog, "unit_from": r.from.unit, "i3_config": r.i3}
	say("Neue Identität für die Installation „" + r.from.name + "“:")
	sayf("  1. Erweiterung      „%s“ (%s) → neuer Schlüssel, neue ID, Name %s\n", r.oldID.Name, r.oldID.ExtensionID, extShown)
	sayf("  2. Host             %s → neu gezogen\n", r.oldID.HostName)
	sayf("  3. Installation     %s → %s (Zustand, Daten, Programm, Konfiguration, Dienst)\n", r.from.name, newName)
	sayf("  4. Virtueller Monitor %s wird entfernt; der Dienst legt den neuen beim Start an\n", wm.VirtOutput())
	sayf("  5. i3-Konfiguration  Fensterregel und Startzeile (Sicherung im Zustand)\n")
	say("  Verhaltenswerte und Monitorgröße werden für die neue Identität neu gezogen.")
	if hs := reidObstacles(r); len(hs) > 0 {
		rep.Obstacles = hs
		say("\nGeht gerade nicht:")
		for _, h := range hs {
			say("  ✗ " + h)
		}
		return rep.finish(asJSON, errors.New("Vorbedingungen nicht erfüllt"))
	}
	if !*run {
		say("\nProbelauf – nichts geändert. Ausführen: sias reidentify -apply")
		return rep.finish(asJSON, nil)
	}
	return rep.finish(asJSON, applyReid(r, rep, say))
}

// applyReid carries out the change. Order: everything that needs the old names first (monitor,
// copies), then the folders, then the files that point to the new places.
func applyReid(r reidPlan, rep *moveReport, say func(...any)) error {
	info := reidInfo{From: r.from.name, OldTitle: r.oldID.Name, OldStart: service.StartCmd(),
		OldExt: filepath.Join(r.from.data, "extension")}
	if r.ownID {
		old := r.oldID
		info.OldIdentity = &old
	}
	// Copies (they move along with the state folder).
	stamp := time.Now().Format("20060102-150405")
	bak := filepath.Join(r.from.state, "backup", "reidentify-"+stamp)
	if err := os.MkdirAll(bak, 0o700); err != nil {
		return err
	}
	info.Backup = filepath.Join("backup", "reidentify-"+stamp)
	for _, f := range []string{r.from.unit, r.i3, hostManifest(r.braveDD, r.oldID.HostName),
		hostManifest(filepath.Join(r.from.state, "test-brave"), r.oldID.HostName)} {
		if b, err := os.ReadFile(f); err == nil {
			_ = os.WriteFile(filepath.Join(bak, strings.ReplaceAll(strings.TrimPrefix(f, "/"), "/", "_")), b, 0o600)
		}
	}
	marker := filepath.Join(r.from.state, state.MarkerFor(r.from.name))
	if b, err := os.ReadFile(marker); err == nil {
		m := string(b)
		info.OldMarker = &m
	}
	// Virtual monitor under the old names (afterwards nobody knows them any more).
	if removed, err := wm.TeardownVirt(); err != nil {
		say("  Hinweis: virtueller Monitor: " + err.Error())
	} else if removed {
		say("  Virtueller Monitor " + wm.VirtOutput() + " entfernt")
	}
	// Folders.
	for i, d := range r.from.dirs() {
		if _, err := os.Stat(d); err != nil {
			continue
		}
		if err := os.MkdirAll(filepath.Dir(r.to.dirs()[i]), 0o700); err != nil {
			return err
		}
		if err := os.Rename(d, r.to.dirs()[i]); err != nil {
			return fmt.Errorf("%s verschieben: %w", d, err)
		}
	}
	oldProg := filepath.Join(r.to.lib, filepath.Base(r.from.prog))
	if err := os.Remove(oldProg); err != nil && !errors.Is(err, os.ErrNotExist) {
		return err
	}
	if err := copyAtomic(r.exe, r.to.prog, 0o755); err != nil {
		return fmt.Errorf("Programm: %w", err)
	}
	// Marker and identity: from here on the new name applies.
	if err := writeReidInfo(r.to.state, info); err != nil {
		return err
	}
	ptr, _ := json.Marshal(reidPointer{Backup: info.Backup})
	if err := os.WriteFile(filepath.Join(r.to.state, reidFile), ptr, 0o600); err != nil {
		return err
	}
	if err := os.WriteFile(filepath.Join(r.to.state, state.MarkerFor(r.to.name)), []byte("{}"), 0o600); err != nil {
		return err
	}
	_ = os.Remove(filepath.Join(r.to.state, state.MarkerFor(r.from.name)))
	if n, _, err := state.Status(); err != nil || n != r.to.name {
		return fmt.Errorf("Name nach dem Umstellen unklar: %q %v", n, err)
	}
	if err := identity.Save(r.newID); err != nil {
		return fmt.Errorf("Identität: %w", err)
	}
	// Files pointing to the new places.
	if err := extension.Write(filepath.Join(r.to.data, "extension")); err != nil {
		return fmt.Errorf("Erweiterung: %w", err)
	}
	testDD := filepath.Join(r.to.state, "test-brave")
	for _, dd := range []string{r.braveDD, testDD} {
		if _, err := os.Stat(dd); err != nil {
			continue
		}
		_ = os.Remove(hostManifest(dd, r.oldID.HostName))
		if _, err := bridge.Install(dd, r.to.prog); err != nil {
			return fmt.Errorf("Native-Messaging-Host: %w", err)
		}
	}
	if err := writeAtomic(r.to.unit, []byte(service.Unit(r.to.prog, "", "")), 0o644); err != nil {
		return fmt.Errorf("Dienst: %w", err)
	}
	_ = os.Remove(r.from.unit)
	if r.from.runtime != "" {
		_ = os.RemoveAll(r.from.runtime) // service stopped: only daemon.json and the lock
	}
	n, err := replaceI3(r.i3, r.oldID.Name, r.newID.Name, info.OldStart, service.StartCmd())
	if err != nil {
		say("  Hinweis: i3-Konfiguration: " + err.Error())
	}
	info.I3Changed = n
	_ = writeReidInfo(r.to.state, info)

	rep.Applied, rep.Name = true, r.to.name
	if rep.Steps == nil {
		rep.Steps = map[string]string{}
	}
	rep.StartCmd, rep.OldUnit, rep.OldExtension = service.StartCmd(), r.from.unit, info.OldExt
	rep.Steps["state"], rep.Steps["data"], rep.Steps["program"] = r.to.state, r.to.data, r.to.prog
	rep.Steps["unit"], rep.Steps["extension"] = r.to.unit, filepath.Join(r.to.data, "extension")
	rep.Todo = []string{"daemon_reload", "i3_reload", "load_extension", "remove_old_extension", "start"}
	say(fmt.Sprintf("\nUmgestellt: Installation „%s“, Erweiterung „%s“ (%s); i3-Konfiguration: %d Zeile(n) ersetzt.",
		r.to.name, r.newID.Name, r.newID.ExtensionID, n))
	say("Jetzt bitte selbst:")
	say("  a) systemctl --user daemon-reload; i3 neu laden (i3-msg reload)")
	say("  b) In Brave, in jedem Rausch-Profil (heute „" + r.oldID.Name + "“ geladen): brave://extensions →")
	say("     „" + r.oldID.Name + "“ entfernen, „Entpackte Erweiterung laden“ → " + filepath.Join(r.to.data, "extension"))
	say("  c) Erst danach den Dienst starten: " + service.StartCmd())
	say("Rückgängig: sias reidentify -undo -apply")
	return nil
}

func writeReidInfo(stateDir string, info reidInfo) error {
	b, _ := json.MarshalIndent(info, "", "  ")
	return os.WriteFile(filepath.Join(stateDir, info.Backup, reidUndo), b, 0o600)
}

func hostManifest(dd, host string) string {
	return filepath.Join(dd, "NativeMessagingHosts", host+".json")
}

// replaceI3 swaps the window rule (title) and the start line in the i3 configuration; other lines
// stay. Returns the number of changed lines.
func replaceI3(path, oldTitle, newTitle, oldStart, newStart string) (int, error) {
	b, err := os.ReadFile(path)
	if err != nil {
		return 0, err
	}
	n := 0
	lines := strings.Split(string(b), "\n")
	oldRule := strings.Split(wm.RuleSnippet(oldTitle), "\n")
	newRule := strings.Split(wm.RuleSnippet(newTitle), "\n")
	for i, l := range lines {
		t := strings.TrimSpace(l)
		for j := range oldRule {
			if t == oldRule[j] {
				lines[i] = strings.Replace(l, oldRule[j], newRule[j], 1)
				n++
			}
		}
		if oldStart != newStart && strings.HasPrefix(t, "exec") && strings.Contains(l, oldStart) {
			lines[i] = strings.Replace(l, oldStart, newStart, 1)
			n++
		}
	}
	if n == 0 {
		return 0, nil
	}
	fi, err := os.Stat(path)
	if err != nil {
		return 0, err
	}
	return n, writeAtomic(path, []byte(strings.Join(lines, "\n")), fi.Mode().Perm())
}

// reidBack undoes a change: folders, marker, identity, extension, host, unit and i3 lines back.
func reidBack(run bool, rep *moveReport, say func(...any)) error {
	cur, moved, err := state.Status()
	if err != nil {
		return err
	}
	to, err := reidPathsFor(cur)
	if err != nil {
		return err
	}
	info, err := readReid(to.state)
	if err != nil || !moved {
		return fmt.Errorf("keine Umstellung zum Rückgängigmachen gefunden (%v)", err)
	}
	from, err := reidPathsFor(info.From)
	if err != nil {
		return err
	}
	curID := identity.Current()
	rep.Name = info.From
	rep.Steps = map[string]string{"from": cur, "to": info.From}
	say("Umstellung rückgängig machen: „" + cur + "“ → „" + info.From + "“, Erweiterung „" + curID.Name + "“ → vorherige")
	mp := movePlan{name: cur, oldName: cur, oldState: to.state, newState: to.state,
		testDD: filepath.Join(to.state, "test-brave"), moved: true}
	hs := moveObstacles(mp, false)
	if service.ActiveUnit(cur+".service") != "" {
		hs = append(hs, "Dienst "+cur+".service läuft – erst: systemctl --user stop "+cur+".service")
	}
	for _, d := range append(from.dirs(), from.unit) {
		if _, err := os.Stat(d); err == nil {
			hs = append(hs, d+" gibt es schon – bitte ansehen")
		}
	}
	if hs = dedupe(hs); len(hs) > 0 {
		rep.Obstacles = hs
		for _, h := range hs {
			say("  ✗ " + h)
		}
		return errors.New("Vorbedingungen nicht erfüllt")
	}
	if !run {
		say("\nProbelauf – nichts geändert. Ausführen: sias reidentify -undo -apply")
		return nil
	}
	return applyReidBack(info, rep, say)
}

func readReid(stateDir string) (reidInfo, error) {
	var ptr reidPointer
	var info reidInfo
	b, err := os.ReadFile(filepath.Join(stateDir, reidFile))
	if err != nil {
		return info, err
	}
	if err := json.Unmarshal(b, &ptr); err != nil || ptr.Backup == "" {
		return info, fmt.Errorf("%s unlesbar", reidFile)
	}
	if b, err = os.ReadFile(filepath.Join(stateDir, ptr.Backup, reidUndo)); err != nil {
		return info, fmt.Errorf("Sicherung %s fehlt – rückgängig geht nicht mehr", ptr.Backup)
	}
	return info, json.Unmarshal(b, &info)
}

// applyReidBack carries out the undo described by info.
func applyReidBack(info reidInfo, rep *moveReport, say func(...any)) error {
	cur := state.Name()
	to, err := reidPathsFor(cur)
	if err != nil {
		return err
	}
	from, err := reidPathsFor(info.From)
	if err != nil {
		return err
	}
	curID := identity.Current()
	braveDD, err := brave.UserDataDir()
	if err != nil {
		return err
	}
	exe, _ := os.Executable()
	exe, _ = filepath.EvalSymlinks(exe)
	newStart := service.StartCmd()
	if _, err := wm.TeardownVirt(); err != nil {
		say("  Hinweis: virtueller Monitor: " + err.Error())
	}
	for i, d := range to.dirs() {
		if _, err := os.Stat(d); err != nil {
			continue
		}
		if err := os.Rename(d, from.dirs()[i]); err != nil {
			return fmt.Errorf("%s zurück: %w", d, err)
		}
	}
	_ = os.Remove(filepath.Join(from.lib, filepath.Base(to.prog)))
	if err := copyAtomic(exe, from.prog, 0o755); err != nil {
		return fmt.Errorf("Programm: %w", err)
	}
	oldMarker := []byte("{}")
	if info.OldMarker != nil {
		oldMarker = []byte(*info.OldMarker)
	}
	if err := os.WriteFile(filepath.Join(from.state, state.MarkerFor(info.From)), oldMarker, 0o600); err != nil {
		return err
	}
	_ = os.Remove(filepath.Join(from.state, state.MarkerFor(cur)))
	_ = os.Remove(filepath.Join(from.state, reidFile))
	if info.OldIdentity != nil {
		if err := identity.Save(*info.OldIdentity); err != nil {
			return err
		}
	} else {
		f, _ := identity.File()
		_ = os.Remove(f)
		identity.Forget()
	}
	if err := extension.Write(filepath.Join(from.data, "extension")); err != nil {
		return fmt.Errorf("Erweiterung: %w", err)
	}
	for _, dd := range []string{braveDD, filepath.Join(from.state, "test-brave")} {
		if _, err := os.Stat(dd); err != nil {
			continue
		}
		_ = os.Remove(hostManifest(dd, curID.HostName))
		if _, err := bridge.Install(dd, from.prog); err != nil {
			return fmt.Errorf("Native-Messaging-Host: %w", err)
		}
	}
	if err := writeAtomic(from.unit, []byte(service.Unit(from.prog, "", "")), 0o644); err != nil {
		return err
	}
	_ = os.Remove(to.unit)
	if to.runtime != "" {
		_ = os.RemoveAll(to.runtime)
	}
	if _, err := replaceI3(i3Config(), curID.Name, info.OldTitle, newStart, info.OldStart); err != nil {
		say("  Hinweis: i3-Konfiguration: " + err.Error())
	}
	rep.Applied = true
	rep.Todo = []string{"daemon_reload", "i3_reload", "load_extension", "remove_new_extension", "start"}
	say("Zurück. Jetzt bitte selbst: systemctl --user daemon-reload; i3-msg reload; in Brave „" + curID.Name +
		"“ entfernen und " + filepath.Join(from.data, "extension") + " laden; dann " + service.StartCmd())
	return nil
}
