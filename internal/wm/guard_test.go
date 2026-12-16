package wm

import (
	"encoding/json"
	"fmt"
	"reflect"
	"strings"
	"testing"
)

func TestStrays(t *testing.T) {
	tree := `{"type":"root","nodes":[
	  {"type":"output","name":"HDMI-A-0","nodes":[{"type":"con","nodes":[
	    {"type":"workspace","name":"4","nodes":[{"id":1,"window":11,"window_properties":{"class":"st-256color"}}]}]}]},
	  {"type":"output","name":"rh-virt","nodes":[{"type":"con","nodes":[
	    {"type":"workspace","name":"rh","nodes":[
	      {"id":2,"window":12,"window_properties":{"class":"Brave-browser"}},
	      {"id":3,"type":"con","nodes":[{"id":4,"window":14,"window_properties":{"class":"Gimp"}}]}],
	     "floating_nodes":[{"id":5,"type":"floating_con","nodes":[{"id":6,"window":16,"window_properties":{"class":"st-256color"}}]}]}]}]},
	  {"type":"output","name":"__i3","nodes":[{"type":"con","nodes":[
	    {"type":"workspace","name":"__i3_scratch","floating_nodes":[{"id":7,"window":17,"window_properties":{"class":"Gimp"}}]}]}]}]}`
	var root node
	if err := json.Unmarshal([]byte(tree), &root); err != nil {
		t.Fatal(err)
	}
	got := strays(root)
	want := []stray{{4, "Gimp"}, {6, "st-256color"}}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("%v, erwartet %v", got, want)
	}
}

func TestTarget(t *testing.T) {
	ws := []workspace{
		{Name: "rh", Output: VirtOutput(), Visible: true, Focused: true},
		{Name: "1", Output: "HDMI-A-0"},
		{Name: "4", Output: "HDMI-A-0", Visible: true},
	}
	if got := target(ws); got != "4" {
		t.Fatalf("Ziel %q, erwartet den sichtbaren echten Workspace 4", got)
	}
	ws[2].Focused = true
	ws = append(ws, workspace{Name: "9", Output: "DP-1", Visible: true})
	if got := target(ws); got != "4" {
		t.Fatalf("Ziel %q, erwartet den fokussierten 4", got)
	}
	if got := target([]workspace{{Name: "rh", Output: VirtOutput(), Visible: true}}); got != "" {
		t.Fatalf("ohne echten Monitor: %q", got)
	}
}

func TestBarrierLine(t *testing.T) {
	hdmi := monitor{name: "HDMI-A-0", w: 1920, h: 1080}
	virt := monitor{name: VirtOutput(), x: 1920, w: 1366, h: 768}
	if x, h, ok := barrierLine([]monitor{hdmi, virt}); !ok || x != 1920 || h != 1080 {
		t.Fatalf("ein Monitor: %d %d %v", x, h, ok)
	}
	// A second real monitor appears where the virtual one is: no barrier, it would lock you out.
	dp := monitor{name: "DP-1", x: 1920, w: 1920, h: 1080}
	if _, _, ok := barrierLine([]monitor{hdmi, dp, virt}); ok {
		t.Fatal("Barriere trotz echtem Monitor im Bereich")
	}
	// Virtual monitor moved to the right of both: barrier at the new edge.
	virt.x = 3840
	if x, _, ok := barrierLine([]monitor{hdmi, dp, virt}); !ok || x != 3840 {
		t.Fatalf("zwei Monitore: %d %v", x, ok)
	}
	if _, _, ok := barrierLine([]monitor{hdmi}); ok {
		t.Fatal("Barriere ohne virtuellen Monitor")
	}
	// Taller real monitor than the virtual one: full height of the real one.
	tall := monitor{name: "HDMI-A-0", w: 1080, h: 1920}
	if _, h, ok := barrierLine([]monitor{tall, {name: VirtOutput(), x: 1080, w: 1366, h: 768}}); !ok || h != 1920 {
		t.Fatalf("Höhe %d", h)
	}
}

// Monitor and workspace per installation (OPEN-SOURCE.md 1.2): older installations unchanged.
func TestVirtNames(t *testing.T) {
	for _, n := range []string{"reading-helper", "sias"} {
		if o, w := virtNames(n); o != "rh-virt" || w != "rh" {
			t.Errorf("%s: %s/%s", n, o, w)
		}
	}
	if VirtOutput() != "rh-virt" || VirtWorkspace() != "rh" {
		t.Error("tests run as an older installation")
	}
	seen := map[string]string{}
	for n, ws := range map[string]string{"lesezeichen-plus": "lp", "page-saver": "ps", "tabnotes": "ta",
		"read-it-later-now": "ril", "r2-helper": "rh2"} {
		o, w := virtNames(n)
		if n == "r2-helper" { // initials "r", "h" would be "rh": digits are no initials, so "rh"
			if w == "rh" {
				t.Errorf("%s: workspace rh is the older installations' one", n)
			}
			continue
		}
		if w != ws || !strings.HasPrefix(o, ws+"-") || len(o) != len(ws)+2 {
			t.Errorf("%s: %s/%s, want workspace %s", n, o, w, ws)
		}
		if o2, _ := virtNames(n); o2 != o {
			t.Errorf("%s: not stable", n)
		}
		seen[o] = n
	}
}

// Size of the virtual monitor per installation; older installations keep 1366x768.
func TestVirtSize(t *testing.T) {
	for _, n := range []string{"reading-helper", "sias"} {
		if w, h := virtSizeFor(n); w != 1366 || h != 768 {
			t.Errorf("%s: %dx%d", n, w, h)
		}
	}
	if w, h := VirtSize(); w != 1366 || h != 768 {
		t.Errorf("tests run as an older installation: %dx%d", w, h)
	}
	sizes := map[[2]int]bool{}
	for i := 0; i < 200; i++ {
		n := fmt.Sprintf("name-%d", i)
		w, h := virtSizeFor(n)
		if w2, h2 := virtSizeFor(n); w2 != w || h2 != h {
			t.Fatal("not stable")
		}
		sizes[[2]int{w, h}] = true
	}
	if len(sizes) != len(virtSizes) {
		t.Errorf("only %d of %d sizes drawn", len(sizes), len(virtSizes))
	}
}
