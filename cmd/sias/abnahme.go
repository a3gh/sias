package main

import (
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"sias/internal/brave"
	"sias/internal/bridge"
	"sias/internal/budget"
	"sias/internal/klassif"
	"sias/internal/messung"
	"sias/internal/persona"
	"sias/internal/service"
	"sias/internal/state"
)

// ---------- Abnahme 10.5: Bandbreite und Arbeitsspeicher ----------

func cmdMessung(args []string) error {
	fs := flag.NewFlagSet("messung", flag.ExitOnError)
	tage := fs.Int("tage", 30, "Zeitraum der Stichproben in Tagen")
	_ = fs.Parse(args)
	sd, err := state.Dir()
	if err != nil {
		return err
	}
	ps, err := messung.Lesen(sd, time.Now().AddDate(0, 0, -*tage))
	if err != nil {
		return err
	}
	r := messung.Auswerten(ps)
	gb := func(b int64) string { return fmt.Sprintf("%.2f GB", float64(b)/(1<<30)) }
	gbk := func(kb int64) string { return fmt.Sprintf("%.2f GB", float64(kb)/(1<<20)) }
	fmt.Println("Abnahme 10.5: Bandbreite und Arbeitsspeicher über", messung.Betriebstage, "Betriebstage (Pflichtenheft 7.1/7.2)")
	if r.Proben == 0 {
		fmt.Println("  Noch keine Stichproben – der Dienst sammelt sie jede Minute, solange sias an ist.")
		return nil
	}
	fmt.Printf("  %d Stichproben, %s bis %s, %d Betriebstage (Tage mit Sitzung)\n\n",
		r.Proben, r.Von.Format("02.01. 15:04"), r.Bis.Format("02.01. 15:04"), r.Betriebstage)

	fmt.Println("Datenvolumen (geschätzt: Seiten × 3 MB plus Videorate, kein Mitschnitt) – Grenze 10 GB/Tag, 200 GB/Monat:")
	for _, t := range r.Tage {
		m := "✓"
		if t.Bytes > messung.TagGrenze {
			m = "✗"
		}
		s := ""
		if !t.Sitzungen {
			s = "  (keine Sitzung)"
		}
		fmt.Printf("  %s %s  %s%s\n", m, t.Datum, gb(t.Bytes), s)
	}
	fmt.Printf("  höchster Monatsstand %s → %s\n\n", gb(r.MonatMax), r.Bandbreite())

	fmt.Println("Arbeitsspeicher – Ziel ≤ 1,5 GB zusätzlich, harte Grenze 2,5 GB:")
	fmt.Printf("  Daemon höchstens %s\n", gbk(r.DaemonMaxKB))
	if len(r.Sitzungen) > 0 {
		fmt.Printf("  Brave je Sitzung (Spitze minus Wert davor, %d Sitzungen): Median %s, höchstens %s\n",
			len(r.Sitzungen), gbk(r.RAMMedianKB), gbk(r.RAMMaxKB))
	}
	if r.OhneBasis > 0 {
		fmt.Printf("  · %d Sitzung(en) ohne Wert davor (Start des Dienstes) nicht gewertet\n", r.OhneBasis)
	}
	fmt.Println("  Obergrenze: Im Parallelmodus steckt auch dein eigenes Surfen während der Sitzung darin.")
	fmt.Printf("  → %s\n\n", r.RAM())
	fmt.Println("Ladezeiten deiner Seiten (≤ +20 %): nicht gemessen – das ginge nur mit zusätzlicher Netzmessung.")

	switch {
	case r.Bandbreite() == "überschritten":
		return errors.New("Abnahme 10.5 nicht erfüllt: Datenvolumen über der Grenze")
	case r.Bandbreite() == "läuft" || r.RAM() == "läuft":
		fmt.Printf("\nErgebnis: läuft noch – %d von %d Betriebstagen, %d von mindestens %d Sitzungen mit Ausgangswert.\n",
			r.Betriebstage, messung.Betriebstage, len(r.Sitzungen), messung.MinSitzungen)
	case r.RAM() == "erfüllt":
		fmt.Println("\nErgebnis: Abnahme 10.5 (Datenvolumen, Arbeitsspeicher) erfüllt.")
	default:
		fmt.Println("\nErgebnis: Datenvolumen erfüllt; Arbeitsspeicher nicht entscheidbar (Obergrenze über dem Ziel).")
	}
	return nil
}

// ---------- Abnahme 10.4: Kill-Switch über 24 h Betriebszeit ----------

