package state

import (
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
)

// Names on the device (P3). Before the move everything is called "sias"; `sias move` gives the
// installation its own name (state, runtime folder, service, program, data). Installations from
// before 16.12.2026 are called "reading-helper". The name is found by a marker that only
// `sias move` writes – never by whether a folder exists: Dir() creates folders, and the name must
// not switch in the middle of operation.
const (
	OldName = "sias"
	// NewName: the name of installations moved before names were free (and of the default
	// identity "Reading Helper"). New installations may not take it – it is in the public code.
	NewName = "reading-helper"
	// Marker: the marker of installations named NewName (fixed, from before 16.12.2026). Other
	// installations use MarkerFor.
	Marker = ".installiert"
)

// MarkerFor: the marker file in the state folder of installation n, written by `sias move` when
// the move is finished. Derived from the name instead of fixed, so that no file name is shared by
// all installations; NewName keeps Marker.
func MarkerFor(n string) string {
	if n == NewName {
		return Marker
	}
	h := sha256.Sum256([]byte("marker\x00" + n))
	return "." + hex.EncodeToString(h[:5])
}

// errTestHome: tests must never read or write the real state or data of the computer they run on
// (basis.toml is derived from your topics). A test that needs them sets XDG_STATE_HOME or
// XDG_DATA_HOME to t.TempDir().
var errTestHome = errors.New("Test ohne XDG_STATE_HOME/XDG_DATA_HOME: kein Zugriff auf den echten Zustand")

// StateBase: $XDG_STATE_HOME or ~/.local/state.
func StateBase() (string, error) {
	if b := os.Getenv("XDG_STATE_HOME"); b != "" {
		return b, nil
	}
	if testing.Testing() {
		return "", errTestHome
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(home, ".local", "state"), nil
}

// Name returns the valid name: the installation's name after the move, otherwise OldName. If the
// name cannot be determined (two installations), OldName – Dir, DataDir and RuntimeDir refuse in
// that case instead of creating folders (Resolve).
func Name() string {
	n, err := Resolve()
	if err != nil {
		return OldName
	}
	return n
}

// Resolve determines the name. The installed program (~/.local/lib/<n>/<n>, so daemon and native
// messaging host) takes its own name if the marker is there; other calls (the program in the
// repo) look for the one state folder with the marker.
func Resolve() (string, error) {
	b, err := StateBase()
	if err != nil {
		return OldName, nil
	}
	if n := selfName(); n != "" && hasMarker(b, n) {
		return n, nil
	}
	return nameIn(b)
}

// selfName: <n> if this program runs as ~/.local/lib/<n>/<n>.
func selfName() string {
	exe, err := os.Executable()
	if err != nil {
		return ""
	}
	if r, err := filepath.EvalSymlinks(exe); err == nil {
		exe = r
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return ""
	}
	n := filepath.Base(exe)
	if filepath.Dir(exe) != filepath.Join(home, ".local", "lib", n) {
		return ""
	}
	return n
}

func hasMarker(base, n string) bool {
	_, err := os.Stat(filepath.Join(base, n, MarkerFor(n)))
	return err == nil
}

// nameIn: the folder in base that carries the marker; none = OldName, several = error.
func nameIn(base string) (string, error) {
	es, err := os.ReadDir(base)
	if err != nil {
		return OldName, nil
	}
	var found []string
	for _, e := range es {
		if e.IsDir() && hasMarker(base, e.Name()) {
			found = append(found, e.Name())
		}
	}
	switch len(found) {
	case 0:
		return OldName, nil
	case 1:
		return found[0], nil
	}
	return "", fmt.Errorf("mehrere Installationen in %s (%s) – nicht eindeutig; die Marke der überzähligen entfernen (sias move -undo)",
		base, strings.Join(found, ", "))
}

// Moved reports whether the move is complete.
func Moved() bool { return Name() != OldName }

// installName: [a-z0-9][a-z0-9-]{2,30}, valid as folder and systemd unit.
var installName = regexp.MustCompile(`^[a-z0-9][a-z0-9-]{2,30}$`)

// CheckName checks a name for a new installation. "sias" and NewName are refused: both are in the
// public code.
func CheckName(n string) error {
	switch {
	case !installName.MatchString(n):
		return fmt.Errorf("Name %q: 3–31 Zeichen, nur a–z, 0–9 und -, am Anfang kein -", n)
	case n == OldName || n == NewName || strings.Contains(n, "sias"):
		return fmt.Errorf("Name %q steht im öffentlichen Quelltext – bitte einen anderen wählen", n)
	}
	return nil
}

// Slug turns an extension name into an installation name ("Page Saver" → "page-saver").
func Slug(s string) string {
	var b strings.Builder
	dash := false
	s = strings.NewReplacer("ä", "ae", "ö", "oe", "ü", "ue", "ß", "ss").Replace(strings.ToLower(s))
	for _, r := range s {
		switch {
		case r >= 'a' && r <= 'z' || r >= '0' && r <= '9':
			b.WriteRune(r)
			dash = false
		case b.Len() > 0 && !dash:
			b.WriteByte('-')
			dash = true
		}
	}
	out := strings.TrimRight(b.String(), "-")
	if len(out) > 31 {
		out = strings.TrimRight(out[:31], "-")
	}
	return out
}

// ServiceUnit: name of the systemd user service.
func ServiceUnit() string { return Name() + ".service" }

// DataBase: $XDG_DATA_HOME or ~/.local/share.
func DataBase() (string, error) {
	if b := os.Getenv("XDG_DATA_HOME"); b != "" {
		return b, nil
	}
	if testing.Testing() {
		return "", errTestHome
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(home, ".local", "share"), nil
}

// DataDir: extension and personas after the move ($XDG_DATA_HOME/<name>). Before the move it
// does not exist (error).
func DataDir() (string, error) {
	n, err := Resolve()
	if err != nil {
		return "", err
	}
	if n == OldName {
		return "", errors.New("noch nicht umgezogen")
	}
	b, err := DataBase()
	if err != nil {
		return "", err
	}
	return filepath.Join(b, n), nil
}

// ProgramPath: location of the installed program (~/.local/lib/<name>/<name>).
func ProgramPath() (string, error) { return ProgramPathFor(Name()) }

// ProgramPathFor: the program location for name n (the move plans with the target name).
func ProgramPathFor(n string) (string, error) {
	home, err := os.UserHomeDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(home, ".local", "lib", n, n), nil
}
