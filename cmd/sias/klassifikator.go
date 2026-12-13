package main

import (
	"flag"
	"fmt"
	"math"
	"path/filepath"
	"sort"
	"time"

	"sias/internal/brave"
	"sias/internal/bridge"
	"sias/internal/klassif"
	"sias/internal/persona"
	"sias/internal/state"
)

// fixFromAPI: Commit 09701c7 (Navigation ohne Kennung „von einer Erweiterung“, Park-Seiten
// gelöscht). Rausch-Sitzungen davor tragen ein längst behobenes Merkmal und würden die AUC
// verfälschen; sie erscheinen nur getrennt zum Vergleich.
// Neu gesetzt auf Commit 5a4c7d0 (neue Tabs per Strg+Klick mit Opener, installiert am
// 11.12.2026 um 19:02: davor fehlte der Opener fast immer) und Commit 5ac99a6 (Anteile neuer
// Tabs nach Herkunft, Einstiege 25 % statt 95 %), installiert am 11.12.2026 um 20:09, und
// Commit 0cad5ba (Maps-Ausflüge), installiert am 11.12.2026 um 21:34. Beides wirkte erst mit
// Erweiterung Build 36 samt neuem Zeitverhalten (Lesezeit, Pausen), installiert am 12.12.2026 14:08.
// Build 37 (kürzere Abstände, Suchverhalten, Linkauswahl), installiert am 12.12.2026 15:04.
// Build 38 (Einstiege ohne vorige Seite als Herkunft, ein Spiel je Website), installiert am 12.12.2026 23:41.
// Build 39 (Ansichten in Web-Apps kurz, keine Einstiege im neuen Tab nach einer Suche, verschluckte
// Klicks nicht wiederholen), installiert am 13.12.2026 19:47.
const fixFromAPI = "2026-12-13 19:47"

// Unter so vielen Rausch-Sitzungen ist die AUC kein Abnahmeergebnis.
const minRauschSitzungen = 30

// echtUndRausch: Brave-Ordner, dein Profil und die Rausch-Profile darin.
func echtUndRausch() (dd, echt string, rausch []string, err error) {
	if dd, err = brave.UserDataDir(); err != nil {
		return
	}
	ps, err := persona.LoadDir(persona.DirFromEnv())
	if err != nil {
		return
	}
	profs, last, err := brave.Profiles(dd)
	if err != nil {
		return
	}
	names := map[string]bool{}
	for _, p := range ps {
		names[p.Persona.Profil] = true
	}
	rausch = brave.NoiseDirs(dd, profs, names, bridge.ExtensionID)
	return dd, brave.UserDir(profs, last, rausch), rausch, nil
}

