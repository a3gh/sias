// sias – Browser-Traffic-Simulator. Siehe PFLICHTENHEFT.md.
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
	"sias/internal/guard"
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
  sias status                 Zustand anzeigen (AN / PAUSIERT / AUS) und Dienst
  sias enable                 einschalten (startet den Dienst, falls eingerichtet)
  sias kill                   sofort alles beenden und dauerhaft ausschalten
  sias pause <dauer>          pausieren, z. B. 30m, 2h
  sias resume                 Pause aufheben
  sias persona [use <id> | mix <id>=<gewicht> …]
                              aktive Persona bzw. Mischung anzeigen/setzen (ab der nächsten Sitzung)
  sias inspect [id]           pausieren und das Rausch-Profil sichtbar öffnen (Verlauf ansehen);
                              danach Fenster schließen und sias resume
  sias mode <parallel|autonom|gemischt> [2h | bis 18:00]
                              Betriebsmodus, dauerhaft oder befristet (danach gilt wieder der alte)
  sias selbsttest             prüfen, ob alles bereit ist (u. a. ob das Dienst-Programm veraltet ist)
  sias version                Git-Stand dieses Programms

Personas & Brave:
  sias personas [check]       Personas auflisten bzw. prüfen ($SIAS_PERSONAS, Standard ./personas)
  sias profiles               Brave-Profile und Persona-Zuordnung anzeigen
  sias profiles echt <Ordner|auto>
                              dein echtes Profil festlegen (Kalibrierung, Vorlage der Einstellungen);
                              auto = "Default"
  sias profile create <id>    Rausch-Profil für eine Persona anlegen (Brave muss geschlossen sein)
  sias calibrate [-days N] [-profile Default]
                              Verlauf auswerten (nur Verteilungen, keine URLs)
  sias basis [-days N] [-unbekannte N]
                              Basis-Persona aus deinen Themen erzeugen (nur Kategorie-Anteile
                              aus dem Verlauf; Seiten aus dem Katalog; danach wöchentlich neu);
                              -unbekannte zeigt nur, welche Seiten der Katalog nicht kennt

Entdeckung (F-D1–F-D7, Standard aus):
  sias entdeckung [an|aus]    Status je Persona bzw. ein-/ausschalten
  sias entdeckung pruefen     reife Kandidaten jetzt offline prüfen (Sperrlisten, UT1, Hostname)
  sias entdeckung zeigen <id> neue Domains und gelernte Suchbegriffe einer Persona (F-D12)

Dienst (P1):
  sias blocklists update|check Sperrlisten (Malware/Phishing) laden bzw. alle Startseiten der
                              Personas offline dagegen prüfen (der Daemon lädt sie wöchentlich)
  sias service install [-persona jonas]
                              systemd-User-Dienst einrichten (Start beim Anmelden über i3)
  sias service uninstall      Dienst stoppen und entfernen
  sias messung [-tage 30]     Abnahme 10.5: Datenvolumen und Arbeitsspeicher aus den Stichproben des
                              Dienstes (7 Betriebstage)
  sias korpus [-proben 40]     Abnahme 10.6: gesperrte Kategorien gegen den Filter aller Personas
                              (Korpus, Stichproben aus UT1 und hagezi; offline)
  sias sitzungen [-seit DATUM] [-tage 90] [-test]
                              jede Rausch-Sitzung neben deinen Werten: Abstände, neue Tabs, Suchen,
                              Maps (nur lesend, nur Zahlen)
  sias seitenzeit [-tage 7]   je echter Sitzung: geplante gegen tatsächliche Lesezeit, Laden,
                              Einlesen, Banner, Video (nur Zahlen)
  sias umzug [-ausfuehren] [-zurueck]
                              auf neutrale Namen (reading-helper) umziehen bzw. aktualisieren;
                              ohne -ausfuehren nur Probelauf
  sias virt setup|remove      virtuellen Monitor für Rausch-Fenster anlegen/entfernen
  sias captchas [-tage 30]     Captcha-Rate des Rauschens gegen deine (Abnahme 10.7)
  sias testinstanz [einrichten] eigenes Brave für Testsitzungen (drive -testinstanz)
                              (macht der Daemon selbst, solange er läuft)
  sias plan [-days 7] [-mode M] Vorschau: wann der Scheduler surfen würde (nichts wird gespeichert)
  sias run [-persona jonas] [-v] [-debug]
                              Daemon (startet der Dienst; -debug schreibt URLs ins Journal)

Stufe S2 (echtes Brave):
  sias bridge install         Native-Messaging-Host für die Erweiterung registrieren
  sias drive <id> [-steps N] [-minutes M] [-fast] [-virt] [-search] [-start seite]
                              Test-Sitzung einer Persona in ihrem Brave-Profil (sias muss AN sein)

Phase P0 (Testaufbau S1):
  sias probe fingerprint [-display xvfb|current] [-url URL]
  sias probe compare <echt.json> <test.json>
