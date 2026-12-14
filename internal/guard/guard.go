// Package guard is the resource guard v1 (spec F-S4, 7.2): it reports when sias should not
// start a session or should end a running one – video call (microphone in use), fullscreen
// (video, game, presentation), high system load, battery almost empty – and when it should
// browse less often (on battery).
package guard

import (
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"sias/internal/defaults"
	"strconv"
	"strings"
	"sync"
	"time"
)

const cacheFor = 10 * time.Second

// Limits: thresholds of the guard (config.toml, section [guard]).
type Limits struct {
	MinBattery    int     // percent; below this no sessions on battery
	BatteryFactor float64 // session rate on battery
	LoadPerCPU    float64 // 5-minute load per CPU from which to pause
}

// DefaultLimits: the built-in thresholds.
var DefaultLimits = Limits{defaults.MinBattery, defaults.BatteryFactor, defaults.LoadPerCPU}

// Check reads the environment. The path prefix can be swapped for tests.
type Check struct {
	Root   string // "" = real system
	limits *Limits
	mu     sync.Mutex
	at     time.Time
	why    string
	fac    float64
}

// Blocked returns a reason why no browsing should happen now ("" = free) and the factor for the
// session rate. Results are cached briefly.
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

// SetLimits replaces the thresholds (nil = DefaultLimits) and drops the cached result.
func (c *Check) SetLimits(l *Limits) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if l == nil && c.limits == nil || l != nil && c.limits != nil && *l == *c.limits {
		return
	}
	c.limits = l
	c.at = time.Time{}
}

func (c *Check) evaluate() (string, float64) {
	lim := DefaultLimits
	if c.limits != nil {
		lim = *c.limits
	}
	if c.micInUse() {
		return "Mikrofon in Benutzung (Videocall?)", 0
	}
	if c.Root == "" && fullscreen() {
		return "Vollbild", 0
	}
	if l := c.load5(); l > lim.LoadPerCPU*float64(runtime.NumCPU()) {
		return "hohe Systemlast", 0
	}
	onBat, capa := c.battery()
	if onBat {
		if capa >= 0 && capa < lim.MinBattery {
			return "Akku unter " + strconv.Itoa(lim.MinBattery) + " %", 0
		}
		return "", lim.BatteryFactor
	}
	return "", 1
}

func (c *Check) path(p string) string { return filepath.Join(c.Root, p) }

// micInUse: an ALSA capture device is running. PipeWire/PulseAudio release unused devices
// after a few seconds, so a running capture means: someone is using the microphone.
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

// battery: on battery (no power supply online, battery present) and charge level
// (-1 = unknown).
func (c *Check) battery() (bool, int) {
	dirs, _ := filepath.Glob(c.path("/sys/class/power_supply/*"))
	mains, haveMains, haveBat, capa := false, false, false, -1
	for _, d := range dirs {
		kind := readTrim(filepath.Join(d, "type"))
		switch kind {
		case "Mains", "USB":
			if kind == "Mains" {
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

// fullscreen: the focused window is fullscreen (i3).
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
