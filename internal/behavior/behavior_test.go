package behavior

import (
	"fmt"
	"testing"

	"sias/internal/defaults"
	"sias/internal/identity"
)

// Without an own identity every value must be exactly the default (older installations change
// nothing).
func TestDefaultUnchanged(t *testing.T) {
	for _, p := range []*Params{Derive("any key", false), Get()} {
		for _, v := range Values(p) {
			if v.Value != v.Default {
				t.Errorf("%s = %v, want default %v", v.Name, v.Value, v.Default)
			}
		}
		if p.TypeMedianMs != defaults.TypeMedianMs || p.ScrollMaxDelayMs != defaults.ScrollMaxDelayMs || p.VaryExtra != defaults.VaryExtra {
			t.Errorf("spot check: %+v", p)
		}
	}
	if Own() {
		t.Error("tests must run without own identity")
	}
}

func TestDeriveStableAndDifferent(t *testing.T) {
	a, a2, b := Derive("key-a", true), Derive("key-a", true), Derive("key-b", true)
	if *a != *a2 {
		t.Error("same key, different values")
	}
	if *a == *b {
		t.Error("different keys, same values")
	}
}

// Limits and dependencies hold for many keys.
func TestDeriveLimits(t *testing.T) {
	for k := 0; k < 500; k++ {
		p := Derive(fmt.Sprintf("key-%d", k), true)
		for _, v := range Values(p) {
			lo, hi := v.Default*(1-v.Spread), v.Default*(1+v.Spread)
			if v.Value < lo-1 || v.Value > hi+1 { // +1: rounding of ms and the scroll dependency
				if v.Name != "ScrollMaxDelayMs" {
					t.Fatalf("key %d: %s = %v outside %v…%v", k, v.Name, v.Value, lo, hi)
				}
			}
		}
		for name, x := range map[string]float64{"BgOpenRate": p.BgOpenRate, "BgSwitch": p.BgSwitch, "BgKeepOld": p.BgKeepOld,
			"ReloadRate": p.ReloadRate, "TopicStay": p.TopicStay, "TopicSwitch": p.TopicSwitch, "CrossLang": p.CrossLang,
			"PageStart": p.PageStart, "VideoWatch": p.VideoWatch, "VideoBounce": p.VideoBounce, "VideoWhole": p.VideoWhole,
			"SiteSearchType": p.SiteSearchType, "TypeError": p.TypeError, "TypeThinkPause": p.TypeThinkPause} {
			if x <= 0 || x >= 1 {
				t.Fatalf("key %d: probability %s = %v", k, name, x)
			}
		}
		switch {
		case p.ScrollMinDelayMs >= p.ScrollMaxDelayMs, p.ScrollGameMinDelayMs >= p.ScrollMaxDelayMs:
			t.Fatalf("key %d: scroll %d/%d/%d", k, p.ScrollMinDelayMs, p.ScrollGameMinDelayMs, p.ScrollMaxDelayMs)
		case p.VaryExtra+p.VaryYear > 0.95:
			t.Fatalf("key %d: vary %v+%v", k, p.VaryExtra, p.VaryYear)
		case p.PageMean <= 1:
			t.Fatalf("key %d: PageMean %v", k, p.PageMean)
		case !(defaults.TypeMinMs < p.TypeMedianMs && p.TypeMedianMs < defaults.TypeMaxMs):
			t.Fatalf("key %d: TypeMedianMs %v", k, p.TypeMedianMs)
		case p.ReactionSpanMs <= 0:
			t.Fatalf("key %d: ReactionSpanMs %d", k, p.ReactionSpanMs) // rng.IntN panics on 0
		}
	}
}

// An identity created in the same process (a graphical interface) changes the values at once.
func TestGetAfterIdentity(t *testing.T) {
	t.Setenv("XDG_STATE_HOME", t.TempDir())
	if Own() {
		t.Fatal("own values before an identity exists")
	}
	before := *Get()
	id, err := identity.Generate()
	if err != nil {
		t.Fatal(err)
	}
	if err := identity.Save(id); err != nil {
		t.Fatal(err)
	}
	if !Own() || *Get() == before || *Get() != *Derive(id.Key, true) {
		t.Error("values not derived again after the identity was saved")
	}
}
