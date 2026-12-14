package main

import (
	"flag"
	"fmt"
	"net/url"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"sias/internal/budget"
	"sias/internal/calibrate"
	"sias/internal/drive"
	"sias/internal/state"
	"sias/internal/vorgaben"
)

// besuch: a history entry as the captcha evaluation needs it.
type besuch struct {
	t          time.Time
	url, titel string
}

// pruefZahlen: check pages in a history, counted the same way for all profiles.
type pruefZahlen struct {
	Besuche    int // history entries in the period
	Ereignisse int // check pages (entries of the same host in quick succession count once)
	Stehen     int // of which not let through by themselves
	Google     int // of which Google's check page (/sorry, also in front of YouTube)
}

func (z *pruefZahlen) add(o pruefZahlen) {
	z.Besuche += o.Besuche
	z.Ereignisse += o.Ereignisse
	z.Stehen += o.Stehen
	z.Google += o.Google
}

func hostOf(raw string) string {
	u, err := url.Parse(raw)
	if err != nil {
		return ""
	}
	return strings.ToLower(u.Hostname())
}

// pruefHost: host for grouping check pages, without "www." – a redirect from www.example.org to
// example.org is one event (07.12.2026: one block page counted twice).
func pruefHost(raw string) string { return strings.TrimPrefix(hostOf(raw), "www.") }

// pruefseiten counts check-page events. Entries with a check marker (drive.CaptchaKind) on
// the same host that are less than vorgaben.PruefGruppe apart are one event (Cloudflare
// writes several). An event was let through if the same host appears in the history without
// a check marker within vorgaben.PruefDurch afterwards.
func pruefseiten(vs []besuch) pruefZahlen {
	sort.SliceStable(vs, func(i, j int) bool { return vs[i].t.Before(vs[j].t) })
	z := pruefZahlen{Besuche: len(vs)}
	type ereignis struct {
		host   string
		bis    time.Time
		i      int
		google bool
	}
	var es []ereignis
	for i, v := range vs {
		k := drive.CaptchaKind(v.url, v.titel)
		if k == "" {
			continue
		}
		h := pruefHost(v.url)
		if n := len(es); n > 0 && es[n-1].host == h && v.t.Sub(es[n-1].bis) < vorgaben.PruefGruppe {
			es[n-1].bis, es[n-1].i = v.t, i
			es[n-1].google = es[n-1].google || k == "Google"
			continue
		}
		es = append(es, ereignis{host: h, bis: v.t, i: i, google: k == "Google"})
	}
	for _, e := range es {
		z.Ereignisse++
		if e.google {
			z.Google++
		}
		durch := false
		for _, v := range vs[e.i+1:] {
			d := v.t.Sub(e.bis)
			if d > vorgaben.PruefDurch {
				break
			}
			if d > 0 && pruefHost(v.url) == e.host && drive.CaptchaKind(v.url, v.titel) == "" {
				durch = true
				break
			}
		}
		if !durch {
			z.Stehen++
		}
	}
	return z
}

func liesPruefseiten(profileDir string, seit time.Time) (pruefZahlen, error) {
	var vs []besuch
	err := calibrate.ScanVisitsMitWeiterleitungen(profileDir, seit, func(t time.Time, raw, title string) {
		vs = append(vs, besuch{t, raw, title})
	})
	return pruefseiten(vs), err
}

// cmdCaptchas compares check pages (captchas, waiting walls) of the noise with yours
// (acceptance 10.7). Both sides are counted the same way: from the history, over the same
// period, as events. The test instance is listed separately (fresh profile, targeted check
// visits). Your history is read locally from a copy; only totals are printed.
func cmdCaptchas(args []string) error {
	fs := flag.NewFlagSet("captchas", flag.ContinueOnError)
	days := fs.Int("tage", 30, "Zeitraum in Tagen (für alle Zeilen gleich)")
	if err := fs.Parse(args); err != nil {
		return err
	}
	seit := time.Now().AddDate(0, 0, -*days)
	dd, echt, rausch, err := echtUndRausch()
	if err != nil {
		return err
	}
	du, err := liesPruefseiten(filepath.Join(dd, echt), seit)
	if err != nil {
		return fmt.Errorf("dein Verlauf: %w", err)
	}
	var si pruefZahlen
	for _, d := range rausch {
		z, err := liesPruefseiten(filepath.Join(dd, d), seit)
		if err != nil {
			fmt.Printf("  · Profil %s nicht lesbar: %v\n", d, err)
			continue
		}
		si.add(z)
	}
	sd, err := state.Dir()
	if err != nil {
		return err
	}
	test, testErr := liesPruefseiten(filepath.Join(sd, "test-brave", testProfile), seit)

	je := func(n, of int) string {
		if of == 0 {
			return "–"
		}
		return fmt.Sprintf("%.1f", 1000*float64(n)/float64(of))
	}
	zeile := func(name string, z pruefZahlen) {
		fmt.Printf("  %-14s %8d %10d %8s %10d %8s %7d\n", name, z.Besuche, z.Ereignisse, je(z.Ereignisse, z.Besuche), z.Stehen, je(z.Stehen, z.Besuche), z.Google)
	}
	fmt.Printf("Prüfseiten in den letzten %d Tagen (Abnahme 10.7):\n", *days)
	fmt.Printf("  %-14s %8s %10s %8s %10s %8s %7s\n", "", "Besuche", "Prüfseiten", "je 1000", "geblieben", "je 1000", "Google")
	zeile("du", du)
	zeile("sias", si)
	if testErr == nil && test.Besuche > 0 {
		zeile("Test-Instanz", test)
	}
	fmt.Println()
	fmt.Println("Prüfseiten  Captchas und Wartesperren („Just a moment …“); Einträge desselben Hosts binnen")
	fmt.Printf("            %s zählen einmal\n", vorgaben.PruefGruppe)
	fmt.Printf("geblieben   nicht binnen %s von selbst durchgelassen – das, was ein Mensch lösen müsste\n", vorgaben.PruefDurch)
	fmt.Println("Google      Googles Prüfseite („ungewöhnlicher Datenverkehr“), auch vor YouTube; trifft deine IP")
	fmt.Println("sias        nur die Rausch-Profile; die Test-Instanz (frisches Profil) steht getrennt")
	fmt.Println("Dein Wert ist eher zu niedrig: Der Verlauf speichert je Adresse nur den letzten Titel.")

	if u, err := budget.Load(sd); err == nil {
		if _, caps := u.MonthRate(time.Now()); caps > 0 {
			fmt.Printf("\nZähler im Budget (dieser Monat, mit Test-Instanz und Sperrseiten): %d\n", caps)
		}
	}
	switch {
	case si.Besuche < 500:
		fmt.Println("sias hat im Zeitraum erst wenige Seiten aufgerufen – der Vergleich schwankt noch stark.")
	case float64(si.Stehen)/float64(si.Besuche) > 2*float64(du.Stehen+1)/float64(max(du.Besuche, 1)):
		fmt.Println("Beim Rauschen bleiben deutlich mehr Prüfseiten stehen als bei dir.")
	default:
		fmt.Println("Beim Rauschen bleiben nicht deutlich mehr Prüfseiten stehen als bei dir.")
	}
	return nil
}
