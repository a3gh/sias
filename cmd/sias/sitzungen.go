package main

import (
	"flag"
	"fmt"
	"path/filepath"
	"sort"
	"time"

	"sias/internal/brave"
	"sias/internal/bridge"
	"sias/internal/calibrate"
	"sias/internal/persona"
	"sias/internal/state"
)

// cmdSitzungen zeigt jede Rausch-Sitzung neben deinen Werten. Beide Seiten rechnet dieselbe
// Auswertung (calibrate.Compute). Nur lesend, auf Kopien; ausgegeben werden nur Zahlen.
func cmdSitzungen(args []string) error {
	fs := flag.NewFlagSet("sitzungen", flag.ExitOnError)
	seitS := fs.String("seit", letzteAenderung, "Rausch-Sitzungen ab diesem Zeitpunkt (JJJJ-MM-TT [HH:MM])")
	tage := fs.Int("tage", 90, "Zeitraum deines Verlaufs in Tagen")
	minB := fs.Int("min", 2, "Mindestzahl Besuche je Sitzung")
	test := fs.Bool("test", false, "Sitzungen der Test-Instanz statt der echten zeigen")
	_ = fs.Parse(args)

	seit, err := parseSeit(*seitS)
	if err != nil {
		return err
	}
	dd, echtDir, noiseDirs, err := echtUndRausch()
	if err != nil {
		return err
	}
	quelle := "Rausch-Sitzungen"
	dirs := make([]string, 0, len(noiseDirs))
	for _, d := range noiseDirs {
		dirs = append(dirs, filepath.Join(dd, d))
	}
	if *test {
		sd, err := state.Dir()
		if err != nil {
			return err
		}
		quelle, dirs = "Test-Sitzungen", []string{filepath.Join(sd, "test-brave", testProfile)}
	}

	var ss [][]calibrate.Visit
	for _, d := range dirs {
		vs, err := calibrate.ReadHistory(d, seit)
		if err != nil {
			fmt.Printf("  · Profil %s nicht lesbar: %v\n", filepath.Base(d), err)
			continue
		}
		ss = append(ss, calibrate.Sitzungen(vs, *minB)...)
	}
	sort.Slice(ss, func(i, j int) bool { return ss[i][0].Time.Before(ss[j][0].Time) })
	du, err := calibrate.ReadHistory(filepath.Join(dd, echtDir), time.Now().AddDate(0, 0, -*tage))
	if err != nil {
		return fmt.Errorf("dein Profil: %w", err)
	}

	fmt.Printf("%s seit %s: %d", quelle, seit.Format("02.01.2006 15:04"), len(ss))
	fmt.Printf("\n\n%-13s%5s%7s%9s%8s%7s%13s%13s%8s%9s%6s\n", "Beginn", "Min.", "Seiten", "Abstand", "Pausen", "Lesen", "Tab gleiche", "Tab andere", "Suchen", "Treffer", "Maps")
	var alle []calibrate.Visit
	for _, s := range ss {
		st := calibrate.Compute(s)
		sitzungsZeile(s[0].Time.Format("02.01. 15:04"), st, karten(s))
		alle = append(alle, s...)
	}
	if len(ss) > 1 {
		sitzungsZeile("zusammen", calibrate.Compute(alle), karten(alle))
	}
	var deine []calibrate.Visit
	for _, s := range calibrate.Sitzungen(du, *minB) {
		deine = append(deine, s...)
	}
	sitzungsZeile("du", calibrate.Compute(deine), -1)

	fmt.Printf(`
Min., Seiten   Dauer und neue Seiten je Sitzung („zusammen“ und „du“: Median der Dauer, Mittel der Seiten)
Abstand        Median zwischen zwei neuen Seiten; Lesen: Median im Vordergrund (beides in s)
Pausen         Anteil der Abstände über %.0f min
Tab            Links in neuem Tab, auf dieselbe bzw. eine andere Website (dahinter: Zahl der Links)
Suchen         Anteil an den neuen Seiten; Treffer: Suchen mit geöffnetem Treffer
Maps           Kartenansichten; bei „du“ Anteil der Sitzungen mit Maps
`, calibrate.PauseAb.Minutes())
	if len(ss) < 5 {
		fmt.Println("\nEinzelne Sitzungen schwanken stark – ein Vergleich lohnt sich ab etwa 5.")
	}
	return nil
}

// karten zählt die Kartenansichten.
func karten(vs []calibrate.Visit) int {
	n := 0
	for _, v := range vs {
		if v.Karte {
			n++
		}
	}
	return n
}

// sitzungsZeile: maps < 0 zeigt statt der Ansichten den Anteil der Sitzungen mit Maps.
func sitzungsZeile(name string, st calibrate.Stats, maps int) {
	pct := func(x float64, n int) string {
		if n == 0 {
			return "–"
		}
		return fmt.Sprintf("%.0f %%", 100*x)
	}
	von := func(x float64, n int) string {
		if n == 0 {
			return "–"
		}
		return fmt.Sprintf("%.0f %% (%d)", 100*x, n)
	}
	sek := func(x float64) string {
		if x == 0 {
			return "–"
		}
		return fmt.Sprintf("%.1f", x)
	}
	m := fmt.Sprint(maps)
	if maps < 0 {
		m = pct(st.KartenSitzungen, st.Sitzungen)
	}
	seiten := 0.0
	if st.Sitzungen > 0 {
		seiten = float64(st.NeueSeiten) / float64(st.Sitzungen)
	}
	fmt.Printf("%-13s%5.0f%7.0f%9s%8s%7s%13s%13s%8s%9s%6s\n", name, st.SitzungsdauerMin.P50, seiten,
		sek(st.AbstandNeuSek.P50), pct(st.PausenAnteil, st.NeueSeiten-1), sek(st.LesezeitSeite.P50),
		von(st.NeuerTabGleich, st.LinksGleich), von(st.NeuerTabFremd, st.LinksFremd),
		pct(st.SuchenAnteil, st.NeueSeiten), pct(st.SucheTreffer, st.SuchenN), m)
}

// letzteAenderung: Installation der letzten Verhaltensänderung (Erweiterung Build 39: Ansichten in
// Web-Apps kurz, keine Einstiege im neuen Tab nach einer Suche, verschluckte Klicks nicht
// wiederholen). Ältere Sitzungen zeigen altes Verhalten; mit -seit trotzdem auswertbar.
const letzteAenderung = "2026-12-13 21:35"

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
	return dd, brave.UserDir(profs, last, rausch, wunschProfil()), rausch, nil
}

func parseSeit(s string) (time.Time, error) {
	for _, f := range []string{"2006-01-02 15:04", "2006-01-02"} {
		if t, err := time.ParseInLocation(f, s, time.Local); err == nil {
			return t, nil
		}
	}
	return time.Time{}, fmt.Errorf("-seit %q: Format JJJJ-MM-TT [HH:MM]", s)
}

// wunschProfil: eingestelltes echtes Profil (sias profiles echt), leer = automatisch.
func wunschProfil() string {
	st, _ := state.Load()
	return st.EchtesProfil
}
