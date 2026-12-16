// sias – browser traffic simulator. See README.md and DESIGN.md.
package main

import (
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"math/rand/v2"
	"os"
	"os/exec"
	"os/signal"
	"path/filepath"
	"sias/internal/config"
	"sort"
	"strconv"
	"strings"
	"syscall"
	"time"

	"sias/internal/avoid"
	"sias/internal/basis"
	"sias/internal/brave"
	"sias/internal/bridge"
	"sias/internal/budget"
	"sias/internal/calibrate"
	"sias/internal/daemon"
	"sias/internal/discover"
	"sias/internal/drive"
	"sias/internal/generator"
	"sias/internal/persona"
	"sias/internal/probe"
	"sias/internal/safety"
	"sias/internal/schedule"
	"sias/internal/service"
	"sias/internal/state"
	"sias/internal/wm"
	"sias/internal/xvfb"
)

const usage = `sias – Browser-Traffic-Simulator

Steuerung:
  sias status [-json]         Zustand anzeigen (AN / PAUSIERT / AUS) und Dienst
  sias enable                 einschalten (startet den Dienst, falls eingerichtet)
  sias kill                   sofort alles beenden und dauerhaft ausschalten
  sias pause <dauer>          pausieren, z. B. 30m, 2h
  sias resume                 Pause aufheben
  sias persona [use <id> | mix <id>=<gewicht> …]
                              aktive Persona bzw. Mischung anzeigen/setzen (ab der nächsten Sitzung)
  sias inspect [id]           pausieren und das Rausch-Profil sichtbar öffnen (Verlauf ansehen);
                              danach Fenster schließen und sias resume
  sias mode <parallel|autonomous|mixed> [2h | until 18:00]
                              Betriebsmodus, dauerhaft oder befristet (danach gilt wieder der alte)
  sias selftest [-json]       prüfen, ob alles bereit ist (u. a. ob das Dienst-Programm veraltet ist);
                              auch als sias doctor
  sias setup [-json] [run <schritt> | name <name> [beschreibung]]
                              Einrichtung Schritt für Schritt: zeigt, was fehlt; run erledigt einen
                              automatischen Schritt (Identität, Native Messaging, Kalibrierung …);
                              name: Namen der Erweiterung selbst wählen (vor dem Laden in Brave)
  sias version                Git-Stand dieses Programms
  sias config [-json] [check | set <schlüssel> <wert> | unset <schlüssel> | reset | template | path]
                              Einstellungen (echtes Profil, Datenvolumen, Wächter, Brave-Pfade)
                              anzeigen und ändern; -json für Programme

Personas & Brave:
  sias personas [check] [-json]
                              Personas auflisten bzw. prüfen ($SIAS_PERSONAS, Standard ./personas)
  sias profiles [-json]       Brave-Profile und Persona-Zuordnung anzeigen
  sias profiles real <Ordner|auto>
                              dein echtes Profil festlegen (Kalibrierung, Vorlage der Einstellungen);
                              auto = "Default"; steht in der Konfiguration (browser.real_profile)
  sias profile create <id>    Rausch-Profil für eine Persona anlegen (Brave muss geschlossen sein)
  sias calibrate [-days N] [-profile Default]
                              Verlauf auswerten (nur Verteilungen, keine URLs)
  sias basis [-days N] [-unknown N]
                              Basis-Persona aus deinen Themen erzeugen (nur Kategorie-Anteile
                              aus dem Verlauf; Seiten aus dem Katalog; danach wöchentlich neu);
                              -unknown zeigt nur, welche Seiten der Katalog nicht kennt

Entdeckung (F-D1–F-D7, Standard aus):
  sias discovery [on|off]     Status je Persona bzw. ein-/ausschalten
  sias discovery check        reife Kandidaten jetzt offline prüfen (Sperrlisten, UT1, Hostname)
  sias discovery show <id>    neue Domains und gelernte Suchbegriffe einer Persona (F-D12)

Dienst (P1):
  sias blocklists update|check Sperrlisten (Malware/Phishing) laden bzw. alle Startseiten der
                              Personas offline dagegen prüfen (der Daemon lädt sie wöchentlich)
  sias service install [-persona <id>]
                              systemd-User-Dienst einrichten (Start beim Anmelden über i3)
  sias service uninstall      Dienst stoppen und entfernen
  sias metrics [-days 30]     Abnahme 10.5: Datenvolumen und Arbeitsspeicher aus den Stichproben des
                              Dienstes (7 Betriebstage)
  sias corpus [-samples 40]   Abnahme 10.6: gesperrte Kategorien gegen den Filter aller Personas
                              (Korpus, Stichproben aus UT1 und hagezi; offline)
  sias sessions [-since DATUM] [-days 90] [-test]
                              jede Rausch-Sitzung neben deinen Werten: Abstände, neue Tabs, Suchen,
                              Maps (nur lesend, nur Zahlen)
  sias pagetime [-days 7]     je echter Sitzung: geplante gegen tatsächliche Lesezeit, Laden,
                              Einlesen, Banner, Video (nur Zahlen)
  sias reidentify [-ext-name N] [-name n] [-apply] [-undo]
                              neue Identität und neuer Name für eine bestehende Installation
  sias move [-apply] [-undo]
                              auf neutrale Namen (reading-helper) umziehen bzw. aktualisieren;
                              ohne -apply nur Probelauf
  sias virt setup|remove      virtuellen Monitor für Rausch-Fenster anlegen/entfernen
  sias captchas [-days 30]    Captcha-Rate des Rauschens gegen deine (Abnahme 10.7)
  sias testinstance [setup]   eigenes Brave für Testsitzungen (drive -testinstance)
                              (macht der Daemon selbst, solange er läuft)
  sias behavior [-json]       Verhaltenswerte dieser Installation (je Installation gezogen)
  sias plan [-days 7] [-mode M] Vorschau: wann der Scheduler surfen würde (nichts wird gespeichert)
  sias run [-persona <id>] [-v] [-debug]
                              Daemon (startet der Dienst; -debug schreibt URLs ins Journal)

Stufe S2 (echtes Brave):
  sias bridge install         Native-Messaging-Host für die Erweiterung registrieren
  sias drive <id> [-steps N] [-minutes M] [-fast] [-virt] [-search] [-start seite]
                              Test-Sitzung einer Persona in ihrem Brave-Profil (sias muss AN sein)

Phase P0 (Testaufbau S1):
  sias probe fingerprint [-display xvfb|current] [-url URL]
  sias probe compare <echt.json> <test.json>

-json (status, enable, kill, pause, resume, mode, persona, personas, profiles, discovery, selftest,
setup, config, sessions, pagetime, captchas, metrics, traces, plan, blocklists, service, basis,
calibrate, profile create, move) gibt dasselbe maschinenlesbar aus, für Programme wie eine grafische Oberfläche; es darf
an beliebiger Stelle stehen (sias pause 2h -json).

Die deutschen Befehle und Flags von vor dem 14.12.2026 (selbsttest, umzug -ausfuehren, sitzungen,
-tage, …) funktionieren weiter.
`

// hostArg: argument of the native messaging host after the re-exec (see main).
const hostArg = "stdio"

