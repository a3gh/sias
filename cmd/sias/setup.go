package main

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sias/extension"
	"sias/internal/brave"
	"sias/internal/bridge"
	"sias/internal/daemon"
	"sias/internal/identity"
	"sias/internal/safety"
	"sias/internal/service"
	"sias/internal/state"
	"sias/internal/wm"
	"sort"
	"strings"
)

// setupStep is one step of the setup. A graphical interface shows the list, explains each step
// and runs the automatic ones one at a time (sias setup run <id>); manual ones carry the
// instruction for the person. The list is computed fresh each time from the system.
type setupStep struct {
	ID       string `json:"id"`
	Title    string `json:"title"`
	Done     bool   `json:"done"`
	Auto     bool   `json:"auto"`               // sias setup run <id> does it
	Optional bool   `json:"optional,omitempty"` // recommended, may be skipped
	Detail   string `json:"detail"`             // state or what is missing
	Howto    string `json:"howto,omitempty"`    // instruction for manual steps
	Command  string `json:"command,omitempty"`  // equivalent single command
	run      func() error
}

func setupSteps() []setupStep {
	var steps []setupStep
	add := func(s setupStep) { steps = append(steps, s) }

	// 1. Identity of this installation.
	id, exists, err := identity.Load()
	switch {
	case err != nil:
		add(setupStep{ID: "identity", Title: "Identität der Installation", Detail: err.Error(),
			Howto: "identity.json von Hand berichtigen oder aus der Sicherung zurückholen"})
	case exists:
		add(setupStep{ID: "identity", Title: "Identität der Installation", Done: true,
			Detail: fmt.Sprintf("Erweiterung „%s“ (%s), Host %s", id.Name, id.ExtensionID, id.HostName)})
	case existingInstall():
		add(setupStep{ID: "identity", Title: "Identität der Installation", Done: true,
			Detail: "bisherige Identität („" + identity.Default.Name + "“, " + identity.Default.ExtensionID + "). " +
				"Sie steht im Quelltext; vor einer Veröffentlichung des Codes ist ein Wechsel nötig (OPEN-SOURCE.md 9.2, Schritt 2)"})
	default:
		add(setupStep{ID: "identity", Title: "Identität der Installation", Auto: true, Command: "sias setup run identity",
			Detail: "neue Installation: eigener Schlüssel, eigene Erweiterungs-ID und eigener Host-Name werden erzeugt",
			run: func() error {
				nid, err := identity.Generate()
				if err != nil {
					return err
				}
				// Choose the installation's name right away, so that the state never lies in
				// a folder called "sias" (sias setup name renames it along until the move).
				if slug := state.Slug(nid.Name); state.CheckName(slug) == nil {
					if err := state.Pend(slug); err != nil {
						return err
					}
				}
				return identity.Save(nid)
			}})
	}

	// 1b. Name of the extension: one's own instead of one from the public pool.
	switch {
	case err != nil:
	case !exists && existingInstall():
		add(setupStep{ID: "name", Title: "Name der Erweiterung", Done: true,
			Detail: "„" + identity.Default.Name + "“ (bisherige Installation)"})
	case !exists:
		add(setupStep{ID: "name", Title: "Name der Erweiterung", Optional: true,
			Detail: "nach der Identität: eigenen Namen wählen (sias setup name <name>)"})
	case !identity.FromPool(id.Name):
		add(setupStep{ID: "name", Title: "Name der Erweiterung", Done: true, Detail: "„" + id.Name + "“ (selbst gewählt)"})
	case extensionInUse() != "":
		add(setupStep{ID: "name", Title: "Name der Erweiterung", Done: true,
			Detail: "„" + id.Name + "“ aus der Liste im Quelltext; die Erweiterung ist schon geladen, ein Wechsel geht erst später"})
	default:
		add(setupStep{ID: "name", Title: "Name der Erweiterung", Optional: true,
			Command: "sias setup name <name> [beschreibung]",
			Detail:  "„" + id.Name + "“ stammt aus einer Liste im öffentlichen Quelltext; ein eigener Name tarnt besser",
			Howto:   "Eigenen Namen wählen, bevor die Erweiterung in Brave geladen wird, z. B.: sias setup name \"Lesezeichen Plus\" (überspringen: Name bleibt „" + id.Name + "“)"})
	}

	// 2. Browser.
	bin, berr := brave.Binary()
	dd, derr := brave.UserDataDir()
	if derr == nil {
		if _, err := os.Stat(filepath.Join(dd, "Local State")); err != nil {
			derr = fmt.Errorf("kein Brave-Datenordner in %s", dd)
		}
	}
	switch {
	case berr != nil:
		add(setupStep{ID: "browser", Title: "Brave", Detail: berr.Error(),
			Howto: "Brave installieren oder den Pfad setzen: sias config set browser.binary <Pfad>"})
	case derr != nil:
		add(setupStep{ID: "browser", Title: "Brave", Detail: derr.Error(),
			Howto: "Brave einmal starten oder den Ordner setzen: sias config set browser.data_dir <Ordner>"})
	default:
		add(setupStep{ID: "browser", Title: "Brave", Done: true, Detail: bin + " · " + dd})
	}

	// 2b. Name of the installation (roadmap step 2): program, service and folders get their own
	// name instead of "sias" – before host and extension, which the move sets up under that name.
	inst := setupStep{ID: "install", Title: "Name der Installation (Programm, Dienst, Ordner)"}
	switch n, moved, nerr := state.Status(); {
	case nerr != nil:
		inst.Detail = nerr.Error()
	case moved:
		inst.Done, inst.Detail = true, "„"+n+"“"
	case n != state.OldName && derr == nil:
		inst.Auto, inst.Command = true, "sias move -apply"
		inst.Howto = "Anderen Namen wählen: sias move -apply -name <name> (3–31 Zeichen, a–z, 0–9, -)"
		inst.Detail = "„" + n + "“ (vorgemerkt); Programm, Dienst und Daten folgen mit dem Umzug"
		inst.run = func() error { return cmdMove([]string{"-apply"}) }
	case !exists:
		inst.Detail = "erst die Identität erzeugen"
	case derr != nil:
		inst.Detail = "erst Brave einrichten"
	default:
		slug := state.Slug(id.Name)
		inst.Command, inst.Howto = "sias move -apply", "Eigenen Namen wählen: sias move -apply -name <name> (3–31 Zeichen, a–z, 0–9, -)"
		if err := state.CheckName(slug); err != nil {
			inst.Detail = "aus dem Erweiterungsnamen folgt kein brauchbarer Name (" + err.Error() + ")"
			inst.Command = "sias move -apply -name <name>"
		} else {
			inst.Auto, inst.Optional = true, false
			inst.Detail = "heißt noch „" + state.OldName + "“; wird „" + slug + "“ (aus dem Erweiterungsnamen)"
			inst.run = func() error { return cmdMove([]string{"-apply"}) }
		}
	}
	add(inst)

	// 3. Native messaging host.
	nm := setupStep{ID: "bridge", Title: "Verbindung Erweiterung ↔ sias (Native Messaging)", Auto: true,
		Command: "sias bridge install", run: func() error { return cmdBridge([]string{"install"}) }}
	if derr == nil {
		var m struct {
			Path string `json:"path"`
		}
		b, err := os.ReadFile(filepath.Join(dd, "NativeMessagingHosts", bridge.HostName()+".json"))
		switch {
		case err != nil:
			nm.Detail = "nicht registriert"
		case json.Unmarshal(b, &m) != nil:
			nm.Detail = "Eintrag unlesbar"
		default:
			if _, err := os.Stat(m.Path); err != nil {
				nm.Detail = "zeigt auf " + m.Path + ", das fehlt"
			} else {
				nm.Done, nm.Detail = true, "→ "+m.Path
			}
		}
	} else {
		nm.Auto, nm.run, nm.Detail = false, nil, "erst Brave einrichten"
	}
	add(nm)

	// 4. Extension files for this identity (Brave loads them unpacked from there).
	ext := extensionDir()
	if extension.Matches(ext) {
		add(setupStep{ID: "extension", Title: "Erweiterung bereitlegen", Done: true, Detail: ext})
	} else {
		add(setupStep{ID: "extension", Title: "Erweiterung bereitlegen", Auto: true, Command: "sias setup run extension",
			Detail: "fehlt oder veraltet in " + ext, run: func() error { return extension.Write(ext) }})
	}

	// 5. Noise profile with the extension, per active persona.
	for _, pid := range activePersonas() {
		s := setupStep{ID: "profile-" + pid, Title: "Rausch-Profil der Persona " + pid}
		p, err := findPersona(pid)
		if err != nil {
			s.Detail = err.Error()
			add(s)
			continue
		}
		if dir, err := daemon.Eligible(p); err == nil {
			s.Done, s.Detail = true, fmt.Sprintf("Profil „%s“ (%s) mit Erweiterung", p.Persona.Profile, dir)
		} else {
			s.Detail = err.Error()
			s.Howto = fmt.Sprintf("Falls das Profil „%s“ fehlt: Brave schließen, dann sias profile create %s. "+
				"Danach in Brave im Profil „%s“: brave://extensions → Entwicklermodus → „Entpackte Erweiterung laden“ → %s",
				p.Persona.Profile, pid, p.Persona.Profile, extensionDir())
		}
		add(s)
	}

	// 6. Window rule (i3).
	title := bridge.ParkTitle()
	if ruleOK := ruleInstalled(title); ruleOK {
		add(setupStep{ID: "windows", Title: "Fensterregel (i3)", Done: true, Detail: "Rausch-Fenster werden sofort versteckt"})
	} else {
		add(setupStep{ID: "windows", Title: "Fensterregel (i3)",
			Detail: "fehlt in " + i3Config() + " – ohne sie erscheinen Rausch-Fenster kurz auf deinem Bildschirm",
			Howto:  "In " + i3Config() + " eintragen und i3 neu laden:\n" + i3Snippet(title)})
	}

	// 7. Calibration.
	if cal, err := daemon.LoadCalibration(); err == nil {
		add(setupStep{ID: "calibrate", Title: "Kalibrierung aus deinem Verlauf", Done: true,
			Detail: "vom " + cal.CreatedAt.Format("02.01.2006")})
	} else {
		add(setupStep{ID: "calibrate", Title: "Kalibrierung aus deinem Verlauf", Auto: true, Command: "sias calibrate",
			Detail: "fehlt (nur Verteilungen wie Uhrzeiten und Verweildauer, keine Adressen)",
			run:    func() error { return cmdCalibrate(nil) }})
	}

	// 8. Block lists.
	bl := ""
	if sd, err := state.Dir(); err == nil {
		bl = filepath.Join(sd, "blocklists")
	}
	if _, has := safety.Age(bl); has {
		add(setupStep{ID: "blocklists", Title: "Sperrlisten (Malware, Phishing)", Done: true, Detail: "vorhanden"})
	} else {
		add(setupStep{ID: "blocklists", Title: "Sperrlisten (Malware, Phishing)", Auto: true, Command: "sias blocklists update",
			Detail: "fehlen (Download)", run: func() error { return cmdBlocklists([]string{"update"}) }})
	}

	// 9. Service.
	if service.Installed() {
		add(setupStep{ID: "service", Title: "Hintergrunddienst", Done: true, Detail: service.Active()})
	} else {
		add(setupStep{ID: "service", Title: "Hintergrunddienst", Auto: true, Command: "sias service install",
			Detail: "nicht eingerichtet", run: func() error { return cmdService([]string{"install"}) }})
	}
	return steps
}

