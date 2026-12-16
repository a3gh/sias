// Package behavior draws the behaviour parameters of an installation (OPEN-SOURCE.md 1.2, step 5
// of the roadmap): values like the chance to open a background tab, to page on or to watch a
// video differ between installations, so that the program is harder to recognise by its
// behaviour. They stay stable for one installation.
//
// Each value is derived from the installation key (identity.json) and its own name, not from one
// shared random stream: adding a parameter later leaves the others as they are. Nothing has to be
// stored or moved – the key is the stored part. Without an own identity (identity.Default: older
// installations and tests) every value is exactly the default from package defaults.
//
// Only values that shape visible behaviour are drawn. Limits for safety and the computer (adult
// share, budgets, guard, RAM tabs), plausible ranges of the calibration, values the calibration
// replaces anyway, and waits for programs stay fixed in package defaults.
package behavior

import (
	"crypto/sha256"
	"encoding/binary"
	"math"
	"sync"
	"sync/atomic"

	"sias/internal/defaults"
	"sias/internal/identity"
)

// Params: the drawn values. Field names follow the constants in package defaults.
type Params struct {
	// Tabs
	BgOpenRate, BgSwitch, BgKeepOld, ReloadRate float64
	// Link choice
	LinkNav, LinkHome, LinkParent, LinkVideo, LinkTitle float64
	// Topics and searches
	TopicStay, TopicSwitch, CrossLang, LearnedQueryShare float64
	VaryLearned, VaryFixed, VaryExtra, VaryYear          float64
	SiteSearchRate, SiteSearchType, SiteSearchStart      float64
	// Paging
	PageStart, PageStartSearch, PageMean float64
	// Videos, Maps, games
	VideoWatch, VideoBounce, VideoWhole float64
	MapsZoom, MapsClose, GameScroll     float64
	// Scrolling and reaction (ms)
	ScrollMinDelayMs, ScrollMaxDelayMs, ScrollGameMinDelayMs int
	ReactionMs, ReactionSpanMs                               int
	// Typing
	TypeMedianMs, TypeSigma, TypeError, TypeThinkPause float64
}

// Value: one parameter for display (sias behavior).
type Value struct {
	Name    string  `json:"name"`
	Default float64 `json:"default"`
	Value   float64 `json:"value"`
	Spread  float64 `json:"spread"` // ± relative range of the draw
}

// param: one row of the table. lo/hi: absolute limits after the draw.
type param struct {
	name         string
	base, spread float64
	lo, hi       float64
	f            *float64
	i            *int
}

// table lists every drawn parameter with its spread. Probabilities stay in (lo, hi).
func table(p *Params) []param {
	pr := func(name string, base, spread float64, f *float64) param {
		return param{name: name, base: base, spread: spread, lo: 0.002, hi: 0.95, f: f}
	}
	w := func(name string, base, spread float64, f *float64) param {
		return param{name: name, base: base, spread: spread, lo: 0.0001, hi: 100, f: f}
	}
	ms := func(name string, base int, spread float64, i *int) param {
		return param{name: name, base: float64(base), spread: spread, lo: 1, hi: 60000, i: i}
	}
	return []param{
		pr("BgOpenRate", defaults.BgOpenRate, 0.3, &p.BgOpenRate),
		pr("BgSwitch", defaults.BgSwitch, 0.25, &p.BgSwitch),
		pr("BgKeepOld", defaults.BgKeepOld, 0.3, &p.BgKeepOld),
		pr("ReloadRate", defaults.ReloadRate, 0.4, &p.ReloadRate),
		w("LinkNav", defaults.LinkNav, 0.3, &p.LinkNav),
		w("LinkHome", defaults.LinkHome, 0.3, &p.LinkHome),
		w("LinkParent", defaults.LinkParent, 0.3, &p.LinkParent),
		w("LinkVideo", defaults.LinkVideo, 0.3, &p.LinkVideo),
		w("LinkTitle", defaults.LinkTitle, 0.3, &p.LinkTitle),
		pr("TopicStay", defaults.TopicStay, 0.15, &p.TopicStay),
		pr("TopicSwitch", defaults.TopicSwitch, 0.3, &p.TopicSwitch),
		pr("CrossLang", defaults.CrossLang, 0.3, &p.CrossLang),
		pr("LearnedQueryShare", defaults.LearnedQueryShare, 0.25, &p.LearnedQueryShare),
		pr("VaryLearned", defaults.VaryLearned, 0.3, &p.VaryLearned),
		pr("VaryFixed", defaults.VaryFixed, 0.3, &p.VaryFixed),
		pr("VaryExtra", defaults.VaryExtra, 0.2, &p.VaryExtra),
		pr("VaryYear", defaults.VaryYear, 0.3, &p.VaryYear),
		pr("SiteSearchRate", defaults.SiteSearchRate, 0.35, &p.SiteSearchRate),
		pr("SiteSearchType", defaults.SiteSearchType, 0.15, &p.SiteSearchType),
		pr("SiteSearchStart", defaults.SiteSearchStart, 0.2, &p.SiteSearchStart),
		pr("PageStart", defaults.PageStart, 0.25, &p.PageStart),
		pr("PageStartSearch", defaults.PageStartSearch, 0.35, &p.PageStartSearch),
		param{name: "PageMean", base: defaults.PageMean, spread: 0.25, lo: 1.5, hi: 20, f: &p.PageMean},
		pr("VideoWatch", defaults.VideoWatch, 0.12, &p.VideoWatch),
		pr("VideoBounce", defaults.VideoBounce, 0.3, &p.VideoBounce),
		pr("VideoWhole", defaults.VideoWhole, 0.3, &p.VideoWhole),
		pr("MapsZoom", defaults.MapsZoom, 0.3, &p.MapsZoom),
		pr("MapsClose", defaults.MapsClose, 0.3, &p.MapsClose),
		pr("GameScroll", defaults.GameScroll, 0.3, &p.GameScroll),
		ms("ScrollMinDelayMs", defaults.ScrollMinDelayMs, 0.25, &p.ScrollMinDelayMs),
		ms("ScrollMaxDelayMs", defaults.ScrollMaxDelayMs, 0.2, &p.ScrollMaxDelayMs),
		ms("ScrollGameMinDelayMs", defaults.ScrollGameMinDelayMs, 0.25, &p.ScrollGameMinDelayMs),
		ms("ReactionMs", defaults.ReactionMs, 0.4, &p.ReactionMs),
		ms("ReactionSpanMs", defaults.ReactionSpanMs, 0.3, &p.ReactionSpanMs),
		param{name: "TypeMedianMs", base: defaults.TypeMedianMs, spread: 0.2, lo: defaults.TypeMinMs * 2, hi: defaults.TypeMaxMs / 4, f: &p.TypeMedianMs},
		param{name: "TypeSigma", base: defaults.TypeSigma, spread: 0.15, lo: 0.2, hi: 1, f: &p.TypeSigma},
		pr("TypeError", defaults.TypeError, 0.35, &p.TypeError),
		pr("TypeThinkPause", defaults.TypeThinkPause, 0.3, &p.TypeThinkPause),
	}
}