func main() {
	// Started by Brave as native messaging host: the argument is the origin of the extension.
	// The origin (extension ID) would otherwise sit in /proc/<pid>/cmdline for the whole session,
	// readable by every program with user rights (P3): re-exec at once with a neutral argument –
	// same PID, same pipes to Brave. If that fails, the host just runs as it is.
	if len(os.Args) > 1 && strings.HasPrefix(os.Args[1], "chrome-extension://") {
		_ = syscall.Exec("/proc/self/exe", []string{os.Args[0], hostArg}, os.Environ())
		_ = bridge.RunHost(os.Stdin, os.Stdout)
		return
	}
	if len(os.Args) == 2 && os.Args[1] == hostArg {
		_ = bridge.RunHost(os.Stdin, os.Stdout)
		return
	}
	if len(os.Args) < 2 {
		fmt.Print(usage)
		os.Exit(2)
	}
	var err error
	cmd, args := os.Args[1], os.Args[2:]
	if en, ok := oldCommands[cmd]; ok {
		cmd = en
	}
	if len(args) > 0 && (cmd == "discovery" || cmd == "profiles" || cmd == "testinstance") {
		if en, ok := oldWords[args[0]]; ok {
			args = append([]string{en}, args[1:]...)
		}
	}
	switch cmd {
	case "status":
		err = cmdStatus(args)
	case "enable":
		err = cmdEnable(args)
	case "kill", "disable", "stop":
		err = cmdKill(args)
	case "pause":
		err = cmdPause(args)
	case "resume":
		err = cmdResume(args)
	case "mode":
		err = cmdMode(args)
	case "personas":
		err = cmdPersonas(args)
	case "profiles":
		if len(args) > 0 && args[0] == "real" {
			err = cmdProfileReal(args[1:])
		} else {
			err = cmdProfiles(args)
		}
	case "blocklists":
		err = cmdBlocklists(args)
	case "profile":
		err = cmdProfile(args)
	case "calibrate":
		err = cmdCalibrate(args)
	case "basis":
		err = cmdBasis(args)
	case "selftest", "doctor":
		err = cmdSelfTest(args)
	case "version", "--version":
		err = cmdVersion()
	case "discovery":
		err = cmdDiscovery(args)
	case "discoveries": // F-D12: sias discoveries <persona>
		err = cmdDiscovery(append([]string{"show"}, args...))
	case "probe":
		err = cmdProbe(args)
	case "bridge":
		err = cmdBridge(args)
	case "drive":
		err = cmdDrive(args)
	case "run":
		err = cmdRun(args)
	case "service":
		err = cmdService(args)
	case "captchas":
		err = cmdCaptchas(args)
	case "testinstance":
		err = cmdTestInstance(args)
	case "traces":
		err = cmdTraces(args)
	case "reidentify":
		err = cmdReidentify(args)
	case "move":
		err = cmdMove(args)
	case "sessions":
		err = cmdSessions(args)
	case "pagetime":
		err = cmdPageTime(args)
	case "corpus":
		err = cmdCorpus(args)
	case "metrics":
		err = cmdMetrics(args)
	case "virt":
		err = cmdVirt(args)
	case "plan":
		err = cmdPlan(args)
	case "behavior", "verhalten":
		err = cmdBehavior(args)
	case "persona":
		err = cmdPersona(args)
	case "inspect":
		err = cmdInspect(args)
	case "config":
		err = cmdConfig(args)
	case "setup":
		err = cmdSetup(args)
	case "help", "-h", "--help":
		fmt.Print(usage)
	default:
		err = fmt.Errorf("unbekannter Befehl %q\n\n%s", cmd, usage)
	}
	if err != nil {
		fmt.Fprintln(os.Stderr, "Fehler:", err)
		os.Exit(1)
	}
}

func cmdStatus(args []string) error {
	asJSON, args := jsonFlag(args)
	if len(args) > 0 {
		return fmt.Errorf("Aufruf: sias status [-json]")
	}
	return showStatus(asJSON)
}

func cmdBlocklists(args []string) error {
	sd, err := state.Dir()
	if err != nil {
		return err
	}
	dir := filepath.Join(sd, "blocklists")
	asJSON, args := jsonFlag(args)
	sub := ""
	if len(args) > 0 {
		sub = args[0]
	}
	switch sub {
	case "update":
		for _, s := range safety.Sources {
			if !asJSON {
				fmt.Printf("Lade %s (%s) …\n", s.Name, s.Info)
			}
		}
		if err := safety.Update(context.Background(), dir); err != nil {
			return err
		}
		if !asJSON {
			fmt.Printf("Lade %s (%s) …\n", safety.UT1.Name, safety.UT1.Info)
		}
		if err := safety.UpdateUT1(context.Background(), dir); err != nil {
			return err
		}
		fallthrough
	case "check", "":
		ps, err := persona.LoadDir(persona.DirFromEnv())
		if err != nil {
			return err
		}
		if _, ok := safety.Age(dir); !ok {
			return fmt.Errorf("Sperrlisten fehlen in %s – erst: sias blocklists update", dir)
		}
		if k, err := basis.LoadCatalog(); err == nil {
			ps = append(ps, basis.CatalogPersona(k)) // whole catalogue, not only the selected categories
		}
		hits, hosts, entries, err := safety.CheckPersonas(ps, dir)
		if err != nil {
			return err
		}
		age, _ := safety.Age(dir)
		if asJSON {
			type hit struct {
				Persona string `json:"persona"`
				Area    string `json:"area"`
				Page    string `json:"page"`
				Record  string `json:"record"`
			}
			out := struct {
				Updated  bool           `json:"updated"`
				Hosts    int            `json:"hosts"`
				Personas int            `json:"personas"`
				Entries  int            `json:"entries"`
				AgeSec   float64        `json:"list_age_sec"`
				Hits     []hit          `json:"hits"`
				UT1      *ut1Categories `json:"ut1,omitempty"`
			}{Updated: sub == "update", Hosts: hosts, Personas: len(ps), Entries: entries, AgeSec: age.Seconds(), Hits: []hit{}}
			for _, h := range hits {
				out.Hits = append(out.Hits, hit{h.Persona, h.Area, h.Page, h.Record})
			}
			if _, ok := safety.UT1Age(dir); ok {
				if u, err := ut1Info(ps, dir); err == nil {
					out.UT1 = &u
				}
			}
			if err := printJSON(out); err != nil {
				return err
			}
			if len(hits) > 0 {
				return fmt.Errorf("%d Startseite(n) auf Sperrlisten – werden nie aufgerufen; bitte ersetzen", len(hits))
			}
			return nil
		}
		fmt.Printf("%d Hosts aus %d Personas gegen %d Sperreinträge geprüft (Listen %s alt, nur lokal).\n",
			hosts, len(ps), entries, age.Round(time.Minute))
		for _, h := range hits {
			fmt.Printf("  ✗ %-8s %-16s %s  (gesperrt: %s)\n", h.Persona, h.Area, h.Page, h.Record)
		}
		if len(hits) > 0 {
			return fmt.Errorf("%d Startseite(n) auf Sperrlisten – werden nie aufgerufen; bitte ersetzen", len(hits))
		}
		fmt.Println("Keine Startseite auf einer Sperrliste.")
		if _, ok := safety.UT1Age(dir); ok {
			printUT1Info(ps, dir)
		}
		return nil
	}
	return fmt.Errorf("Aufruf: sias blocklists [update|check]")
}

// printUT1Info shows which start pages are in a UT1 block category. Only a hint: the
// categories apply to newly discovered domains only.
// ut1Categories: start-page hosts that UT1's categories would block (only applied to new domains).
type ut1Categories struct {
	Checked int       `json:"checked"`
	Hits    []ut1Host `json:"hits"`
}

type ut1Host struct {
	Host     string `json:"host"`
	Category string `json:"category"`
	Where    string `json:"where"` // persona/area
}

func ut1Info(ps []*persona.Persona, dir string) (ut1Categories, error) {
	var hosts []string
	where := map[string]string{}
	for _, p := range ps {
		for _, b := range p.Areas {
			for _, x := range b.Pages {
				h, _, _ := strings.Cut(x, "/")
				if _, ok := where[h]; !ok {
					hosts = append(hosts, h)
					where[h] = p.Persona.ID + "/" + b.Name
				}
			}
		}
	}
	hits, err := safety.CategoryHits(dir, hosts)
	if err != nil {
		return ut1Categories{}, err
	}
	u := ut1Categories{Checked: len(hosts), Hits: []ut1Host{}}
	sort.Strings(hosts)
	for _, h := range hosts {
		if c, ok := hits[h]; ok {
			u.Hits = append(u.Hits, ut1Host{h, c, where[h]})
		}
	}
	return u, nil
}

func printUT1Info(ps []*persona.Persona, dir string) {
	u, err := ut1Info(ps, dir)
	if err != nil {
		fmt.Fprintln(os.Stderr, "UT1:", err)
		return
	}
	fmt.Printf("UT1-Kategorien (nur für neue Domains): %d von %d Startseiten-Hosts wären dort gesperrt.\n", len(u.Hits), u.Checked)
	for _, h := range u.Hits {
		fmt.Printf("  · %-28s %-18s %s\n", h.Host, h.Category, h.Where)
	}
}