`

// hostArg: Argument des Native-Messaging-Hosts nach dem Neustart (siehe main).
const hostArg = "stdio"

func main() {
	// Von Brave als Native-Messaging-Host gestartet: Argument ist die Herkunft der Erweiterung.
	// Die Herkunft (ID der Erweiterung) stünde sonst die ganze Sitzung in /proc/<pid>/cmdline, die
	// jedes Programm mit Nutzerrechten liest (P3): sofort mit neutralem Argument neu starten –
	// gleiche PID, gleiche Pipes zu Brave. Schlägt das fehl, läuft der Host eben so.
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
	switch cmd, args := os.Args[1], os.Args[2:]; cmd {
	case "status":
		err = cmdStatus()
	case "enable":
		err = cmdEnable()
	case "kill", "disable", "stop":
		err = cmdKill()
	case "pause":
		err = cmdPause(args)
	case "resume":
		err = cmdResume()
	case "mode":
		err = cmdMode(args)
	case "personas":
		err = cmdPersonas(args)
	case "profiles":
		if len(args) > 0 && args[0] == "echt" {
			err = cmdProfilEcht(args[1:])
		} else {
			err = cmdProfiles()
		}
	case "blocklists":
		err = cmdBlocklists(args)
	case "profile":
		err = cmdProfile(args)
	case "calibrate":
		err = cmdCalibrate(args)
	case "basis":
		err = cmdBasis(args)
	case "selbsttest", "doctor":
		err = cmdSelbsttest()
	case "version", "--version":
		err = cmdVersion()
	case "entdeckung":
		err = cmdEntdeckung(args)
	case "discoveries": // F-D12: sias discoveries <persona>
		err = cmdEntdeckung(append([]string{"zeigen"}, args...))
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
	case "testinstanz":
		err = cmdTestinstanz(args)
	case "spuren":
		err = cmdSpuren()
	case "umzug":
		err = cmdUmzug(args)
	case "sitzungen":
		err = cmdSitzungen(args)
	case "seitenzeit":
		err = cmdSeitenzeit(args)
	case "korpus":
		err = cmdKorpus(args)
	case "messung":
		err = cmdMessung(args)
	case "virt":
		err = cmdVirt(args)
	case "plan":
		err = cmdPlan(args)
	case "persona":
		err = cmdPersona(args)
	case "inspect":
		err = cmdInspect(args)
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

func cmdStatus() error {
	s, err := state.Load()
	if err != nil {
		return err
	}
	fmt.Println("sias:", s.Describe(time.Now()))
	switch ds, ok := daemon.ReadStatus(); {
	case ok:
		fmt.Printf("Dienst: läuft (PID %d, %s)\n", ds.PID, ds.Phase)
	case service.Installed():
		fmt.Println("Dienst: eingerichtet,", service.Active())
	default:
		fmt.Println("Dienst: nicht eingerichtet (sias service install)")
	}
	why, fac := (&guard.Check{}).Blocked()
	switch {
	case why != "":
		fmt.Println("Wächter: keine Sitzungen –", why)
	case fac < 1:
		fmt.Printf("Wächter: Akkubetrieb, Sitzungen ×%.1f\n", fac)
	default:
		fmt.Println("Wächter: frei")
	}
	if sd, err := state.Dir(); err == nil {
		if u, err := budget.Load(sd); err == nil {
			dm, mm := u.Today(time.Now())
			fmt.Printf("Datenvolumen (geschätzt): heute %d MB, Monat %d MB", dm, mm)
			if cd, cm := u.Captchas(time.Now()); cm > 0 {
				fmt.Printf(" · Captchas heute %d, Monat %d", cd, cm)
			}
			if n := len(daemon.AvoidNow(sd)); n > 0 {
				fmt.Printf(" · %d Host(s) nach Captcha/Sperrseite vorerst gemieden", n)
			}
			if why := u.Exceeded(time.Now(), s.BudgetDayMB, s.BudgetMonthMB); why != "" {
				fmt.Print(" – ", why)
			}
			fmt.Println()
		}
		dir := filepath.Join(sd, "blocklists")
		if age, ok := safety.Age(dir); !ok {
			fmt.Println("Sperrlisten: fehlen – sias blocklists update")
		} else if age > safety.UpdateAfter {
			fmt.Printf("Sperrlisten: %d Tage alt – sias blocklists update\n", int(age.Hours()/24))
		}
		if s.Entdeckung {
			if _, ok := safety.UT1Age(dir); ok {
				fmt.Println("Entdeckung: an (sias entdeckung zeigt Einzelheiten)")
			} else {
				fmt.Println("Entdeckung: an, aber UT1-Listen fehlen – nichts wird neu zugelassen (sias blocklists update)")
			}
		} else {
			fmt.Println("Entdeckung neuer Domains: aus · Suchbegriffe lernen: an (F-P4)")
		}
	}
	if g, err := persona.GeneratedFile(); err == nil {
		if fi, err := os.Stat(g); err == nil {
			fmt.Printf("Basis-Persona: erzeugt am %s\n", fi.ModTime().Format("2006-01-02"))
		}
	}
	printProfileDiffs(false)
	return nil
}

func cmdBlocklists(args []string) error {
	sd, err := state.Dir()
	if err != nil {
		return err
	}
	dir := filepath.Join(sd, "blocklists")
	sub := ""
	if len(args) > 0 {
		sub = args[0]
	}
	switch sub {
	case "update":
		for _, s := range safety.Sources {
			fmt.Printf("Lade %s (%s) …\n", s.Name, s.Info)
		}
		if err := safety.Update(context.Background(), dir); err != nil {
			return err
		}
		fmt.Printf("Lade %s (%s) …\n", safety.UT1.Name, safety.UT1.Info)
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
		if k, err := basis.LoadKatalog(); err == nil {
			ps = append(ps, basis.KatalogPersona(k)) // ganzer Katalog, nicht nur die gewählten Kategorien
		}
		hits, hosts, entries, err := safety.CheckPersonas(ps, dir)
		if err != nil {
			return err
		}
		age, _ := safety.Age(dir)
		fmt.Printf("%d Hosts aus %d Personas gegen %d Sperreinträge geprüft (Listen %s alt, nur lokal).\n",
			hosts, len(ps), entries, age.Round(time.Minute))
		for _, h := range hits {
			fmt.Printf("  ✗ %-8s %-16s %s  (gesperrt: %s)\n", h.Persona, h.Bereich, h.Seite, h.Eintrag)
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

// printUT1Info zeigt, welche Startseiten in einer UT1-Sperrkategorie stehen. Nur Hinweis: Die
// Kategorien gelten ausschließlich für neu entdeckte Domains.
func printUT1Info(ps []*persona.Persona, dir string) {
	var hosts []string
	where := map[string]string{}
	for _, p := range ps {
		for _, b := range p.Bereiche {
			for _, x := range b.Seiten {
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
		fmt.Fprintln(os.Stderr, "UT1:", err)
		return
	}
	fmt.Printf("UT1-Kategorien (nur für neue Domains): %d von %d Startseiten-Hosts wären dort gesperrt.\n", len(hits), len(hosts))
	sort.Strings(hosts)
	for _, h := range hosts {
		if c, ok := hits[h]; ok {
			fmt.Printf("  · %-28s %-18s %s\n", h, c, where[h])
		}
	}
}

func cmdEntdeckung(args []string) error {
	sub := ""
	if len(args) > 0 {
		sub = args[0]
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
	case "an", "aus":
		st.Entdeckung = sub == "an"
		if err := state.Save(st); err != nil {
			return err
		}
		if st.Entdeckung {
			if _, ok := safety.UT1Age(bl); !ok {
				fmt.Println("Hinweis: UT1-Listen fehlen – ohne sie wird nichts neu zugelassen: sias blocklists update")
			}
		}
		fmt.Println("Entdeckung neuer Domains:", map[bool]string{true: "AN", false: "AUS"}[st.Entdeckung])
		return nil
	case "", "pruefen", "zeigen":
	default:
		return fmt.Errorf("Aufruf: sias entdeckung [an|aus|pruefen|zeigen <persona>]")
	}
	ps, err := persona.LoadDir(persona.DirFromEnv())
	if err != nil {
		return err
	}
	if sub == "zeigen" {
		if len(args) < 2 {
			return fmt.Errorf("Aufruf: sias entdeckung zeigen <persona>")
		}
		ds, err := discover.Load(args[1])
		if err != nil {
			return err
		}
		fmt.Printf("Zugelassene neue Domains von %s (F-D12):\n", args[1])
		for _, h := range ds.Hosts() {
			d := ds.Zugelassen[h]
			fmt.Printf("  %-36s %-20s seit %s, %d Besuch(e)\n", h, d.Bereich, d.Seit.Format("2006-01-02"), d.Besuche)
		}
		fmt.Printf("%d Kandidaten, %d dauerhaft gesperrt.\n", len(ds.Kandidaten), len(ds.Gesperrt))
		var bs []string
		for b := range ds.Begriffe {
			bs = append(bs, b)
		}
		sort.Strings(bs)
		for _, b := range bs {
			fmt.Printf("Gelernte Suchbegriffe in %s (F-D2):\n", b)
			var qs []string
			for q := range ds.Begriffe[b] {
				qs = append(qs, q)
			}
			sort.Strings(qs)
			for _, q := range qs {
				x := ds.Begriffe[b][q]
				fmt.Printf("  %-2s %-12s %2d× gesehen, %2d× gesucht  %s\n", x.Sprache, x.Quelle, x.Gesehen, x.Genutzt, q)
			}
		}
		var gs []string
		for h := range ds.Gesperrt {
			gs = append(gs, h)
		}
		sort.Strings(gs)
		for _, h := range gs {
			fmt.Printf("  ✗ %-34s %s\n", h, ds.Gesperrt[h].Grund)
		}
		return nil
	}
	fmt.Println("Entdeckung neuer Domains:", map[bool]string{true: "AN", false: "AUS (sias entdeckung an)"}[st.Entdeckung])
	for _, p := range ps {
		if ok, why := discover.Eligible(p); !ok {
			fmt.Printf("  %-8s entdeckt nicht: %s\n", p.Persona.ID, why)
			continue
		}
		ds, err := discover.Load(p.Persona.ID)
		if err != nil {
			return err
		}
		if sub == "pruefen" {
			e, err := ds.Check(bl, time.Now())
			if err != nil {
				return err
			}
			if err := ds.Save(); err != nil {
				return err
			}
			fmt.Printf("  %-8s %d geprüft, %d zugelassen, %d gesperrt, %d verblasst\n", p.Persona.ID, e.Geprueft, len(e.Zugelassen), len(e.Gesperrt), e.Verblasst)
		}
		fmt.Printf("  %-8s %3d zugelassen · %4d Kandidaten · %3d gesperrt · %3d Suchbegriffe gelernt\n", p.Persona.ID, len(ds.Zugelassen), len(ds.Kandidaten), len(ds.Gesperrt), ds.AnzahlBegriffe())
	}
	return nil
}

func cmdEnable() error {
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
	return cmdStatus()
}

func cmdKill() error {
	n, err := state.Kill()
	if err != nil {
		return err
	}
	if dir, err := filepath.Abs(persona.DirFromEnv()); err == nil {
		if changed, _ := daemon.RestoreStartProfile(dir); changed {
			fmt.Println("Brave-Startprofil auf dein Profil zurückgesetzt.")
		}
	}
	// Falls der Daemon hart beendet wurde und nicht mehr selbst aufräumen konnte.
	if removed, err := wm.TeardownVirt(); err != nil {
		fmt.Fprintln(os.Stderr, "Warnung: virtueller Monitor:", err)
	} else if removed {
		fmt.Println("Virtueller Monitor entfernt.")
	}
	fmt.Printf("sias: AUS. %d Prozess(e) beendet. Einschalten erst wieder mit 'sias enable'.\n", n)
	return nil
}

func cmdPause(args []string) error {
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
	return cmdStatus()
}

func cmdResume() error {
	s, err := state.Load()
	if err != nil {
		return err
	}
	s.PausedUntil = time.Time{}
	if err := state.Save(s); err != nil {
		return err
	}
	return cmdStatus()
}

func cmdMode(args []string) error {
	modes := map[string]bool{"parallel": true, "autonom": true, "gemischt": true}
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
	return cmdStatus()
}

// modeUntil: „2h“ bzw. „bis 18:00“ (heute, sonst morgen) → Zeitpunkt.
func modeUntil(args []string, now time.Time) (time.Time, error) {
	if len(args) == 2 && args[0] == "bis" {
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
	ps, err := persona.LoadDir(persona.DirFromEnv())
	if err != nil {
		return err
	}
	check := len(args) > 0 && args[0] == "check"
	fehler := 0
	for _, e := range persona.ValidateSet(ps) {
		fmt.Println("  ✗", e)
		fehler++
	}
	for _, p := range ps {
		errs := p.Validate()
		mark := "✓"
		if len(errs) > 0 {
			mark = "✗"
		}
		fmt.Printf("%s %-8s Profil %-11q Bereiche %d  Startseiten %3d  Sprachen %s  Erwachsen %.0f%%\n",
			mark, p.Persona.ID, p.Persona.Profil, len(p.Bereiche), p.AnzahlSeiten(),
			langs(p.Persona.Sprachen), p.Persona.Erwachsen*100)
		for _, e := range errs {
			fmt.Println("    ✗", e)
		}
		fehler += len(errs)
	}
	if fehler > 0 {
		return fmt.Errorf("%d Fehler in den Persona-Dateien", fehler)
	}
	if check {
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

func cmdProfiles() error {
	bin, err := brave.Binary()
	if err != nil {
		return err
	}
	ver, _ := brave.Version(bin)
	dd, err := brave.UserDataDir()
	if err != nil {
		return err
	}
	fmt.Printf("Brave: %s (%s)\nDaten: %s\n\n", ver, bin, dd)
	if dir, err := filepath.Abs(persona.DirFromEnv()); err == nil {
		if changed, _ := daemon.RestoreStartProfile(dir); changed {
			fmt.Println("Startprofil auf dein Profil zurückgesetzt (Brave lief nicht).")
		}
	}
	profs, last, err := brave.Profiles(dd)
	if err != nil {
		return err
	}
	byName := map[string]string{}
	if ps, err := persona.LoadDir(persona.DirFromEnv()); err == nil {
		for _, p := range ps {
			byName[p.Persona.Profil] = p.Persona.ID
		}
	}
	echt := daemon.EchtesProfil()
	fmt.Println("Vorhandene Brave-Profile:")
	for _, p := range profs {
		who := "eigenes Profil"
		if p.Dir == echt {
			who = "dein echtes Profil (Kalibrierung)"
		}
		if id, ok := byName[p.Name]; ok {
			who = "Persona " + id
		}
		mark := ""
		if p.Dir == last {
			mark = "  (zuletzt genutzt)"
		}
		fmt.Printf("  %-12s %-16q %s%s\n", p.Dir, p.Name, who, mark)
	}
	fmt.Println("\nGeplante Rausch-Profile (noch nicht angelegt, falls oben nicht aufgeführt):")
	existing := map[string]bool{}
	for _, p := range profs {
		existing[p.Name] = true
	}
	if ps, err := persona.LoadDir(persona.DirFromEnv()); err == nil {
		for _, p := range ps {
			st := "fehlt"
			if existing[p.Persona.Profil] {
				st = "vorhanden"
			}
			fmt.Printf("  %-12q → %-8s %s\n", p.Persona.Profil, p.Persona.ID, st)
		}
	}
	printProfileDiffs(true)
	return nil
}

// printProfileDiffs vergleicht deine Datenschutz-Einstellungen mit den Rausch-Profilen (F-B5)
// und gleicht sie bei beendetem Brave an. DNS (F-B7) gilt in Brave für alle Profile gemeinsam.
func printProfileDiffs(verbose bool) {
	dir, err := filepath.Abs(persona.DirFromEnv())
	if err != nil {
		return
	}
	if n, err := daemon.SyncProfileSettings(dir); err == nil && n > 0 {
		fmt.Printf("\nEinstellungen in %d Rausch-Profil(en) angeglichen (dein Profil, Sprachen der Persona).\n", n)
	}
	diffs, err := daemon.ProfileDiffs(dir)
	if err != nil {
		fmt.Fprintln(os.Stderr, "Einstellungsvergleich:", err)
		return
	}
	total := 0
	for _, d := range diffs {
		total += len(d)
	}
	if total == 0 {
		fmt.Println("\nEinstellungen: Rausch-Profile gleich wie dein Profil (Shields, Cookies, DNS), Sprachen wie ihre Persona.")
		return
	}
	fmt.Printf("\nEinstellungen: %d Abweichung(en).", total)
	if !verbose {
		fmt.Println(" Details: sias profiles")
		return
	}
	fmt.Println(" Werden beim nächsten Beenden von Brave angeglichen (Erweiterungen bitte selbst installieren):")
	for dir, ds := range diffs {
		for _, d := range ds {
			fmt.Printf("  %s: %s\n", dir, d)
		}
	}
}

func cmdBasis(args []string) error {
	fs := flag.NewFlagSet("basis", flag.ExitOnError)
	days := fs.Int("days", 90, "Zeitraum in Tagen")
	unbekannte := fs.Int("unbekannte", 0, "nur anzeigen: die N häufigsten Seiten deines Verlaufs ohne Kategorie (nichts wird gespeichert)")
	_ = fs.Parse(args)

	if *unbekannte > 0 {
		k, err := basis.LoadKatalog()
		if err != nil {
			return err
		}
		dd, err := brave.UserDataDir()
		if err != nil {
			return err
		}
		hosts, tage, err := basis.Unbekannte(k, filepath.Join(dd, daemon.EchtesProfil()), time.Now().AddDate(0, 0, -*days), *unbekannte)
		if err != nil {
			return err
		}
		fmt.Println("Häufigste Seiten ohne Kategorie (Tage mit Besuch) – nur hier angezeigt, nicht gespeichert:")
		for i, h := range hosts {
			fmt.Printf("  %4d  %s\n", tage[i], h)
		}
		return nil
	}

	p, in, path, err := daemon.RegenerateBasis(*days)
	if in.Einheiten > 0 {
		fmt.Printf("Verlauf der letzten %d Tage: %d Einheiten (Seite × Tag), %.0f %% einer Kategorie zugeordnet.\n",
			*days, in.Einheiten, 100*in.Abdeckung())
		type kv struct {
			k string
			v float64
		}
		var xs []kv
		for k, v := range in.Anteile {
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
	fmt.Printf("\nBasis-Persona %q (Profil %q):\n", p.Persona.ID, p.Persona.Profil)
	for _, b := range p.Bereiche {
		fmt.Printf("  %-22s %-12s Gewicht %.2f\n", b.Name, b.Art, b.Gewicht)
	}
	fmt.Printf("  Sprachen %s · Suchmaschinen %v\n", p.Persona.AcceptLanguage, p.Persona.Suchmaschinen)
	fmt.Println("\nGespeichert (nur Kategorien, keine Adressen aus deinem Verlauf):", path)
	fmt.Printf("Einmalig: Brave beenden → sias profile create %s → Erweiterung im Profil %q laden.\n", p.Persona.ID, p.Persona.Profil)
	fmt.Printf("Dann in die Mischung aufnehmen, z. B.: sias persona mix jonas=3 %s=2\n", p.Persona.ID)
	return nil
}

func cmdCalibrate(args []string) error {
	fs := flag.NewFlagSet("calibrate", flag.ExitOnError)
	days := fs.Int("days", 90, "Zeitraum in Tagen")
	prof := fs.String("profile", daemon.EchtesProfil(), "Brave-Profilordner (dein echtes Profil)")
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
	daemon.MitLaufzeit(&st, since)
	d, err := state.Dir()
	if err != nil {
		return err
	}
	out := filepath.Join(d, "calibration.json")
	b, _ := json.MarshalIndent(st, "", "  ")
	if err := os.WriteFile(out, b, 0o600); err != nil {
		return err
	}
	printCalibration(st)
	fmt.Println("\nGespeichert (nur Verteilungen):", out)
	return nil
}

func printCalibration(st calibrate.Stats) {
	fmt.Printf("Zeitraum %s bis %s (%d Tage): %d Navigationen in %d Sitzungen\n",
		st.Zeitraum[0], st.Zeitraum[1], st.Tage, st.Besuche, st.Sitzungen)
	q := func(name string, x calibrate.Quantile, unit string) {
		fmt.Printf("  %-26s Median %7.1f %s   (10%%: %.1f · 90%%: %.1f · Mittel %.1f)\n", name, x.P50, unit, x.P10, x.P90, x.Mittel)
	}
	q("Sitzungen pro Tag", st.SitzungenProTag, "")
	q("Sitzungsdauer", st.SitzungsdauerMin, "min")
	q("Seiten pro Sitzung", st.SeitenProSitzung, "")
	q("Verweildauer pro Seite", st.VerweildauerSek, "s")
	q("Lesezeit Ergebnisseite", st.LesezeitSuche, "s")
	q("Lesezeit Startseite", st.LesezeitStart, "s")
	q("Lesezeit übrige Seiten", st.LesezeitSeite, "s")
	q("Zeit je Ansicht", st.Ansicht, "s")
	q(fmt.Sprintf("Pausen (%.0f %% d. Seiten)", st.PausenAnteil*100), st.PausenSek, "s")
	q("Abstand zw. Seiten", st.AbstandInSitzungSek, "s")
	if st.SuchenN > 0 {
		fmt.Printf("  Suchen: %d (%.0f %% der neuen Seiten), %.0f %% mit geöffnetem Treffer; ohne Treffer folgt in %.0f %% gleich die nächste Suche\n",
			st.SuchenN, st.SuchenAnteil*100, st.SucheTreffer*100, st.SucheErneut*100)
	}
	fmt.Print("  Übergänge:")
	for _, k := range []string{"link", "getippt", "lesezeichen", "suche_adressleiste", "neu_laden", "formular", "automatisch", "sonstige"} {
		if v, ok := st.Uebergaenge[k]; ok {
			fmt.Printf(" %s %.0f%%", k, v*100)
		}
	}
	fmt.Println()
	fmt.Printf("  Neue Tabs: Links auf derselben Seite %.0f%% (von %d), auf andere Seiten %.0f%% (von %d), Einstiege %.0f%% (%d Links ohne Herkunft)\n",
		st.NeuerTabGleich*100, st.LinksGleich, st.NeuerTabFremd*100, st.LinksFremd, st.NeuerTabEinstieg*100, st.LinksOhneHerkunft)
	fmt.Printf("  Google Maps: in %.0f%% der Sitzungen, Ansichten je Ausflug Median %.0f (10%%: %.0f · 90%%: %.0f)\n",
		st.KartenSitzungen*100, st.KartenAnsichten.P50, st.KartenAnsichten.P10, st.KartenAnsichten.P90)
	fmt.Println("  Aktivität nach Stunde (alle Wochentage):")
	var hours [24]float64
	maxv := 0.0
	for d := 0; d < 7; d++ {
		for h := 0; h < 24; h++ {
			hours[h] += st.Wochenprofil[d][h]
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
		gleich, diffs := probe.Compare(a, b)
		for _, g := range gleich {
			fmt.Println("  ✓", g)
		}
		for _, d := range diffs {
			fmt.Printf("  ✗ %s\n      echt: %s\n      test: %s\n", d.Feld, d.A, d.B)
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
			name = p.Persona.Profil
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
	fmt.Printf("Profil %q angelegt (%s) für Persona %s.\nBeim nächsten Start öffnet Brave wie gewohnt dein Profil.\n", name, dir, args[1])
	return nil
}

func cmdBridge(args []string) error {
	if len(args) != 1 || args[0] != "install" {
		return fmt.Errorf("Aufruf: sias bridge install")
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
	fmt.Println("Erweiterungs-ID:", bridge.ExtensionID)
	return nil
}

func cmdDrive(args []string) error {
	fs := flag.NewFlagSet("drive", flag.ExitOnError)
	steps := fs.Int("steps", 8, "Anzahl Seiten (0 = nur -minutes; mit -minutes ohne -steps: unbegrenzt)")
	minutes := fs.Float64("minutes", 0, "Sitzungsdauer in Minuten (statt bzw. zusätzlich zu -steps)")
	fast := fs.Bool("fast", false, "Wartezeiten stark verkürzen (nur Test)")
	search := fs.Bool("search", false, "Sitzung immer mit einer Suche beginnen (Test)")
	start := fs.String("start", "", "Einstieg über diese Startseite der Persona, z. B. www.computerbase.de/forum/ (Test)")
	omnibox := fs.String("omnibox", "", "Suchweg erzwingen: an = Adressleiste, aus = getippt im Suchfeld (Test)")
	virt := fs.Bool("virt", false, "Fenster auf den virtuellen Monitor (sias-virt) statt ins Scratchpad")
	testinst := fs.Bool("testinstanz", false, "in der Test-Instanz (eigenes Brave, sias testinstanz) statt in deinem Brave")
	seedcheck := fs.Bool("startseiten", false, "jede Startseite einmal aufrufen und melden, was kommt (nur mit -testinstanz)")
	tabtest := fs.Bool("tabtest", false, "Hintergrund-Tabs, Tab-Wechsel und Neuladen viel häufiger (Test F-N4)")
	mapstest := fs.Bool("mapstest", false, "gleich zu Beginn und danach oft ein Maps-Ausflug (Test)")
	if len(args) == 0 {
		return fmt.Errorf("Aufruf: sias drive <persona-id> [-steps N] [-minutes M] [-fast] [-virt]")
	}
	id := args[0]
	_ = fs.Parse(args[1:])
	stepsSet := false
	fs.Visit(func(f *flag.Flag) { stepsSet = stepsSet || f.Name == "steps" })
	if *minutes > 0 && !stepsSet {
		*steps = 0 // -minutes allein: die Dauer zählt, nicht die Standard-Seitenzahl
	}

	ps, err := persona.LoadDir(persona.DirFromEnv())
	if err != nil {
		return err
	}
	var p *persona.Persona
	for _, x := range ps {
		if x.Persona.ID == id {
			p = x
		}
	}
	if p == nil {
		return fmt.Errorf("Persona %q nicht gefunden", id)
	}
	// Dieselbe Grenze wie im Daemon (daemon.Eligible): Personas mit hohem Erwachsenen-Anteil
	// surfen erst mit der Positivliste F-X1a – auch nicht in der Test-Instanz.
	if p.Persona.Erwachsen > daemon.AdultMax {
		return fmt.Errorf("Persona %s: Erwachsenen-Anteil %.0f %% – erst mit der Positivliste (F-X1a)", id, p.Persona.Erwachsen*100)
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
	if *seedcheck && !*testinst {
		return fmt.Errorf("-startseiten nur mit -testinstanz: die schnelle Aufruf-Folge passt nicht zu deinem Brave")
	}
	var dir, testDD string
	if *testinst {
		if testDD, err = testDataDir(); err != nil {
			return err
		}
		if !testReady(testDD) {
			return fmt.Errorf("Test-Instanz nicht bereit – erst: sias testinstanz einrichten")
		}
		// Erweiterung aus diesem Arbeitsstand in die Kopie der Test-Instanz und die Instanz frisch
		// starten: eine per --load-extension geladene Erweiterung meldet sich nach
		// runtime.reload() nicht wieder.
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
		if dir, err = drive.ProfileDirFor(byDir, p.Persona.Profil); err != nil {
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
	case "an":
		mix.Omnibox = 1
	case "aus":
		mix.Omnibox = 0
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
	var disc *discover.Store
	if st, err := state.Load(); err == nil {
		disc = daemon.PrepareDiscovery(st, p, filepath.Join(sd, "blocklists"), logf, logf)
	}
	var queries *discover.Store
	if disc == nil {
		if queries = daemon.PrepareQueries(p, logf); queries != nil {
			defer func() {
				if err := queries.Save(); err != nil {
					fmt.Fprintln(os.Stderr, "Suchbegriffe speichern:", err)
				}
			}()
		}
	}
	if disc != nil {
		fmt.Printf("Entdeckung an: %d zugelassene neue Domain(s)\n", len(disc.Zugelassen))
		defer func() {
			if err := disc.Save(); err != nil {
				fmt.Fprintln(os.Stderr, "Entdeckung speichern:", err)
			}
		}()
	}
	return drive.Run(ctx, p, drive.Options{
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
		// Testsitzungen sind echter Verkehr: ins Budget zählen.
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
	return drive.ProfileDirFor(byDir, p.Persona.Profil)
}

func cmdPersona(args []string) error {
	st, err := state.Load()
	if err != nil {
		return err
	}
	if len(args) == 0 {
		return showPersonas(st)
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
		fmt.Printf("Aktive Persona: %s (Profil %q), ab der nächsten Sitzung.\n", p.Persona.ID, p.Persona.Profil)
		return nil
	case "mix":
		if len(args) < 2 {
			break
		}
		w := map[string]float64{}
		for _, a := range args[1:] {
			id, val, ok := strings.Cut(a, "=")
			x, err := strconv.ParseFloat(val, 64)
			if !ok || err != nil || x <= 0 {
				return fmt.Errorf("%q: erwartet id=gewicht, z. B. jonas=3", a)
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
		return showPersonas(st)
	}
	return fmt.Errorf("Aufruf: sias persona [use <id> | mix <id>=<gewicht> …]")
}

// showPersonas zeigt aktive Persona bzw. Mischung und, welche Personas surfen könnten.
func showPersonas(st state.State) error {
	ps, err := persona.LoadDir(persona.DirFromEnv())
	if err != nil {
		return err
	}
	var total float64
	for _, w := range st.Weights {
		total += w
	}
	switch {
	case len(st.Weights) > 0:
		fmt.Println("Mischung (Wahl pro Sitzung):")
	case st.Persona != "":
		fmt.Println("Aktive Persona:", st.Persona)
	default:
		fmt.Println("Aktive Persona: Vorgabe des Dienstes (sias service install -persona …, Standard jonas)")
	}
	fmt.Println()
	for _, p := range ps {
		id := p.Persona.ID
		share := ""
		if w := st.Weights[id]; w > 0 {
			share = fmt.Sprintf("%3.0f %%", 100*w/total)
		} else if len(st.Weights) == 0 && id == st.Persona {
			share = "aktiv"
		}
		status := "bereit"
		if _, err := daemon.Eligible(p); err != nil {
			status = err.Error()
		}
		fmt.Printf("  %-8s %-12q %-6s %s\n", id, p.Persona.Profil, share, status)
	}
	fmt.Println("\nMischung setzen: sias persona mix jonas=3 frank=1 · eine Persona: sias persona use <id>")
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
	// Erst pausieren: Eine laufende Sitzung bricht ab und schließt ihre Fenster, und deine
	// Klicks im Profil vermischen sich nicht mit dem Rauschen.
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
	fmt.Printf("sias pausiert (höchstens 24 h). Profil %q geöffnet (Verlauf).\nDanach das Fenster schließen und 'sias resume'.\n", p.Persona.Profil)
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
	if len(args) == 0 {
		return fmt.Errorf("Aufruf: sias service install [-persona jonas] | sias service uninstall")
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
			// Nach dem Umzug: installiertes Programm, Personas aus dem Datenordner, Persona aus
			// dem Zustand (sias persona …) – nichts davon in Kommandozeile oder Umgebung.
			if unitExe, err = state.ProgramPath(); err != nil {
				return err
			}
			unitDir, unitID = "", ""
		}
		p, err := service.Install(unitExe, unitDir, unitID)
		if err != nil {
			return err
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
		fmt.Printf("Virtueller Monitor %q mit Workspace %q angelegt.\n", wm.VirtOutput, wm.VirtWorkspace)
	} else {
		fmt.Printf("Virtueller Monitor %q mit Workspace %q ist bereits eingerichtet.\n", wm.VirtOutput, wm.VirtWorkspace)
	}
	return nil
}

func cmdPlan(args []string) error {
	fs := flag.NewFlagSet("plan", flag.ExitOnError)
	days := fs.Int("days", 7, "Tage")
	mode := fs.String("mode", "", "Modus (Standard: aktueller)")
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
	// Vorschau: Nutzeraktivität aus dem Profil geschätzt (aktiv, wo du sonst surfst).
	active := func(t time.Time) bool { return m.RateAt(t) > 0.3*m.MaxRate }
	rng := rand.New(rand.NewPCG(rand.Uint64(), rand.Uint64()))
	from := time.Now()
	ss := m.Simulate(rng, from, from.AddDate(0, 0, *days), *mode, active)
	fmt.Printf("Modus %s · Beispiel-Plan für %d Tage (jeder Aufruf zieht neu; höchstens %d Sitzungen/Tag)\n", *mode, *days, m.MaxPerDay)
	day := ""
	var sum time.Duration
	for _, s := range ss {
		if d := s.Start.Format("Mon 02.01."); d != day {
			day = d
			fmt.Printf("\n%s ", d)
		}
		fmt.Printf(" %s (%d min)", s.Start.Format("15:04"), int(s.Dauer.Minutes()))
		sum += s.Dauer
	}
	fmt.Printf("\n\n%d Sitzungen, im Mittel %.1f pro Tag und %.0f min pro Tag\n", len(ss), float64(len(ss))/float64(*days), sum.Minutes()/float64(*days))
	return nil
}

func i3Config() string {
	cfg, _ := os.UserConfigDir()
	return filepath.Join(cfg, "i3", "config")
}

// testArgs: Startparameter für die Test-Instanz, nil für dein Brave.
func testArgs(dd string) []string {
	if dd == "" {
		return nil
	}
	return testBraveArgs(dd)
}

// cmdProfilEcht legt dein echtes Profil fest (state.EchtesProfil): Daraus kalibriert sias und
// übernimmt die Einstellungen. auto = "Default".
func cmdProfilEcht(args []string) error {
	if len(args) != 1 {
		return errors.New("Aufruf: sias profiles echt <Ordner|auto>, z. B. sias profiles echt \"Profile 3\"")
	}
	wunsch := args[0]
	if wunsch == "auto" {
		wunsch = ""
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
			ok = ok || p.Dir == wunsch
		}
		if !ok {
			return fmt.Errorf("kein Brave-Profil im Ordner %q (sias profiles zeigt die Ordner)", wunsch)
		}
		if ps, err := persona.LoadDir(persona.DirFromEnv()); err == nil {
			for _, p := range ps {
				for _, pr := range profs {
					if pr.Dir == wunsch && pr.Name == p.Persona.Profil && brave.ExtensionInstalled(dd, pr.Dir, bridge.ExtensionID) {
						return fmt.Errorf("%q ist das Rausch-Profil der Persona %s", wunsch, p.Persona.ID)
					}
				}
			}
		}
	}
	st, err := state.Load()
	if err != nil {
		return err
	}
	st.EchtesProfil = wunsch
	if err := state.Save(st); err != nil {
		return err
	}
	fmt.Printf("Echtes Profil: %s. Wirkt ab der nächsten Kalibrierung (sias calibrate) und nach einem Neustart des Dienstes.\n", brave.RealProfile(wunsch))
	return nil
}
