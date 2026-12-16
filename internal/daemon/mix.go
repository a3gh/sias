package daemon

import (
	"errors"
	"fmt"
	"math/rand/v2"
	"sias/internal/config"
	"sort"
	"time"

	"sias/internal/brave"
	"sias/internal/bridge"
	"sias/internal/budget"
	"sias/internal/defaults"
	"sias/internal/persona"
	"sias/internal/state"
)

// Several personas (F-P2): weights in state.json, switch per session, each in its own profile.

// AdultMax: personas with a higher adult share stay out of the mix as long as safety filter v1
// blocks adult content for everyone (allow list F-X1a missing) – otherwise only a small,
// untypical remainder of them would be left.
const AdultMax = defaults.AdultMax

// NoExtensionError: the extension is not registered (or disabled) in the persona's profile.
// Dir is the profile folder, so callers (self test) can explain why.
type NoExtensionError struct{ Profile, Dir string }

func (e *NoExtensionError) Error() string {
	return fmt.Sprintf("Erweiterung fehlt im Profil %q (README: Erweiterung)", e.Profile)
}

// Eligible checks whether p can browse in the daemon and returns the profile folder.
func Eligible(p *persona.Persona) (string, error) {
	if errs := p.Validate(); len(errs) > 0 {
		return "", fmt.Errorf("ungültig: %v", errs[0])
	}
	if p.Persona.Adult > AdultMax {
		return "", fmt.Errorf("Erwachsenen-Anteil %.0f %% – erst mit der Positivliste (F-X1a)", p.Persona.Adult*100)
	}
	dir, err := profileDir(p)
	if err != nil {
		return "", err
	}
	dd, err := brave.UserDataDir()
	if err != nil {
		return "", err
	}
	if !brave.HasExtension(dd, dir, bridge.ExtensionID()) {
		return "", &NoExtensionError{Profile: p.Persona.Profile, Dir: dir}
	}
	return dir, nil
}

// PickPersona draws a suitable persona from personaDir according to weights. skip reports each
// unsuitable one (e.g. once to the journal).
func PickPersona(rng *rand.Rand, personaDir string, weights map[string]float64, skip func(id string, err error)) (*persona.Persona, string, error) {
	ps, err := persona.LoadDir(personaDir)
	if err != nil {
		return nil, "", err
	}
	byID := map[string]*persona.Persona{}
	for _, p := range ps {
		byID[p.Persona.ID] = p
	}
	ids := make([]string, 0, len(weights))
	for id := range weights {
		ids = append(ids, id)
	}
	sort.Strings(ids)
	type cand struct {
		p   *persona.Persona
		dir string
		w   float64
	}
	var cs []cand
	var total float64
	for _, id := range ids {
		w := weights[id]
		if w <= 0 {
			continue
		}
		p := byID[id]
		if p == nil {
			skip(id, errors.New("nicht gefunden"))
			continue
		}
		dir, err := Eligible(p)
		if err != nil {
			skip(id, err)
			continue
		}
		cs = append(cs, cand{p, dir, w})
		total += w
	}
	if len(cs) == 0 {
		return nil, "", errors.New("keine geeignete Persona in der Mischung")
	}
	x := rng.Float64() * total
	for _, c := range cs {
		x -= c.w
		if x <= 0 {
			return c.p, c.dir, nil
		}
	}
	c := cs[len(cs)-1]
	return c.p, c.dir, nil
}

// lowVideo: videos in 360p once half of the daily budget is used (7.1).
func lowVideo(sd string, st state.State) bool {
	u, err := budget.Load(sd)
	if err != nil {
		return true
	}
	day := int64(budget.DefaultDayMB)
	if cfg, err := config.Load(); err == nil {
		day = cfg.Budget.DayMB
	}
	used, _ := u.Today(time.Now())
	return used*2 >= day
}
