package generator

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"time"

	"sias/internal/persona"
)

// PageResult: what the start page test in the test instance (phase G2) found for one page.
type PageResult struct {
	Page    string `json:"page"`
	Status  string `json:"status"`  // as in the log of 'sias drive -startpages'
	Verdict string `json:"verdict"` // ok | hard | soft (drive.SeedVerdict)
}

// Check: the last start page test of a draft (<id>.check.json next to the draft).
type Check struct {
	Time    time.Time    `json:"time"`
	Results []PageResult `json:"results"`
}

func (d Drafts) checkPath(id string) string { return filepath.Join(d.Dir, id+".check.json") }

// SaveCheck stores the result of a start page test.
func (d Drafts) SaveCheck(id string, c Check) error {
	if id != ID(id) {
		return fmt.Errorf("ungültige ID %q", id)
	}
	b, err := json.MarshalIndent(c, "", "  ")
	if err != nil {
		return err
	}
	return os.WriteFile(d.checkPath(id), b, 0o600)
}

// LoadCheck reads the last start page test; nil without a test.
func (d Drafts) LoadCheck(id string) (*Check, error) {
	b, err := os.ReadFile(d.checkPath(id))
	if errors.Is(err, os.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	var c Check
	if err := json.Unmarshal(b, &c); err != nil {
		return nil, fmt.Errorf("%s: %w", d.checkPath(id), err)
	}
	return &c, nil
}

// TestState compares the pages of p with the last test: pages never tested (or not since the
// last test) and pages that failed hard.
func TestState(p *persona.Persona, c *Check) (untested []string, hard []PageResult) {
	res := map[string]PageResult{}
	if c != nil {
		for _, r := range c.Results {
			res[r.Page] = r
		}
	}
	seen := map[string]bool{}
	for _, a := range p.Areas {
		for _, x := range a.Pages {
			if seen[x] {
				continue
			}
			seen[x] = true
			r, ok := res[x]
			switch {
			case !ok:
				untested = append(untested, x)
			case r.Verdict == "hard":
				hard = append(hard, r)
			}
		}
	}
	return untested, hard
}

// RequireTested: refusal for accept – pages untested or failed hard in the test instance.
func (d Drafts) RequireTested(p *persona.Persona) error {
	c, err := d.LoadCheck(p.Persona.ID)
	if err != nil {
		return err
	}
	untested, hard := TestState(p, c)
	if len(hard) > 0 {
		return fmt.Errorf("%d Seite(n) im Test durchgefallen, z. B. %s (%s) – streichen: sias persona draft drop %s <seite> oder draft test %s -drop",
			len(hard), hard[0].Page, hard[0].Status, p.Persona.ID, p.Persona.ID)
	}
	if len(untested) > 0 {
		return fmt.Errorf("%d Seite(n) noch nicht in der Test-Instanz aufgerufen – erst: sias persona draft test %s (oder accept -untested)",
			len(untested), p.Persona.ID)
	}
	return nil
}
