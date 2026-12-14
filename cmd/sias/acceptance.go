package main

import (
	"errors"
	"flag"
	"fmt"
	"time"

	"sias/internal/metrics"
	"sias/internal/state"
)

// ---------- Acceptance 10.5: bandwidth and memory ----------

func cmdMetrics(args []string) error {
	fs := flag.NewFlagSet("messung", flag.ExitOnError)
	days := fs.Int("days", 30, "Zeitraum der Stichproben in Tagen")
	alias(fs, "tage", "days")
	_ = fs.Parse(args)
	sd, err := state.Dir()
	if err != nil {
		return err
	}
	ps, err := metrics.Read(sd, time.Now().AddDate(0, 0, -*days))
	if err != nil {
		return err
	}
	r := metrics.Evaluate(ps)
	gb := func(b int64) string { return fmt.Sprintf("%.2f GB", float64(b)/(1<<30)) }
	gbk := func(kb int64) string { return fmt.Sprintf("%.2f GB", float64(kb)/(1<<20)) }
	fmt.Println("Abnahme 10.5: Bandbreite und Arbeitsspeicher über", metrics.OperatingDays, "Betriebstage (Pflichtenheft 7.1/7.2)")
	if r.Samples == 0 {
		fmt.Println("  Noch keine Stichproben – der Dienst sammelt sie jede Minute, solange sias an ist.")
		return nil
	}
	fmt.Printf("  %d Stichproben, %s bis %s, %d Betriebstage (Tage mit Sitzung)\n\n",
		r.Samples, r.From.Format("02.01. 15:04"), r.Until.Format("02.01. 15:04"), r.OperatingDays)

	fmt.Println("Datenvolumen (geschätzt: Seiten × 3 MB plus Videorate, kein Mitschnitt) – Grenze 10 GB/Tag, 200 GB/Monat:")
	for _, t := range r.Days {
		m := "✓"
		if t.Bytes > metrics.DayLimit {
			m = "✗"
		}
		s := ""
		if !t.Sessions {
			s = "  (keine Sitzung)"
		}
		fmt.Printf("  %s %s  %s%s\n", m, t.Date, gb(t.Bytes), s)
	}
	fmt.Printf("  höchster Monatsstand %s → %s\n\n", gb(r.MonthMax), r.Bandwidth())

	fmt.Println("Arbeitsspeicher – Ziel ≤ 1,5 GB zusätzlich, harte Grenze 2,5 GB:")
	fmt.Printf("  Daemon höchstens %s\n", gbk(r.DaemonMaxKB))
	if len(r.Sessions) > 0 {
		fmt.Printf("  Brave je Sitzung (Spitze minus Wert davor, %d Sitzungen): Median %s, höchstens %s\n",
			len(r.Sessions), gbk(r.RAMMedianKB), gbk(r.RAMMaxKB))
	}
	if r.NoBase > 0 {
		fmt.Printf("  · %d Sitzung(en) ohne Wert davor (Start des Dienstes) nicht gewertet\n", r.NoBase)
	}
	fmt.Println("  Obergrenze: Im Parallelmodus steckt auch dein eigenes Surfen während der Sitzung darin.")
	fmt.Printf("  → %s\n\n", r.RAM())
	fmt.Println("Ladezeiten deiner Seiten (≤ +20 %): nicht gemessen – das ginge nur mit zusätzlicher Netzmessung.")

	switch {
	case r.Bandwidth() == "überschritten":
		return errors.New("Abnahme 10.5 nicht erfüllt: Datenvolumen über der Grenze")
	case r.Bandwidth() == "läuft" || r.RAM() == "läuft":
		fmt.Printf("\nErgebnis: läuft noch – %d von %d Betriebstagen, %d von mindestens %d Sitzungen mit Ausgangswert.\n",
			r.OperatingDays, metrics.OperatingDays, len(r.Sessions), metrics.MinSessions)
	case r.RAM() == "erfüllt":
		fmt.Println("\nErgebnis: Abnahme 10.5 (Datenvolumen, Arbeitsspeicher) erfüllt.")
	default:
		fmt.Println("\nErgebnis: Datenvolumen erfüllt; Arbeitsspeicher nicht entscheidbar (Obergrenze über dem Ziel).")
	}
	return nil
}
