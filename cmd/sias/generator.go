package main

import (
	"errors"
	"flag"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"time"

	"sias/internal/basis"
	"sias/internal/brave"
	"sias/internal/daemon"
	"sias/internal/discover"
	"sias/internal/drive"
	"sias/internal/generator"
	"sias/internal/identity"
	"sias/internal/persona"
	"sias/internal/safety"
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
	Places    []string           `json:"places"`
	Region    string             `json:"region,omitempty"` // country with own data that was used
	Areas     []draftArea        `json:"areas"`
	Matches   []generator.Match  `json:"matches,omitempty"`
	Unmatched []string           `json:"unmatched,omitempty"`
	Everyday  []string           `json:"everyday,omitempty"`
	SharesOK  *bool              `json:"from_your_shares,omitempty"` // everyday areas by your shares
	Notes     []string           `json:"notes,omitempty"`
	Problems  []string           `json:"problems"` // validation; empty = valid
	Blocked   []blockedPage      `json:"blocked"`  // pages on block lists or in blocked UT1 categories
	ListsOK   bool               `json:"lists_ok"` // block lists present (accept needs them)
	Test      draftTest          `json:"test"`     // start page test in the test instance (G2)
	// Sensitive topics of your keywords (G4): not blocked, but accept needs -confirm-sensitive.
	Sensitive []generator.SensitiveHit `json:"sensitive"`
}

// draftTest: state of the start page test.
type draftTest struct {
	Time     *time.Time             `json:"time,omitempty"` // last test; null = never tested
	Untested []string               `json:"untested"`       // pages without a result
	Hard     []generator.PageResult `json:"hard"`           // failed: unusable, accept refuses
	Soft     []generator.PageResult `json:"soft"`           // conspicuous, maybe the fresh test profile
}

// blockedPage: a start page the safety check rejects.
type blockedPage struct {
	Page   string `json:"page"`
	Reason string `json:"reason"`
}

// draftSafety checks the pages of p like 'sias blocklists check', locally: block lists (malware,
// phishing) and the blocked UT1 categories (drafts bring new domains). listsOK false: lists
// missing, nothing could be checked.
func draftSafety(p *persona.Persona) (blocked []blockedPage, listsOK bool, err error) {
	sd, err := state.Dir()
	if err != nil {
		return nil, false, err
	}
	dir := filepath.Join(sd, "blocklists")
	if _, ok := safety.Age(dir); !ok {
		return nil, false, nil
	}
	hits, _, _, err := safety.CheckPersonas([]*persona.Persona{p}, dir)
	if err != nil {
		return nil, false, err
	}
	for _, h := range hits {
		blocked = append(blocked, blockedPage{h.Page, "Sperrliste (" + h.Record + ")"})
	}
	if _, ok := safety.UT1Age(dir); !ok {
		return blocked, false, nil
	}
	pages := map[string][]string{}
	var hosts []string
	for _, a := range p.Areas {
		for _, x := range a.Pages {
			h, _, _ := strings.Cut(x, "/")
			if _, ok := pages[h]; !ok {
				hosts = append(hosts, h)
			}
			pages[h] = append(pages[h], x)
		}
	}
	cats, err := safety.CategoryHits(dir, hosts)
	if err != nil {
		return nil, false, err
	}
	sort.Strings(hosts)
	for _, h := range hosts {
		if c, ok := cats[h]; ok {
			for _, x := range pages[h] {
				blocked = append(blocked, blockedPage{x, "UT1-Kategorie " + c})
			}
		}
	}
	return blocked, true, nil
}

// checkDraft: refusal for accept – lists missing or a page blocked.
func checkDraft(p *persona.Persona) error {
	blocked, ok, err := draftSafety(p)
	if err != nil {
		return err
	}
	if !ok {
		return errors.New("Sperrlisten fehlen – erst: sias blocklists update")
	}
	if len(blocked) > 0 {
		return fmt.Errorf("%d Seite(n) gesperrt, z. B. %s (%s) – mit sias persona draft drop streichen", len(blocked), blocked[0].Page, blocked[0].Reason)
	}
	return nil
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
		Accept: p.Persona.AcceptLanguage, Places: p.Persona.Places, Areas: []draftArea{}, Problems: []string{}}
	if r.Places == nil {
		r.Places = []string{}
	}
	for _, a := range p.Areas {
		r.Areas = append(r.Areas, draftArea{a.Name, a.Kind, a.Weight, a.Pages, a.Searches})
	}
	for _, e := range p.Validate() {
		r.Problems = append(r.Problems, e.Error())
	}
	b, ok, err := draftSafety(p)
	if err != nil {
		r.Problems = append(r.Problems, "Sperrlisten-Prüfung: "+err.Error())
	}
	r.Blocked, r.ListsOK = b, ok
	if r.Blocked == nil {
		r.Blocked = []blockedPage{}
	}
	r.Test = draftTest{Untested: []string{}, Hard: []generator.PageResult{}, Soft: []generator.PageResult{}}
	r.Sensitive = []generator.SensitiveHit{}
	if d, err := draftsDir(); err == nil {
		r.Sensitive = append(r.Sensitive, draftSensitive(d, p)...)
		c, err := d.LoadCheck(p.Persona.ID)
		if err != nil {
			r.Problems = append(r.Problems, "Testergebnis: "+err.Error())
		}
		u, h := generator.TestState(p, c)
		r.Test.Untested = append(r.Test.Untested, u...)
		r.Test.Hard = append(r.Test.Hard, h...)
		if c != nil {
			t := c.Time
			r.Test.Time = &t
			pages := map[string]bool{}
			for _, a := range p.Areas {
				for _, x := range a.Pages {
					pages[x] = true
				}
			}
			for _, x := range c.Results {
				if x.Verdict == "soft" && pages[x.Page] {
					r.Test.Soft = append(r.Test.Soft, x)
				}
			}
		}
	}
	return r
}

