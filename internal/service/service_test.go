package service

import (
	"strings"
	"testing"
)

func TestUnit(t *testing.T) {
	u := Unit("/home/a b/bin/sias", "/home/a b/personas", "jonas")
	for _, want := range []string{
		`ExecStart="/home/a b/bin/sias" run -persona jonas`,
		`Environment="SIAS_PERSONAS=/home/a b/personas"`,
		"Restart=no",             // Kill-Switch: nie von selbst neu starten
		"KillMode=control-group", // alle Kindprozesse mit beenden
	} {
		if !strings.Contains(u, want) {
			t.Errorf("Unit ohne %q:\n%s", want, u)
		}
	}
	if strings.Contains(strings.ToLower(u), "noise") || strings.Contains(strings.ToLower(u), "rausch") {
		t.Error("Unit verrät den Zweck")
	}
}

func TestUnitMoved(t *testing.T) {
	u := Unit("/home/u/.local/lib/reading-helper/reading-helper", "", "")
	if !strings.Contains(u, `ExecStart="/home/u/.local/lib/reading-helper/reading-helper" run`+"\n") {
		t.Errorf("ExecStart falsch:\n%s", u)
	}
	for _, bad := range []string{"sias", "SIAS", "persona"} {
		if strings.Contains(u, bad) {
			t.Errorf("Unit nach dem Umzug nennt %q:\n%s", bad, u)
		}
	}
}
