// Package activity erkennt, ob du gerade am Rechner bist (Pflichtenheft F-K5): Leerlaufzeit
// über die X11-Erweiterung MIT-SCREEN-SAVER, Bildschirmsperre über logind (LockedHint).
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

	"sias/internal/vorgaben"
)

// IdleLimit: Wer länger keine Eingabe gemacht hat, gilt als abwesend.
const IdleLimit = vorgaben.IdleLimit

// Monitor fragt den X-Server ab; die Verbindung bleibt offen.
type Monitor struct {
	mu   sync.Mutex
	conn *xgb.Conn
	root xproto.Window
}

// Open verbindet sich mit $DISPLAY.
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

// Close trennt die Verbindung.
func (m *Monitor) Close() {
	if m != nil && m.conn != nil {
		m.conn.Close()
	}
}

// Idle liefert die Zeit seit der letzten Tastatur- oder Mauseingabe.
func (m *Monitor) Idle() (time.Duration, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	r, err := screensaver.QueryInfo(m.conn, xproto.Drawable(m.root)).Reply()
	if err != nil {
		return 0, err
	}
	return time.Duration(r.MsSinceUserInput) * time.Millisecond, nil
}

// Locked meldet, ob die Sitzung gesperrt ist (logind). Unbekannt gilt als nicht gesperrt.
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

// UserActive: nicht gesperrt und Eingabe innerhalb von IdleLimit. Fehler gelten als „abwesend“.
// Entscheidet, ob eine Sitzung beginnt.
func (m *Monitor) UserActive() bool { return m.present(IdleLimit) }

// StillThere: Eine laufende Sitzung endet erst nach NachIdle ohne Eingabe; die Sperre beendet
// sie sofort. Wer liest oder ein Video sieht, tippt minutenlang nichts: Mit 5 min endeten
// Sitzungen im Median nach 15 statt nach geplanten 31 min (13.12.2026).
func (m *Monitor) StillThere() bool { return m.present(NachIdle) }

// NachIdle: so lange darf eine laufende Sitzung ohne deine Eingabe weiterlaufen.
const NachIdle = vorgaben.NachIdle

func (m *Monitor) present(limit time.Duration) bool {
	if m == nil {
		return false
	}
	locked := Locked()
	d, err := m.Idle()
	return Present(locked, d, err, limit)
}

// Present: nicht gesperrt und letzte Eingabe vor weniger als limit; Fehler gelten als abwesend.
func Present(locked bool, idle time.Duration, err error, limit time.Duration) bool {
	return !locked && err == nil && idle < limit
}
