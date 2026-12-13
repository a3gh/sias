package activity

import (
	"errors"
	"os"
	"testing"
	"time"
)

// Läuft nur mit X-Display.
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

// Eine laufende Sitzung übersteht Lesepausen bis NachIdle, die Sperre nie.
func TestPresent(t *testing.T) {
	for _, c := range []struct {
		locked bool
		idle   time.Duration
		err    error
		limit  time.Duration
		want   bool
	}{
		{false, 2 * time.Minute, nil, IdleLimit, true},
		{false, 8 * time.Minute, nil, IdleLimit, false}, // kein Start nach 8 min ohne Eingabe
		{false, 8 * time.Minute, nil, NachIdle, true},   // laufende Sitzung geht weiter
		{false, 16 * time.Minute, nil, NachIdle, false},
		{true, 0, nil, NachIdle, false}, // gesperrt: sofort Schluss
		{false, 0, errors.New("X weg"), NachIdle, false},
	} {
		if got := Present(c.locked, c.idle, c.err, c.limit); got != c.want {
			t.Errorf("Present(%v, %v, %v, %v) = %v", c.locked, c.idle, c.err, c.limit, got)
		}
	}
	if NachIdle <= IdleLimit {
		t.Fatal("Nachfrist kürzer als die Startgrenze")
	}
}
