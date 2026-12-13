// Package state verwaltet den Ein/Aus-Zustand (Kill-Switch) und die Ablageorte von sias.
package state

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"syscall"
	"time"
)

// State ist der persistente Betriebszustand.
type State struct {
	Enabled     bool      `json:"enabled"`
	PausedUntil time.Time `json:"paused_until,omitempty"`
	Mode        string    `json:"mode"` // parallel | autonom | gemischt
	// Zeitgesteuerter Modus (F-S1): bis TempModeUntil gilt TempMode statt Mode.
	TempMode      string    `json:"temp_mode,omitempty"`
	TempModeUntil time.Time `json:"temp_mode_until,omitempty"`
	Persona       string    `json:"persona,omitempty"` // aktive Persona; leer = Vorgabe des Dienstes
	// Weights: Mischung mehrerer Personas (F-P2), Wahl pro Sitzung; leer = nur Persona.
	Weights map[string]float64 `json:"weights,omitempty"`
	// Bandbreitenbudget in MB (0 = Standard 10 GB/Tag, 200 GB/Monat, Pflichtenheft 7.1).
	BudgetDayMB   int64 `json:"budget_day_mb,omitempty"`
	BudgetMonthMB int64 `json:"budget_month_mb,omitempty"`
	// Entdeckung: neue Domains entdecken und nach Prüfung besuchen (F-D1–F-D7). Standard aus.
	Entdeckung bool `json:"entdeckung,omitempty"`
	// EchtesProfil: Ordner deines eigenen Brave-Profils (Kalibrierung, Vorlage der Einstellungen,
	// Vergleich); leer = "Default".
	EchtesProfil string    `json:"echtes_profil,omitempty"`
	ChangedAt    time.Time `json:"changed_at"`
}

// Dir liefert das Zustandsverzeichnis ($XDG_STATE_HOME/<Name()> bzw. ~/.local/state/<Name()>).
func Dir() (string, error) {
	base, err := StateBase()
	if err != nil {
		return "", err
	}
	d := filepath.Join(base, Name())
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

// Load liest den Zustand. Fehlt die Datei, gilt sias als AUS (sicherer Standard).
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
	if err := json.Unmarshal(b, &s); err != nil {
		return State{}, fmt.Errorf("state.json defekt: %w", err)
	}
	if s.Mode == "" {
		s.Mode = "gemischt"
	}
	return s, nil
}

// Save schreibt den Zustand atomar.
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

// Active meldet, ob sias gerade Traffic erzeugen darf.
func (s State) Active(now time.Time) bool {
	return s.Enabled && !now.Before(s.PausedUntil)
}

// Describe liefert eine eindeutige Statuszeile: an / pausiert / aus.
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

// ModeAt liefert den Modus, der zum Zeitpunkt now gilt (zeitgesteuert oder dauerhaft).
func (s State) ModeAt(now time.Time) string {
	if s.TempMode != "" && now.Before(s.TempModeUntil) {
		return s.TempMode
	}
	return s.Mode
}

// RuntimeDir liefert $XDG_RUNTIME_DIR/<Name()> (flüchtig, nur im RAM).
func RuntimeDir() (string, error) {
	rt := os.Getenv("XDG_RUNTIME_DIR")
	if rt == "" {
		return "", errors.New("XDG_RUNTIME_DIR nicht gesetzt")
	}
	d := filepath.Join(rt, Name())
	return d, os.MkdirAll(d, 0o700)
}

// LockSession sorgt dafür, dass immer nur eine Sitzung läuft (ein Rausch-Profil, ein
// Bridge-Socket). Rückgabe: Freigabe-Funktion. Ist die Sperre belegt, kommt sofort ein Fehler.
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
