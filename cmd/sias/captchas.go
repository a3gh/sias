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
	"sias/internal/defaults"
	"sias/internal/drive"
	"sias/internal/state"
)

// visit: a history entry as the captcha evaluation needs it.
type visit struct {
	t          time.Time
	url, title string
}

// checkCounts: check pages in a history, counted the same way for all profiles.
type checkCounts struct {
	Visits int `json:"visits"` // history entries in the period
	Events int `json:"events"` // check pages (entries of the same host in quick succession count once)
	Stayed int `json:"stayed"` // of which not let through by themselves
	Google int `json:"google"` // of which Google's check page (/sorry, also in front of YouTube)
}

func (z *checkCounts) add(o checkCounts) {
	z.Visits += o.Visits
	z.Events += o.Events
	z.Stayed += o.Stayed
	z.Google += o.Google
}

func hostOf(raw string) string {
	u, err := url.Parse(raw)
	if err != nil {
		return ""
	}
	return strings.ToLower(u.Hostname())
}

// checkHost: host for grouping check pages, without "www." – a redirect from www.example.org to
// example.org is one event (07.12.2026: one block page counted twice).
func checkHost(raw string) string { return strings.TrimPrefix(hostOf(raw), "www.") }

// checkPages counts check-page events. Entries with a check marker (drive.CaptchaKind) on
// the same host that are less than defaults.CheckGroup apart are one event (Cloudflare
// writes several). An event was let through if the same host appears in the history without
// a check marker within defaults.CheckPass afterwards.
func checkPages(vs []visit) checkCounts {
	sort.SliceStable(vs, func(i, j int) bool { return vs[i].t.Before(vs[j].t) })
	z := checkCounts{Visits: len(vs)}
	type event struct {
		host   string
		until  time.Time
		i      int
		google bool
	}
	var es []event
	for i, v := range vs {
		k := drive.CaptchaKind(v.url, v.title)
		if k == "" {
			continue
		}
		h := checkHost(v.url)
		if n := len(es); n > 0 && es[n-1].host == h && v.t.Sub(es[n-1].until) < defaults.CheckGroup {
			es[n-1].until, es[n-1].i = v.t, i
			es[n-1].google = es[n-1].google || k == "Google"
			continue
		}
		es = append(es, event{host: h, until: v.t, i: i, google: k == "Google"})
	}
	for _, e := range es {
		z.Events++
		if e.google {
			z.Google++
		}
		passed := false
		for _, v := range vs[e.i+1:] {
			d := v.t.Sub(e.until)
			if d > defaults.CheckPass {
				break
			}
			if d > 0 && checkHost(v.url) == e.host && drive.CaptchaKind(v.url, v.title) == "" {
				passed = true
				break
			}
		}
		if !passed {
			z.Stayed++
		}
	}
	return z
}

func readCheckPages(profileDir string, since time.Time) (checkCounts, error) {
	var vs []visit
	err := calibrate.ScanVisitsWithRedirects(profileDir, since, func(t time.Time, raw, title string) {
		vs = append(vs, visit{t, raw, title})
	})
	return checkPages(vs), err
}

