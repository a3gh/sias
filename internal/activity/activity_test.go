package activity

import (
	"os"
	"testing"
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
