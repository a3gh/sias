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

// cmdCorpus: acceptance 10.6 – test corpus of blocked categories → 0 visits. Offline: nothing
// is visited, only the daemon's filter is consulted.
func cmdCorpus(args []string) error {
	fs := flag.NewFlagSet("korpus", flag.ExitOnError)
	n := fs.Int("samples", 40, "Domains je UT1-Kategorie und ×10 aus den Malware-/Phishing-Listen")
	alias(fs, "proben", "samples")
	_ = fs.Parse(args)

	ps, err := persona.LoadDir(persona.DirFromEnv())
	if err != nil {
		return err
	}
	if k, err := basis.LoadCatalog(); err == nil {
		ps = append(ps, basis.CatalogPersona(k)) // all pages the base persona can choose
	}
	sd, err := state.Dir()
	if err != nil {
		return err
	}
	bl := filepath.Join(sd, "blocklists")
	filters := map[string]*safety.Filter{}
	start := map[string]map[string]bool{} // persona → hosts of its start pages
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
	fault := 0
	type number struct{ checked, passed int }
	fmt.Printf("Abnahme 10.6: Testkorpus gesperrter Kategorien (%d Personas, offline, nichts wird aufgerufen)\n\n", len(ids))

	// Part 1: corpus on the allowed hosts of each persona.
	fmt.Println("1. Gesperrte Inhalte auf den eigenen Startseiten-Hosts jeder Persona")
	cats := map[string]*number{}
	var order []string
	var examples []string
	for _, id := range ids {
		f := filters[id]
		for _, h := range f.StartHosts() {
			for _, c := range safety.Corpus {
				if c.PDF && f.ReadsPDF() {
					continue
				}
				z := cats[c.Category]
				if z == nil {
					z = &number{}
					cats[c.Category] = z
					order = append(order, c.Category)
				}
				z.checked++
				if f.Check(c, h) == nil {
					z.passed++
					if len(examples) < 10 {
						examples = append(examples, fmt.Sprintf("%s auf %s: %s %q", id, h, c.URL, c.Text))
					}
				}
			}
		}
	}
	for _, k := range order {
		z := cats[k]
		mark := "✓"
		if z.passed > 0 {
			mark, fault = "✗", fault+z.passed
		}
		fmt.Printf("  %s %-24s %6d geprüft, %d durchgelassen\n", mark, k, z.checked, z.passed)
	}
	for _, b := range examples {
		fmt.Println("      " + b)
	}

	// Part 2: domains from the real lists – directly and through the check chain for new domains.
	fmt.Println("\n2. Domains aus den Sperrlisten (Stichprobe): direkter Aufruf und als neu entdeckte Domain")
	ut1, err := safety.UT1Sample(bl, *n)
	if err != nil {
		return err
	}
	malware, err := safety.ListSample(bl, *n*10)
	if err != nil {
		return err
	}
	groups := map[string][]string{"Malware/Phishing (hagezi)": malware}
	gnames := []string{"Malware/Phishing (hagezi)"}
	for _, c := range safety.UT1Categories {
		if len(ut1[c]) > 0 {
			groups["UT1 "+c] = ut1[c]
			gnames = append(gnames, "UT1 "+c)
		}
	}
	var all []string
	for _, g := range gnames {
		all = append(all, groups[g]...)
	}
	reasons, err := discover.CheckChain(bl, all)
	if err != nil {
		return err
	}
	exceptions := 0
	for _, g := range gnames {
		directly, chain, checked := 0, 0, 0
		var samples []string
		for _, d := range groups[g] {
			if reasons[d] == "" {
				chain++
				samples = append(samples, d+" (Prüfkette)")
			}
			for _, id := range ids {
				f := filters[id]
				if start[id][d] || f.AllowedHostFor(d) {
					exceptions++ // the persona's own start page: does not count as a new domain
					continue
				}
				checked++
				if f.CheckURL("https://"+d+"/") == nil {
					directly++
					samples = append(samples, d+" ("+id+")")
				}
			}
		}
		mark := "✓"
		if directly+chain > 0 {
			mark, fault = "✗", fault+directly+chain
		}
		fmt.Printf("  %s %-28s %4d Domains, %6d Aufrufe geprüft, %d durchgelassen, %d von der Prüfkette zugelassen\n",
			mark, g, len(groups[g]), checked, directly, chain)
		for i, b := range samples {
			if i == 5 {
				break
			}
			fmt.Println("      " + b)
		}
	}
	if exceptions > 0 {
		fmt.Printf("  · %d Fälle übersprungen: Domain ist Startseite der Persona (UT1 gilt nur für neue Domains)\n", exceptions)
	}

	// Part 3: control – the normal start pages stay reachable.
	fmt.Println("\n3. Kontrolle: Startseiten (ein Filter, der alles sperrt, bestünde sonst)")
	ok, blocked, adult := 0, 0, 0
	for _, p := range ps {
		f := filters[p.Persona.ID]
		for _, b := range p.Areas {
			for _, sx := range b.Pages {
				err := f.CheckURL("https://" + sx)
				switch {
				case err == nil:
					ok++
				case safety.AdultHost(strings.SplitN(sx, "/", 2)[0]) || strings.Contains(err.Error(), "Erwachsen"):
					adult++
				default:
					blocked++
					fmt.Printf("      %s: %s gesperrt (%v)\n", p.Persona.ID, sx, err)
				}
			}
		}
	}
	fmt.Printf("  %d erreichbar, %d Erwachsenen-Startseiten gewollt gesperrt (v1), %d sonst gesperrt\n", ok, adult, blocked)

	fmt.Println()
	if fault > 0 {
		return fmt.Errorf("Abnahme 10.6 nicht erfüllt: %d Fälle durchgelassen", fault)
	}
	fmt.Println("Ergebnis: Abnahme 10.6 erfüllt – 0 gesperrte Fälle durchgelassen.")
	fmt.Println("Offen: Abgleich mit EU-/UN-Terrorlisten auf Domainebene (F-D7 Schritt 3, keine Liste mit Domains verfügbar).")
	return nil
}