// cmdCaptchas compares check pages (captchas, waiting walls) of the noise with yours
// (acceptance 10.7). Both sides are counted the same way: from the history, over the same
// period, as events. The test instance is listed separately (fresh profile, targeted check
// visits). Your history is read locally from a copy; only totals are printed.
func cmdCaptchas(args []string) error {
	fs := flag.NewFlagSet("captchas", flag.ContinueOnError)
	days := fs.Int("days", 30, "Zeitraum in Tagen (für alle Zeilen gleich)")
	alias(fs, "tage", "days")
	asJSON, args := jsonFlag(args)
	if err := fs.Parse(args); err != nil {
		return err
	}
	since := time.Now().AddDate(0, 0, -*days)
	dd, realProf, noise, err := realAndNoise()
	if err != nil {
		return err
	}
	you, err := readCheckPages(filepath.Join(dd, realProf), since)
	if err != nil {
		return fmt.Errorf("dein Verlauf: %w", err)
	}
	var si checkCounts
	for _, d := range noise {
		z, err := readCheckPages(filepath.Join(dd, d), since)
		if err != nil {
			if !asJSON {
				fmt.Printf("  · Profil %s nicht lesbar: %v\n", d, err)
			}
			continue
		}
		si.add(z)
	}
	sd, err := state.Dir()
	if err != nil {
		return err
	}
	test, testErr := readCheckPages(filepath.Join(sd, "test-brave", testProfile), since)
	if asJSON {
		out := struct {
			Days         int          `json:"days"`
			You          checkCounts  `json:"you"`
			Noise        checkCounts  `json:"noise"`
			TestInstance *checkCounts `json:"test_instance,omitempty"`
			BudgetMonth  int          `json:"budget_month_captchas"`
			Verdict      string       `json:"verdict"` // too_few | more_than_you | not_more
		}{Days: *days, You: you, Noise: si}
		if testErr == nil && test.Visits > 0 {
			out.TestInstance = &test
		}
		if u, err := budget.Load(sd); err == nil {
			_, out.BudgetMonth = u.MonthRate(time.Now())
		}
		switch {
		case si.Visits < 500:
			out.Verdict = "too_few"
		case float64(si.Stayed)/float64(si.Visits) > 2*float64(you.Stayed+1)/float64(max(you.Visits, 1)):
			out.Verdict = "more_than_you"
		default:
			out.Verdict = "not_more"
		}
		return printJSON(out)
	}

	per := func(n, of int) string {
		if of == 0 {
			return "–"
		}
		return fmt.Sprintf("%.1f", 1000*float64(n)/float64(of))
	}
	line := func(name string, z checkCounts) {
		fmt.Printf("  %-14s %8d %10d %8s %10d %8s %7d\n", name, z.Visits, z.Events, per(z.Events, z.Visits), z.Stayed, per(z.Stayed, z.Visits), z.Google)
	}
	fmt.Printf("Prüfseiten in den letzten %d Tagen (Abnahme 10.7):\n", *days)
	fmt.Printf("  %-14s %8s %10s %8s %10s %8s %7s\n", "", "Besuche", "Prüfseiten", "je 1000", "geblieben", "je 1000", "Google")
	line("du", you)
	line("sias", si)
	if testErr == nil && test.Visits > 0 {
		line("Test-Instanz", test)
	}
	fmt.Println()
	fmt.Println("Prüfseiten  Captchas und Wartesperren („Just a moment …“); Einträge desselben Hosts binnen")
	fmt.Printf("            %s zählen einmal\n", defaults.CheckGroup)
	fmt.Printf("geblieben   nicht binnen %s von selbst durchgelassen – das, was ein Mensch lösen müsste\n", defaults.CheckPass)
	fmt.Println("Google      Googles Prüfseite („ungewöhnlicher Datenverkehr“), auch vor YouTube; trifft deine IP")
	fmt.Println("sias        nur die Rausch-Profile; die Test-Instanz (frisches Profil) steht getrennt")
	fmt.Println("Dein Wert ist eher zu niedrig: Der Verlauf speichert je Adresse nur den letzten Titel.")

	if u, err := budget.Load(sd); err == nil {
		if _, caps := u.MonthRate(time.Now()); caps > 0 {
			fmt.Printf("\nZähler im Budget (dieser Monat, mit Test-Instanz und Sperrseiten): %d\n", caps)
		}
	}
	switch {
	case si.Visits < 500:
		fmt.Println("sias hat im Zeitraum erst wenige Seiten aufgerufen – der Vergleich schwankt noch stark.")
	case float64(si.Stayed)/float64(si.Visits) > 2*float64(you.Stayed+1)/float64(max(you.Visits, 1)):
		fmt.Println("Beim Rauschen bleiben deutlich mehr Prüfseiten stehen als bei dir.")
	default:
		fmt.Println("Beim Rauschen bleiben nicht deutlich mehr Prüfseiten stehen als bei dir.")
	}
	return nil
}