// Nach dem Schließen des Rausch-Fensters schreibt Brave noch eine Weile ins Profil: am 08.12.2026
// zuletzt 9 min nach Sitzungsende (ads_service, TransportSecurity), danach nichts mehr.
const killNachlauf = 15 * time.Minute

type killTest struct {
	Kill        time.Time `json:"kill"`
	MonatBytes  int64     `json:"monat_bytes"`
	MonatSeiten int       `json:"monat_seiten"`
}

func killTestFile() (string, error) {
	sd, err := state.Dir()
	if err != nil {
		return "", err
	}
	return filepath.Join(sd, "killtest.json"), nil
}

func cmdKilltest(args []string) error {
	if len(args) == 0 {
		return errors.New("Aufruf: sias killtest start | pruefen")
	}
	p, err := killTestFile()
	if err != nil {
		return err
	}
	sd, err := state.Dir()
	if err != nil {
		return err
	}
	switch args[0] {
	case "start":
		n, err := state.Kill()
		if err != nil {
			return err
		}
		u, _ := budget.Load(sd)
		kt := killTest{Kill: time.Now(), MonatBytes: u.MonthBytes, MonatSeiten: u.MonthPages}
		b, _ := json.MarshalIndent(kt, "", "  ")
		if err := os.WriteFile(p, b, 0o600); err != nil {
			return err
		}
		fmt.Printf("sias kill ausgeführt (%d Prozess(e) beendet), Zeitpunkt %s gespeichert.\n", n, kt.Kill.Format("02.01.2006 15:04:05"))
		fmt.Println("Jetzt sias aus lassen, bis 24 h Betriebszeit zusammen sind (Rechner darf nachts aus sein),")
		fmt.Println("und das Profil „Freizeit“ (und jedes andere Rausch-Profil) nicht öffnen.")
		fmt.Println("Stand jederzeit: sias killtest pruefen")
		return nil
	case "pruefen":
		b, err := os.ReadFile(p)
		if err != nil {
			return errors.New("kein Kill-Test gestartet – erst: sias killtest start")
		}
		var kt killTest
		if err := json.Unmarshal(b, &kt); err != nil {
			return err
		}
		return killPruefen(kt, sd)
	}
	return fmt.Errorf("unbekannt: killtest %s", args[0])
}

