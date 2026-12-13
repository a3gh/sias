package main

import (
	"errors"
	"flag"
	"fmt"
	"time"

	"sias/internal/messung"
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