// existingInstall: an installation from before 14.12.2026, recognised by the move marker. It
// keeps the built-in identity. Nothing else counts (a calibration or a registered host could
// come from a new installation that skipped the identity step).
func existingInstall() bool { return state.Moved() }

// needIdentity refuses steps that write the identity into files (host registration, extension)
// as long as a new installation has none: otherwise the public default identity would stick.
func needIdentity() error {
	if existingInstall() {
		return nil
	}
	if _, exists, err := identity.Load(); err != nil || !exists {
		return errors.New("zuerst die eigene Identität erzeugen: sias setup run identity")
	}
	return nil
}

func activePersonas() []string {
	st, _ := state.Load()
	set := map[string]bool{}
	for id := range st.Weights {
		set[id] = true
	}
	if len(set) == 0 {
		id := st.Persona
		if id == "" {
			id = "jonas"
		}
		set[id] = true
	}
	var ids []string
	for id := range set {
		ids = append(ids, id)
	}
	sort.Strings(ids)
	return ids
}

// extensionDir: where Brave loads the extension from: $XDG_DATA_HOME/<name>/extension (after
// the move the folder sias move maintains). Never the repo folder: it carries the default
// identity.
func extensionDir() string {
	if d, err := state.DataDir(); err == nil {
		return filepath.Join(d, "extension")
	}
	b, err := state.DataBase()
	if err != nil {
		return "extension"
	}
	return filepath.Join(b, state.Name(), "extension")
}