func killPruefen(kt killTest, sd string) error {
	fehler := 0
	ok := func(f string, a ...any) { fmt.Printf("  ✓ "+f+"\n", a...) }
	bad := func(f string, a ...any) { fmt.Printf("  ✗ "+f+"\n", a...); fehler++ }
	ab := kt.Kill.Add(killNachlauf)
	fmt.Printf("Abnahme 10.4: Kill-Switch seit %s (Ersatz für den Netz-Mitschnitt: Spuren im Gerät)\n", kt.Kill.Format("02.01.2006 15:04"))

	st, err := state.Load()
	switch {
	case err != nil:
		bad("Zustand nicht lesbar: %v", err)
	case st.Enabled:
		bad("sias ist wieder eingeschaltet (seit %s) – Test abgebrochen", st.ChangedAt.Format("02.01. 15:04"))
	default:
		ok("sias ist aus")
	}
	if a := service.Active(); a == "active" || a == "activating" {
		bad("Dienst läuft (%s)", a)
	} else {
		ok("Dienst läuft nicht (%s)", a)
	}
	procs := 0
	ents, _ := os.ReadDir("/proc")
	self := ancestors()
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
		if (base == state.OldName || base == state.NewName) && len(parts) > 1 &&
			(parts[1] == "run" || parts[1] == "drive" || parts[1] == hostArg || strings.HasPrefix(parts[1], "chrome-extension://")) {
			procs++
			bad("Prozess %d läuft: %s %s", pid, base, parts[1])
		}
	}
	if procs == 0 {
		ok("kein Prozess von sias (Daemon, Sitzung, Native-Messaging-Host)")
	}

	u, _ := budget.Load(sd)
	if u.MonthBytes > kt.MonatBytes || u.MonthPages > kt.MonatSeiten {
		bad("Datenvolumen-Zähler seit dem Kill gestiegen (%d Seiten)", u.MonthPages-kt.MonatSeiten)
	} else {
		ok("Datenvolumen-Zähler unverändert")
	}

	if out, err := exec.Command("journalctl", "--user", "-u", state.ServiceUnit(), "--since", "@"+strconv.FormatInt(kt.Kill.Unix(), 10),
		"--no-pager", "-o", "cat").Output(); err == nil {
		laeufe, starts := 0, 0
		for _, l := range strings.Split(string(out), "\n") {
			switch {
			case strings.HasPrefix(l, "gestartet"):
				laeufe++
			case strings.Contains(l, "ausgeschaltet – beendet"):
				starts++
			}
		}
		if laeufe > 0 {
			bad("Journal: Daemon %d-mal gelaufen", laeufe)
		} else {
			ok("Journal: kein Lauf des Daemons (%d Start(s) beim Anmelden, sofort beendet)", starts)
		}
	}

	// Rausch-Profile: keine Besuche, keine Schreibzugriffe, nicht als zuletzt aktiv vermerkt.
	dd, err := brave.UserDataDir()
	if err != nil {
		return err
	}
	ps, _ := persona.LoadDir(persona.DirFromEnv())
	profs, _, _ := brave.Profiles(dd)
	names := map[string]bool{}
	for _, p := range ps {
		names[p.Persona.Profil] = true
	}
	var aktiv []string
	if b, err := os.ReadFile(filepath.Join(dd, "Local State")); err == nil {
		var ls struct {
			Profile struct {
				LastActive []string `json:"last_active_profiles"`
			} `json:"profile"`
		}
		_ = json.Unmarshal(b, &ls)
		aktiv = ls.Profile.LastActive
	}
	noise := map[string]bool{}
	for _, d := range brave.NoiseDirs(dd, profs, names, bridge.ExtensionID) {
		noise[d] = true
	}
	for _, pr := range profs {
		if !noise[pr.Dir] {
			continue
		}
		dir := filepath.Join(dd, pr.Dir)
		if n, err := klassif.BesucheSeit(dir, kt.Kill); err != nil {
			bad("Profil „%s“: History nicht lesbar: %v", pr.Name, err)
		} else if n > 0 {
			bad("Profil „%s“: %d Besuche seit dem Kill", pr.Name, n)
		} else {
			ok("Profil „%s“: keine Besuche seit dem Kill", pr.Name)
		}
		if f, t := neuesteDatei(dir); t.After(ab) {
			bad("Profil „%s“: Brave schrieb am %s in %s (Profil war geöffnet)", pr.Name, t.Format("02.01. 15:04"), f)
		} else {
			ok("Profil „%s“: keine Schreibzugriffe seit dem Kill", pr.Name)
		}
		for _, a := range aktiv {
			if a == pr.Dir {
				bad("Profil „%s“ ist als zuletzt aktiv vermerkt – Brave öffnet es beim nächsten Start", pr.Name)
			}
		}
	}

	h := betriebszeit(kt.Kill, time.Now())
	fmt.Printf("\nBetriebszeit seit dem Kill: %.1f h von 24 h\n", h.Hours())
	switch {
	case fehler > 0:
		return fmt.Errorf("Abnahme 10.4 nicht erfüllt: %d Befund(e)", fehler)
	case h < 24*time.Hour:
		fmt.Println("Ergebnis: bisher sauber – läuft weiter.")
	default:
		fmt.Println("Ergebnis: Abnahme 10.4 erfüllt. Wieder einschalten: sias enable")
	}
	return nil
}

// neuesteDatei: jüngste Änderung im ganzen Profilordner. Brave schreibt dort nur, solange das
// Profil geladen ist (History, Cookies, Network/TransportSecurity …).
func neuesteDatei(dir string) (string, time.Time) {
	var name string
	var newest time.Time
	_ = filepath.WalkDir(dir, func(p string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return nil
		}
		if fi, err := d.Info(); err == nil && fi.ModTime().After(newest) {
			newest, name = fi.ModTime(), strings.TrimPrefix(p, dir+"/")
		}
		return nil
	})
	return name, newest
}

// betriebszeit: Summe der Laufzeiten aller Boots (laut Journal) zwischen von und bis.
func betriebszeit(von, bis time.Time) time.Duration {
	out, err := exec.Command("journalctl", "--list-boots", "-o", "json", "--no-pager").Output()
	if err != nil {
		return 0
	}
	var boots []struct {
		First int64 `json:"first_entry"`
		Last  int64 `json:"last_entry"`
	}
	if json.Unmarshal(out, &boots) != nil {
		return 0
	}
	var sum time.Duration
	for i, b := range boots {
		a, e := time.UnixMicro(b.First), time.UnixMicro(b.Last)
		if i == len(boots)-1 {
			e = bis // laufender Boot
		}
		if a.Before(von) {
			a = von
		}
		if e.After(bis) {
			e = bis
		}
		if e.After(a) {
			sum += e.Sub(a)
		}
	}
	return sum
}
