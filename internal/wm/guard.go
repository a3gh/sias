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
//     visible workspace, and whole workspaces of yours that took the place of "rh" (17.12.2026)
//     onto a real monitor. It never moves the pointer (no input on your behalf, same line as the
//     ban on XTEST); if the pointer is in the area anyway it only notes that in the journal.
//     WatchVirt also follows monitor changes: a new real monitor to the right must not end up
//     behind the barrier.

import (
	"context"
	"errors"
	"fmt"
	"os"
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
	mu     sync.Mutex
	conn   *xgb.Conn
	root   xproto.Window
	id     xfixes.Barrier
	active bool
	right  int // x of the barrier = first pixel column of the virtual area
	height int
}

// barrierLine decides where the barrier goes for the monitor layout ms: at the right edge of the
// real monitors over the full height, as long as the virtual monitor lies completely to the right
// of them. ok false: no virtual monitor, or a real monitor reaches into its area (then a barrier
// would cut you off from your own screen).
func barrierLine(ms []monitor) (x, height int, ok bool) {
	right, bottom := realExtent(ms)
	var virt *monitor
	for i := range ms {
		if ms[i].name == VirtOutput() {
			virt = &ms[i]
		}
	}
	if right == 0 || virt == nil || virt.x < right {
		return 0, 0, false
	}
	return right, max(bottom, virt.y+virt.h), true
}

