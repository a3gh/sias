package main

import (
	"errors"
	"flag"
	"fmt"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"time"

	"sias/internal/basis"
	"sias/internal/brave"
	"sias/internal/daemon"
	"sias/internal/generator"
	"sias/internal/identity"
	"sias/internal/persona"
	"sias/internal/state"
)

// draftsDir: <data>/personas/drafts after the move, before it in the state folder.
func draftsDir() (generator.Drafts, error) {
	if d, err := state.DataDir(); err == nil {
		return generator.Drafts{Dir: filepath.Join(d, "personas", "drafts")}, nil
	}
	sd, err := state.Dir()
	if err != nil {
		return generator.Drafts{}, err
	}
	return generator.Drafts{Dir: filepath.Join(sd, "drafts")}, nil
}

// parseLanguages: "de=0.7,en=0.3" (or "de,en": equal shares).
func parseLanguages(s string) (map[string]float64, error) {
	out := map[string]float64{}
	for _, part := range strings.Split(s, ",") {
		part = strings.TrimSpace(part)
		if part == "" {
			continue
		}
		l, a, has := strings.Cut(part, "=")
		v := 1.0
		if has {
			f, err := strconv.ParseFloat(strings.TrimSpace(a), 64)
			if err != nil {
				return nil, fmt.Errorf("Sprache %q: Anteil keine Zahl", part)
			}
			v = f
		}
		out[strings.ToLower(strings.TrimSpace(l))] = v
	}
	return out, nil
}

// draftReport: a draft for programs (sias persona new/draft -json).
type draftReport struct {
	ID        string             `json:"id"`
	Profile   string             `json:"profile"`
	File      string             `json:"file,omitempty"`
	Languages map[string]float64 `json:"languages"`
	Accept    string             `json:"accept_language"`
	Areas     []draftArea        `json:"areas"`
	Matches   []generator.Match  `json:"matches,omitempty"`
	Unmatched []string           `json:"unmatched,omitempty"`
	Everyday  []string           `json:"everyday,omitempty"`
	SharesOK  *bool              `json:"from_your_shares,omitempty"` // everyday areas by your shares
	Notes     []string           `json:"notes,omitempty"`
	Problems  []string           `json:"problems"` // validation; empty = valid
}

type draftArea struct {
	Name     string              `json:"name"`
	Kind     string              `json:"kind"`
	Weight   float64             `json:"weight"`
	Pages    []string            `json:"pages"`
	Searches map[string][]string `json:"searches"`
}

func newDraftReport(p *persona.Persona, file string) draftReport {
	r := draftReport{ID: p.Persona.ID, Profile: p.Persona.Profile, File: file, Languages: p.Persona.Languages,
		Accept: p.Persona.AcceptLanguage, Areas: []draftArea{}, Problems: []string{}}
	for _, a := range p.Areas {
		r.Areas = append(r.Areas, draftArea{a.Name, a.Kind, a.Weight, a.Pages, a.Searches})
	}
	for _, e := range p.Validate() {
		r.Problems = append(r.Problems, e.Error())
	}
	return r
}

func printDraft(r draftReport) {
	fmt.Printf("Entwurf %s (Profil %q, Sprachen %s)\n", r.ID, r.Profile, r.Accept)
	for _, a := range r.Areas {
		fmt.Printf("  %-22s %-12s Gewicht %.2f  %d Seiten\n", a.Name, a.Kind, a.Weight, len(a.Pages))
		for _, pg := range a.Pages {
			fmt.Printf("      %s\n", pg)
		}
	}
	for _, m := range r.Matches {
		fmt.Printf("  · %s ← %s\n", m.Category, strings.Join(m.Keywords, ", "))
	}
	if len(r.Unmatched) > 0 {
		fmt.Printf("  · ohne passende Kategorie: %s\n", strings.Join(r.Unmatched, ", "))
	}
	for _, n := range r.Notes {
		fmt.Println("  · " + n)
	}
	if len(r.Problems) > 0 {
		for _, e := range r.Problems {
			fmt.Println("  ✗ " + e)
		}
	} else {
		fmt.Println("  ✓ gültig (sias personas check)")
	}
	if r.File != "" {
		fmt.Println("Datei:", r.File)
	}
}