// cmdKlassifikator: Abnahme 10.3 – lassen sich Rausch-Sitzungen an der History unterscheiden?
// Nur lesend, auf Kopien; ausgegeben werden nur Zahlen.
func cmdKlassifikator(args []string) error {
	fs := flag.NewFlagSet("klassifikator", flag.ExitOnError)
	seitS := fs.String("seit", fixFromAPI, "Rausch-Sitzungen erst ab diesem Zeitpunkt (JJJJ-MM-TT [HH:MM])")
	tage := fs.Int("tage", 90, "Zeitraum deiner echten Sitzungen in Tagen")
	minB := fs.Int("min", 2, "Mindestzahl Besuche je Sitzung")
	test := fs.Bool("test", false, "auch Sitzungen der Test-Instanz als Rauschen (Timing dort nicht repräsentativ)")
	wdh := fs.Int("wdh", 20, "Wiederholungen der Kreuzvalidierung")
	alle := fs.Bool("alle", false, "alle Merkmale einzeln zeigen (sonst die auffälligsten)")
	_ = fs.Parse(args)

	seit, err := parseSeit(*seitS)
	if err != nil {
		return err
	}
	dd, echtDir, noiseDirs, err := echtUndRausch()
	if err != nil {
		return err
	}

	var echt, rausch, vorher []klassif.Sitzung
	ss, fremd, err := klassif.ProfilSitzungen(filepath.Join(dd, echtDir), time.Now().AddDate(0, 0, -*tage), *minB)
	if err != nil {
		return fmt.Errorf("dein Profil: %w", err)
	}
	echt = ss
	for _, d := range noiseDirs {
		ss, _, err := klassif.ProfilSitzungen(filepath.Join(dd, d), time.Now().AddDate(0, 0, -*tage), *minB)
		if err != nil {
			fmt.Printf("  · Profil %s nicht lesbar: %v\n", d, err)
			continue
		}
		for _, s := range ss {
			if s.Start.Before(seit) {
				vorher = append(vorher, s)
			} else {
				rausch = append(rausch, s)
			}
		}
	}
	if *test {
		if sd, err := state.Dir(); err == nil {
			ss, _, err := klassif.ProfilSitzungen(filepath.Join(sd, "test-brave", testProfile), seit, *minB)
			if err == nil {
				rausch = append(rausch, ss...)
				fmt.Printf("Test-Instanz: %d Sitzungen mitgezählt\n", len(ss))
			}
		}
	}

	fmt.Println("Geräte-Klassifikator (Abnahme 10.3): Rauschen gegen dein Surfen, nur aus der History")
	fmt.Printf("  dein Profil (%s): %d Sitzungen der letzten %d Tage", echtDir, len(echt), *tage)
	if fremd > 0 {
		fmt.Printf(" (%d per Sync von anderen Geräten ausgelassen)", fremd)
	}
	fmt.Printf("\n  Rausch-Profile (%d): %d Sitzungen seit %s", len(noiseDirs), len(rausch), seit.Format("02.01.2006 15:04"))
	if len(vorher) > 0 {
		fmt.Printf(", %d davor (nur zum Vergleich)", len(vorher))
	}
	fmt.Printf("\n  Sitzung = Besuche mit Lücken ≤ %s, mindestens %d Besuche\n\n", klassif.SessionGap, *minB)

	X := func(ss []klassif.Sitzung) [][]float64 {
		out := make([][]float64, len(ss))
		for i, s := range ss {
			out[i] = s.X
		}
		return out
	}
	xe, xr := X(echt), X(rausch)
	var all, ohne []int
	for i, m := range klassif.Merkmale {
		all = append(all, i)
		if !m.Grenze {
			ohne = append(ohne, i)
		}
	}
	zeig := func(label string, r klassif.Ergebnis) {
		if math.IsNaN(r.AUC) {
			fmt.Printf("  %-40s zu wenige Sitzungen\n", label)
			return
		}
		fmt.Printf("  %-40s AUC %.2f  (95 %%: %.2f–%.2f, %d-fach, %d×)\n", label, r.AUC, r.KIu, r.KIo, r.Folds, r.Wiederholt)
	}
	fmt.Println("Logistische Regression, Kreuzvalidierung (0,5 = Raten, 1 = sicher erkennbar, Ziel ≤ 0,6):")
	rAll := klassif.Kreuzvalidiert(xr, xe, all, *wdh, 1)
	zeig("alle Merkmale", rAll)
	zeig("ohne Grenze (getippt/Lesezeichen/Leiste)", klassif.Kreuzvalidiert(xr, xe, ohne, *wdh, 1))
	if len(vorher) >= 2 {
		zeig("vorher, alle Merkmale (nur Vergleich)", klassif.Kreuzvalidiert(X(vorher), xe, all, *wdh, 1))
	}
	fmt.Println()
	switch {
	case len(rausch) < minRauschSitzungen:
		fmt.Printf("Ergebnis: nicht aussagekräftig – %d Rausch-Sitzungen, für eine Abnahme mindestens %d.\n", len(rausch), minRauschSitzungen)
	case rAll.AUC <= 0.6:
		fmt.Println("Ergebnis: Abnahme 10.3 (History) erfüllt.")
	default:
		fmt.Println("Ergebnis: Abnahme 10.3 (History) nicht erfüllt.")
	}

	basis := "Rausch-Sitzungen seit " + seit.Format("02.01.")
	if len(xr) < 5 && len(vorher) > 0 {
		// Zu wenige neue Sitzungen: Einzelmerkmale über alle, als Hinweis (enthält Behobenes).
		xr = append(X(vorher), xr...)
		basis = "alle Rausch-Sitzungen, auch vor dem Fix – nur Hinweise"
	}
	type zeile struct {
		i   int
		auc float64
	}
	if len(xr) == 0 || len(xe) == 0 {
		return nil
	}
	var zs []zeile
	for i := range klassif.Merkmale {
		zs = append(zs, zeile{i, klassif.Einzeln(xr, xe, i)})
	}
	sort.SliceStable(zs, func(a, b int) bool { return math.Abs(zs[a].auc-0.5) > math.Abs(zs[b].auc-0.5) })
	fmt.Printf("\nEinzelne Merkmale, %s (%d Sitzungen)\n(AUC über 0,5: beim Rauschen höher; Mediane Rauschen | du):\n", basis, len(xr))
	for n, z := range zs {
		if !*alle && (n >= 12 || math.Abs(z.auc-0.5) < 0.1) {
			break
		}
		m := klassif.Merkmale[z.i]
		g := ""
		if m.Grenze {
			g = "  (Grenze)"
		}
		fmt.Printf("  %-30s %.2f   %8.2f | %-8.2f%s\n", m.Name, z.auc, klassif.Median(xr, z.i), klassif.Median(xe, z.i), g)
	}
	fmt.Println("\nProzesse, Dateien und Sockets (übriger Teil von 10.3): sias spuren")
	return nil
}

func parseSeit(s string) (time.Time, error) {
	for _, f := range []string{"2006-01-02 15:04", "2006-01-02"} {
		if t, err := time.ParseInLocation(f, s, time.Local); err == nil {
			return t, nil
		}
	}
	return time.Time{}, fmt.Errorf("-seit %q: Format JJJJ-MM-TT [HH:MM]", s)
}
