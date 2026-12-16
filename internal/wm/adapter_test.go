package wm

import (
	"encoding/json"
	"os"
	"strings"
	"testing"

	"sias/internal/guard"
)

// fakeWM and fakeDisplay stand in for a further window manager and display: the package's
// functions must go only through the adapters.
type fakeWM struct {
	ws   []workspace
	cmds []string
}

func (*fakeWM) Name() string                       { return "fake" }
func (*fakeWM) Available() bool                    { return true }
func (*fakeWM) ConfigPath() string                 { return "/nonexistent" }
func (*fakeWM) Tree() (node, error)                { return node{}, nil }
func (f *fakeWM) Workspaces() ([]workspace, error) { return f.ws, nil }
func (f *fakeWM) Command(args ...string) error {
	f.cmds = append(f.cmds, strings.Join(args, " "))
	if strings.HasPrefix(args[0], "rename workspace") {
		f.ws = []workspace{{Name: VirtWorkspace(), Output: VirtOutput(), Visible: true}}
	}
	return nil
}

type fakeDisplay struct {
	ms     []monitor
	calls  []string
	sw, sh int
}

func (d *fakeDisplay) Screen() (int, int, error) { return d.sw, d.sh, nil }

func (d *fakeDisplay) Monitors() ([]monitor, error) { return d.ms, nil }
func (d *fakeDisplay) Framebuffer(w, h int) error {
	d.calls = append(d.calls, "fb")
	return nil
}
func (d *fakeDisplay) AddMonitor(name string, w, h, x int) error {
	d.calls = append(d.calls, "add "+name)
	return nil
}
func (d *fakeDisplay) RemoveMonitor(name string) error {
	d.calls = append(d.calls, "remove "+name)
	return nil
}

func TestAdapters(t *testing.T) {
	t.Setenv("PATH", t.TempDir()) // no i3-msg, no xrandr
	t.Setenv("XDG_STATE_HOME", t.TempDir())
	w := &fakeWM{ws: []workspace{{Name: "3", Output: "rh-virt", Visible: true}}}
	d := &fakeDisplay{ms: []monitor{{name: "eDP-1", w: 1920, h: 1080}}}
	oldM, oldD := mgr, disp
	mgr, disp = w, d
	defer func() { mgr, disp = oldM, oldD }()
	if ManagerName() != "fake" || !Available() {
		t.Fatal("adapter not used")
	}
	if made, err := SetupVirt(); !made || err != nil {
		t.Fatalf("SetupVirt: %v %v", made, err)
	}
	if MoveToVirt([]int64{7}) != 1 {
		t.Error("MoveToVirt")
	}
	if strings.Join(d.calls, ";") != "fb;add rh-virt" {
		t.Errorf("display calls: %v", d.calls)
	}
	if len(w.cmds) != 2 || w.cmds[1] != "[id=7] move container to workspace rh, floating disable" {
		t.Errorf("window manager commands: %v", w.cmds)
	}
}

// Fullscreen through the adapter decides like the guard's old i3 query (testdata/fullscreen.json
// was checked against it before the move).
func TestFullscreen(t *testing.T) {
	b, _ := os.ReadFile("testdata/fullscreen.json")
	var cases []struct {
		Want bool `json:"want"`
		Tree node `json:"tree"`
	}
	if err := json.Unmarshal(b, &cases); err != nil || len(cases) == 0 {
		t.Fatal(err)
	}
	old := mgr
	defer func() { mgr = old }()
	for i, c := range cases {
		mgr = &treeWM{c.Tree}
		if got := Fullscreen(); got != c.Want {
			t.Errorf("case %d: %v, want %v", i, got, c.Want)
		}
		if guard.Fullscreen == nil || guard.Fullscreen() != c.Want {
			t.Errorf("case %d: guard not wired", i)
		}
	}
}

type treeWM struct{ root node }

func (*treeWM) Name() string                     { return "tree" }
func (*treeWM) Available() bool                  { return true }
func (*treeWM) ConfigPath() string               { return "" }
func (w *treeWM) Tree() (node, error)            { return w.root, nil }
func (*treeWM) Workspaces() ([]workspace, error) { return nil, nil }
func (*treeWM) Command(...string) error          { return nil }

// After a monitor change the screen shrank to the real monitors (16.12.2026): the virtual
// monitor must come back onto it; a moved real edge moves it along.
func TestRepairVirt(t *testing.T) {
	t.Setenv("XDG_STATE_HOME", t.TempDir())
	virt := monitor{name: "rh-virt", x: 1920, w: 1366, h: 768}
	hdmi := monitor{name: "HDMI-A-0", w: 1920, h: 1080}
	for _, c := range []struct {
		ms         []monitor
		sw, sh     int
		move, grow bool
	}{
		{[]monitor{hdmi, virt}, 3286, 1080, false, false},
		{[]monitor{hdmi, virt}, 1920, 1080, false, true},
		{[]monitor{hdmi, {name: "eDP", x: 1920, w: 1920, h: 1200}, virt}, 3840, 1200, true, true},
		{[]monitor{hdmi}, 1920, 1080, false, false},
	} {
		move, grow, _, _ := virtRepair(c.ms, c.sw, c.sh)
		if move != c.move || grow != c.grow {
			t.Errorf("%v %dx%d: move %v grow %v", c.ms, c.sw, c.sh, move, grow)
		}
	}
	d := &fakeDisplay{ms: []monitor{hdmi, virt}, sw: 1920, sh: 1080}
	old := disp
	disp = d
	defer func() { disp = old }()
	what, err := RepairVirt()
	if err != nil || what == "" || strings.Join(d.calls, ";") != "fb" {
		t.Errorf("repair: %q %v %v", what, err, d.calls)
	}
	d.sw, d.calls = 3286, nil
	if what, _ := RepairVirt(); what != "" || len(d.calls) != 0 {
		t.Errorf("nothing to repair: %q %v", what, d.calls)
	}
}
