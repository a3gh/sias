package uptime

import (
	"math"
	"testing"
	"time"
)

func TestSlots(t *testing.T) {
	mo := time.Date(2026, 12, 7, 9, 30, 0, 0, time.Local) // Montag 9:30
	bs := []Boot{{mo, mo.Add(2 * time.Hour)}, {mo.Add(24 * time.Hour), mo.Add(25 * time.Hour)}}
	s := Slots(bs, mo.Add(-time.Hour), mo.Add(48*time.Hour))
	near := func(a, b float64) bool { return math.Abs(a-b) < 1e-9 }
	if !near(s[0][9], 0.5) || !near(s[0][10], 1) || !near(s[0][11], 0.5) || !near(s[1][9], 0.5) || !near(s[1][10], 0.5) {
		t.Fatalf("Slots: Mo %v Di %v", s[0][9:12], s[1][9:12])
	}
	// Begrenzung auf [von, bis)
	s = Slots(bs, mo.Add(time.Hour), mo.Add(90*time.Minute))
	if !near(s[0][10], 0.5) || !near(s[0][11], 0) {
		t.Fatalf("Begrenzung: %v", s[0][9:12])
	}
}
