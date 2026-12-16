// Package state manages the on/off state (kill switch) and sias's storage locations.
package state

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sias/internal/compat"
	"syscall"
	"time"
)

// State is the persistent operating state.
type State struct {
	Enabled     bool      `json:"enabled"`
	PausedUntil time.Time `json:"paused_until,omitempty"`
	Mode        string    `json:"mode"` // parallel | autonom | gemischt
	// Timed mode (F-S1): until TempModeUntil, TempMode applies instead of Mode.
	TempMode      string    `json:"temp_mode,omitempty"`
	TempModeUntil time.Time `json:"temp_mode_until,omitempty"`
	Persona       string    `json:"persona,omitempty"` // active persona; empty = the service's default
	// Weights: mix of several personas (F-P2), choice per session; empty = Persona only.
	Weights map[string]float64 `json:"weights,omitempty"`
	// Bandwidth budget in MB and RealProfileDir: before 14.12.2026 stored here, now in
	// config.toml (budget.*, browser.real_profile). Only read as fallback by internal/config;
	// sias profiles real clears RealProfileDir.
	BudgetDayMB   int64 `json:"budget_day_mb,omitempty"`
	BudgetMonthMB int64 `json:"budget_month_mb,omitempty"`
	// Discovery: discover new domains and visit them after checking (F-D1–F-D7). Off by default.
	Discovery      bool      `json:"discovery,omitempty" alias:"entdeckung"`
	RealProfileDir string    `json:"real_profile,omitempty" alias:"echtes_profil"`
	ChangedAt      time.Time `json:"changed_at"`
}

// Dir returns the state directory ($XDG_STATE_HOME/<Name()> or ~/.local/state/<Name()>).
func Dir() (string, error) {
	base, err := StateBase()
	if err != nil {
		return "", err
	}
	n, err := Resolve()
	if err != nil {
		return "", err
	}
	d := filepath.Join(base, n)
	if err := os.MkdirAll(d, 0o700); err != nil {
		return "", err
	}
	return d, nil
}

func file() (string, error) {
	d, err := Dir()
	if err != nil {
		return "", err
	}
	return filepath.Join(d, "state.json"), nil
}

// Load reads the state. If the file is missing, sias counts as OFF (safe default).
func Load() (State, error) {
	f, err := file()
	if err != nil {
		return State{}, err
	}
	b, err := os.ReadFile(f)
	if errors.Is(err, os.ErrNotExist) {
		return State{Enabled: false, Mode: "gemischt"}, nil
	}
	if err != nil {
		return State{}, err
	}
	var s State
	if err := compat.UnmarshalJSON(b, &s); err != nil {
		return State{}, fmt.Errorf("state.json defekt: %w", err)
	}
	if s.Mode == "" {
		s.Mode = "gemischt"
	}
	return s, nil
}

// Save writes the state atomically.
func Save(s State) error {
	f, err := file()
	if err != nil {
		return err
	}
	s.ChangedAt = time.Now()
	b, err := json.MarshalIndent(s, "", "  ")
	if err != nil {
		return err
	}
	tmp := f + ".tmp"
	if err := os.WriteFile(tmp, b, 0o600); err != nil {
		return err
	}
	return os.Rename(tmp, f)
}

// Active reports whether sias may generate traffic right now.
func (s State) Active(now time.Time) bool {
	return s.Enabled && !now.Before(s.PausedUntil)
}

// Describe returns an unambiguous status line: on / paused / off.
func (s State) Describe(now time.Time) string {
	switch {
	case !s.Enabled:
		return "AUS"
	case now.Before(s.PausedUntil):
		return fmt.Sprintf("PAUSIERT bis %s", s.PausedUntil.Format("02.01. 15:04"))
	case s.TempMode != "" && now.Before(s.TempModeUntil):
		return fmt.Sprintf("AN (Modus: %s bis %s, danach %s)", s.TempMode, s.TempModeUntil.Format("02.01. 15:04"), s.Mode)
	default:
		return "AN (Modus: " + s.Mode + ")"
	}
}

// ModeAt returns the mode that applies at time now (timed or permanent).
func (s State) ModeAt(now time.Time) string {
	if s.TempMode != "" && now.Before(s.TempModeUntil) {
		return s.TempMode
	}
	return s.Mode
}

// RuntimeDir returns $XDG_RUNTIME_DIR/<Name()> (volatile, RAM only).
func RuntimeDir() (string, error) {
	rt := os.Getenv("XDG_RUNTIME_DIR")
	if rt == "" {
		return "", errors.New("XDG_RUNTIME_DIR nicht gesetzt")
	}
	n, err := Resolve()
	if err != nil {
		return "", err
	}
	d := filepath.Join(rt, n)
	return d, os.MkdirAll(d, 0o700)
}

// LockSession makes sure that only one session runs at a time (one noise profile, one bridge
// socket). Returns a release function. If the lock is taken, an error comes at once.
func LockSession() (func(), error) {
	d, err := RuntimeDir()
	if err != nil {
		return nil, err
	}
	f, err := os.OpenFile(filepath.Join(d, "session.lock"), os.O_CREATE|os.O_RDWR, 0o600)
	if err != nil {
		return nil, err
	}
	if err := syscall.Flock(int(f.Fd()), syscall.LOCK_EX|syscall.LOCK_NB); err != nil {
		f.Close()
		return nil, errors.New("es läuft bereits eine Sitzung (Daemon oder sias drive)")
	}
	return func() { _ = syscall.Flock(int(f.Fd()), syscall.LOCK_UN); f.Close() }, nil
}