func cmdDiscovery(args []string) error {
	asJSON, args := jsonFlag(args)
	sub := ""
	if len(args) > 0 {
		sub = args[0]
	}
	if asJSON {
		return discoveryJSON(sub, args)
	}
	st, err := state.Load()
	if err != nil {
		return err
	}
	sd, err := state.Dir()
	if err != nil {
		return err
	}
	bl := filepath.Join(sd, "blocklists")
	switch sub {
	case "on", "off":
		st.Discovery = sub == "on"
		if err := state.Save(st); err != nil {
			return err
		}
		if st.Discovery {
			if _, ok := safety.UT1Age(bl); !ok {
				fmt.Println("Hinweis: UT1-Listen fehlen – ohne sie wird nichts neu zugelassen: sias blocklists update")
			}
		}
		fmt.Println("Entdeckung neuer Domains:", map[bool]string{true: "AN", false: "AUS"}[st.Discovery])
		return nil
	case "", "check", "show":
	default:
		return fmt.Errorf("Aufruf: sias discovery [on|off|check|show <persona>]")
	}
	ps, err := persona.LoadDir(persona.DirFromEnv())
	if err != nil {
		return err
	}
	if sub == "show" {
		if len(args) < 2 {
			return fmt.Errorf("Aufruf: sias discovery show <persona>")
		}
		ds, err := discover.Load(args[1])
		if err != nil {
			return err
		}
		fmt.Printf("Zugelassene neue Domains von %s (F-D12):\n", args[1])
		for _, h := range ds.Hosts() {
			d := ds.Admitted[h]
			fmt.Printf("  %-36s %-20s seit %s, %d Besuch(e)\n", h, d.Area, d.Since.Format("2006-01-02"), d.Visits)
		}
		fmt.Printf("%d Kandidaten, %d dauerhaft gesperrt.\n", len(ds.Candidates), len(ds.Blocked))
		var bs []string
		for b := range ds.Terms {
			bs = append(bs, b)
		}
		sort.Strings(bs)
		for _, b := range bs {
			fmt.Printf("Gelernte Suchbegriffe in %s (F-D2):\n", b)
			var qs []string
			for q := range ds.Terms[b] {
				qs = append(qs, q)
			}
			sort.Strings(qs)
			for _, q := range qs {
				x := ds.Terms[b][q]
				fmt.Printf("  %-2s %-12s %2d× gesehen, %2d× gesucht  %s\n", x.Lang, x.Source, x.Seen, x.Used, q)
			}
		}
		var gs []string
		for h := range ds.Blocked {
			gs = append(gs, h)
		}
		sort.Strings(gs)
		for _, h := range gs {
			fmt.Printf("  ✗ %-34s %s\n", h, ds.Blocked[h].Reason)
		}
		return nil
	}
	fmt.Println("Entdeckung neuer Domains:", map[bool]string{true: "AN", false: "AUS (sias discovery on)"}[st.Discovery])
	for _, p := range ps {
		if ok, why := discover.Eligible(p); !ok {
			fmt.Printf("  %-8s entdeckt nicht: %s\n", p.Persona.ID, why)
			continue
		}
		ds, err := discover.Load(p.Persona.ID)
		if err != nil {
			return err
		}
		if sub == "check" {
			e, err := ds.Check(bl, time.Now())
			if err != nil {
				return err
			}
			if err := ds.Save(); err != nil {
				return err
			}
			fmt.Printf("  %-8s %d geprüft, %d zugelassen, %d gesperrt, %d verblasst\n", p.Persona.ID, e.Checked, len(e.Admitted), len(e.Blocked), e.Faded)
		}
		fmt.Printf("  %-8s %3d zugelassen · %4d Kandidaten · %3d gesperrt · %3d Suchbegriffe gelernt\n", p.Persona.ID, len(ds.Admitted), len(ds.Candidates), len(ds.Blocked), ds.TermCount())
	}
	return nil
}

func cmdEnable(args []string) error {
	asJSON, _ := jsonFlag(args)
	s, err := state.Load()
	if err != nil {
		return err
	}
	s.Enabled = true
	if err := state.Save(s); err != nil {
		return err
	}
	if service.Installed() {
		if err := service.Start(); err != nil {
			fmt.Fprintln(os.Stderr, "Warnung:", err)
		}
		time.Sleep(500 * time.Millisecond)
	}
	return showStatus(asJSON)
}

func cmdKill(args []string) error {
	asJSON, _ := jsonFlag(args)
	n, err := state.Kill()
	if err != nil {
		return err
	}
	r := killReport{State: "off", Killed: n}
	if dir, err := filepath.Abs(persona.DirFromEnv()); err == nil {
		r.StartProfileRestored, _ = daemon.RestoreStartProfile(dir)
	}
	// In case the daemon was killed hard and could not clean up by itself.
	removed, verr := wm.TeardownVirt()
	r.VirtRemoved = removed
	if verr != nil {
		r.Warning = "virtueller Monitor: " + verr.Error()
	}
	if asJSON {
		return printJSON(r)
	}
	if r.StartProfileRestored {
		fmt.Println("Brave-Startprofil auf dein Profil zurückgesetzt.")
	}
	if verr != nil {
		fmt.Fprintln(os.Stderr, "Warnung: virtueller Monitor:", verr)
	} else if removed {
		fmt.Println("Virtueller Monitor entfernt.")
	}
	fmt.Printf("sias: AUS. %d Prozess(e) beendet. Einschalten erst wieder mit 'sias enable'.\n", n)
	return nil
}

func cmdPause(args []string) error {
	asJSON, args := jsonFlag(args)
	if len(args) != 1 {
		return fmt.Errorf("Aufruf: sias pause <dauer>, z. B. 2h")
	}
	d, err := time.ParseDuration(args[0])
	if err != nil || d <= 0 {
		return fmt.Errorf("ungültige Dauer %q", args[0])
	}
	s, err := state.Load()
	if err != nil {
		return err
	}
	s.PausedUntil = time.Now().Add(d)
	if err := state.Save(s); err != nil {
		return err
	}
	return showStatus(asJSON)
}

func cmdResume(args []string) error {
	asJSON, _ := jsonFlag(args)
	s, err := state.Load()
	if err != nil {
		return err
	}
	s.PausedUntil = time.Time{}
	if err := state.Save(s); err != nil {
		return err
	}
	return showStatus(asJSON)
}

func cmdMode(args []string) error {
	asJSON, args := jsonFlag(args)
	modes := map[string]bool{"parallel": true, "autonom": true, "gemischt": true}
	if len(args) > 0 {
		if m, ok := modeNames[args[0]]; ok {
			args = append([]string{m}, args[1:]...)
		}
	}
	if len(args) < 1 || !modes[args[0]] {
		return fmt.Errorf("Aufruf: sias mode <parallel|autonom|gemischt> [dauer | bis HH:MM]")
	}
	s, err := state.Load()
	if err != nil {
		return err
	}
	now := time.Now()
	switch {
	case len(args) == 1:
		s.Mode, s.TempMode, s.TempModeUntil = args[0], "", time.Time{}
	default:
		until, err := modeUntil(args[1:], now)
		if err != nil {
			return err
		}
		s.TempMode, s.TempModeUntil = args[0], until
	}
	if err := state.Save(s); err != nil {
		return err
	}
	return showStatus(asJSON)
}

// modeUntil: "2h" or "bis 18:00" (today, otherwise tomorrow) → point in time.
func modeUntil(args []string, now time.Time) (time.Time, error) {
	if len(args) == 2 && (args[0] == "until" || args[0] == "bis") {
		t, err := time.ParseInLocation("15:04", args[1], now.Location())
		if err != nil {
			return time.Time{}, fmt.Errorf("ungültige Uhrzeit %q (HH:MM)", args[1])
		}
		u := time.Date(now.Year(), now.Month(), now.Day(), t.Hour(), t.Minute(), 0, 0, now.Location())
		if !u.After(now) {
			u = u.AddDate(0, 0, 1)
		}
		return u, nil
	}
	if len(args) == 1 {
		if d, err := time.ParseDuration(args[0]); err == nil && d > 0 {
			return now.Add(d), nil
		}
	}
	return time.Time{}, fmt.Errorf("Aufruf: sias mode <modus> [dauer, z. B. 2h | bis HH:MM]")
}

