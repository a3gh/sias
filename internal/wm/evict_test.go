package wm

import (
	"encoding/json"
	"strings"
	"testing"
)

// evictWM: a window manager with a fixed tree and workspace list that logs commands.
type evictWM struct {
	tree node
	ws   []workspace
	cmds []string
}

func (*evictWM) Name() string                       { return "evict" }
func (*evictWM) Available() bool                    { return true }
func (*evictWM) ConfigPath() string                 { return "/nonexistent" }
func (e *evictWM) Tree() (node, error)              { return e.tree, nil }
func (e *evictWM) Workspaces() ([]workspace, error) { return e.ws, nil }
func (e *evictWM) Command(args ...string) error {
	e.cmds = append(e.cmds, strings.Join(args, " "))
	return nil
}

// 17.12.2026: your workspaces 3 and 6 lay on the virtual monitor instead of "rh", with
// Thunderbird and terminals on them; the guard looked away because the monitor was not "ready".
const evictTree = `{"type":"root","nodes":[
  {"type":"output","name":"HDMI-A-0","nodes":[{"type":"con","nodes":[
    {"type":"workspace","name":"9","nodes":[{"id":1,"window":11,"window_properties":{"class":"st-256color"}}]}]}]},
  {"type":"output","name":"rh-virt","nodes":[{"type":"con","nodes":[
    {"type":"workspace","name":"3","nodes":[{"id":2,"window":12,"window_properties":{"class":"thunderbird"}}]},
    {"type":"workspace","name":"7","nodes":[]}]}]}]}`

func evictSetup(t *testing.T, ws []workspace) *evictWM {
	t.Helper()
	t.Setenv("XDG_STATE_HOME", t.TempDir())
	var root node
	if err := json.Unmarshal([]byte(evictTree), &root); err != nil {
		t.Fatal(err)
	}
	e := &evictWM{tree: root, ws: ws}
	old := mgr
	mgr = e
	t.Cleanup(func() { mgr = old })
	return e
}

func TestEvictForeign(t *testing.T) {
	e := evictSetup(t, []workspace{
		{Name: "9", Output: "HDMI-A-0", Visible: true, Focused: true},
		{Name: "3", Output: "rh-virt", Visible: true},
	})
	moved := evictForeign()
	want := []string{`workspace "3"; move workspace to output "HDMI-A-0"`, `workspace "9"`}
	if strings.Join(moved, ",") != "3" || strings.Join(e.cmds, "|") != strings.Join(want, "|") {
		t.Fatalf("moved %v, cmds %q", moved, e.cmds)
	}
}

// If your focus is on the foreign workspace, it stays shown after the move.
func TestEvictForeignKeepsFocus(t *testing.T) {
	e := evictSetup(t, []workspace{
		{Name: "9", Output: "HDMI-A-0", Visible: true},
		{Name: "3", Output: "rh-virt", Visible: true, Focused: true},
	})
	evictForeign()
	if len(e.cmds) != 1 {
		t.Fatalf("cmds %q", e.cmds)
	}
}

// Empty placeholders and the virtual workspace itself stay; without a real output nothing moves.
func TestForeign(t *testing.T) {
	e := evictSetup(t, nil)
	_ = e
	ws := []workspace{
		{Name: "9", Output: "HDMI-A-0", Visible: true},
		{Name: "3", Output: "rh-virt"},
		{Name: "7", Output: "rh-virt", Visible: true},
		{Name: VirtWorkspace(), Output: "rh-virt"},
	}
	if got := foreign(ws, hasWindows); strings.Join(got, ",") != "3" {
		t.Fatalf("foreign %v", got)
	}
	if got := realOutput([]workspace{{Name: "3", Output: "rh-virt", Visible: true, Focused: true}}); got != "" {
		t.Fatalf("realOutput %q", got)
	}
}

// claimVirt never renames a workspace with windows into the virtual one, only an empty one.
func TestClaimVirtOnlyEmpty(t *testing.T) {
	e := evictSetup(t, []workspace{
		{Name: "9", Output: "HDMI-A-0", Visible: true, Focused: true},
		{Name: "3", Output: "rh-virt", Visible: true},
	})
	claimVirt()
	if len(e.cmds) != 0 {
		t.Fatalf("workspace with windows renamed: %q", e.cmds)
	}
	e.ws[1].Name = "7"
	claimVirt()
	if strings.Join(e.cmds, "|") != `rename workspace "7" to "`+VirtWorkspace()+`"` {
		t.Fatalf("cmds %q", e.cmds)
	}
}
