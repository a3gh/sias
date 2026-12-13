package daemon

import (
	"errors"
	"fmt"
	"math/rand/v2"
	"sort"
	"time"

	"sias/internal/brave"
	"sias/internal/bridge"
	"sias/internal/budget"
	"sias/internal/persona"
	"sias/internal/state"
	"sias/internal/vorgaben"
)

// Mehrere Personas (F-P2): Gewichte in state.json, Wechsel pro Sitzung, jede im eigenen Profil.

// AdultMax: Personas mit höherem Erwachsenen-Anteil bleiben aus der Mischung, solange der
// Safety-Filter v1 Erwachseneninhalte für alle sperrt (Positivliste F-X1a fehlt) – sonst bliebe
// von ihnen nur ein kleiner, untypischer Rest.
const AdultMax = vorgaben.AdultMax

// Eligible prüft, ob p im Daemon surfen kann, und liefert den Profilordner.
func Eligible(p *persona.Persona) (string, error) {
	if errs := p.Validate(); len(errs) > 0 {
		return "", fmt.Errorf("ungültig: %v", errs[0])
	}
	if p.Persona.Erwachsen > AdultMax {
		return "", fmt.Errorf("Erwachsenen-Anteil %.0f %% – erst mit der Positivliste (F-X1a)", p.Persona.Erwachsen*100)
	}
	dir, err := profileDir(p)
	if err != nil {
		return "", err
	}
	dd, err := brave.UserDataDir()
	if err != nil {
		return "", err
	}
	if !brave.HasExtension(dd, dir, bridge.ExtensionID) {
		return "", fmt.Errorf("Erweiterung fehlt im Profil %q (README: Erweiterung)", p.Persona.Profil)
	}
	return dir, nil
}

// PickPersona zieht nach weights eine geeignete Persona aus personaDir. skip meldet jede
// ungeeignete (z. B. einmalig ins Journal).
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

// lowVideo: Videos in 360p, sobald die Hälfte des Tagesbudgets verbraucht ist (7.1).
func lowVideo(sd string, st state.State) bool {
	u, err := budget.Load(sd)
	if err != nil {
		return true
	}
	day := st.BudgetDayMB
	if day <= 0 {
		day = budget.DefaultDayMB
	}
	used, _ := u.Today(time.Now())
	return used*2 >= day
}
