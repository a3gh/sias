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
	"time"
)

type node struct {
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
	VirtOutput    = "rh-virt"
	VirtWorkspace = "rh"
)

// VirtReady meldet, ob der Workspace VirtWorkspace auf VirtOutput liegt und dort sichtbar ist
// (sonst wären die Fenster darauf verdeckt und gedrosselt). Nur dann
// dürfen Rausch-Fenster dorthin – sonst würde i3 den Workspace auf deinem Bildschirm anlegen.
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
		if w.Name == VirtWorkspace {
			return w.Output == VirtOutput && w.Visible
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

type monitor struct {
	name       string
	x, y, w, h int
}

// monitors liest `xrandr --listmonitors`.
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

// realExtent: rechte und untere Kante aller echten Monitore.
func realExtent(ms []monitor) (right, bottom int) {
	for _, m := range ms {
		if m.name != VirtOutput {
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

// wsEmpty meldet, ob der Workspace name keine Fenster hat.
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

// freeNumber: die kleinste Workspace-Nummer, die es noch nicht gibt (wie i3 sie selbst vergäbe).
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

// SetupVirt legt den virtuellen Monitor rechts neben allen echten Monitoren an und den
// Workspace VirtWorkspace darauf (Ergebnis P0: dort gilt das Fenster als sichtbar und wird nicht
// gedrosselt; der Mauszeiger erreicht die Fläche nicht). Der Fokus bleibt, wo er ist: i3 legt
// auf dem neuen Ausgang selbst einen Workspace an, der nur umbenannt wird.
// Die i3-Bar muss auf die echten Ausgänge beschränkt sein (output/tray_output), sonst landet
// z. B. das Tray auf dem virtuellen Monitor. Rückgabe: true, wenn etwas angelegt wurde.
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
		haveVirt = haveVirt || m.name == VirtOutput
	}
	if !haveVirt {
		fb := fmt.Sprintf("%dx%d", right+virtW, max(bottom, virtH))
		if out, err := exec.Command("xrandr", "--fb", fb).CombinedOutput(); err != nil {
			return false, fmt.Errorf("xrandr --fb %s: %v: %s", fb, err, strings.TrimSpace(string(out)))
		}
		geo := fmt.Sprintf("%d/1x%d/1+%d+0", virtW, virtH, right)
		if out, err := exec.Command("xrandr", "--setmonitor", VirtOutput, geo, "none").CombinedOutput(); err != nil {
			return false, fmt.Errorf("xrandr --setmonitor: %v: %s", err, strings.TrimSpace(string(out)))
		}
	}
	for i := 0; i < 30 && !VirtReady(); i++ {
		var onVirt string
		exists := false
		for _, w := range workspaces() {
			if w.Output == VirtOutput && w.Visible {
				onVirt = w.Name
			}
			exists = exists || w.Name == VirtWorkspace
		}
		switch {
		case onVirt == "" || onVirt == VirtWorkspace:
			// i3 hat den Ausgang noch nicht übernommen bzw. gleich fertig
		case exists && strayVisible(VirtWorkspace):
			// „rh“ liegt leer und sichtbar auf einem echten Monitor (nach einem Abbau, 11.12.2026):
			// dort verschwindet es nie von selbst. Es bekommt eine freie Nummer wie jeder neue
			// Workspace, danach kann der auf dem virtuellen Monitor „rh“ heißen.
			_ = exec.Command("i3-msg", "rename workspace "+strconv.Quote(VirtWorkspace)+" to "+strconv.Quote(freeNumber(workspaces()))).Run()
		case exists:
			// Workspace „sias“ gibt es schon (z. B. mit zurückgebliebenen Fenstern), aber nicht
			// sichtbar auf dem virtuellen Monitor: Fenster auf den dort sichtbaren Workspace
			// verschieben; der leere alte verschwindet, danach wird umbenannt.
			_ = exec.Command("i3-msg", `[workspace="^`+VirtWorkspace+`$"]`, "move container to workspace "+strconv.Quote(onVirt)).Run()
		default:
			_ = exec.Command("i3-msg", "rename workspace "+strconv.Quote(onVirt)+" to "+VirtWorkspace).Run()
		}
		time.Sleep(100 * time.Millisecond)
	}
	if !VirtReady() {
		return true, fmt.Errorf("Workspace %q liegt nach dem Anlegen nicht auf %q", VirtWorkspace, VirtOutput)
	}
	return true, nil
}

// TeardownVirt entfernt den virtuellen Monitor und stellt die Bildschirmfläche der echten
// Monitore wieder her. Fenster darauf wandern zu i3 auf einen echten Monitor (Workspace „sias“).
// Rückgabe: true, wenn etwas entfernt wurde.
func TeardownVirt() (bool, error) {
	ms, err := monitors()
	if err != nil {
		return false, err
	}
	have := false
	for _, m := range ms {
		have = have || m.name == VirtOutput
	}
	if !have {
		return false, nil
	}
	// Was auf den echten Monitoren zu sehen ist und wo der Fokus liegt, merken: Beim Entfernen des
	// Ausgangs schiebt i3 dessen Workspace „rh“ auf einen echten Monitor, wo er sichtbar werden und
	// den Fokus bekommen kann (11.12.2026: leeres „rh“ statt deines Workspaces).
	var shown []string
	focus := ""
	for _, w := range workspaces() {
		if w.Output != VirtOutput && w.Visible {
			shown = append(shown, w.Name)
		}
		if w.Output != VirtOutput && w.Focused {
			focus = w.Name
		}
	}
	defer func() {
		changed := false
		for _, w := range workspaces() {
			if w.Visible && w.Name == VirtWorkspace {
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
	if out, err := exec.Command("xrandr", "--delmonitor", VirtOutput).CombinedOutput(); err != nil {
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

// strayVisible: Workspace name ist leer und sichtbar auf einem echten Monitor.
func strayVisible(name string) bool {
	for _, w := range workspaces() {
		if w.Name == name && w.Output != VirtOutput && w.Visible {
			return wsEmpty(name)
		}
	}
	return false
}