func ruleInstalled(title string) bool { return wm.RuleInstalled(i3Config(), title) }

// i3Snippet: the lines of the window rule for the extension's title.
func i3Snippet(title string) string { return wm.RuleSnippet(title) }

// cmdSetup lists the setup steps or runs one. Nothing happens without "run".
func cmdSetup(args []string) error {
	asJSONv, rest := jsonFlag(args)
	asJSON := &asJSONv
	if len(rest) == 0 {
		steps := setupSteps()
		if *asJSON {
			b, err := json.MarshalIndent(steps, "", "  ")
			if err != nil {
				return err
			}
			fmt.Println(string(b))
			return nil
		}
		open := 0
		for i, s := range steps {
			mark, opt := "✓", ""
			switch {
			case s.Done:
			case s.Optional:
				mark, opt = "○", " (empfohlen, kann übersprungen werden)"
			default:
				mark, open = "○", open+1
			}
			fmt.Printf("%s %d. %s%s – %s\n", mark, i+1, s.Title, opt, s.Detail)
			if !s.Done {
				switch {
				case s.Auto:
					fmt.Printf("     erledigen: sias setup run %s\n", s.ID)
				case s.Howto != "":
					for _, l := range strings.Split(s.Howto, "\n") {
						fmt.Println("     " + l)
					}
				}
			}
		}
		if open == 0 {
			fmt.Println("\nEinrichtung vollständig.")
		}
		return nil
	}
	if rest[0] == "name" {
		return setupName(rest[1:], *asJSON)
	}
	if len(rest) != 2 || rest[0] != "run" {
		return errors.New("Aufruf: sias setup [-json] | sias setup run <schritt> | sias setup name <name> [beschreibung]")
	}
	for _, s := range setupSteps() {
		if s.ID != rest[1] {
			continue
		}
		switch {
		case s.Done:
			fmt.Println("Schon erledigt:", s.Title)
			return nil
		case !s.Auto || s.run == nil:
			return fmt.Errorf("%s geht nicht automatisch: %s", s.Title, s.Howto)
		}
		if s.ID != "identity" {
			if err := needIdentity(); err != nil {
				return err
			}
		}
		if err := s.run(); err != nil {
			return err
		}
		fmt.Println("Erledigt:", s.Title)
		return nil
	}
	return fmt.Errorf("unbekannter Schritt %q (sias setup zeigt alle)", rest[1])
}