func cmdPersonas(args []string) error {
	asJSON, args := jsonFlag(args)
	check := len(args) > 0 && args[0] == "check"
	r, ps, err := collectPersonas()
	if err != nil {
		return err
	}
	if asJSON {
		if err := printJSON(r); err != nil {
			return err
		}
	} else {
		for _, e := range r.SetErrors {
			fmt.Println("  ✗", e)
		}
		for i, e := range r.Personas {
			mark := "✓"
			if !e.Valid {
				mark = "✗"
			}
			fmt.Printf("%s %-8s Profil %-11q Bereiche %d  Startseiten %3d  Sprachen %s  Erwachsen %.0f%%\n",
				mark, e.ID, e.Profile, e.Areas, e.StartPages, langs(ps[i].Persona.Languages), e.Adult*100)
			for _, x := range e.Errors {
				fmt.Println("    ✗", x)
			}
		}
	}
	if r.Problems > 0 {
		return fmt.Errorf("%d Fehler in den Persona-Dateien", r.Problems)
	}
	if check && !asJSON {
		fmt.Println("Alle Personas gültig.")
	}
	return nil
}

func langs(m map[string]float64) string {
	var parts []string
	for _, l := range []string{"de", "en", "ar"} {
		if v, ok := m[l]; ok {
			parts = append(parts, fmt.Sprintf("%s %.0f", l, v*100))
		}
	}
	return strings.Join(parts, "/")
}

func cmdProfiles(args []string) error {
	asJSON, args := jsonFlag(args)
	if len(args) > 0 {
		return fmt.Errorf("Aufruf: sias profiles [-json] | sias profiles real <Ordner|auto>")
	}
	r, err := collectProfiles()
	if err != nil {
		return err
	}
	if asJSON {
		return printJSON(r)
	}
	printProfiles(r)
	return nil
}

func cmdBasis(args []string) error {
	fs := flag.NewFlagSet("basis", flag.ExitOnError)
	days := fs.Int("days", 90, "Zeitraum in Tagen")
	unknown := fs.Int("unknown", 0, "nur anzeigen: die N häufigsten Seiten deines Verlaufs ohne Kategorie (nichts wird gespeichert)")
	alias(fs, "unbekannte", "unknown")
	asJSON, args := jsonFlag(args)
	_ = fs.Parse(args)

	if *unknown > 0 {
		k, err := basis.LoadCatalog()
		if err != nil {
			return err
		}
		dd, err := brave.UserDataDir()
		if err != nil {
			return err
		}
		hosts, days, err := basis.Unknown(k, filepath.Join(dd, daemon.RealProfileDir()), time.Now().AddDate(0, 0, -*days), *unknown)
		if err != nil {
			return err
		}
		if asJSON {
			type unk struct {
				Host string `json:"host"`
				Days int    `json:"days"`
			}
			out := struct {
				Unknown []unk `json:"unknown"` // shown only, nothing stored
			}{[]unk{}}
			for i, h := range hosts {
				out.Unknown = append(out.Unknown, unk{h, days[i]})
			}
			return printJSON(out)
		}
		fmt.Println("Häufigste Seiten ohne Kategorie (Tage mit Besuch) – nur hier angezeigt, nicht gespeichert:")
		for i, h := range hosts {
			fmt.Printf("  %4d  %s\n", days[i], h)
		}
		return nil
	}

	p, in, path, err := daemon.RegenerateBase(*days)
	if asJSON {
		if err != nil {
			return err
		}
		type area struct {
			Name   string  `json:"name"`
			Kind   string  `json:"kind"`
			Weight float64 `json:"weight"`
		}
		out := struct {
			Days           int                `json:"days"`
			Units          int                `json:"units"`
			Coverage       float64            `json:"coverage"`
			Shares         map[string]float64 `json:"shares"`
			ID             string             `json:"id"`
			Profile        string             `json:"profile"`
			Areas          []area             `json:"areas"`
			AcceptLanguage string             `json:"accept_language"`
			SearchEngines  map[string]float64 `json:"search_engines"`
			Saved          string             `json:"saved"` // categories only, no addresses from your history
		}{Days: *days, Units: in.Units, Shares: in.Shares, ID: p.Persona.ID, Profile: p.Persona.Profile,
			Areas: []area{}, AcceptLanguage: p.Persona.AcceptLanguage, SearchEngines: p.Persona.SearchEngines, Saved: path}
		if in.Units > 0 {
			out.Coverage = in.Coverage()
		}
		for _, b := range p.Areas {
			out.Areas = append(out.Areas, area{b.Name, b.Kind, b.Weight})
		}
		return printJSON(out)
	}
	if in.Units > 0 {
		fmt.Printf("Verlauf der letzten %d Tage: %d Einheiten (Seite × Tag), %.0f %% einer Kategorie zugeordnet.\n",
			*days, in.Units, 100*in.Coverage())
		type kv struct {
			k string
			v float64
		}
		var xs []kv
		for k, v := range in.Shares {
			xs = append(xs, kv{k, v})
		}
		sort.Slice(xs, func(i, j int) bool { return xs[i].v > xs[j].v || xs[i].v == xs[j].v && xs[i].k < xs[j].k })
		for _, x := range xs {
			fmt.Printf("  %-22s %5.1f %%\n", x.k, 100*x.v)
		}
	}
	if err != nil {
		return err
	}
	fmt.Printf("\nBasis-Persona %q (Profil %q):\n", p.Persona.ID, p.Persona.Profile)
	for _, b := range p.Areas {
		fmt.Printf("  %-22s %-12s Gewicht %.2f\n", b.Name, b.Kind, b.Weight)
	}
	fmt.Printf("  Sprachen %s · Suchmaschinen %v\n", p.Persona.AcceptLanguage, p.Persona.SearchEngines)
	fmt.Println("\nGespeichert (nur Kategorien, keine Adressen aus deinem Verlauf):", path)
	fmt.Printf("Einmalig: Brave beenden → sias profile create %s → Erweiterung im Profil %q laden.\n", p.Persona.ID, p.Persona.Profile)
	fmt.Printf("Dann in die Mischung aufnehmen, z. B.: sias persona mix <andere-id>=3 %s=2\n", p.Persona.ID)
	return nil
}

func cmdCalibrate(args []string) error {
	fs := flag.NewFlagSet("calibrate", flag.ExitOnError)
	days := fs.Int("days", 90, "Zeitraum in Tagen")
	prof := fs.String("profile", daemon.RealProfileDir(), "Brave-Profilordner (dein echtes Profil)")
	asJSON, args := jsonFlag(args)
	_ = fs.Parse(args)

	dd, err := brave.UserDataDir()
	if err != nil {
		return err
	}
	since := time.Now().AddDate(0, 0, -*days)
	vs, err := calibrate.ReadHistory(filepath.Join(dd, *prof), since)
	if err != nil {
		return err
	}
	st := calibrate.Compute(vs)
	daemon.WithUptime(&st, since)
	d, err := state.Dir()
	if err != nil {
		return err
	}
	out := filepath.Join(d, "calibration.json")
	b, _ := json.MarshalIndent(st, "", "  ")
	if err := os.WriteFile(out, b, 0o600); err != nil {
		return err
	}
	if asJSON {
		return printJSON(struct {
			Saved       string          `json:"saved"` // distributions only
			Calibration calibrate.Stats `json:"calibration"`
		}{out, st})
	}
	printCalibration(st)
	fmt.Println("\nGespeichert (nur Verteilungen):", out)
	return nil
}

