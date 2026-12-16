// Package service sets sias up as a systemd user service (spec F-U7).
//
// Restart=no: after "sias kill" (SIGKILL if necessary) systemd must not revive the service
// (F-U2). The service is not activated via systemd but started at login from the i3
// configuration, after DISPLAY and XAUTHORITY were passed to systemd; without them the daemon
// reaches neither i3 nor the X server. If sias is OFF, the daemon exits by itself at once.
package service

import (
	"bytes"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"

	"sias/internal/identity"
	"sias/internal/state"
)

// UnitPath returns ~/.config/systemd/user/sias.service.
func UnitPath() (string, error) {
	cfg, err := os.UserConfigDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(cfg, "systemd", "user", state.ServiceUnit()), nil
}

// Unit generates the unit file.
//
// After the move (P3) without persona and without SIAS_PERSONAS: every program with user
// rights sees the process's command line and environment; the persona is in the state, the
// personas are in the data folder.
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
Description=%s
After=graphical-session.target

[Service]
Type=simple
ExecStart=%s
%sRestart=no
KillMode=control-group
TimeoutStopSec=10
Nice=10
`, description(), start, env)
}

// description: the extension's name, so that the unit fits the installation. With the default
// identity the text of older installations (unchanged unit file).
func description() string {
	id, _, _ := identity.Load() // fresh: the move may run in the process that created the identity
	if id.Key == identity.Default.Key {
		return "Reading helper"
	}
	return id.Name
}

// Install writes the unit and reloads systemd. Returns the path of the unit.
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
	// For the current session right away; permanently via the i3 configuration.
	_ = exec.Command("systemctl", "--user", "import-environment", "DISPLAY", "XAUTHORITY").Run()
	return p, nil
}

// Uninstall stops the service and removes the unit.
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

// Installed reports whether the unit exists.
func Installed() bool {
	p, err := UnitPath()
	if err != nil {
		return false
	}
	_, err = os.Stat(p)
	return err == nil
}

// Start starts the service (on sias enable).
func Start() error {
	out, err := exec.Command("systemctl", "--user", "start", state.ServiceUnit()).CombinedOutput()
	if err != nil {
		return fmt.Errorf("systemctl start: %v: %s", err, bytes.TrimSpace(out))
	}
	return nil
}

// Active reports the systemd state (active, inactive, failed …).
// ActiveUnit: the state of unit if it is running or about to ("active", "activating",
// "deactivating"), otherwise "".
func ActiveUnit(unit string) string {
	out, _ := exec.Command("systemctl", "--user", "is-active", unit).Output()
	switch s := strings.TrimSpace(string(out)); s {
	case "active", "activating", "deactivating":
		return s
	}
	return ""
}

func Active() string {
	out, _ := exec.Command("systemctl", "--user", "is-active", state.ServiceUnit()).Output()
	return strings.TrimSpace(string(out))
}

// StartCmd passes DISPLAY/XAUTHORITY to systemd and starts the service (at login from i3).
func StartCmd() string {
	return "systemctl --user import-environment DISPLAY XAUTHORITY && systemctl --user start " + state.ServiceUnit()
}
