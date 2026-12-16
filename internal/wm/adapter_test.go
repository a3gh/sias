package wm

import (
	"strings"
	"testing"
)

// fakeWM and fakeDisplay stand in for a further window manager and display: the package's
// functions must go only through the adapters.
type fakeWM struct {
	ws   []workspace
	cmds []string
}

func (*fakeWM) Name() string                       { return "fake" }
func (*fakeWM) Available() bool                    { return true }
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
	ms    []monitor
	calls []string
}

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