// setupName lets the person choose the extension's name (and description) instead of the one
// drawn from the pool, which stands in the public code. Only before Brave has the extension:
// afterwards a new name would mean reloading the extension and changing the i3 rule.
func setupName(args []string, asJSON bool) error {
	if len(args) < 1 || len(args) > 2 {
		return errors.New("Aufruf: sias setup name <name> [beschreibung], z. B. sias setup name \"Lesezeichen Plus\"")
	}
	desc := ""
	if len(args) == 2 {
		desc = args[1]
	}
	if err := identity.CheckName(args[0]); err != nil {
		return err
	}
	if p := extensionInUse(); p != "" {
		return fmt.Errorf("die Erweiterung ist in Brave schon geladen (Profil %s); einen neuen Namen übernimmt sias erst, "+
			"wenn das Umstellen einer bestehenden Installation unterstützt wird (OPEN-SOURCE.md 9.2, Schritt 2)", p)
	}
	id, err := identity.Rename(args[0], desc)
	if err != nil {
		return err
	}
	// Before the move the installation's name follows the extension's name.
	note := ""
	if n, moved, err := state.Status(); err == nil && !moved && n != state.OldName {
		slug := state.Slug(id.Name)
		switch err := state.Pend(slug); {
		case slug == n:
		case err != nil:
			note = "Name der Installation bleibt „" + n + "“: " + err.Error()
		default:
			note = "Name der Installation jetzt „" + slug + "“"
		}
	}
	if asJSON {
		return printJSON(id)
	}
	fmt.Printf("Erweiterung heißt jetzt „%s“ (%s).\n", id.Name, id.Description)
	if note != "" {
		fmt.Println(note + ".")
	}
	fmt.Println("Weiter mit sias setup: Erweiterung bereitlegen und die i3-Regel mit dem neuen Titel eintragen.")
	return nil
}

// extensionInUse: folder of a Brave profile that already has this installation's extension, or "".
func extensionInUse() string {
	dd, err := brave.UserDataDir()
	if err != nil {
		return ""
	}
	profs, _, err := brave.Profiles(dd)
	if err != nil {
		return ""
	}
	cur, _, _ := identity.Load()
	for _, p := range profs {
		if brave.ExtensionInstalled(dd, p.Dir, cur.ExtensionID) {
			return p.Dir
		}
	}
	return ""
}
