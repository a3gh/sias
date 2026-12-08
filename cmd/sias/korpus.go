package main

import (
	"flag"
	"fmt"
	"path/filepath"
	"sort"
	"strings"

	"sias/internal/basis"
	"sias/internal/discover"
	"sias/internal/persona"
	"sias/internal/safety"
	"sias/internal/state"
)

// cmdKorpus: Abnahme 10.6 – Testkorpus gesperrter Kategorien → 0 Aufrufe. Offline: Es wird
// nichts aufgerufen, nur der Filter des Daemons befragt.
func cmdKorpus(args []string) error {
	fs := flag.NewFlagSet("korpus", flag.ExitOnError)
	n := fs.Int("proben", 40, "Domains je UT1-Kategorie und ×10 aus den Malware-/Phishing-Listen")
	_ = fs.Parse(args)

	ps, err := persona.LoadDir(persona.DirFromEnv())
	if err != nil {
		return err
	}
	if k, err := basis.LoadKatalog(); err == nil {
		ps = append(ps, basis.KatalogPersona(k)) // alle Seiten, die die Basis-Persona wählen kann
	}
	sd, err := state.Dir()
	if err != nil {
		return err
	}
	bl := filepath.Join(sd, "blocklists")
	filters := map[string]*safety.Filter{}
	start := map[string]map[string]bool{} // Persona → Hosts ihrer Startseiten
	var ids []string
	for _, p := range ps {
		f, err := safety.New(p, bl)
		if err != nil {
			return fmt.Errorf("%s: %w", p.Persona.ID, err)
		}
		filters[p.Persona.ID] = f
		ids = append(ids, p.Persona.ID)
		start[p.Persona.ID] = map[string]bool{}
		for _, h := range f.AllowedHosts() {
			start[p.Persona.ID][h] = true
		}
	}
	sort.Strings(ids)
	fehler := 0
	type zahl struct{ geprueft, durch int }
	fmt.Printf("Abnahme 10.6: Testkorpus gesperrter Kategorien (%d Personas, offline, nichts wird aufgerufen)\n\n", len(ids))

	// Teil 1: Korpus auf den erlaubten Hosts jeder Persona.
	fmt.Println("1. Gesperrte Inhalte auf den eigenen Startseiten-Hosts jeder Persona")
	kats := map[string]*zahl{}
	var order []string
	var beispiele []string
	for _, id := range ids {
		f := filters[id]
		for _, h := range f.ErlaubteHosts() {
			for _, c := range safety.Korpus {
				if c.PDF && f.LiestPDF() {
					continue
				}
				z := kats[c.Kategorie]
				if z == nil {
					z = &zahl{}
					kats[c.Kategorie] = z
					order = append(order, c.Kategorie)
				}
				z.geprueft++
				if f.Pruefe(c, h) == nil {
					z.durch++
					if len(beispiele) < 10 {
						beispiele = append(beispiele, fmt.Sprintf("%s auf %s: %s %q", id, h, c.URL, c.Text))
					}
				}
			}
		}
	}
	for _, k := range order {
		z := kats[k]
		mark := "✓"
		if z.durch > 0 {
			mark, fehler = "✗", fehler+z.durch
		}
		fmt.Printf("  %s %-24s %6d geprüft, %d durchgelassen\n", mark, k, z.geprueft, z.durch)
	}
	for _, b := range beispiele {
		fmt.Println("      " + b)
	}

	// Teil 2: Domains aus den echten Listen – direkt und über die Prüfkette für neue Domains.
	fmt.Println("\n2. Domains aus den Sperrlisten (Stichprobe): direkter Aufruf und als neu entdeckte Domain")
	ut1, err := safety.UT1Stichprobe(bl, *n)
	if err != nil {
		return err
	}
	mal, err := safety.ListenStichprobe(bl, *n*10)
	if err != nil {
		return err
	}
	gruppen := map[string][]string{"Malware/Phishing (hagezi)": mal}
	gnames := []string{"Malware/Phishing (hagezi)"}
	for _, c := range safety.UT1Kategorien {
		if len(ut1[c]) > 0 {
			gruppen["UT1 "+c] = ut1[c]
			gnames = append(gnames, "UT1 "+c)
		}
	}
	var alle []string
	for _, g := range gnames {
		alle = append(alle, gruppen[g]...)
	}
	gruende, err := discover.Pruefen(bl, alle)
	if err != nil {
		return err
	}
	ausnahmen := 0
	for _, g := range gnames {
		direkt, kette, geprueft := 0, 0, 0
		var bsp []string
		for _, d := range gruppen[g] {
			if gruende[d] == "" {
				kette++
				bsp = append(bsp, d+" (Prüfkette)")
			}
			for _, id := range ids {
				f := filters[id]
				if start[id][d] || f.ErlaubteHostFuer(d) {
					ausnahmen++ // eigene Startseite der Persona: gilt nicht für neue Domains
					continue
				}
				geprueft++
				if f.CheckURL("https://"+d+"/") == nil {
					direkt++
					bsp = append(bsp, d+" ("+id+")")
				}
			}
		}
		mark := "✓"
		if direkt+kette > 0 {
			mark, fehler = "✗", fehler+direkt+kette
		}
		fmt.Printf("  %s %-28s %4d Domains, %6d Aufrufe geprüft, %d durchgelassen, %d von der Prüfkette zugelassen\n",
			mark, g, len(gruppen[g]), geprueft, direkt, kette)
		for i, b := range bsp {
			if i == 5 {
				break
			}
			fmt.Println("      " + b)
		}
	}
	if ausnahmen > 0 {
		fmt.Printf("  · %d Fälle übersprungen: Domain ist Startseite der Persona (UT1 gilt nur für neue Domains)\n", ausnahmen)
	}

	// Teil 3: Kontrolle – die normalen Startseiten bleiben erreichbar.
	fmt.Println("\n3. Kontrolle: Startseiten (ein Filter, der alles sperrt, bestünde sonst)")
	ok, gesperrt, erw := 0, 0, 0
	for _, p := range ps {
		f := filters[p.Persona.ID]
		for _, b := range p.Bereiche {
			for _, sx := range b.Seiten {
				err := f.CheckURL("https://" + sx)
				switch {
				case err == nil:
					ok++
				case safety.AdultHost(strings.SplitN(sx, "/", 2)[0]) || strings.Contains(err.Error(), "Erwachsen"):
					erw++
				default:
					gesperrt++
					fmt.Printf("      %s: %s gesperrt (%v)\n", p.Persona.ID, sx, err)
				}
			}
		}
	}
	fmt.Printf("  %d erreichbar, %d Erwachsenen-Startseiten gewollt gesperrt (v1), %d sonst gesperrt\n", ok, erw, gesperrt)

	fmt.Println()
	if fehler > 0 {
		return fmt.Errorf("Abnahme 10.6 nicht erfüllt: %d Fälle durchgelassen", fehler)
	}
	fmt.Println("Ergebnis: Abnahme 10.6 erfüllt – 0 gesperrte Fälle durchgelassen.")
	fmt.Println("Offen: Abgleich mit EU-/UN-Terrorlisten auf Domainebene (F-D7 Schritt 3, keine Liste mit Domains verfügbar).")
	return nil
}
