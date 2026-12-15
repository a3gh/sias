package generator

import (
	"bytes"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"github.com/BurntSushi/toml"

	"sias/internal/persona"
)

// Drafts: the folder with the drafts (<data>/personas/drafts). Persona folders only read
// *.toml directly inside, so drafts there are never surfed.
type Drafts struct{ Dir string }

func (d Drafts) path(id string) string { return filepath.Join(d.Dir, id+".toml") }

// Save writes a draft (readable only by you).
func (d Drafts) Save(p *persona.Persona, note string) (string, error) {
	if err := os.MkdirAll(d.Dir, 0o700); err != nil {
		return "", err
	}
	var b bytes.Buffer
	fmt.Fprintf(&b, "# Entwurf des Persona-Generators (F-P6), %s.\n", time.Now().Format("2006-01-02"))
	for _, l := range strings.Split(strings.TrimSpace(note), "\n") {
		if l != "" {
			fmt.Fprintf(&b, "# %s\n", l)
		}
	}
	fmt.Fprintln(&b, "# Wird erst mit 'sias persona draft accept' zu einer Persona.")
	fmt.Fprintln(&b)
	if err := toml.NewEncoder(&b).Encode(p); err != nil {
		return "", err
	}
	f := d.path(p.Persona.ID)
	tmp := f + ".tmp"
	if err := os.WriteFile(tmp, b.Bytes(), 0o600); err != nil {
		return "", err
	}
	return f, os.Rename(tmp, f)
}

// Load reads a draft.
func (d Drafts) Load(id string) (*persona.Persona, error) {
	if id != ID(id) {
		return nil, fmt.Errorf("ungültige ID %q", id)
	}
	p, err := persona.Load(d.path(id))
	if errors.Is(err, os.ErrNotExist) {
		return nil, fmt.Errorf("kein Entwurf %q", id)
	}
	return p, err
}

// List returns the IDs of all drafts.
func (d Drafts) List() ([]string, error) {
	fs, err := filepath.Glob(filepath.Join(d.Dir, "*.toml"))
	if err != nil {
		return nil, err
	}
	ids := make([]string, 0, len(fs))
	for _, f := range fs {
		ids = append(ids, strings.TrimSuffix(filepath.Base(f), ".toml"))
	}
	sort.Strings(ids)
	return ids, nil
}

// RemovePages removes the pages in drop from p. An area left without pages goes too; the weights
// of the rest are scaled back to 1. Returns the number of removed pages.
func RemovePages(p *persona.Persona, drop map[string]bool) (int, error) {
	n := 0
	var keep []persona.Area
	for _, a := range p.Areas {
		var pages []string
		for _, x := range a.Pages {
			if drop[x] {
				n++
				continue
			}
			pages = append(pages, x)
		}
		a.Pages = pages
		if len(pages) > 0 {
			keep = append(keep, a)
		}
	}
	if n == 0 {
		return 0, nil
	}
	if len(keep) == 0 {
		return 0, errors.New("keine Seite bliebe übrig")
	}
	if len(keep) < len(p.Areas) {
		raw := make([]float64, len(keep))
		for i, a := range keep {
			raw[i] = a.Weight
		}
		raw = normalize(raw)
		for i := range keep {
			keep[i].Weight = raw[i]
		}
	}
	p.Areas = keep
	return n, nil
}

// Drop removes a start page from a draft (see RemovePages).
func (d Drafts) Drop(id, page string) (*persona.Persona, error) {
	p, err := d.Load(id)
	if err != nil {
		return nil, err
	}
	n, err := RemovePages(p, map[string]bool{page: true})
	if err != nil {
		return nil, fmt.Errorf("%v – Entwurf lieber verwerfen", err)
	}
	if n == 0 {
		return nil, fmt.Errorf("Seite %q steht nicht im Entwurf %s", page, id)
	}
	if errs := p.Validate(); len(errs) > 0 {
		return nil, fmt.Errorf("Entwurf danach ungültig: %v", errs[0])
	}
	_, err = d.Save(p, "Seiten von Hand gestrichen.")
	return p, err
}

// Accept moves a valid draft into the persona folder dir. An existing persona with the same ID
// is never overwritten. check (may be nil) is the safety check (block lists); an error refuses.
func (d Drafts) Accept(id, dir string, check func(*persona.Persona) error) (string, error) {
	p, err := d.Load(id)
	if err != nil {
		return "", err
	}
	if errs := p.Validate(); len(errs) > 0 {
		return "", fmt.Errorf("Entwurf ungültig: %v", errs[0])
	}
	if check != nil {
		if err := check(p); err != nil {
			return "", err
		}
	}
	if ps, err := persona.LoadDir(dir); err == nil {
		for _, q := range ps {
			if q.Persona.ID == id {
				return "", fmt.Errorf("Persona %q gibt es schon", id)
			}
			if q.Persona.Profile == p.Persona.Profile {
				return "", fmt.Errorf("Profil %q gehört schon zur Persona %s", p.Persona.Profile, q.Persona.ID)
			}
		}
	}
	dst := filepath.Join(dir, id+".toml")
	if _, err := os.Stat(dst); err == nil {
		return "", fmt.Errorf("%s gibt es schon", dst)
	}
	b, err := os.ReadFile(d.path(id))
	if err != nil {
		return "", err
	}
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return "", err
	}
	if err := os.WriteFile(dst, b, 0o600); err != nil {
		return "", err
	}
	_ = os.Remove(d.checkPath(id))
	_ = os.Remove(filepath.Join(d.Dir, id+".input.json"))
	return dst, os.Remove(d.path(id))
}

// Discard deletes a draft.
func (d Drafts) Discard(id string) error {
	if id != ID(id) {
		return fmt.Errorf("ungültige ID %q", id)
	}
	_ = os.Remove(d.checkPath(id))
	_ = os.Remove(filepath.Join(d.Dir, id+".input.json"))
	err := os.Remove(d.path(id))
	if errors.Is(err, os.ErrNotExist) {
		return fmt.Errorf("kein Entwurf %q", id)
	}
	return err
}
