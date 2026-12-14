package state

import (
	"errors"
	"os"
	"path/filepath"
)

// Names on the device (P3). Before the move everything is called "sias", afterwards
// "reading-helper": state, runtime folder, service, program, data. The decision is made by a
// marker that only `sias umzug` writes – never by whether a folder exists: Dir() creates
// folders, and the name must not switch in the middle of operation.
const (
	OldName = "sias"
	NewName = "reading-helper"
	// Marker lies in the new state folder as soon as the move is finished.
	Marker = ".installiert"
)

// StateBase: $XDG_STATE_HOME or ~/.local/state.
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

// Name returns the valid name: NewName if the move is complete, otherwise OldName.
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

// Moved reports whether the move is complete.
func Moved() bool { return Name() == NewName }

// ServiceUnit: name of the systemd user service.
func ServiceUnit() string { return Name() + ".service" }

// DataBase: $XDG_DATA_HOME or ~/.local/share.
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

// DataDir: extension and personas after the move ($XDG_DATA_HOME/reading-helper). Before the
// move it does not exist (error).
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

// ProgramPath: location of the program after the move (~/.local/lib/reading-helper/reading-helper).
func ProgramPath() (string, error) {
	home, err := os.UserHomeDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(home, ".local", "lib", NewName, NewName), nil
}