// BlockVirt opens an X connection and sets the barrier for the current layout.
func BlockVirt() (*Barrier, error) {
	if os.Getenv("DISPLAY") == "" {
		return nil, errors.New("DISPLAY nicht gesetzt")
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
	b := &Barrier{conn: c, root: xproto.Setup(c).DefaultScreen(c).Root}
	if _, err := b.Refresh(); err != nil {
		b.Close()
		return nil, err
	}
	return b, nil
}

// Refresh moves the barrier to the current monitor layout (or lifts it, see barrierLine).
// Reports what changed ("" = nothing).
func (b *Barrier) Refresh() (string, error) {
	if b == nil {
		return "", nil
	}
	ms, err := monitors()
	if err != nil {
		return "", err
	}
	x, h, ok := barrierLine(ms)
	b.mu.Lock()
	defer b.mu.Unlock()
	if b.conn == nil || (b.active == ok && (!ok || x == b.right && h == b.height)) {
		return "", nil
	}
	if b.active {
		_ = xfixes.DeletePointerBarrierChecked(b.conn, b.id).Check()
		b.active = false
	}
	if !ok {
		return "Mausgrenze aufgehoben (Monitore geändert, kein freier Bereich rechts)", nil
	}
	id, err := xfixes.NewBarrierId(b.conn)
	if err != nil {
		return "", err
	}
	// Vertical line over the whole height; permeable only towards negative x, so a pointer that
	// is already on the right can come back.
	if err := xfixes.CreatePointerBarrierChecked(b.conn, id, b.root, uint16(x), 0, uint16(x), uint16(h),
		xfixes.BarrierDirectionsNegativeX, 0, nil).Check(); err != nil {
		return "", fmt.Errorf("Zeigerbarriere: %w", err)
	}
	b.id, b.active, b.right, b.height = id, true, x, h
	return fmt.Sprintf("Mausgrenze bei x=%d", x), nil
}

// Close removes the barrier.
func (b *Barrier) Close() {
	if b == nil {
		return
	}
	b.mu.Lock()
	defer b.mu.Unlock()
	if b.conn != nil {
		if b.active {
			_ = xfixes.DeletePointerBarrierChecked(b.conn, b.id).Check()
		}
		b.conn.Close()
		b.conn = nil
	}
}

// PointerInside reports whether the pointer is in the virtual area. Read only: sias never moves it.
func (b *Barrier) PointerInside() bool {
	if b == nil {
		return false
	}
	b.mu.Lock()
	defer b.mu.Unlock()
	if b.conn == nil || !b.active {
		return false
	}
	p, err := xproto.QueryPointer(b.conn, b.root).Reply()
	return err == nil && int(p.RootX) >= b.right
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
		if ws == VirtWorkspace() && n.Window != nil && n.WindowProperties.Class != NoiseClass {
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
		if w.Output == VirtOutput() || !w.Visible {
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
	root, err := mgr.Tree()
	if err != nil {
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
		if mgr.Command(sel, "move container to workspace "+strconv.Quote(dest)) == nil {
			moved = append(moved, s.class)
		}
	}
	if len(moved) > 0 {
		_ = mgr.Command("workspace " + strconv.Quote(dest))
		_ = mgr.Command("[con_id="+strconv.FormatInt(ss[len(ss)-1].con, 10)+"]", "focus")
	}
	return moved
}

// WatchVirt runs the safety net until ctx ends: every interval it follows monitor changes with the
// barrier (if b is set), notes a pointer in the virtual area and rescues windows of other
// programs from the virtual workspace.
func WatchVirt(ctx context.Context, b *Barrier, interval time.Duration, logf func(string, ...any)) {
	t := time.NewTicker(interval)
	defer t.Stop()
	inside := false
	offScreen := 0 // ticks in a row with the virtual monitor off the screen
	for {
		select {
		case <-ctx.Done():
			return
		case <-t.C:
		}
		// Repair only when the layout has been stable for two ticks, so as not to work against a
		// tool that is just setting up the monitors.
		if ms, err := monitors(); err == nil {
			if sw, sh, err := disp.Screen(); err == nil {
				if move, grow, _, _ := virtRepair(ms, sw, sh); move || grow {
					offScreen++
				} else {
					offScreen = 0
				}
			}
		}
		if offScreen >= 2 {
			offScreen = 0
			if what, err := RepairVirt(); err != nil {
				logf("Virtueller Monitor: %v", err)
			} else if what != "" {
				logf("%s", what)
			}
		}
		// Foreign workspaces first and regardless of VirtReady: when one of yours takes the place of
		// VirtWorkspace, the virtual monitor is no longer "ready", and the guard must not look away
		// then (17.12.2026).
		if moved := evictForeign(); len(moved) > 0 {
			logf("Workspace(s) %v vom unsichtbaren Monitor auf deinen Bildschirm zurückgeholt", moved)
		}
		if !VirtReady() && virtPresent() {
			claimVirt()
		}
		if !VirtReady() {
			continue
		}
		if what, err := b.Refresh(); err != nil {
			logf("Mausgrenze: %v", err)
		} else if what != "" {
			logf("%s", what)
		}
		if now := b.PointerInside(); now != inside {
			inside = now
			if now {
				logf("Mauszeiger im unsichtbaren Bereich (nach links kommt er zurück)")
			}
		}
		if moved := RescueStrays(); len(moved) > 0 {
			logf("%d fremde(s) Fenster vom unsichtbaren Monitor zurückgeholt (%v)", len(moved), moved)
		}
	}
}

// foreign: workspaces with windows on the virtual monitor other than VirtWorkspace. Numbered
// ones are reachable with $mod+N, so everything you open there disappears from view (17.12.2026:
// workspaces 3 and 6). Empty ones are i3's placeholders and become VirtWorkspace (claimVirt).
func foreign(ws []workspace, full func(string) bool) []string {
	var out []string
	for _, w := range ws {
		if w.Output == VirtOutput() && w.Name != VirtWorkspace() && full(w.Name) {
			out = append(out, w.Name)
		}
	}
	return out
}

// realOutput: the output you are working on (that of the focused workspace, if it is real),
// otherwise any real output with a visible workspace.
func realOutput(ws []workspace) string {
	out := ""
	for _, w := range ws {
		if w.Output == VirtOutput() || !w.Visible {
			continue
		}
		if w.Focused {
			return w.Output
		}
		if out == "" {
			out = w.Output
		}
	}
	return out
}

// evictForeign moves foreign workspaces (with all windows on them) from the virtual monitor to a
// real one. If one of them had the focus it stays shown, otherwise your view is restored.
// Returns the names moved.
func evictForeign() []string {
	ws := workspaces()
	names := foreign(ws, hasWindows)
	if len(names) == 0 {
		return nil
	}
	out := realOutput(ws)
	if out == "" {
		return nil
	}
	focus := ""
	for _, w := range ws {
		if w.Focused {
			focus = w.Name
		}
	}
	var moved []string
	keep := false
	for _, n := range names {
		if mgr.Command("workspace "+strconv.Quote(n)+"; move workspace to output "+strconv.Quote(out)) == nil {
			moved = append(moved, n)
			keep = keep || n == focus
		}
	}
	if len(moved) > 0 && !keep && focus != "" {
		_ = mgr.Command("workspace " + strconv.Quote(focus))
	}
	return moved
}

// virtPresent reports whether the virtual monitor exists.
func virtPresent() bool {
	ms, err := monitors()
	if err != nil {
		return false
	}
	for _, m := range ms {
		if m.name == VirtOutput() {
			return true
		}
	}
	return false
}

// virtRepair: what has to happen so that the virtual monitor lies on the screen again, to the right
// of the real monitors (16.12.2026: a monitor change shrank the X screen to the real monitors;
// the virtual monitor lay outside, its windows counted as hidden and were throttled). move: the
// real monitors now reach into or end before its place; grow: the screen is too small.
func virtRepair(ms []monitor, sw, sh int) (move, grow bool, fbW, fbH int) {
	right, bottom := realExtent(ms)
	for _, m := range ms {
		if m.name != VirtOutput() || right == 0 {
			continue
		}
		move = m.x != right
		fbW, fbH = right+m.w, max(bottom, m.h)
		grow = sw < fbW || sh < fbH
		return
	}
	return false, false, 0, 0
}

// RepairVirt puts the virtual monitor back onto the screen after a monitor change. Returns what
// it did ("" = nothing needed).
func RepairVirt() (string, error) {
	ms, err := monitors()
	if err != nil {
		return "", err
	}
	sw, sh, err := disp.Screen()
	if err != nil {
		return "", err
	}
	move, grow, fbW, fbH := virtRepair(ms, sw, sh)
	if !move && !grow {
		return "", nil
	}
	right, _ := realExtent(ms)
	var w, h int
	for _, m := range ms {
		if m.name == VirtOutput() {
			w, h = m.w, m.h
		}
	}
	if grow {
		if err := disp.Framebuffer(fbW, fbH); err != nil {
			return "", err
		}
	}
	if move {
		if err := disp.RemoveMonitor(VirtOutput()); err != nil {
			return "", err
		}
		if err := disp.AddMonitor(VirtOutput(), w, h, right); err != nil {
			return "", err
		}
	}
	return fmt.Sprintf("Virtueller Monitor wieder auf dem Bildschirm (Fläche %dx%d, Monitor bei x=%d)", fbW, fbH, right), nil
}
