package main

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	"sias/internal/brave"
	"sias/internal/bridge"
	"sias/internal/daemon"
	"sias/internal/identity"
	"sias/internal/state"
)

// extensionHints explains a missing extension in the self test: other profile, disabled, old
// extension still registered, Brave has not saved since the identity changed.
func extensionHints(ne *daemon.NoExtensionError) []string {
	dd, err := brave.UserDataDir()
	if err != nil {
		return nil
	}
	profs, _, _ := brave.Profiles(dd)
	d := brave.DiagnoseExtension(dd, ne.Dir, bridge.ExtensionID(), profs)
	var since time.Time
	if f, err := identity.File(); err == nil {
		if fi, err := os.Stat(f); err == nil {
			since = fi.ModTime()
		}
	}
	extDir := "dem Datenordner (extension)"
	if dir, err := state.DataDir(); err == nil {
		extDir = filepath.Join(dir, "extension")
	}
	return extHintsFor(d, ne.Profile, identity.Current().Name, bridge.ExtensionID(), extDir, since)
}

// extHintsFor: the texts for diagnosis d (pure, for tests). since = when the identity was written
// (zero if unknown).
func extHintsFor(d brave.ExtDiag, profile, name, id, extDir string, since time.Time) []string {
	var out []string
	if d.Disabled {
		out = append(out, fmt.Sprintf("„%s“ ist in %q geladen, aber ausgeschaltet – in brave://extensions einschalten", name, profile))
		return out
	}
	if len(d.Elsewhere) > 0 {
		out = append(out, fmt.Sprintf("„%s“ (%s) steht in einem anderen Profil: %s – dort entfernen und in %q laden",
			name, id, strings.Join(quote(d.Elsewhere), ", "), profile))
	}
	for _, p := range d.Orphans {
		out = append(out, fmt.Sprintf("in %q ist noch eine Erweiterung aus einem gelöschten Ordner registriert (%s) – in brave://extensions entfernen", profile, p))
	}
	switch {
	case d.Saved.IsZero():
		out = append(out, fmt.Sprintf("Einstellungen von %q nicht lesbar", profile))
	case !since.IsZero() && d.Saved.Before(since):
		out = append(out, fmt.Sprintf("Brave hat die Einstellungen von %q seit der neuen Identität (%s) nicht gespeichert – kurz warten oder Brave neu starten",
			profile, since.Format("02.01. 15:04")))
	default:
		out = append(out, fmt.Sprintf("Brave hat %q zuletzt um %s gespeichert, ohne „%s“ (%s) – in brave://extensions „Entpackte Erweiterung laden“ → %s",
			profile, d.Saved.Format("15:04"), name, id, extDir))
	}
	return out
}

func quote(xs []string) []string {
	out := make([]string, len(xs))
	for i, x := range xs {
		out[i] = fmt.Sprintf("%q", x)
	}
	return out
}
