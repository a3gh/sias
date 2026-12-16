package wm

// Two layers, so that further window managers (Sway) and displays (Wayland) can be added
// without touching the callers (OPEN-SOURCE.md, step 3):
//   - Manager: the window manager's tree, workspaces and commands. i3 speaks it through i3-msg;
//     Sway uses the same protocol and command language through swaymsg.
//   - Display: the virtual monitor outside the visible area. Under X11 xrandr creates it; the
//     pointer barrier (guard.go, XFixes) also belongs to X11.
// Window IDs (int64) are handles of the Manager: under i3 the X window ID. The "class" is the
// window class (under Sway it would be app_id for native Wayland windows).

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"

	"sias/internal/guard"
)

// Manager talks to the window manager.
type Manager interface {
	Name() string
	Available() bool
	Tree() (node, error)
	Workspaces() ([]workspace, error)
	// Command runs a command; args as with i3-msg (optionally criteria, then the command).
	Command(args ...string) error
	// ConfigPath: the configuration file that holds the rule for noise windows.
	ConfigPath() string
}

// Display creates and removes the virtual monitor.
type Display interface {
	Monitors() ([]monitor, error)
	// Screen: current size of the whole screen.
	Screen() (w, h int, err error)
	// Framebuffer sets the size of the whole screen (all monitors).
	Framebuffer(w, h int) error
	AddMonitor(name string, w, h, x int) error
	RemoveMonitor(name string) error
}

// mgr and disp: the adapters in use. Only i3 and X11 exist; there is deliberately no detection
// yet (I3SOCK/SWAYSOCK are often missing in the service's environment).
var (
	mgr  Manager = i3{}
	disp Display = xrandr{}
)

func init() { guard.Fullscreen = Fullscreen }

// Fullscreen reports whether the focused window is fullscreen (guard: no session then).
func Fullscreen() bool {
	root, err := mgr.Tree()
	if err != nil {
		return false
	}
	var walk func(n node) bool
	walk = func(n node) bool {
		if n.Focused {
			return n.FullscreenMode > 0
		}
		for _, c := range n.Nodes {
			if walk(c) {
				return true
			}
		}
		for _, c := range n.FloatingNodes {
			if walk(c) {
				return true
			}
		}
		return false
	}
	return walk(root)
}

// ConfigPath: the window manager's configuration file (rule for noise windows).
func ConfigPath() string { return mgr.ConfigPath() }

// Names: names of monitors, outputs and workspaces (sias traces looks for "sias" in them).
func Names() []string {
	var out []string
	if ms, err := disp.Monitors(); err == nil {
		for _, m := range ms {
			out = append(out, m.name)
		}
	}
	for _, w := range workspaces() {
		out = append(out, w.Name, w.Output)
	}
	return out
}

// ManagerName: name of the window manager adapter in use.
func ManagerName() string { return mgr.Name() }

// i3 talks to i3 through i3-msg.
type i3 struct{}

func (i3) Name() string { return "i3" }

func (i3) Available() bool { return exec.Command("i3-msg", "-t", "get_version").Run() == nil }

func (i3) Tree() (node, error) {
	var root node
	out, err := exec.Command("i3-msg", "-t", "get_tree").Output()
	if err != nil {
		return root, err
	}
	err = json.Unmarshal(out, &root)
	return root, err
}

func (i3) Workspaces() ([]workspace, error) {
	out, err := exec.Command("i3-msg", "-t", "get_workspaces").Output()
	if err != nil {
		return nil, err
	}
	var ws []workspace
	err = json.Unmarshal(out, &ws)
	return ws, err
}

func (i3) Command(args ...string) error { return exec.Command("i3-msg", args...).Run() }

func (i3) ConfigPath() string {
	cfg, _ := os.UserConfigDir()
	return filepath.Join(cfg, "i3", "config")
}

// xrandr creates the virtual monitor under X11.
type xrandr struct{}

// Monitors reads `xrandr --listmonitors`.
func (xrandr) Monitors() ([]monitor, error) {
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

// Screen reads "current W x H" from xrandr --current (no new probing of the outputs).
func (xrandr) Screen() (w, h int, err error) {
	out, err := exec.Command("xrandr", "--current").Output()
	if err != nil {
		return 0, 0, fmt.Errorf("xrandr: %w", err)
	}
	first, _, _ := strings.Cut(string(out), "\n")
	_, cur, ok := strings.Cut(first, "current ")
	if !ok {
		return 0, 0, errors.New("xrandr: Bildschirmgröße nicht gefunden")
	}
	if _, err := fmt.Sscanf(cur, "%d x %d", &w, &h); err != nil {
		return 0, 0, fmt.Errorf("xrandr: Bildschirmgröße: %w", err)
	}
	return w, h, nil
}

func (xrandr) Framebuffer(w, h int) error {
	fb := fmt.Sprintf("%dx%d", w, h)
	if out, err := exec.Command("xrandr", "--fb", fb).CombinedOutput(); err != nil {
		return fmt.Errorf("xrandr --fb %s: %v: %s", fb, err, strings.TrimSpace(string(out)))
	}
	return nil
}

func (xrandr) AddMonitor(name string, w, h, x int) error {
	geo := fmt.Sprintf("%d/1x%d/1+%d+0", w, h, x)
	if out, err := exec.Command("xrandr", "--setmonitor", name, geo, "none").CombinedOutput(); err != nil {
		return fmt.Errorf("xrandr --setmonitor: %v: %s", err, strings.TrimSpace(string(out)))
	}
	return nil
}

func (xrandr) RemoveMonitor(name string) error {
	if out, err := exec.Command("xrandr", "--delmonitor", name).CombinedOutput(); err != nil {
		return fmt.Errorf("xrandr --delmonitor: %v: %s", err, strings.TrimSpace(string(out)))
	}
	return nil
}

// monitors: the monitors of the display in use.
func monitors() ([]monitor, error) { return disp.Monitors() }
