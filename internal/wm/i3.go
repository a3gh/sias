// Package wm versteckt Rausch-Fenster unter i3 (Scratchpad), ohne den Fokus zu stehlen.
package wm

import (
	"encoding/json"
	"os/exec"
	"strconv"
)

type node struct {
	Window           *int64 `json:"window"`
	WindowProperties struct {
		Class string `json:"class"`
	} `json:"window_properties"`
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

// Placement legt fest, wohin neue Rausch-Fenster kommen.
type Placement string

const (
	Scratchpad Placement = "scratchpad" // unsichtbar, aber von X11 "unmapped" → Brave drosselt
	Offscreen  Placement = "offscreen"  // schwebend, auf allen Workspaces, außerhalb des Bildschirms
)

// HideNew verschiebt alle Fenster, die nicht in before enthalten sind und deren Klasse passt,
// in das i3-Scratchpad. Rückgabe: Anzahl versteckter Fenster.
func HideNew(before map[int64]string, class string, how Placement) (int, error) {
	now, err := Windows()
	if err != nil {
		return 0, err
	}
	n := 0
	for id, cl := range now {
		if _, old := before[id]; old || cl != class {
			continue
		}
		sel := "[id=" + strconv.FormatInt(id, 10) + "]"
		var err error
		switch how {
		case Offscreen:
			err = exec.Command("i3-msg", sel, "floating enable, sticky enable, resize set 1366 px 768 px, move position 20000 px 20000 px").Run()
		default:
			err = exec.Command("i3-msg", sel, "move", "scratchpad").Run()
		}
		if err == nil {
			n++
		}
	}
	return n, nil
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
