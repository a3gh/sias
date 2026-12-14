package guard

import (
	"os"
	"path/filepath"
	"testing"
)

func write(t *testing.T, root, p, v string) {
	t.Helper()
	f := filepath.Join(root, p)
	if err := os.MkdirAll(filepath.Dir(f), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(f, []byte(v+"\n"), 0o644); err != nil {
		t.Fatal(err)
	}
}

func TestGuard(t *testing.T) {
	root := t.TempDir()
	write(t, root, "/proc/loadavg", "0.5 0.4 0.3 1/100 1")
	write(t, root, "/proc/asound/card0/pcm0c/sub0/status", "closed")
	write(t, root, "/sys/class/power_supply/ADP1/type", "Mains")
	write(t, root, "/sys/class/power_supply/ADP1/online", "1")
	write(t, root, "/sys/class/power_supply/BAT0/type", "Battery")
	write(t, root, "/sys/class/power_supply/BAT0/capacity", "80")
	check := func(wantBlocked bool, wantFac float64) {
		t.Helper()
		c := &Check{Root: root}
		why, fac := c.Blocked()
		if (why != "") != wantBlocked || fac != wantFac {
			t.Fatalf("Blocked = %q, %v; erwartet blockiert=%v, Faktor %v", why, fac, wantBlocked, wantFac)
		}
	}
	check(false, 1)
	write(t, root, "/sys/class/power_supply/ADP1/online", "0")
	check(false, DefaultLimits.BatteryFactor)
	write(t, root, "/sys/class/power_supply/BAT0/capacity", "20")
	check(true, 0)
	write(t, root, "/sys/class/power_supply/ADP1/online", "1")
	check(false, 1)
	write(t, root, "/proc/asound/card0/pcm0c/sub0/status", "state: RUNNING")
	check(true, 0)
	write(t, root, "/proc/asound/card0/pcm0c/sub0/status", "closed")
	write(t, root, "/proc/loadavg", "500 500 500 1/100 1")
	check(true, 0)
}