func printCalibration(st calibrate.Stats) {
	fmt.Printf("Zeitraum %s bis %s (%d Tage): %d Navigationen in %d Sitzungen\n",
		st.Period[0], st.Period[1], st.Days, st.Visits, st.Sessions)
	q := func(name string, x calibrate.Quantile, unit string) {
		fmt.Printf("  %-26s Median %7.1f %s   (10%%: %.1f · 90%%: %.1f · Mittel %.1f)\n", name, x.P50, unit, x.P10, x.P90, x.Mean)
	}
	q("Sitzungen pro Tag", st.SessionsPerDay, "")
	q("Sitzungsdauer", st.SessionDurationMin, "min")
	q("Seiten pro Sitzung", st.PagesPerSession, "")
	q("Verweildauer pro Seite", st.DwellSec, "s")
	q("Lesezeit Ergebnisseite", st.ReadTimeSearch, "s")
	q("Lesezeit Startseite", st.ReadTimeStart, "s")
	q("Lesezeit übrige Seiten", st.ReadTimePage, "s")
	q("Zeit je Ansicht", st.View, "s")
	q(fmt.Sprintf("Pausen (%.0f %% d. Seiten)", st.PausesShare*100), st.PausesSec, "s")
	q("Abstand zw. Seiten", st.GapInSessionSec, "s")
	if st.SearchN > 0 {
		fmt.Printf("  Suchen: %d (%.0f %% der neuen Seiten), %.0f %% mit geöffnetem Treffer; ohne Treffer folgt in %.0f %% gleich die nächste Suche\n",
			st.SearchN, st.SearchShare*100, st.SearchHit*100, st.SearchAgain*100)
	}
	fmt.Print("  Übergänge:")
	for _, k := range []string{"link", "getippt", "lesezeichen", "suche_adressleiste", "neu_laden", "formular", "automatisch", "sonstige"} {
		if v, ok := st.Transitions[k]; ok {
			fmt.Printf(" %s %.0f%%", k, v*100)
		}
	}
	fmt.Println()
	fmt.Printf("  Neue Tabs: Links auf derselben Seite %.0f%% (von %d), auf andere Seiten %.0f%% (von %d), Einstiege %.0f%% (%d Links ohne Herkunft)\n",
		st.NewTabSame*100, st.LinksSame, st.NewTabOther*100, st.LinksOther, st.NewTabEntry*100, st.LinksNoOrigin)
	fmt.Printf("  Google Maps: in %.0f%% der Sitzungen, Ansichten je Ausflug Median %.0f (10%%: %.0f · 90%%: %.0f)\n",
		st.MapSessions*100, st.MapViews.P50, st.MapViews.P10, st.MapViews.P90)
	fmt.Println("  Aktivität nach Stunde (alle Wochentage):")
	var hours [24]float64
	maxv := 0.0
	for d := 0; d < 7; d++ {
		for h := 0; h < 24; h++ {
			hours[h] += st.WeekProfile[d][h]
		}
	}
	for _, v := range hours {
		if v > maxv {
			maxv = v
		}
	}
	for h, v := range hours {
		bar := 0
		if maxv > 0 {
			bar = int(v / maxv * 40)
		}
		fmt.Printf("   %02d h %-40s %4.1f%%\n", h, strings.Repeat("█", bar), v*100)
	}
}

func cmdProbe(args []string) error {
	if len(args) == 0 {
		return fmt.Errorf("Aufruf: sias probe fingerprint | sias probe compare <a> <b>")
	}
	switch args[0] {
	case "fingerprint":
		fs := flag.NewFlagSet("probe fingerprint", flag.ExitOnError)
		disp := fs.String("display", "xvfb", "xvfb oder current")
		url := fs.String("url", probe.DefaultURL, "Fingerprint-Dienst")
		keep := fs.Bool("keep", false, "Brave-Datenverzeichnis behalten")
		_ = fs.Parse(args[1:])

		ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
		defer stop()
		raw, err := probe.Run(ctx, probe.Options{URL: *url, Display: *disp, Timeout: 60 * time.Second, Keep: *keep})
		if err != nil {
			return err
		}
		p, err := probe.SaveRaw(raw, "test-"+time.Now().Format("20060102-150405")+".json")
		if err != nil {
			return err
		}
		fp, err := probe.Parse(raw)
		if err != nil {
			return err
		}
		for k, v := range fp {
			fmt.Printf("  %-20s %s\n", k, v)
		}
		fmt.Println("\nGespeichert:", p)
		return nil
	case "compare":
		if len(args) != 3 {
			return fmt.Errorf("Aufruf: sias probe compare <echt.json> <test.json>")
		}
		a, err := loadFP(args[1])
		if err != nil {
			return err
		}
		b, err := loadFP(args[2])
		if err != nil {
			return err
		}
		same, diffs := probe.Compare(a, b)
		for _, g := range same {
			fmt.Println("  ✓", g)
		}
		for _, d := range diffs {
			fmt.Printf("  ✗ %s\n      echt: %s\n      test: %s\n", d.Field, d.A, d.B)
		}
		if len(diffs) > 0 {
			return fmt.Errorf("%d Abweichung(en)", len(diffs))
		}
		fmt.Println("Fingerprints identisch.")
		return nil
	default:
		return fmt.Errorf("unbekannt: probe %s", args[0])
	}
}

func loadFP(path string) (probe.Fingerprint, error) {
	b, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	raw, err := probe.ExtractJSON(b)
	if err != nil {
		return nil, fmt.Errorf("%s: %w", path, err)
	}
	return probe.Parse(raw)
}

func cmdProfile(args []string) error {
	asJSON, args := jsonFlag(args)
	if len(args) != 2 || args[0] != "create" {
		return fmt.Errorf("Aufruf: sias profile create <persona-id>")
	}
	ps, err := persona.LoadDir(persona.DirFromEnv())
	if err != nil {
		return err
	}
	var name string
	for _, p := range ps {
		if p.Persona.ID == args[1] {
			name = p.Persona.Profile
		}
	}
	if name == "" {
		return fmt.Errorf("Persona %q nicht gefunden", args[1])
	}
	bin, err := brave.Binary()
	if err != nil {
		return err
	}
	dd, err := brave.UserDataDir()
	if err != nil {
		return err
	}
	display, stop, err := xvfb.Setup("xvfb")
	if err != nil {
		return err
	}
	defer stop()
	sd, err := state.Dir()
	if err != nil {
		return err
	}
	dir, err := brave.CreateProfile(bin, dd, brave.CreateOptions{Name: name, Display: display, Backup: filepath.Join(sd, "backup")})
	if err != nil {
		return err
	}
	if asJSON {
		return printJSON(struct {
			Profile string `json:"profile"`
			Dir     string `json:"dir"`
			Persona string `json:"persona"`
		}{name, dir, args[1]})
	}
	fmt.Printf("Profil %q angelegt (%s) für Persona %s.\nBeim nächsten Start öffnet Brave wie gewohnt dein Profil.\n", name, dir, args[1])
	return nil
}

func cmdBridge(args []string) error {
	if len(args) != 1 || args[0] != "install" {
		return fmt.Errorf("Aufruf: sias bridge install")
	}
	if err := needIdentity(); err != nil {
		return err
	}
	exe, err := os.Executable()
	if err != nil {
		return err
	}
	exe, _ = filepath.EvalSymlinks(exe)
	dd, err := brave.UserDataDir()
	if err != nil {
		return err
	}
	p, err := bridge.Install(dd, exe)
	if err != nil {
		return err
	}
	fmt.Println("Native-Messaging-Host registriert:", p)
	fmt.Println("Erweiterungs-ID:", bridge.ExtensionID())
	return nil
}

