// Package service richtet sias als systemd-User-Dienst ein (Pflichtenheft F-U7).
//
// Restart=no: Nach „sias kill“ (notfalls SIGKILL) darf systemd den Dienst nicht wiederbeleben
// (F-U2). Der Dienst wird nicht über systemd aktiviert, sondern beim Anmelden aus der
// i3-Konfiguration gestartet, nachdem DISPLAY und XAUTHORITY an systemd übergeben wurden; ohne
// sie erreicht der Daemon weder i3 noch den X-Server. Ist sias AUS, beendet sich der Daemon
// sofort von selbst.
package service

import (
	"bytes"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"

	"sias/internal/state"
)

// UnitPath liefert ~/.config/systemd/user/sias.service.
func UnitPath() (string, error) {
	cfg, err := os.UserConfigDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(cfg, "systemd", "user", state.ServiceUnit()), nil
}

// Unit erzeugt die Unit-Datei.
//
// Nach dem Umzug (P3) ohne Persona und ohne SIAS_PERSONAS: Kommandozeile und Umgebung des
// Prozesses sieht jedes Programm mit Nutzerrechten; die Persona steht im Zustand, die Personas im
// Datenordner.
func Unit(exe, personaDir, personaID string) string {
	q := func(s string) string { return `"` + strings.ReplaceAll(s, `"`, `\"`) + `"` }
	start := q(exe) + " run"
	if personaID != "" {
		start += " -persona " + personaID
	}
	env := ""
	if personaDir != "" {
		env = fmt.Sprintf("Environment=\"SIAS_PERSONAS=%s\"\n", personaDir)
	}
	return fmt.Sprintf(`[Unit]
Description=Reading helper
After=graphical-session.target

[Service]
Type=simple
ExecStart=%s
%sRestart=no
KillMode=control-group
TimeoutStopSec=10
Nice=10
`, start, env)
}

// Install schreibt die Unit und lädt systemd neu. Rückgabe: Pfad der Unit.
func Install(exe, personaDir, personaID string) (string, error) {
	p, err := UnitPath()
	if err != nil {
		return "", err
	}
	if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
		return "", err
	}
	if err := os.WriteFile(p, []byte(Unit(exe, personaDir, personaID)), 0o644); err != nil {
		return "", err
	}
	if out, err := exec.Command("systemctl", "--user", "daemon-reload").CombinedOutput(); err != nil {
		return p, fmt.Errorf("systemctl daemon-reload: %v: %s", err, bytes.TrimSpace(out))
	}
	// Für die laufende Sitzung schon jetzt; dauerhaft über die i3-Konfiguration.
	_ = exec.Command("systemctl", "--user", "import-environment", "DISPLAY", "XAUTHORITY").Run()
	return p, nil
}

// Uninstall stoppt den Dienst und entfernt die Unit.
func Uninstall() error {
	_ = exec.Command("systemctl", "--user", "stop", state.ServiceUnit()).Run()
	p, err := UnitPath()
	if err != nil {
		return err
	}
	if err := os.Remove(p); err != nil && !os.IsNotExist(err) {
		return err
	}
	return exec.Command("systemctl", "--user", "daemon-reload").Run()
}

// Installed meldet, ob die Unit existiert.
func Installed() bool {
	p, err := UnitPath()
	if err != nil {
		return false
	}
	_, err = os.Stat(p)
	return err == nil
}

// Start startet den Dienst (bei sias enable).
func Start() error {
	out, err := exec.Command("systemctl", "--user", "start", state.ServiceUnit()).CombinedOutput()
	if err != nil {
		return fmt.Errorf("systemctl start: %v: %s", err, bytes.TrimSpace(out))
	}
	return nil
}

// Active meldet den systemd-Zustand (active, inactive, failed …).
func Active() string {
	out, _ := exec.Command("systemctl", "--user", "is-active", state.ServiceUnit()).Output()
	return strings.TrimSpace(string(out))
}

// StartCmd übergibt DISPLAY/XAUTHORITY an systemd und startet den Dienst (beim Anmelden aus i3).
func StartCmd() string {
	return "systemctl --user import-environment DISPLAY XAUTHORITY && systemctl --user start " + state.ServiceUnit()
}
