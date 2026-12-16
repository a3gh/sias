package activity

import (
	"errors"
	"os"
	"strings"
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

type fakeIdle struct {
	d      time.Duration
	err    error
	closed bool
}

func (f *fakeIdle) Idle() (time.Duration, error) { return f.d, f.err }
func (f *fakeIdle) Close()                       { f.closed = true }

// The decision goes only through the IdleSource (and logind); a nil Monitor counts as away.
func TestIdleSource(t *testing.T) {
	t.Setenv("PATH", t.TempDir()) // no loginctl: not locked
	f := &fakeIdle{d: time.Minute}
	m := With(f)
	if !m.UserActive() || !m.StillThere() {
		t.Error("present after one minute")
	}
	f.d = IdleLimit + time.Second
	if m.UserActive() || !m.StillThere() {
		t.Error("after IdleLimit: no new session, running one continues")
	}
	f.err = errors.New("x")
	if m.StillThere() {
		t.Error("error counts as away")
	}
	m.Close()
	if !f.closed {
		t.Error("source not closed")
	}
	var none *Monitor
	if none.UserActive() || none.StillThere() {
		t.Error("nil monitor present")
	}
	none.Close()
	t.Setenv("DISPLAY", "")
	if _, err := Open(); err == nil || !strings.Contains(err.Error(), "DISPLAY nicht gesetzt") {
		t.Errorf("Open without DISPLAY: %v", err)
	}
}