func cmdDrive(args []string) error {
	fs := flag.NewFlagSet("drive", flag.ExitOnError)
	steps := fs.Int("steps", 8, "Anzahl Seiten (0 = nur -minutes; mit -minutes ohne -steps: unbegrenzt)")
	minutes := fs.Float64("minutes", 0, "Sitzungsdauer in Minuten (statt bzw. zusätzlich zu -steps)")
	fast := fs.Bool("fast", false, "Wartezeiten stark verkürzen (nur Test)")
	search := fs.Bool("search", false, "Sitzung immer mit einer Suche beginnen (Test)")
	start := fs.String("start", "", "Einstieg über diese Startseite der Persona, z. B. www.computerbase.de/forum/ (Test)")
	omnibox := fs.String("omnibox", "", "Suchweg erzwingen: on = Adressleiste, off = getippt im Suchfeld (Test)")
	virt := fs.Bool("virt", false, "Fenster auf den virtuellen Monitor statt ins Scratchpad")
	testInst := fs.Bool("testinstance", false, "in der Test-Instanz (eigenes Brave, sias testinstance) statt in deinem Brave")
	seedcheck := fs.Bool("startpages", false, "jede Startseite einmal aufrufen und melden, was kommt (nur mit -testinstance)")
	tabtest := fs.Bool("tabtest", false, "Hintergrund-Tabs, Tab-Wechsel und Neuladen viel häufiger (Test F-N4)")
	mapstest := fs.Bool("mapstest", false, "gleich zu Beginn und danach oft ein Maps-Ausflug (Test)")
	draft := fs.Bool("draft", false, "Entwurf des Generators statt einer Persona (nur mit -testinstance und -startpages oder -harvest)")
	harvest := fs.Bool("harvest", false, "Suchernte: die Stichworte des Entwurfs einmal suchen (nur mit -draft -testinstance)")
	if len(args) == 0 {
		return fmt.Errorf("Aufruf: sias drive <persona-id> [-steps N] [-minutes M] [-fast] [-virt]")
	}
	id := args[0]
	alias(fs, "testinstanz", "testinstance", "startseiten", "startpages")
	_ = fs.Parse(args[1:])
	stepsSet := false
	fs.Visit(func(f *flag.Flag) { stepsSet = stepsSet || f.Name == "steps" })
	if *minutes > 0 && !stepsSet {
		*steps = 0 // -minutes alone: the duration counts, not the default page count
	}

	var p *persona.Persona
	var drafts generator.Drafts
	var err error
	if *draft {
		// A draft never surfs: only its start pages are called up once, in the test instance.
		if !*testInst || *seedcheck == *harvest {
			return errors.New("-draft nur mit -testinstance und entweder -startpages oder -harvest")
		}
		if drafts, err = draftsDir(); err != nil {
			return err
		}
		if p, err = drafts.Load(id); err != nil {
			return err
		}
	} else {
		ps, err := persona.LoadDir(persona.DirFromEnv())
		if err != nil {
			return err
		}
		for _, x := range ps {
			if x.Persona.ID == id {
				p = x
			}
		}
		if p == nil {
			return fmt.Errorf("Persona %q nicht gefunden", id)
		}
	}
	// Same limit as in the daemon (daemon.Eligible): personas with a high adult share only browse
	// once the allow list F-X1a exists – not in the test instance either.
	if p.Persona.Adult > daemon.AdultMax {
		return fmt.Errorf("Persona %s: Erwachsenen-Anteil %.0f %% – erst mit der Positivliste (F-X1a)", id, p.Persona.Adult*100)
	}
	st, err := state.Load()
	if err != nil {
		return err
	}
	if !st.Active(time.Now()) {
		return fmt.Errorf("sias ist %s — erst 'sias enable'", st.Describe(time.Now()))
	}
	bin, err := brave.Binary()
	if err != nil {
		return err
	}
	if *seedcheck && !*testInst {
		return fmt.Errorf("-startpages nur mit -testinstance: die schnelle Aufruf-Folge passt nicht zu deinem Brave")
	}
	var dir, testDD string
	if *testInst {
		if testDD, err = testDataDir(); err != nil {
			return err
		}
		if !testReady(testDD) {
			return fmt.Errorf("Test-Instanz nicht bereit – erst: sias testinstance setup")
		}
		// Copy the extension from this working tree into the test instance's copy and start the
		// instance fresh: an extension loaded via --load-extension does not reconnect after
		// runtime.reload().
		stopTestInstance(testDD)
		if brave.RunningFor(testDD) {
			return fmt.Errorf("Test-Instanz lässt sich nicht beenden")
		}
		if err := resetTestInstance(testDD); err != nil {
			return err
		}
		if err := syncTestExtension(testDD); err != nil {
			return err
		}
		dir = testProfile
	} else {
		dd, err := brave.UserDataDir()
		if err != nil {
			return err
		}
		profs, _, err := brave.Profiles(dd)
		if err != nil {
			return err
		}
		byDir := map[string]string{}
		for _, pr := range profs {
			byDir[pr.Dir] = pr.Name
		}
		if dir, err = drive.ProfileDirFor(byDir, p.Persona.Profile); err != nil {
			return err
		}
	}
	scale := 1.0
	if *fast {
		scale = 0.15
	}
	mix := drive.DefaultMix
	if cal, err := daemon.LoadCalibration(); err == nil {
		mix = drive.MixFromStats(cal)
	}
	sd, err := state.Dir()
	if err != nil {
		return err
	}
	if *search {
		mix.StartSearch = 1
	}
	switch *omnibox {
	case "on", "an":
		mix.Omnibox = 1
	case "off", "aus":
		mix.Omnibox = 0
	}
	if *draft {
		// Start page, not a search: the draft only checks its pages or harvests its keywords.
		mix.Omnibox, mix.StartSearch = 0, 0
	}
	fmt.Printf("Suchen: %.0f %% über die Adressleiste\n", mix.Omnibox*100)
	logf := func(f string, a ...any) { fmt.Printf(time.Now().Format("15:04:05 ")+f+"\n", a...) }
	if *virt {
		made, err := wm.SetupVirt()
		if err != nil {
			return err
		}
		if made {
			defer wm.TeardownVirt()
		}
	}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	if *virt && !daemonRunning() {
		// Without the service nobody else keeps the mouse and your windows off the area.
		b, err := wm.BlockVirt()
		if err != nil {
			logf("Mausgrenze zum virtuellen Monitor: %v", err)
		}
		defer b.Close()
		go wm.WatchVirt(ctx, b, 2*time.Second, logf)
	}
	var disc *discover.Store
	if st, err := state.Load(); err == nil && !*draft {
		disc = daemon.PrepareDiscovery(st, p, filepath.Join(sd, "blocklists"), logf, logf)
	}
	var queries *discover.Store
	if disc == nil && !*draft {
		if queries = daemon.PrepareQueries(p, logf); queries != nil {
			defer func() {
				if err := queries.Save(); err != nil {
					fmt.Fprintln(os.Stderr, "Suchbegriffe speichern:", err)
				}
			}()
		}
	}
	if disc != nil {
		fmt.Printf("Entdeckung an: %d zugelassene neue Domain(s)\n", len(disc.Admitted))
		defer func() {
			if err := disc.Save(); err != nil {
				fmt.Fprintln(os.Stderr, "Entdeckung speichern:", err)
			}
		}()
	}
	var hq []drive.HarvestQuery
	if *harvest {
		if !*draft {
			return errors.New("-harvest nur mit -draft")
		}
		in, err := drafts.LoadInput(id)
		if err != nil {
			return err
		}
		for _, q := range generator.Queries(p, in.Keywords) {
			hq = append(hq, drive.HarvestQuery{Keyword: q.Keyword, Query: q.Query})
		}
		// The harvest reads DuckDuckGo's script-free results page; allow that host for this run only
		// (weight 0, the draft file stays as it is).
		cp := *p
		cp.Persona.SearchEngines = map[string]float64{"html.duckduckgo.com": 0}
		for k, v := range p.Persona.SearchEngines {
			cp.Persona.SearchEngines[k] = v
		}
		p = &cp
	}
	var seeds []generator.PageResult
	if *draft {
		defer func() {
			if len(seeds) == 0 {
				return
			}
			// Merge with the last test: pages not reached this time keep their old result.
			c := generator.Check{Time: time.Now(), Results: seeds}
			if old, _ := drafts.LoadCheck(id); old != nil {
				got := map[string]bool{}
				for _, r := range seeds {
					got[r.Page] = true
				}
				for _, r := range old.Results {
					if !got[r.Page] {
						c.Results = append(c.Results, r)
					}
				}
			}
			if err := drafts.SaveCheck(id, c); err != nil {
				fmt.Fprintln(os.Stderr, "Testergebnis speichern:", err)
			}
		}()
	}
	return drive.Run(ctx, p, drive.Options{
		Harvest: hq,
		OnHarvest: func(r drive.HarvestResult) {
			if harvestSink != nil {
				harvestSink(r)
			}
		},
		OnSeed: func(page, status string) {
			seeds = append(seeds, generator.PageResult{Page: page, Status: status, Verdict: drive.SeedVerdict(status)})
		},
		Start:     *start,
		Discovery: disc,
		Queries:   queries,
		BraveArgs: testArgs(testDD),
		TabTest:   *tabtest,
		MapsTest:  *mapstest,
		SeedCheck: *seedcheck,
		BraveBin:  bin, ProfileDir: dir, Steps: *steps, Duration: time.Duration(*minutes * float64(time.Minute)),
		DwellScale: scale, Virt: *virt, I3Config: i3Config(), BlocklistDir: filepath.Join(sd, "blocklists"),
		Mix: mix, Log: logf, Trace: logf,
		// Test sessions are real traffic: count them in the budget.
		OnPage:    func() { _ = budget.AddPages(sd, 1, time.Now()) },
		OnVideo:   func(n int64) { _ = budget.AddBytes(sd, n, time.Now()) },
		OnCaptcha: func() { _ = budget.AddCaptcha(sd, time.Now()) },
		Avoid:     daemon.AvoidNow(sd),
		OnAvoid:   func(h string) { _ = avoid.Add(sd, h, time.Now()) },
	})
}

