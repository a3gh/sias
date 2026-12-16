// Package wm hides noise windows under i3 (scratchpad) without stealing the focus.
package wm

import (
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"regexp"
	"strconv"
	"strings"
	"time"

	"sias/internal/config"
	"sias/internal/state"
)

type node struct {
	ID               int64  `json:"id"` // i3 container id
	Type             string `json:"type"`
	Window           *int64 `json:"window"`
	WindowProperties struct {
		Class string `json:"class"`
	} `json:"window_properties"`
	Name          string `json:"name"`
	Focused       bool   `json:"focused"`
	Nodes         []node `json:"nodes"`
	FloatingNodes []node `json:"floating_nodes"`
}

// Available reports whether i3 is reachable.
func Available() bool {
	return exec.Command("i3-msg", "-t", "get_version").Run() == nil
}

// Windows returns all X window IDs with their class.
func Windows() (map[int64]string, error) {
	out, err := exec.Command("i3-msg", "-t", "get_tree").Output()
	if err != nil {
		return nil, err
	}
	var root node
	if err := json.Unmarshal(out, &root); err != nil {
		return nil, err
	}
	res := map[int64]string{}
	var walk func(n node)
	walk = func(n node) {
		if n.Window != nil {
			res[*n.Window] = n.WindowProperties.Class
		}
		for _, c := range n.Nodes {
			walk(c)
		}
		for _, c := range n.FloatingNodes {
			walk(c)
		}
	}
	walk(root)
	return res, nil
}

// RuleInstalled checks whether the i3 rule for noise windows is in the configuration.
func RuleInstalled(configPath, title string) bool {
	b, err := os.ReadFile(configPath)
	if err != nil {
		return false
	}
	t := TitleRegex(title)
	return strings.Contains(string(b), `title="`+t+`"] move scratchpad`) &&
		strings.Contains(string(b), `no_focus [class="Brave-browser" title="`+t+`"]`)
}

// TitleRegex: i3 criterion for windows whose title starts with title (regex characters such
// as "." escaped; for the default "Reading Helper" simply "^Reading Helper").
func TitleRegex(title string) string { return "^" + regexp.QuoteMeta(title) }

// RuleSnippet: the two lines of the i3 rule for noise windows.
func RuleSnippet(title string) string {
	t := TitleRegex(title)
	return fmt.Sprintf("for_window [class=\"Brave-browser\" title=\"%s\"] move scratchpad\nno_focus [class=\"Brave-browser\" title=\"%s\"]", t, t)
}

// NewIDs returns the windows from now that are missing in before and have the class.
func NewIDs(before, now map[int64]string, class string) []int64 {
	var ids []int64
	for id, cl := range now {
		if _, old := before[id]; !old && cl == class {
			ids = append(ids, id)
		}
	}
	return ids
}

// Show brings windows from the scratchpad onto the current workspace (tiled).
func Show(ids []int64) int {
	now, err := Windows()
	if err != nil {
		return 0
	}
	n := 0
	for _, id := range ids {
		if _, ok := now[id]; !ok {
			continue
		}
		sel := "[id=" + strconv.FormatInt(id, 10) + "]"
		if exec.Command("i3-msg", sel, "scratchpad show, floating disable").Run() == nil {
			n++
		}
	}
	return n
}

// KillNewParks closes windows that are new since before and still carry the park title
// (start windows left behind by an aborted session).
func KillNewParks(before map[int64]string, class, title string) int {
	out, err := exec.Command("i3-msg", "-t", "get_tree").Output()
	if err != nil {
		return 0
	}
	var root node
	if json.Unmarshal(out, &root) != nil {
		return 0
	}
	n := 0
	var walk func(x node)
	walk = func(x node) {
		if x.Window != nil && x.WindowProperties.Class == class && strings.HasPrefix(x.Name, title) {
			if _, old := before[*x.Window]; !old {
				if exec.Command("i3-msg", "[id="+strconv.FormatInt(*x.Window, 10)+"]", "kill").Run() == nil {
					n++
				}
			}
		}
		for _, c := range x.Nodes {
			walk(c)
		}
		for _, c := range x.FloatingNodes {
			walk(c)
		}
	}
	walk(root)
	return n
}

