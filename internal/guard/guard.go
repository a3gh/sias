// Package guard ist der Ressourcen-Wächter v1 (Pflichtenheft F-S4, 7.2): Er meldet, wann sias
// keine Sitzung beginnen bzw. eine laufende beenden soll – Videocall (Mikrofon in Benutzung),
// Vollbild (Video, Spiel, Präsentation), hohe Systemlast, Akku fast leer – und wann es seltener
// surfen soll (Akkubetrieb).
package guard

import (
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"sync"
	"time"
)

// Grenzen.
const (
	MinBattery    = 30   // Prozent; darunter keine Sitzungen im Akkubetrieb
	BatteryFactor = 0.5  // Rate im Akkubetrieb
	LoadPerCPU    = 0.85 // 5-Minuten-Last je CPU, ab der pausiert wird
	cacheFor      = 10 * time.Second
)

// Check liest die Umgebung. Der Pfad-Präfix ist für Tests austauschbar.
type Check struct {
	Root string // "" = echtes System
	mu   sync.Mutex
	at   time.Time
	why  string
	fac  float64
}

// Blocked liefert einen Grund, warum jetzt nicht gesurft werden soll ("" = frei), und den
// Faktor für die Sitzungsrate. Ergebnisse werden kurz zwischengespeichert.
func (c *Check) Blocked() (string, float64) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if time.Since(c.at) < cacheFor && !c.at.IsZero() {
		return c.why, c.fac
	}
	c.why, c.fac = c.evaluate()
	c.at = time.Now()
	return c.why, c.fac
}

func (c *Check) evaluate() (string, float64) {
	if c.micInUse() {
		return "Mikrofon in Benutzung (Videocall?)", 0
	}
	if c.Root == "" && fullscreen() {
		return "Vollbild", 0
	}
	if l := c.load5(); l > LoadPerCPU*float64(runtime.NumCPU()) {
		return "hohe Systemlast", 0
	}
	onBat, capa := c.battery()
	if onBat {
		if capa >= 0 && capa < MinBattery {
			return "Akku unter " + strconv.Itoa(MinBattery) + " %", 0
		}
		return "", BatteryFactor
	}
	return "", 1
}

func (c *Check) path(p string) string { return filepath.Join(c.Root, p) }

// micInUse: ein ALSA-Aufnahmegerät läuft. PipeWire/PulseAudio geben ungenutzte Geräte nach
// wenigen Sekunden frei, eine laufende Aufnahme heißt also: jemand nutzt das Mikrofon.
func (c *Check) micInUse() bool {
	files, _ := filepath.Glob(c.path("/proc/asound/card*/pcm*c/sub*/status"))
	for _, f := range files {
		b, err := os.ReadFile(f)
		if err == nil && strings.Contains(string(b), "RUNNING") {
			return true
		}
	}
	return false
}

func (c *Check) load5() float64 {
	b, err := os.ReadFile(c.path("/proc/loadavg"))
	if err != nil {
		return 0
	}
	f := strings.Fields(string(b))
	if len(f) < 2 {
		return 0
	}
	v, _ := strconv.ParseFloat(f[1], 64)
	return v
}

// battery: Akkubetrieb (kein Netzteil online, Akku vorhanden) und Ladestand (-1 = unbekannt).
func (c *Check) battery() (bool, int) {
	dirs, _ := filepath.Glob(c.path("/sys/class/power_supply/*"))
	mains, haveMains, haveBat, capa := false, false, false, -1
	for _, d := range dirs {
		typ := readTrim(filepath.Join(d, "type"))
		switch typ {
		case "Mains", "USB":
			if typ == "Mains" {
				haveMains = true
			}
			if readTrim(filepath.Join(d, "online")) == "1" {
				mains = true
			}
		case "Battery":
			haveBat = true
			if v, err := strconv.Atoi(readTrim(filepath.Join(d, "capacity"))); err == nil {
				capa = v
			}
		}
	}
	if !haveBat || (!haveMains && mains) {
		return false, capa
	}
	return !mains, capa
}

func readTrim(p string) string {
	b, _ := os.ReadFile(p)
	return strings.TrimSpace(string(b))
}

// fullscreen: das fokussierte Fenster ist im Vollbild (i3).
func fullscreen() bool {
	out, err := exec.Command("i3-msg", "-t", "get_tree").Output()
	if err != nil {
		return false
	}
	var root map[string]any
	if json.Unmarshal(out, &root) != nil {
		return false
	}
	var walk func(n map[string]any) bool
	walk = func(n map[string]any) bool {
		if f, _ := n["focused"].(bool); f {
			m, _ := n["fullscreen_mode"].(float64)
			return m > 0
		}
		for _, k := range []string{"nodes", "floating_nodes"} {
			cs, _ := n[k].([]any)
			for _, ch := range cs {
				if m, ok := ch.(map[string]any); ok && walk(m) {
					return true
				}
			}
		}
		return false
	}
	return walk(root)
}