func findPersona(id string) (*persona.Persona, error) {
	ps, err := persona.LoadDir(persona.DirFromEnv())
	if err != nil {
		return nil, err
	}
	for _, p := range ps {
		if p.Persona.ID == id {
			return p, nil
		}
	}
	return nil, fmt.Errorf("Persona %q nicht gefunden", id)
}

func profileDirOf(p *persona.Persona) (string, error) {
	dd, err := brave.UserDataDir()
	if err != nil {
		return "", err
	}
	profs, _, err := brave.Profiles(dd)
	if err != nil {
		return "", err
	}
	byDir := map[string]string{}
	for _, pr := range profs {
		byDir[pr.Dir] = pr.Name
	}
	return drive.ProfileDirFor(byDir, p.Persona.Profile)
}

func cmdPersona(args []string) error {
	asJSON, args := jsonFlag(args)
	st, err := state.Load()
	if err != nil {
		return err
	}
	if len(args) == 0 {
		return showPersonas(st, asJSON)
	}
	switch args[0] {
	case "use":
		if len(args) != 2 {
			break
		}
		p, err := findPersona(args[1])
		if err != nil {
			return err
		}
		if errs := p.Validate(); len(errs) > 0 {
			return fmt.Errorf("Persona %s ungültig: %v", p.Persona.ID, errs[0])
		}
		if _, err := profileDirOf(p); err != nil {
			return err
		}
		st.Persona, st.Weights = p.Persona.ID, nil
		if err := state.Save(st); err != nil {
			return err
		}
		if asJSON {
			return showPersonas(st, true)
		}
		fmt.Printf("Aktive Persona: %s (Profil %q), ab der nächsten Sitzung.\n", p.Persona.ID, p.Persona.Profile)
		return nil
	case "new":
		return cmdPersonaNew(args[1:], asJSON)
	case "draft", "drafts":
		return cmdPersonaDraft(args[1:], asJSON)
	case "mix":
		if len(args) < 2 {
			break
		}
		w := map[string]float64{}
		for _, a := range args[1:] {
			id, val, ok := strings.Cut(a, "=")
			x, err := strconv.ParseFloat(val, 64)
			if !ok || err != nil || x <= 0 {
				return fmt.Errorf("%q: erwartet id=gewicht, z. B. hobby=3", a)
			}
			p, err := findPersona(id)
			if err != nil {
				return err
			}
			if _, err := daemon.Eligible(p); err != nil {
				return fmt.Errorf("%s kann nicht in die Mischung: %v", id, err)
			}
			w[id] = x
		}
		st.Weights = w
		if err := state.Save(st); err != nil {
			return err
		}
		return showPersonas(st, asJSON)
	}
	return fmt.Errorf("Aufruf: sias persona [use <id> | mix <id>=<gewicht> … | new … | draft …] [-json]")
}

// showPersonas shows the active persona or mix and which personas could browse.
func showPersonas(st state.State, asJSON bool) error {
	r, err := collectPersonaChoice(st)
	if err != nil {
		return err
	}
	if asJSON {
		return printJSON(r)
	}
	printPersonaChoice(r)
	return nil
}

func cmdInspect(args []string) error {
	st, err := state.Load()
	if err != nil {
		return err
	}
	id := st.Persona
	if len(args) > 0 {
		id = args[0]
	}
	if id == "" {
		id = "jonas"
	}
	p, err := findPersona(id)
	if err != nil {
		return err
	}
	dir, err := profileDirOf(p)
	if err != nil {
		return err
	}
	// Pause first: a running session aborts and closes its windows, and your clicks in the
	// profile do not mix with the noise.
	st.PausedUntil = time.Now().Add(24 * time.Hour)
	if err := state.Save(st); err != nil {
		return err
	}
	time.Sleep(3 * time.Second)
	bin, err := brave.Binary()
	if err != nil {
		return err
	}
	if err := exec.Command(bin, "--profile-directory="+dir, "--new-window", "brave://history").Start(); err != nil {
		return err
	}
	fmt.Printf("sias pausiert (höchstens 24 h). Profil %q geöffnet (Verlauf).\nDanach das Fenster schließen und 'sias resume'.\n", p.Persona.Profile)
	return nil
}

func cmdRun(args []string) error {
	fs := flag.NewFlagSet("run", flag.ExitOnError)
	id := fs.String("persona", "jonas", "Persona")
	verbose := fs.Bool("v", false, "Sitzungsbeginn/-ende protokollieren (ohne URLs)")
	debug := fs.Bool("debug", false, "alle Einzelheiten inkl. URLs protokollieren (nur zur Fehlersuche)")
	now := fs.Bool("now", false, "erste Sitzung sofort beginnen (Test)")
	_ = fs.Parse(args)
	dir, err := filepath.Abs(persona.DirFromEnv())
	if err != nil {
		return err
	}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	return daemon.Run(ctx, daemon.Config{
		PersonaDir: dir, PersonaID: *id, I3Config: i3Config(), Verbose: *verbose, Debug: *debug, Now: *now,
		Log: func(f string, a ...any) { fmt.Printf(f+"\n", a...) },
	})
}

func cmdService(args []string) error {
	asJSON, args := jsonFlag(args)
	if len(args) == 0 {
		return fmt.Errorf("Aufruf: sias service install [-persona <id>] | sias service uninstall")
	}
	switch args[0] {
	case "install":
		fs := flag.NewFlagSet("service install", flag.ExitOnError)
		id := fs.String("persona", "jonas", "Persona")
		_ = fs.Parse(args[1:])
		exe, err := os.Executable()
		if err != nil {
			return err
		}
		exe, _ = filepath.EvalSymlinks(exe)
		dir, err := filepath.Abs(persona.DirFromEnv())
		if err != nil {
			return err
		}
		if _, err := persona.LoadDir(dir); err != nil {
			return err
		}
		unitExe, unitDir, unitID := exe, dir, *id
		if state.Moved() {
			// After the move: installed program, personas from the data folder, persona from the state
			// (sias persona …) – none of it on the command line or in the environment.
			if unitExe, err = state.ProgramPath(); err != nil {
				return err
			}
			unitDir, unitID = "", ""
		}
		p, err := service.Install(unitExe, unitDir, unitID)
		if err != nil {
			return err
		}
		if asJSON {
			return printJSON(struct {
				Unit     string `json:"unit"`
				StartCmd string `json:"start_cmd"` // for the i3 config: exec --no-startup-id <start_cmd>
				I3Config string `json:"i3_config"`
			}{p, service.StartCmd(), i3Config()})
		}
		fmt.Println("Dienst eingerichtet:", p)
		fmt.Printf("\nFür den Start beim Anmelden diese Zeile in %s eintragen:\n\n", i3Config())
		fmt.Printf("  exec --no-startup-id %s\n\n", service.StartCmd())
		fmt.Println("Die i3-Bar muss auf die echten Ausgänge beschränkt sein (output/tray_output im bar-Block, siehe README).")
		fmt.Println("Jetzt starten: sias enable (der Dienst beendet sich von selbst, solange sias AUS ist).")
		return nil
	case "uninstall":
		if err := service.Uninstall(); err != nil {
			return err
		}
		if asJSON {
			return printJSON(struct {
				Removed bool `json:"removed"`
			}{true})
		}
		fmt.Println("Dienst entfernt.")
		return nil
	default:
		return fmt.Errorf("unbekannt: service %s", args[0])
	}
}