// FocusBack returns the focus to the previously focused window.
func FocusBack(id int64) {
	if id == 0 {
		return
	}
	_ = exec.Command("i3-msg", "[id="+strconv.FormatInt(id, 10)+"]", "focus").Run()
}

// Focused returns the currently focused window.
func Focused() int64 {
	out, err := exec.Command("i3-msg", "-t", "get_tree").Output()
	if err != nil {
		return 0
	}
	var root node
	if json.Unmarshal(out, &root) != nil {
		return 0
	}
	var found int64
	var walk func(n node)
	walk = func(n node) {
		if n.Focused && n.Window != nil {
			found = *n.Window
		}
		for _, c := range n.Nodes {
			walk(c)
		}
		for _, c := range n.FloatingNodes {
			walk(c)
		}
	}
	walk(root)
	return found
}

// VirtOutput is the name of the virtual monitor (xrandr --setmonitor) outside the visible
// area; VirtWorkspace the i3 workspace on it. Both follow the installation's name (OPEN-SOURCE.md
// 1.2), so that installations do not share them; older installations ("reading-helper", before
// the move "sias") keep rh-virt and rh.
func VirtOutput() string { o, _ := virtNames(state.Name()); return o }

// VirtWorkspace: see VirtOutput.
func VirtWorkspace() string { _, w := virtNames(state.Name()); return w }

// virtNames: workspace = initials of the name's parts ("lesezeichen-plus" → "lp"; one part: its
// first two letters), monitor = initials and a digit that follows from the name ("lp-4").
func virtNames(name string) (output, ws string) {
	if name == state.NewName || name == state.OldName {
		return "rh-virt", "rh"
	}
	var b strings.Builder
	parts := strings.FieldsFunc(name, func(r rune) bool { return r < 'a' || r > 'z' })
	for _, p := range parts {
		if b.Len() < 3 {
			b.WriteByte(p[0])
		}
	}
	ws = b.String()
	if len(ws) < 2 && len(parts) > 0 && len(parts[0]) > 1 {
		ws = parts[0][:2]
	}
	if ws == "" || ws == "rh" {
		ws = "ws"
	}
	h := sha256.Sum256([]byte(name))
	return fmt.Sprintf("%s-%d", ws, 1+int(h[0])%9), ws
}

// VirtReady reports whether workspace VirtWorkspace() is on VirtOutput() and visible there
// (otherwise the windows on it would be covered and throttled). Only then may noise windows
// go there – otherwise i3 would create the workspace on your screen.
func VirtReady() bool {
	out, err := exec.Command("i3-msg", "-t", "get_workspaces").Output()
	if err != nil {
		return false
	}
	var ws []workspace
	if json.Unmarshal(out, &ws) != nil {
		return false
	}
	for _, w := range ws {
		if w.Name == VirtWorkspace() {
			return w.Output == VirtOutput() && w.Visible
		}
	}
	return false
}

// MoveToVirt puts windows (from the scratchpad) tiled onto the virtual workspace.
func MoveToVirt(ids []int64) int {
	if !VirtReady() {
		return 0
	}
	n := 0
	for _, id := range ids {
		sel := "[id=" + strconv.FormatInt(id, 10) + "]"
		if exec.Command("i3-msg", sel, "move container to workspace "+VirtWorkspace()+", floating disable").Run() == nil {
			n++
		}
	}
	return n
}

// virtSizes: common screen sizes of laptops and small monitors; each installation draws one for
// its virtual monitor (the noise windows' size is visible to websites, G5).
var virtSizes = [][2]int{{1366, 768}, {1440, 900}, {1536, 864}, {1600, 900}, {1280, 800}, {1920, 1080}, {1680, 1050}, {1280, 720}}

// VirtSize: size of the virtual monitor – config display.virtual_size, otherwise drawn from the
// installation's name; older installations ("reading-helper", "sias") keep 1366x768.
func VirtSize() (w, h int) {
	if c, err := config.Load(); err == nil && c.Config.Display.VirtualSize != "" {
		if w, h, err := config.ParseSize(c.Config.Display.VirtualSize); err == nil {
			return w, h
		}
	}
	return virtSizeFor(state.Name())
}