// Derive draws the parameters for an installation key. own false (no identity.json): exactly the
// defaults.
func Derive(key string, own bool) *Params {
	p := &Params{}
	for _, x := range table(p) {
		v := x.base
		if own {
			v = math.Min(x.hi, math.Max(x.lo, x.base*(1+x.spread*(2*unit(key, x.name)-1))))
		}
		if x.f != nil {
			*x.f = v
		} else {
			*x.i = int(math.Round(v))
		}
	}
	if !own {
		return p
	}
	// Dependencies between values.
	if p.ScrollMaxDelayMs < p.ScrollMinDelayMs+500 {
		p.ScrollMaxDelayMs = p.ScrollMinDelayMs + 500
	}
	if p.ScrollMaxDelayMs < p.ScrollGameMinDelayMs+500 {
		p.ScrollMaxDelayMs = p.ScrollGameMinDelayMs + 500
	}
	if s := p.VaryExtra + p.VaryYear; s > 0.95 {
		p.VaryExtra, p.VaryYear = p.VaryExtra*0.95/s, p.VaryYear*0.95/s
	}
	return p
}

// unit: a number in [0, 1) from key and parameter name.
func unit(key, name string) float64 {
	h := sha256.Sum256([]byte("behavior\x00" + key + "\x00" + name))
	return float64(binary.LittleEndian.Uint64(h[:])>>11) / (1 << 53)
}

// Values lists p next to the defaults, in table order.
func Values(p *Params) []Value {
	var out []Value
	for _, x := range table(p) {
		v := float64(0)
		if x.f != nil {
			v = *x.f
		} else {
			v = float64(*x.i)
		}
		out = append(out, Value{Name: x.name, Default: x.base, Value: v, Spread: x.spread})
	}
	return out
}

// derived: the parameters and whether they are drawn, for one generation of the identity.
type derived struct {
	p   *Params
	own bool
	gen uint64
}

var (
	mu      sync.Mutex
	current atomic.Pointer[derived]
)

// Get returns the parameters of this installation, derived once per process – again if the
// identity was created or changed in this process (identity.Generation).
func Get() *Params { return get().p }

func get() *derived {
	gen := identity.Generation()
	if d := current.Load(); d != nil && d.gen == gen {
		return d
	}
	mu.Lock()
	defer mu.Unlock()
	if d := current.Load(); d != nil && d.gen == gen {
		return d
	}
	id, own, err := identity.Load()
	if err != nil {
		own = false // broken identity.json: defaults (selftest reports it)
	}
	d := &derived{p: Derive(id.Key, own), own: own, gen: gen}
	current.Store(d)
	return d
}

// Own: are the values drawn for this installation (own identity.json)?
func Own() bool { return get().own }
