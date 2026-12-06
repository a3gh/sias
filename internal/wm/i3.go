// Package wm versteckt Rausch-Fenster unter i3 (Scratchpad), ohne den Fokus zu stehlen.
package wm

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"strconv"
	"strings"
)

type node struct {
	Window           *int64 `json:"window"`
	WindowProperties struct {
		Class string `json:"class"`
	} `json:"window_properties"`
	Name          string `json:"name"`
	Focused       bool   `json:"focused"`
	Nodes         []node `json:"nodes"`
	FloatingNodes []node `json:"floating_nodes"`
}

// Available meldet, ob i3 erreichbar ist.
func Available() bool {
	return exec.Command("i3-msg", "-t", "get_version").Run() == nil
}

// Windows liefert alle X-Fenster-IDs mit ihrer Klasse.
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

// RuleInstalled prüft, ob die i3-Regel für Rausch-Fenster in der Konfiguration steht.
func RuleInstalled(configPath, title string) bool {
	b, err := os.ReadFile(configPath)
	if err != nil {
		return false
	}
	return strings.Contains(string(b), `title="^`+title+`"] move scratchpad`) &&
		strings.Contains(string(b), `no_focus [class="Brave-browser" title="^`+title+`"]`)
}

// NewIDs liefert die Fenster aus now, die in before fehlen und die Klasse haben.
func NewIDs(before, now map[int64]string, class string) []int64 {
	var ids []int64
	for id, cl := range now {
		if _, old := before[id]; !old && cl == class {
			ids = append(ids, id)
		}
	}
	return ids
}

// Show holt Fenster aus dem Scratchpad auf den aktuellen Workspace (gekachelt).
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

// KillNewParks schließt Fenster, die seit before neu sind und noch den Park-Titel tragen
// (Startfenster, die eine abgebrochene Sitzung zurückgelassen hat).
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

// FocusBack gibt den Fokus an das zuvor fokussierte Fenster zurück.
func FocusBack(id int64) {
	if id == 0 {
		return
	}
	_ = exec.Command("i3-msg", "[id="+strconv.FormatInt(id, 10)+"]", "focus").Run()
}

// Focused liefert das aktuell fokussierte Fenster.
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

// VirtOutput ist der Name des virtuellen Monitors (xrandr --setmonitor) außerhalb des sichtbaren
// Bereichs; VirtWorkspace der i3-Workspace darauf.
const (
	VirtOutput    = "sias-virt"
	VirtWorkspace = "sias"
)

// VirtReady meldet, ob der Workspace VirtWorkspace existiert und auf VirtOutput liegt. Nur dann
// dürfen Rausch-Fenster dorthin – sonst würde i3 den Workspace auf deinem Bildschirm anlegen.
func VirtReady() bool {
	out, err := exec.Command("i3-msg", "-t", "get_workspaces").Output()
	if err != nil {
		return false
	}
	var ws []struct {
		Name   string `json:"name"`
		Output string `json:"output"`
	}
	if json.Unmarshal(out, &ws) != nil {
		return false
	}
	for _, w := range ws {
		if w.Name == VirtWorkspace {
			return w.Output == VirtOutput
		}
	}
	return false
}

// MoveToVirt legt Fenster (aus dem Scratchpad) gekachelt auf den virtuellen Workspace.
func MoveToVirt(ids []int64) int {
	if !VirtReady() {
		return 0
	}
	n := 0
	for _, id := range ids {
		sel := "[id=" + strconv.FormatInt(id, 10) + "]"
		if exec.Command("i3-msg", sel, "move container to workspace "+VirtWorkspace+", floating disable").Run() == nil {
			n++
		}
	}
	return n
}

// Größe des virtuellen Monitors.
const virtW, virtH = 1366, 768

// SetupVirt legt den virtuellen Monitor rechts neben allen echten Monitoren an und den
// Workspace VirtWorkspace darauf (Ergebnis P0: dort gilt das Fenster als sichtbar und wird nicht
// gedrosselt; der Mauszeiger erreicht die Fläche nicht). Ist alles schon da, passiert nichts.
// Rückgabe: true, wenn etwas angelegt wurde.
func SetupVirt() (bool, error) {
	if VirtReady() {
		return false, nil
	}
	out, err := exec.Command("xrandr", "--listmonitors").Output()
	if err != nil {
		return false, fmt.Errorf("xrandr: %w", err)
	}
	right, height, primary, haveVirt := 0, 0, "", false
	for _, line := range strings.Split(string(out), "\n")[1:] {
		f := strings.Fields(line)
		if len(f) < 3 {
			continue
		}
		name := strings.TrimLeft(f[1], "+*")
		if name == VirtOutput {
			haveVirt = true
			continue
		}
		var w, wmm, h, hmm, x, y int
		if _, err := fmt.Sscanf(f[2], "%d/%dx%d/%d+%d+%d", &w, &wmm, &h, &hmm, &x, &y); err != nil {
			continue
		}
		right = max(right, x+w)
		height = max(height, y+h)
		if primary == "" || strings.HasPrefix(f[1], "+*") {
			primary = f[len(f)-1]
		}
	}
	if right == 0 {
		return false, errors.New("kein echter Monitor gefunden")
	}
	if !haveVirt {
		fb := fmt.Sprintf("%dx%d", right+virtW, max(height, virtH))
		if out, err := exec.Command("xrandr", "--fb", fb).CombinedOutput(); err != nil {
			return false, fmt.Errorf("xrandr --fb %s: %v: %s", fb, err, strings.TrimSpace(string(out)))
		}
		geo := fmt.Sprintf("%d/1x%d/1+%d+0", virtW, virtH, right)
		if out, err := exec.Command("xrandr", "--setmonitor", VirtOutput, geo, "none").CombinedOutput(); err != nil {
			return false, fmt.Errorf("xrandr --setmonitor: %v: %s", err, strings.TrimSpace(string(out)))
		}
	}
	// Workspace auf dem virtuellen Monitor anlegen, Fokus zurück auf den echten Monitor.
	cmd := "focus output " + VirtOutput + ", workspace " + VirtWorkspace + ", focus output " + primary
	if out, err := exec.Command("i3-msg", cmd).CombinedOutput(); err != nil {
		return false, fmt.Errorf("i3-msg: %v: %s", err, strings.TrimSpace(string(out)))
	}
	if !VirtReady() {
		return false, fmt.Errorf("Workspace %q liegt nach dem Anlegen nicht auf %q", VirtWorkspace, VirtOutput)
	}
	return true, nil
}