func cmdVirt(args []string) error {
	if len(args) == 1 && args[0] == "remove" {
		removed, err := wm.TeardownVirt()
		if err != nil {
			return err
		}
		fmt.Println(map[bool]string{true: "Virtueller Monitor entfernt.", false: "Kein virtueller Monitor vorhanden."}[removed])
		return nil
	}
	if len(args) != 1 || args[0] != "setup" {
		return fmt.Errorf("Aufruf: sias virt setup|remove")
	}
	made, err := wm.SetupVirt()
	if err != nil {
		return err
	}
	if made {
		w, h := wm.VirtSize()
		fmt.Printf("Virtueller Monitor %q (%dx%d) mit Workspace %q angelegt.\n", wm.VirtOutput(), w, h, wm.VirtWorkspace())
	} else {
		fmt.Printf("Virtueller Monitor %q mit Workspace %q ist bereits eingerichtet.\n", wm.VirtOutput(), wm.VirtWorkspace())
	}
	return nil
}

func cmdPlan(args []string) error {
	fs := flag.NewFlagSet("plan", flag.ExitOnError)
	days := fs.Int("days", 7, "Tage")
	mode := fs.String("mode", "", "Modus (Standard: aktueller)")
	asJSON, args := jsonFlag(args)
	_ = fs.Parse(args)
	cal, err := daemon.LoadCalibration()
	if err != nil {
		return err
	}
	m, err := schedule.FromStats(cal)
	if err != nil {
		return err
	}
	if *mode == "" {
		st, _ := state.Load()
		*mode = st.ModeAt(time.Now())
	}
	// Preview: user activity estimated from the profile (active where you usually browse).
	active := func(t time.Time) bool { return m.RateAt(t) > 0.3*m.MaxRate }
	rng := rand.New(rand.NewPCG(rand.Uint64(), rand.Uint64()))
	from := time.Now()
	ss := m.Simulate(rng, from, from.AddDate(0, 0, *days), *mode, active)
	if asJSON {
		type ses struct {
			Start       time.Time `json:"start"`
			DurationMin float64   `json:"duration_min"`
		}
		out := struct {
			Mode          string  `json:"mode"`
			Days          int     `json:"days"`
			MaxPerDay     int     `json:"max_per_day"`
			Sessions      []ses   `json:"sessions"`
			PerDay        float64 `json:"sessions_per_day"`
			MinutesPerDay float64 `json:"minutes_per_day"`
		}{Mode: *mode, Days: *days, MaxPerDay: m.MaxPerDay, Sessions: []ses{}}
		var sum time.Duration
		for _, s := range ss {
			out.Sessions = append(out.Sessions, ses{s.Start, s.Duration.Minutes()})
			sum += s.Duration
		}
		if *days > 0 {
			out.PerDay, out.MinutesPerDay = float64(len(ss))/float64(*days), sum.Minutes()/float64(*days)
		}
		return printJSON(out)
	}
	fmt.Printf("Modus %s · Beispiel-Plan für %d Tage (jeder Aufruf zieht neu; höchstens %d Sitzungen/Tag)\n", *mode, *days, m.MaxPerDay)
	day := ""
	var sum time.Duration
	for _, s := range ss {
		if d := s.Start.Format("Mon 02.01."); d != day {
			day = d
			fmt.Printf("\n%s ", d)
		}
		fmt.Printf(" %s (%d min)", s.Start.Format("15:04"), int(s.Duration.Minutes()))
		sum += s.Duration
	}
	fmt.Printf("\n\n%d Sitzungen, im Mittel %.1f pro Tag und %.0f min pro Tag\n", len(ss), float64(len(ss))/float64(*days), sum.Minutes()/float64(*days))
	return nil
}

func i3Config() string { return wm.ConfigPath() }

// testArgs: start parameters for the test instance, nil for your Brave.
func testArgs(dd string) []string {
	if dd == "" {
		return nil
	}
	return testBraveArgs(dd)
}

// cmdProfileReal sets your real profile (browser.real_profile in config.toml): sias calibrates from it and
// copies its settings. auto = "Default".
func cmdProfileReal(args []string) error {
	if len(args) != 1 {
		return errors.New("Aufruf: sias profiles real <Ordner|auto>, z. B. sias profiles real \"Profile 3\"")
	}
	wish := args[0]
	if wish == "auto" {
		wish = ""
	} else {
		dd, err := brave.UserDataDir()
		if err != nil {
			return err
		}
		profs, _, err := brave.Profiles(dd)
		if err != nil {
			return err
		}
		ok := false
		for _, p := range profs {
			ok = ok || p.Dir == wish
		}
		if !ok {
			return fmt.Errorf("kein Brave-Profil im Ordner %q (sias profiles zeigt die Ordner)", wish)
		}
		if ps, err := persona.LoadDir(persona.DirFromEnv()); err == nil {
			for _, p := range ps {
				for _, pr := range profs {
					if pr.Dir == wish && pr.Name == p.Persona.Profile && brave.ExtensionInstalled(dd, pr.Dir, bridge.ExtensionID()) {
						return fmt.Errorf("%q ist das Rausch-Profil der Persona %s", wish, p.Persona.ID)
					}
				}
			}
		}
	}
	var err error
	if wish == "" {
		err = config.Unset("browser.real_profile")
	} else {
		err = config.Set("browser.real_profile", wish)
	}
	if err != nil {
		return err
	}
	// The old place (state.json before 14.12.2026) would otherwise still apply after "auto".
	if st, err := state.Load(); err == nil && st.RealProfileDir != "" {
		st.RealProfileDir = ""
		if err := state.Save(st); err != nil {
			return err
		}
	}
	fmt.Printf("Echtes Profil: %s. Wirkt ab der nächsten Kalibrierung (sias calibrate) und nach einem Neustart des Dienstes.\n", brave.RealProfile(wish))
	return nil
}

// oldCommands: German command names from before 14.12.2026; they keep working.
var oldCommands = map[string]string{
	"selbsttest":  "selftest",
	"entdeckung":  "discovery",
	"testinstanz": "testinstance",
	"spuren":      "traces",
	"umzug":       "move",
	"sitzungen":   "sessions",
	"seitenzeit":  "pagetime",
	"korpus":      "corpus",
	"messung":     "metrics",
}

// oldWords: German subcommands (first argument after the command).
var oldWords = map[string]string{
	"echt":       "real",
	"an":         "on",
	"aus":        "off",
	"pruefen":    "check",
	"zeigen":     "show",
	"einrichten": "setup",
}

// modeNames: English names of the operating modes. The state keeps the original values.
var modeNames = map[string]string{
	"autonomous": "autonom",
	"mixed":      "gemischt",
}

// alias registers old flag names (pairs old, new) that set the same value as the new one.
func alias(fs *flag.FlagSet, pairs ...string) {
	for i := 0; i+1 < len(pairs); i += 2 {
		f := fs.Lookup(pairs[i+1])
		fs.Var(f.Value, pairs[i], "wie -"+pairs[i+1])
	}
}

// daemonRunning: the service is running (and guards the virtual monitor itself).
func daemonRunning() bool {
	_, ok := daemon.ReadStatus()
	return ok
}
