package state

import (
	"errors"
	"os"
	"path/filepath"
)

// Namen auf dem Gerät (P3). Vor dem Umzug heißt alles „sias“, danach „reading-helper“: Zustand,
// Laufzeitordner, Dienst, Programm, Daten. Entschieden wird über eine Markierung, die nur
// `sias umzug` schreibt – nie darüber, ob ein Ordner existiert: Dir() legt Ordner an, und
// mitten im Betrieb darf der Name nicht umschalten.
const (
	OldName = "sias"
	NewName = "reading-helper"
	// Marker liegt im neuen Zustandsordner, sobald der Umzug fertig ist.
	Marker = ".installiert"
)

// StateBase: $XDG_STATE_HOME bzw. ~/.local/state.
func StateBase() (string, error) {
	if b := os.Getenv("XDG_STATE_HOME"); b != "" {
		return b, nil
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(home, ".local", "state"), nil
}

// Name liefert den gültigen Namen: NewName, wenn der Umzug abgeschlossen ist, sonst OldName.
func Name() string {
	b, err := StateBase()
	if err != nil {
		return OldName
	}
	return nameIn(b)
}

func nameIn(base string) string {
	if _, err := os.Stat(filepath.Join(base, NewName, Marker)); err == nil {
		return NewName
	}
	return OldName
}

// Moved meldet, ob der Umzug abgeschlossen ist.
func Moved() bool { return Name() == NewName }

// ServiceUnit: Name des systemd-User-Dienstes.
func ServiceUnit() string { return Name() + ".service" }

// DataBase: $XDG_DATA_HOME bzw. ~/.local/share.
func DataBase() (string, error) {
	if b := os.Getenv("XDG_DATA_HOME"); b != "" {
		return b, nil
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(home, ".local", "share"), nil
}

// DataDir: Erweiterung und Personas nach dem Umzug ($XDG_DATA_HOME/reading-helper). Vor dem
// Umzug gibt es ihn nicht (Fehler).
func DataDir() (string, error) {
	if !Moved() {
		return "", errors.New("noch nicht umgezogen")
	}
	b, err := DataBase()
	if err != nil {
		return "", err
	}
	return filepath.Join(b, NewName), nil
}

// ProgramPath: Ort des Programms nach dem Umzug (~/.local/lib/reading-helper/reading-helper).
func ProgramPath() (string, error) {
	home, err := os.UserHomeDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(home, ".local", "lib", NewName, NewName), nil
}
