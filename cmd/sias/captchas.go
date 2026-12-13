package main

import (
	"flag"
	"fmt"
	"path/filepath"
	"time"

	"sias/internal/brave"
	"sias/internal/budget"
	"sias/internal/calibrate"
	"sias/internal/daemon"
	"sias/internal/drive"
	"sias/internal/state"
)

// cmdCaptchas vergleicht die Captcha-Rate des Rauschens mit deiner (Abnahme 10.7). Dein Verlauf
// wird lokal aus einer Kopie gelesen; gezählt werden nur Zahlen, nichts wird gespeichert oder
// angezeigt außer den Summen.
func cmdCaptchas(args []string) error {
	fs := flag.NewFlagSet("captchas", flag.ContinueOnError)
	days := fs.Int("tage", 30, "so viele Tage deines Verlaufs auswerten")
	if err := fs.Parse(args); err != nil {
		return err
	}
	dd, err := brave.UserDataDir()
	if err != nil {
		return err
	}
	var visits, hits int
	err = calibrate.ScanVisits(filepath.Join(dd, daemon.EchtesProfil()), time.Now().AddDate(0, 0, -*days), func(_ time.Time, raw, title string) {
		visits++
		if drive.CaptchaKind(raw, title) != "" {
			hits++
		}
	})
	if err != nil {
		return fmt.Errorf("Verlauf: %w", err)
	}
	sd, err := state.Dir()
	if err != nil {
		return err
	}
	u, err := budget.Load(sd)
	if err != nil {
		return err
	}
	pages, caps := u.MonthRate(time.Now())

	rate := func(n, of int) string {
		if of == 0 {
			return "–"
		}
		return fmt.Sprintf("%.1f", 1000*float64(n)/float64(of))
	}
	fmt.Println("Captchas je 1000 Seitenaufrufe (Abnahme 10.7):")
	fmt.Printf("  du    (letzte %d Tage): %s  (%d von %d Aufrufen)\n", *days, rate(hits, visits), hits, visits)
	if pages == 0 {
		fmt.Printf("  sias  (dieser Monat):   –  (Seitenaufrufe werden erst seit dieser Version gezählt; %d Captchas)\n", caps)
	} else {
		fmt.Printf("  sias  (dieser Monat):   %s  (%d von %d Aufrufen)\n", rate(caps, pages), caps, pages)
	}
	fmt.Println("Hinweis: Dein Wert ist eine Untergrenze. Der Verlauf speichert je Adresse nur den letzten")
	fmt.Println("Titel, gelöste Prüfseiten („Just a moment …“) tragen danach den Titel der eigentlichen Seite.")
	if pages > 0 && pages < 500 {
		fmt.Println("sias hat in diesem Monat erst wenige Seiten aufgerufen – der Wert schwankt noch stark.")
	}
	if visits > 0 && pages >= 500 && float64(caps)/float64(pages) > 2*float64(hits+1)/float64(visits) {
		fmt.Println("Das Rauschen löst deutlich mehr Captchas aus als du.")
	}
	return nil
}
