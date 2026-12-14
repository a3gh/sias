// Package activity detects whether you are at the computer (spec F-K5): idle time via the
// X11 extension MIT-SCREEN-SAVER, screen lock via logind (LockedHint).
package activity

import (
	"errors"
	"os"
	"os/exec"
	"strings"
	"sync"
	"time"

	"github.com/jezek/xgb"
	"github.com/jezek/xgb/screensaver"
	"github.com/jezek/xgb/xproto"

	"sias/internal/defaults"
)

// IdleLimit: whoever has made no input for longer counts as away.
const IdleLimit = defaults.IdleLimit

// Monitor queries the X server; the connection stays open.
type Monitor struct {
	mu   sync.Mutex
	conn *xgb.Conn
	root xproto.Window
}

// Open connects to $DISPLAY.
func Open() (*Monitor, error) {
	if os.Getenv("DISPLAY") == "" {
		return nil, errors.New("DISPLAY nicht gesetzt (Dienst: systemctl --user import-environment DISPLAY XAUTHORITY)")
	}
	c, err := xgb.NewConn()
	if err != nil {
		return nil, err
	}
	if err := screensaver.Init(c); err != nil {
		c.Close()
		return nil, err
	}
	return &Monitor{conn: c, root: xproto.Setup(c).DefaultScreen(c).Root}, nil
}

// Close closes the connection.
func (m *Monitor) Close() {
	if m != nil && m.conn != nil {
		m.conn.Close()
	}
}

// Idle returns the time since the last keyboard or mouse input.
func (m *Monitor) Idle() (time.Duration, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	r, err := screensaver.QueryInfo(m.conn, xproto.Drawable(m.root)).Reply()
	if err != nil {
		return 0, err
	}
	return time.Duration(r.MsSinceUserInput) * time.Millisecond, nil
}

// Locked reports whether the session is locked (logind). Unknown counts as not locked.
func Locked() bool {
	id := os.Getenv("XDG_SESSION_ID")
	args := []string{"show-session", "-p", "LockedHint", "--value"}
	if id != "" {
		args = append(args, id)
	} else {
		args = []string{"show-session", "auto", "-p", "LockedHint", "--value"}
	}
	out, err := exec.Command("loginctl", args...).Output()
	return err == nil && strings.TrimSpace(string(out)) == "yes"
}

// UserActive: not locked and input within IdleLimit. Errors count as "away".
// Decides whether a session starts.
func (m *Monitor) UserActive() bool { return m.present(IdleLimit) }

// StillThere: a running session only ends after AfterIdle without input; the lock ends it at
// once. Someone reading or watching a video types nothing for minutes: with 5 min, sessions
// ended after a median of 15 instead of the planned 31 min (13.12.2026).
func (m *Monitor) StillThere() bool { return m.present(AfterIdle) }

// AfterIdle: how long a running session may continue without your input.
const AfterIdle = defaults.AfterIdle

func (m *Monitor) present(limit time.Duration) bool {
	if m == nil {
		return false
	}
	locked := Locked()
	d, err := m.Idle()
	return Present(locked, d, err, limit)
}

// Present: not locked and last input less than limit ago; errors count as away.
func Present(locked bool, idle time.Duration, err error, limit time.Duration) bool {
	return !locked && err == nil && idle < limit
}