func printDraft(r draftReport) {
	fmt.Printf("Entwurf %s (Profil %q, Sprachen %s)\n", r.ID, r.Profile, r.Accept)
	printSensitive(r.Sensitive)
	for _, a := range r.Areas {
		fmt.Printf("  %-22s %-12s Gewicht %.2f  %d Seiten\n", a.Name, a.Kind, a.Weight, len(a.Pages))
		for _, pg := range a.Pages {
			fmt.Printf("      %s\n", pg)
		}
	}
	if len(r.Places) > 0 {
		fmt.Printf("  Ortssuchen (Maps): %s\n", strings.Join(r.Places, " · "))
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
	for _, b := range r.Blocked {
		fmt.Printf("  ✗ gesperrt: %s (%s)\n", b.Page, b.Reason)
	}
	if !r.ListsOK {
		fmt.Println("  ✗ Sperrlisten fehlen – übernehmen geht erst nach: sias blocklists update")
	} else if len(r.Blocked) == 0 {
		fmt.Println("  ✓ keine Seite auf Sperrlisten oder in gesperrten UT1-Kategorien")
	}
	switch {
	case r.Test.Time == nil:
		fmt.Println("  · Startseiten noch nicht getestet – sias persona draft test " + r.ID)
	default:
		fmt.Printf("  Test in der Test-Instanz vom %s:\n", r.Test.Time.Format("02.01. 15:04"))
		for _, x := range r.Test.Hard {
			fmt.Printf("  ✗ %s: %s\n", x.Page, x.Status)
		}
		for _, x := range r.Test.Soft {
			fmt.Printf("  · %s: %s\n", x.Page, x.Status)
		}
		if len(r.Test.Untested) > 0 {
			fmt.Printf("  · %d Seite(n) ohne Ergebnis\n", len(r.Test.Untested))
		}
		if len(r.Test.Hard) == 0 && len(r.Test.Untested) == 0 {
			fmt.Println("  ✓ alle Startseiten erreichbar")
		}
	}
	if r.File != "" {
		fmt.Println("Datei:", r.File)
	}
	printSensitive(r.Sensitive)
}

// printSensitive: the warning of G4, at the top and at the end of the draft so it is not missed.
func printSensitive(hits []generator.SensitiveHit) {
	for _, h := range hits {
		var why []string
		if len(h.Keywords) > 0 {
			why = append(why, "Stichwort "+strings.Join(h.Keywords, ", "))
		}
		if len(h.Pages) > 0 {
			why = append(why, "Seite "+strings.Join(h.Pages, ", "))
		}
		fmt.Printf("  ⚠ ACHTUNG: %s (%s)\n", h.Warning, strings.Join(why, "; "))
	}
	if len(hits) > 0 {
		fmt.Println("  ⚠ Übernehmen nur mit ausdrücklicher Bestätigung: -confirm-sensitive")
	}
}

// draftSensitive: sensitive topics of a draft's keywords and start pages (G4).
func draftSensitive(d generator.Drafts, p *persona.Persona) []generator.SensitiveHit {
	var pages []string
	for _, a := range p.Areas {
		pages = append(pages, a.Pages...)
	}
	return generator.SensitiveDraft(draftKeywords(d, p), pages)
}

// draftKeywords: the keywords of a draft from <id>.input.json; for older drafts without it the area
// names, which carry the keywords of harvested areas.
func draftKeywords(d generator.Drafts, p *persona.Persona) []string {
	if in, err := d.LoadInput(p.Persona.ID); err == nil {
		return in.Keywords
	}
	var kws []string
	for _, a := range p.Areas {
		kws = append(kws, a.Name)
	}
	return kws
}

// cmdPersonaNew: sias persona new – draft from keywords (F-P6, phase G1: offline catalogue).
func cmdPersonaNew(args []string, asJSON bool) error {
	fs := flag.NewFlagSet("persona new", flag.ContinueOnError)
	kws := fs.String("keywords", "", "Interessen, durch Komma getrennt (1–20)")
	langs := fs.String("languages", "de", "Sprachen mit Anteil, z. B. de=0.7,en=0.3 (de, en, ar)")
	region := fs.String("region", "DE", "Land (zweistelliger Code; eigene Daten für "+strings.Join(generator.Regions(), ", ")+")")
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
	// Blocked pages never get into the draft.
	if blocked, ok, err := draftSafety(res.Persona); err == nil && ok && len(blocked) > 0 {
		drop := map[string]bool{}
		for _, b := range blocked {
			drop[b.Page] = true
		}
		if n, err := generator.RemovePages(res.Persona, drop); err != nil {
			return fmt.Errorf("alle Seiten des Entwurfs sind gesperrt")
		} else {
			notes = append(notes, fmt.Sprintf("%d gesperrte Seite(n) gleich entfernt", n))
		}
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
	if err := d.SaveInput(res.Persona.Persona.ID, in); err != nil {
		return err
	}
	if *offline {
		notes = append(notes, "ohne Suchernte (-offline) – nur Katalog; später: sias persona draft harvest "+res.Persona.Persona.ID)
	} else if hr, err := draftHarvest(d, res.Persona.Persona.ID, asJSON); err != nil {
		notes = append(notes, "Suchernte nicht möglich: "+err.Error()+" – Entwurf nur aus dem Katalog; später: sias persona draft harvest "+res.Persona.Persona.ID)
	} else {
		notes = append(notes, harvestNotes(hr)...)
		if res.Persona, err = d.Load(res.Persona.Persona.ID); err != nil {
			return err
		}
	}
	r := newDraftReport(res.Persona, f)
	if res.Region == "" {
		notes = append(notes, fmt.Sprintf("Region %s ohne eigene Daten (vorhanden: %s) – allgemeine Ortssuchen, keine Seiten des Landes",
			strings.ToUpper(*region), strings.Join(generator.Regions(), ", ")))
	}
	r.Matches, r.Unmatched, r.Everyday, r.SharesOK, r.Notes, r.Region = res.Matches, res.Unmatched, res.Everyday, &fromShares, notes, res.Region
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
	usage := errors.New("Aufruf: sias persona draft [show <id> | drop <id> <seite> | harvest <id> | test <id> [-drop] | accept <id> [-untested] [-confirm-sensitive] | discard <id>] [-json]")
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
	case args[0] == "harvest" && len(args) == 2:
		hr, err := draftHarvest(d, args[1], asJSON)
		if err != nil {
			return err
		}
		p, err := d.Load(args[1])
		if err != nil {
			return err
		}
		r := newDraftReport(p, "")
		r.Notes = harvestNotes(hr)
		if asJSON {
			return printJSON(struct {
				Draft   draftReport             `json:"draft"`
				Harvest generator.HarvestReport `json:"harvest"`
			}{r, hr})
		}
		fmt.Println()
		printDraft(r)
		return nil
	case args[0] == "test" && (len(args) == 2 || len(args) == 3 && args[2] == "-drop"):
		return draftTestRun(d, args[1], len(args) == 3, asJSON)
	case args[0] == "accept" && len(args) >= 2:
		var untested, confirmed bool
		for _, a := range args[2:] {
			switch a {
			case "-untested":
				untested = true
			case "-confirm-sensitive", "-sensibel-bestaetigt":
				confirmed = true
			default:
				return usage
			}
		}
		dst, err := d.Accept(args[1], persona.DirFromEnv(), func(p *persona.Persona) error {
			if err := checkDraft(p); err != nil {
				return err
			}
			if hits := draftSensitive(d, p); len(hits) > 0 && !confirmed {
				var ls []string
				for _, h := range hits {
					ls = append(ls, h.Label)
				}
				return fmt.Errorf("%s\nÜbernehmen nur mit ausdrücklicher Bestätigung: sias persona draft accept %s -confirm-sensitive",
					generator.SensitiveWarning(strings.Join(ls, ", ")), p.Persona.ID)
			}
			if untested {
				return nil
			}
			return d.RequireTested(p)
		})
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

// draftTestRun: sias persona draft test – every start page of the draft once in the test instance
// (sias drive <id> -draft -testinstance -startpages); -drop removes the pages that failed hard.
func draftTestRun(d generator.Drafts, id string, drop, asJSON bool) error {
	if _, err := d.Load(id); err != nil {
		return err
	}
	run := func() error { return cmdDrive([]string{id, "-draft", "-testinstance", "-startpages", "-fast"}) }
	if err := quietFor(asJSON, run); err != nil {
		return err
	}
	p, err := d.Load(id)
	if err != nil {
		return err
	}
	var notes []string
	if drop {
		c, err := d.LoadCheck(id)
		if err != nil {
			return err
		}
		_, hard := generator.TestState(p, c)
		if len(hard) > 0 {
			gone := map[string]bool{}
			for _, h := range hard {
				gone[h.Page] = true
			}
			n, err := generator.RemovePages(p, gone)
			if err != nil {
				return fmt.Errorf("alle Seiten durchgefallen – Entwurf verwerfen: sias persona draft discard %s", id)
			}
			if _, err := d.Save(p, fmt.Sprintf("%d im Test durchgefallene Seite(n) gestrichen.", n)); err != nil {
				return err
			}
			notes = append(notes, fmt.Sprintf("%d durchgefallene Seite(n) gestrichen", n))
		}
	}
	r := newDraftReport(p, "")
	r.Notes = notes
	if asJSON {
		return printJSON(r)
	}
	fmt.Println()
	printDraft(r)
	return nil
}

// harvestSink receives the results pages of a harvest run (set by draftHarvest around cmdDrive).
var harvestSink func(drive.HarvestResult)

// quietFor runs f with stdout on stderr when asJSON (the session log must not mix with JSON).
func quietFor(asJSON bool, f func() error) error {
	if !asJSON {
		return f()
	}
	out := os.Stdout
	os.Stdout = os.Stderr
	defer func() { os.Stdout = out }()
	return f()
}

// draftHarvest: search harvest for a draft in the test instance (G3) – each keyword searched once,
// result domains through the check chain (block lists, UT1 categories, host name words), then
// merged into the draft. The new pages are untested until 'draft test'.
func draftHarvest(d generator.Drafts, id string, asJSON bool) (generator.HarvestReport, error) {
	var rep generator.HarvestReport
	p, err := d.Load(id)
	if err != nil {
		return rep, err
	}
	in, err := d.LoadInput(id)
	if err != nil {
		return rep, err
	}
	sd, err := state.Dir()
	if err != nil {
		return rep, err
	}
	bl := filepath.Join(sd, "blocklists")
	if _, ok := safety.Age(bl); !ok {
		return rep, errors.New("Sperrlisten fehlen – erst: sias blocklists update")
	}
	var got []drive.HarvestResult
	harvestSink = func(r drive.HarvestResult) { got = append(got, r) }
	defer func() { harvestSink = nil }()
	if err := quietFor(asJSON, func() error {
		return cmdDrive([]string{id, "-draft", "-testinstance", "-harvest", "-fast"})
	}); err != nil {
		return rep, err
	}
	ok := 0
	var hosts []string
	seen := map[string]bool{}
	var res []generator.Harvested
	for _, r := range got {
		if r.Status == "ok" {
			ok++
		}
		for _, h := range r.Hosts {
			if !seen[h] {
				seen[h] = true
				hosts = append(hosts, h)
			}
		}
		res = append(res, generator.Harvested{Keyword: r.Keyword, Hosts: r.Hosts, Texts: r.Texts, Related: r.Related})
	}
	if ok == 0 {
		return rep, fmt.Errorf("keine Suche lieferte Treffer (%d versucht)", len(got))
	}
	blocked, err := discover.CheckChain(bl, hosts)
	if err != nil {
		return rep, err
	}
	k, err := basis.LoadCatalog()
	if err != nil {
		return rep, err
	}
	if rep, err = generator.Merge(p, in.Keywords, res, blocked, k.Neutral); err != nil {
		return rep, err
	}
	n := 0
	for _, x := range rep.Added {
		n += len(x)
	}
	_, err = d.Save(p, fmt.Sprintf("Stichworte: %s\nSuchernte: %d Suche(n), %d neue Seite(n).", strings.Join(in.Keywords, ", "), len(got), n))
	return rep, err
}

func harvestNotes(r generator.HarvestReport) []string {
	n := 0
	for _, x := range r.Added {
		n += len(x)
	}
	out := []string{fmt.Sprintf("Suchernte: %d neue Seite(n), %d Treffer-Domain(s) von der Prüfkette abgewiesen – neue Seiten noch ungetestet (draft test)", n, r.Blocked)}
	if len(r.NewAreas) > 0 {
		out = append(out, "neue Bereiche aus der Suche: "+strings.Join(r.NewAreas, ", "))
	}
	if len(r.Skipped) > 0 {
		out = append(out, "zu wenig brauchbare Treffer für: "+strings.Join(r.Skipped, ", "))
	}
	return out
}