// cmdPersonaNew: sias persona new – draft from keywords (F-P6, phase G1: offline catalogue).
func cmdPersonaNew(args []string, asJSON bool) error {
	fs := flag.NewFlagSet("persona new", flag.ContinueOnError)
	kws := fs.String("keywords", "", "Interessen, durch Komma getrennt (1–20)")
	langs := fs.String("languages", "de", "Sprachen mit Anteil, z. B. de=0.7,en=0.3 (de, en, ar)")
	region := fs.String("region", "DE", "Land (zweistelliger Code)")
	profile := fs.String("profile", "", "Name des Brave-Profils (daraus die ID)")
	breadth := fs.Int("breadth", 5, "Zahl der Bereiche, 3–8")
	offline := fs.Bool("offline", false, "ohne Suchernte, nur Katalog")
	alias(fs, "stichworte", "keywords", "sprachen", "languages", "profil", "profile", "umfang", "breadth")
	if err := fs.Parse(args); err != nil {
		return err
	}
	if *profile == "" || *kws == "" {
		return errors.New("Aufruf: sias persona new -keywords \"…\" -profile \"…\" [-languages de=0.7,en=0.3] [-region DE] [-breadth 5] [-offline] [-json]")
	}
	l, err := parseLanguages(*langs)
	if err != nil {
		return err
	}
	in := generator.Input{Languages: l, Region: *region, Profile: *profile, Breadth: *breadth}
	for _, k := range strings.Split(*kws, ",") {
		if k = strings.TrimSpace(k); k != "" {
			in.Keywords = append(in.Keywords, k)
		}
	}
	k, err := basis.LoadCatalog()
	if err != nil {
		return err
	}
	var notes []string
	if !*offline {
		notes = append(notes, "Suchernte noch nicht gebaut (Phase G3) – Entwurf nur aus dem Katalog")
	}
	id, _, err := identity.Load()
	if err != nil {
		return err
	}
	// Overlap with you (decision 5): only the category shares, as for the base persona.
	var shares map[string]float64
	fromShares := false
	if dd, err := brave.UserDataDir(); err == nil {
		if it, err := basis.Read(k, filepath.Join(dd, daemon.RealProfileDir()), time.Now().AddDate(0, 0, -90)); err == nil && it.Detected >= basis.MinUnits {
			shares, fromShares = it.Shares, true
		}
	}
	if !fromShares {
		notes = append(notes, "Alltag ohne deine Anteile gewählt (Verlauf nicht lesbar oder zu kurz)")
	}
	res, err := generator.Generate(k, in, generator.Seed(id.Key, in), shares)
	if err != nil {
		return err
	}
	ps, _ := persona.LoadDir(persona.DirFromEnv())
	for _, q := range ps {
		if q.Persona.ID == res.Persona.Persona.ID {
			return fmt.Errorf("Persona %q gibt es schon – anderen Profilnamen wählen", q.Persona.ID)
		}
	}
	d, err := draftsDir()
	if err != nil {
		return err
	}
	f, err := d.Save(res.Persona, "Stichworte: "+strings.Join(in.Keywords, ", "))
	if err != nil {
		return err
	}
	r := newDraftReport(res.Persona, f)
	r.Matches, r.Unmatched, r.Everyday, r.SharesOK, r.Notes = res.Matches, res.Unmatched, res.Everyday, &fromShares, notes
	if asJSON {
		return printJSON(r)
	}
	printDraft(r)
	fmt.Printf("\nWeiter: sias persona draft drop %s <seite> · accept %s · discard %s\n", r.ID, r.ID, r.ID)
	return nil
}

// cmdPersonaDraft: list, show, trim, accept or discard drafts.
func cmdPersonaDraft(args []string, asJSON bool) error {
	d, err := draftsDir()
	if err != nil {
		return err
	}
	usage := errors.New("Aufruf: sias persona draft [show <id> | drop <id> <seite> | accept <id> | discard <id>] [-json]")
	if len(args) == 0 {
		ids, err := d.List()
		if err != nil {
			return err
		}
		if asJSON {
			out := struct {
				Drafts []draftReport `json:"drafts"`
			}{[]draftReport{}}
			for _, id := range ids {
				if p, err := d.Load(id); err == nil {
					out.Drafts = append(out.Drafts, newDraftReport(p, ""))
				}
			}
			return printJSON(out)
		}
		if len(ids) == 0 {
			fmt.Println("Keine Entwürfe. Neu: sias persona new -keywords \"…\" -profile \"…\"")
			return nil
		}
		sort.Strings(ids)
		for _, id := range ids {
			fmt.Println(id)
		}
		return nil
	}
	switch {
	case args[0] == "show" && len(args) == 2:
		p, err := d.Load(args[1])
		if err != nil {
			return err
		}
		r := newDraftReport(p, "")
		if asJSON {
			return printJSON(r)
		}
		printDraft(r)
		return nil
	case args[0] == "drop" && len(args) == 3:
		p, err := d.Drop(args[1], args[2])
		if err != nil {
			return err
		}
		r := newDraftReport(p, "")
		if asJSON {
			return printJSON(r)
		}
		fmt.Printf("%s gestrichen.\n", args[2])
		printDraft(r)
		return nil
	case args[0] == "accept" && len(args) == 2:
		dst, err := d.Accept(args[1], persona.DirFromEnv())
		if err != nil {
			return err
		}
		if asJSON {
			return printJSON(struct {
				ID   string `json:"id"`
				File string `json:"file"`
			}{args[1], dst})
		}
		fmt.Printf("Übernommen: %s\nNoch nicht aktiv. Erst: sias profile create %s, Erweiterung laden, dann sias persona mix …\n", dst, args[1])
		return nil
	case args[0] == "discard" && len(args) == 2:
		if err := d.Discard(args[1]); err != nil {
			return err
		}
		if asJSON {
			return printJSON(struct {
				Discarded string `json:"discarded"`
			}{args[1]})
		}
		fmt.Println("Entwurf verworfen.")
		return nil
	}
	return usage
}