func virtSizeFor(name string) (w, h int) {
	if name == state.NewName || name == state.OldName {
		return 1366, 768
	}
	s := sha256.Sum256([]byte("size\x00" + name))
	v := virtSizes[int(s[0])%len(virtSizes)]
	return v[0], v[1]
}

type monitor struct {
	name       string
	x, y, w, h int
}

// monitors reads `xrandr --listmonitors`.
func monitors() ([]monitor, error) {
	out, err := exec.Command("xrandr", "--listmonitors").Output()
	if err != nil {
		return nil, fmt.Errorf("xrandr: %w", err)
	}
	var ms []monitor
	for _, line := range strings.Split(string(out), "\n")[1:] {
		f := strings.Fields(line)
		if len(f) < 3 {
			continue
		}
		var m monitor
		var wmm, hmm int
		if _, err := fmt.Sscanf(f[2], "%d/%dx%d/%d+%d+%d", &m.w, &wmm, &m.h, &hmm, &m.x, &m.y); err != nil {
			continue
		}
		m.name = strings.TrimLeft(f[1], "+*")
		ms = append(ms, m)
	}
	return ms, nil
}

// realExtent: right and bottom edge of all real monitors.
func realExtent(ms []monitor) (right, bottom int) {
	for _, m := range ms {
		if m.name != VirtOutput() {
			right = max(right, m.x+m.w)
			bottom = max(bottom, m.y+m.h)
		}
	}
	return
}

type workspace struct {
	Name    string `json:"name"`
	Output  string `json:"output"`
	Visible bool   `json:"visible"`
	Focused bool   `json:"focused"`
}

// wsEmpty reports whether workspace name has no windows.
func wsEmpty(name string) bool {
	out, err := exec.Command("i3-msg", "-t", "get_tree").Output()
	if err != nil {
		return false
	}
	var t node
	if json.Unmarshal(out, &t) != nil {
		return false
	}
	empty, found := true, false
	var walk func(n node, in bool)
	walk = func(n node, in bool) {
		if n.Type == "workspace" {
			in = n.Name == name
			found = found || in
		}
		if in && n.Window != nil {
			empty = false
		}
		for _, c := range n.Nodes {
			walk(c, in)
		}
		for _, c := range n.FloatingNodes {
			walk(c, in)
		}
	}
	walk(t, false)
	return found && empty
}

// freeNumber: the smallest workspace number that does not exist yet (as i3 itself would assign it).
func freeNumber(ws []workspace) string {
	used := map[string]bool{}
	for _, w := range ws {
		used[w.Name] = true
	}
	for i := 1; ; i++ {
		if n := strconv.Itoa(i); !used[n] {
			return n
		}
	}
}

func workspaces() []workspace {
	out, err := exec.Command("i3-msg", "-t", "get_workspaces").Output()
	if err != nil {
		return nil
	}
	var ws []workspace
	_ = json.Unmarshal(out, &ws)
	return ws
}

