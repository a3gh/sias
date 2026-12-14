package activity

import (
	"errors"
	"os"
	"testing"
	"time"
)

// Runs only with an X display.
func TestIdle(t *testing.T) {
	if os.Getenv("DISPLAY") == "" {
		t.Skip("kein DISPLAY")
	}
	m, err := Open()
	if err != nil {
		t.Fatal(err)
	}
	defer m.Close()
	d, err := m.Idle()
	if err != nil {
		t.Fatal(err)
	}
	t.Logf("Leerlauf %v, gesperrt %v, aktiv %v", d, Locked(), m.UserActive())
}

// A running session survives reading pauses up to AfterIdle, never the lock.
func TestPresent(t *testing.T) {
	for _, c := range []struct {
		locked bool
		idle   time.Duration
		err    error
		limit  time.Duration
		want   bool
	}{
		{false, 2 * time.Minute, nil, IdleLimit, true},
		{false, 8 * time.Minute, nil, IdleLimit, false}, // no start after 8 min without input
		{false, 8 * time.Minute, nil, AfterIdle, true},  // running session continues
		{false, 16 * time.Minute, nil, AfterIdle, false},
		{true, 0, nil, AfterIdle, false}, // locked: stop at once
		{false, 0, errors.New("X weg"), AfterIdle, false},
	} {
		if got := Present(c.locked, c.idle, c.err, c.limit); got != c.want {
			t.Errorf("Present(%v, %v, %v, %v) = %v", c.locked, c.idle, c.err, c.limit, got)
		}
	}
	if AfterIdle <= IdleLimit {
		t.Fatal("Nachfrist kürzer als die Startgrenze")
	}
}
