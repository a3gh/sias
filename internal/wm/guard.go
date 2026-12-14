package wm

// Keeping your own windows off the virtual monitor (15.12.2026: GIMP and a terminal opened on the
// invisible workspace "rh"). SetupVirt widens the X screen to the right; without a barrier the
// mouse pointer can move into that area, i3 then focuses "rh" (focus follows mouse), and every
// window opened afterwards lands there unseen.
//
// Two layers:
//   - Barrier: an XFixes pointer barrier at the right edge of the real monitors lets the pointer
//     move left but not right. It lives as long as the X connection of the process holding it.
//   - WatchVirt: a safety net that moves windows of other programs from "rh" back onto your
//     visible workspace and pulls the pointer back if it got there anyway (warp, other tools).

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"strconv"
	"sync"
	"time"

	"github.com/jezek/xgb"
	"github.com/jezek/xgb/xfixes"
	"github.com/jezek/xgb/xproto"
)

// NoiseClass: window class of the browser whose noise windows belong on the virtual monitor.
const NoiseClass = "Brave-browser"

// Barrier blocks the pointer at the right edge of the real monitors.
type Barrier struct {
	mu    sync.Mutex
	conn  *xgb.Conn
	root  xproto.Window
	id    xfixes.Barrier
	right int // first pixel column of the virtual area
}

// BlockVirt creates the barrier at the right edge of the real monitors. Needs the virtual
// monitor to exist (otherwise there is nothing to keep the pointer out of).
func BlockVirt() (*Barrier, error) {
	if os.Getenv("DISPLAY") == "" {
		return nil, errors.New("DISPLAY nicht gesetzt")
	}
	ms, err := monitors()
	if err != nil {
		return nil, err
	}
	right, bottom := realExtent(ms)
	height := bottom
	for _, m := range ms {
		if m.name == VirtOutput {
			height = max(height, m.y+m.h)
		}
	}
	if right == 0 || height == 0 {
		return nil, errors.New("kein echter Monitor gefunden")
	}
	c, err := xgb.NewConn()
	if err != nil {
		return nil, err
	}
	if err := xfixes.Init(c); err != nil {
		c.Close()
		return nil, fmt.Errorf("XFixes: %w", err)
	}
	// Pointer barriers need XFixes 5; the client has to announce the version first.
	v, err := xfixes.QueryVersion(c, 5, 0).Reply()
	if err != nil || v.MajorVersion < 5 {
		c.Close()
		return nil, errors.New("XFixes 5 (Zeigerbarrieren) fehlt")
	}
	id, err := xfixes.NewBarrierId(c)
	if err != nil {
		c.Close()
		return nil, err
	}
	root := xproto.Setup(c).DefaultScreen(c).Root
	// Vertical line at x = right over the whole height; permeable only towards negative x, so a
	// pointer that is already on the right can come back.
	if err := xfixes.CreatePointerBarrierChecked(c, id, root, uint16(right), 0, uint16(right), uint16(height),
		xfixes.BarrierDirectionsNegativeX, 0, nil).Check(); err != nil {
		c.Close()
		return nil, fmt.Errorf("Zeigerbarriere: %w", err)
	}
	return &Barrier{conn: c, root: root, id: id, right: right}, nil
}

// Close removes the barrier.
func (b *Barrier) Close() {
	if b == nil {
		return
	}
	b.mu.Lock()
	defer b.mu.Unlock()
	if b.conn != nil {
		_ = xfixes.DeletePointerBarrierChecked(b.conn, b.id).Check()
		b.conn.Close()
		b.conn = nil
	}
}

// PullBack moves the pointer back onto the real monitors if it is in the virtual area. Reports
// whether it did.
func (b *Barrier) PullBack() bool {
	if b == nil {
		return false
	}
	b.mu.Lock()
	defer b.mu.Unlock()
	if b.conn == nil {
		return false
	}
	p, err := xproto.QueryPointer(b.conn, b.root).Reply()
	if err != nil || int(p.RootX) < b.right {
		return false
	}
	_ = xproto.WarpPointerChecked(b.conn, 0, b.root, 0, 0, 0, 0, int16(b.right-2), p.RootY).Check()
	return true
}

// stray is a window on the virtual workspace that does not belong there.
type stray struct {
	con   int64
	class string
}

// strays finds windows of other programs on workspace VirtWorkspace. Browser windows stay: the
// noise windows are among them, and they cannot be told apart from your own browser windows here.
func strays(root node) []stray {
	var out []stray
	var walk func(n node, ws string)
	walk = func(n node, ws string) {
		if n.Type == "workspace" {
			ws = n.Name
		}
		if ws == VirtWorkspace && n.Window != nil && n.WindowProperties.Class != NoiseClass {
			out = append(out, stray{n.ID, n.WindowProperties.Class})
		}
		for _, c := range n.Nodes {
			walk(c, ws)
		}
		for _, c := range n.FloatingNodes {
			walk(c, ws)
		}
	}
	walk(root, "")
	return out
}

// target: the visible workspace on a real monitor (the focused one if it is real).
func target(ws []workspace) string {
	name := ""
	for _, w := range ws {
		if w.Output == VirtOutput || !w.Visible {
			continue
		}
		if w.Focused {
			return w.Name
		}
		if name == "" {
			name = w.Name
		}
	}
	return name
}

// RescueStrays moves windows of other programs from the virtual workspace onto your visible
// workspace and focuses them. Returns their classes.
func RescueStrays() []string {
	out, err := exec.Command("i3-msg", "-t", "get_tree").Output()
	if err != nil {
		return nil
	}
	var root node
	if json.Unmarshal(out, &root) != nil {
		return nil
	}
	ss := strays(root)
	if len(ss) == 0 {
		return nil
	}
	dest := target(workspaces())
	if dest == "" {
		return nil
	}
	var moved []string
	for _, s := range ss {
		sel := "[con_id=" + strconv.FormatInt(s.con, 10) + "]"
		if exec.Command("i3-msg", sel, "move container to workspace "+strconv.Quote(dest)).Run() == nil {
			moved = append(moved, s.class)
		}
	}
	if len(moved) > 0 {
		_ = exec.Command("i3-msg", "workspace "+strconv.Quote(dest)).Run()
		_ = exec.Command("i3-msg", "[con_id="+strconv.FormatInt(ss[len(ss)-1].con, 10)+"]", "focus").Run()
	}
	return moved
}

// WatchVirt runs the safety net until ctx ends: every interval it pulls the pointer back (if b is
// set) and rescues windows of other programs from the virtual workspace.
func WatchVirt(ctx context.Context, b *Barrier, interval time.Duration, logf func(string, ...any)) {
	t := time.NewTicker(interval)
	defer t.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-t.C:
		}
		if !VirtReady() {
			continue
		}
		if b.PullBack() {
			logf("Mauszeiger aus dem unsichtbaren Bereich zurückgeholt")
		}
		if moved := RescueStrays(); len(moved) > 0 {
			logf("%d fremde(s) Fenster vom unsichtbaren Monitor zurückgeholt (%v)", len(moved), moved)
		}
	}
}