// SetupVirt creates the virtual monitor to the right of all real monitors and the workspace
// VirtWorkspace() on it (result P0: there the window counts as visible and is not throttled). The
// X screen grows by the area, so the mouse pointer could reach it: BlockVirt (guard.go) keeps it
// out, WatchVirt rescues windows that land there anyway. The focus stays where it is: i3 itself creates a
// workspace on the new output, which is only renamed.
// The i3 bar must be limited to the real outputs (output/tray_output), otherwise e.g. the tray
// ends up on the virtual monitor. Returns true if something was created.
func SetupVirt() (bool, error) {
	if VirtReady() {
		return false, nil
	}
	ms, err := monitors()
	if err != nil {
		return false, err
	}
	right, bottom := realExtent(ms)
	if right == 0 {
		return false, errors.New("kein echter Monitor gefunden")
	}
	haveVirt := false
	for _, m := range ms {
		haveVirt = haveVirt || m.name == VirtOutput()
	}
	if !haveVirt {
		virtW, virtH := VirtSize()
		fb := fmt.Sprintf("%dx%d", right+virtW, max(bottom, virtH))
		if out, err := exec.Command("xrandr", "--fb", fb).CombinedOutput(); err != nil {
			return false, fmt.Errorf("xrandr --fb %s: %v: %s", fb, err, strings.TrimSpace(string(out)))
		}
		geo := fmt.Sprintf("%d/1x%d/1+%d+0", virtW, virtH, right)
		if out, err := exec.Command("xrandr", "--setmonitor", VirtOutput(), geo, "none").CombinedOutput(); err != nil {
			return false, fmt.Errorf("xrandr --setmonitor: %v: %s", err, strings.TrimSpace(string(out)))
		}
	}
	for i := 0; i < 30 && !VirtReady(); i++ {
		var onVirt string
		exists := false
		for _, w := range workspaces() {
			if w.Output == VirtOutput() && w.Visible {
				onVirt = w.Name
			}
			exists = exists || w.Name == VirtWorkspace()
		}
		switch {
		case onVirt == "" || onVirt == VirtWorkspace():
			// i3 has not taken over the output yet or is about to finish
		case exists && strayVisible(VirtWorkspace()):
			// "rh" is empty and visible on a real monitor (after a teardown, 11.12.2026): there it never
			// disappears by itself. It gets a free number like any new workspace; afterwards the one on
			// the virtual monitor can be called "rh".
			_ = exec.Command("i3-msg", "rename workspace "+strconv.Quote(VirtWorkspace())+" to "+strconv.Quote(freeNumber(workspaces()))).Run()
		case exists:
			// The workspace already exists (e.g. with leftover windows), but not visible on the virtual
			// monitor: move the windows to the workspace visible there; the empty old one disappears,
			// then rename.
			_ = exec.Command("i3-msg", `[workspace="^`+VirtWorkspace()+`$"]`, "move container to workspace "+strconv.Quote(onVirt)).Run()
		default:
			_ = exec.Command("i3-msg", "rename workspace "+strconv.Quote(onVirt)+" to "+VirtWorkspace()).Run()
		}
		time.Sleep(100 * time.Millisecond)
	}
	if !VirtReady() {
		return true, fmt.Errorf("Workspace %q liegt nach dem Anlegen nicht auf %q", VirtWorkspace(), VirtOutput())
	}
	return true, nil
}

// TeardownVirt removes the virtual monitor and restores the screen area of the real monitors.
// Windows on it move with i3 to a real monitor (workspace VirtWorkspace).
// Returns true if something was removed.
func TeardownVirt() (bool, error) {
	ms, err := monitors()
	if err != nil {
		return false, err
	}
	have := false
	for _, m := range ms {
		have = have || m.name == VirtOutput()
	}
	if !have {
		return false, nil
	}
	// Remember what is visible on the real monitors and where the focus is: when the output is
	// removed, i3 pushes its workspace onto a real monitor, where it may become visible and
	// get the focus (11.12.2026: empty "rh" instead of your workspace).
	var shown []string
	focus := ""
	for _, w := range workspaces() {
		if w.Output != VirtOutput() && w.Visible {
			shown = append(shown, w.Name)
		}
		if w.Output != VirtOutput() && w.Focused {
			focus = w.Name
		}
	}
	defer func() {
		changed := false
		for _, w := range workspaces() {
			if w.Visible && w.Name == VirtWorkspace() {
				changed = true
			}
		}
		if !changed {
			return
		}
		for _, n := range shown {
			_ = exec.Command("i3-msg", "workspace "+strconv.Quote(n)).Run()
		}
		if focus != "" {
			_ = exec.Command("i3-msg", "workspace "+strconv.Quote(focus)).Run()
		}
	}()
	if out, err := exec.Command("xrandr", "--delmonitor", VirtOutput()).CombinedOutput(); err != nil {
		return false, fmt.Errorf("xrandr --delmonitor: %v: %s", err, strings.TrimSpace(string(out)))
	}
	if right, bottom := realExtent(ms); right > 0 {
		fb := fmt.Sprintf("%dx%d", right, bottom)
		if out, err := exec.Command("xrandr", "--fb", fb).CombinedOutput(); err != nil {
			return true, fmt.Errorf("xrandr --fb %s: %v: %s", fb, err, strings.TrimSpace(string(out)))
		}
	}
	return true, nil
}

// strayVisible: workspace name is empty and visible on a real monitor.
func strayVisible(name string) bool {
	for _, w := range workspaces() {
		if w.Name == name && w.Output != VirtOutput() && w.Visible {
			return wsEmpty(name)
		}
	}
	return false
}
