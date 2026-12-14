package brave

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"syscall"
	"time"
)

// CreateOptions control the creation of a noise profile.
type CreateOptions struct {
	Name    string // display name, e.g. "Freizeit"
	Backup  string // directory for the backup of "Local State" (outside the Brave folder)
	Display string // X display for the invisible first start (Xvfb)
}

// CreateProfile creates a new Brave profile. Brave must not be running, because Brave
// overwrites "Local State" when it exits. Steps:
//  1. back up "Local State"
//  2. start Brave invisibly once with --profile-directory=<new> and shut it down cleanly
//  3. set the display name, restore the last used profile, turn off the profile picker at start
//
// Returns the folder name of the new profile (e.g. "Profile 1").
func CreateProfile(bin, dataDir string, o CreateOptions) (string, error) {
	if RunningFor(dataDir) {
		return "", errors.New("Brave läuft — bitte Brave vollständig schließen und erneut versuchen")
	}
	profs, lastUsed, err := Profiles(dataDir)
	if err != nil {
		return "", err
	}
	used := map[string]bool{}
	for _, p := range profs {
		if p.Name == o.Name {
			return "", fmt.Errorf("ein Profil namens %q existiert bereits (%s)", o.Name, p.Dir)
		}
		used[p.Dir] = true
	}
	dir := ""
	for n := 1; n < 100; n++ {
		d := fmt.Sprintf("Profile %d", n)
		if _, err := os.Stat(filepath.Join(dataDir, d)); !used[d] && errors.Is(err, os.ErrNotExist) {
			dir = d
			break
		}
	}
	if dir == "" {
		return "", errors.New("kein freier Profilordner")
	}
	if lastUsed == "" {
		lastUsed = DefaultProfile
	}

	lsPath := filepath.Join(dataDir, "Local State")
	// Backup outside the Brave directory: sias leaves no traces there.
	bdir := o.Backup
	if bdir == "" {
		return "", errors.New("kein Sicherungsverzeichnis angegeben")
	}
	if err := os.MkdirAll(bdir, 0o700); err != nil {
		return "", err
	}
	backup := filepath.Join(bdir, "Local State."+time.Now().Format("20060102-150405"))
	if err := copyFileRaw(lsPath, backup); err != nil {
		return "", fmt.Errorf("Sicherung: %w", err)
	}

	// First start: Brave creates the profile folder and enters it in "Local State".
	args := []string{"--profile-directory=" + dir}
	if def, err := standardDataDir(); err == nil && filepath.Clean(dataDir) != def {
		args = append(args, "--user-data-dir="+dataDir) // only for tests with a different directory
	}
	cmd := exec.Command(bin, args...)
	cmd.Env = append(os.Environ(), "DISPLAY="+o.Display)
	if err := cmd.Start(); err != nil {
		return "", err
	}
	prefs := filepath.Join(dataDir, dir, "Preferences")
	ok := false
	for i := 0; i < 300; i++ { // up to 30 s
		if _, err := os.Stat(prefs); err == nil {
			ok = true
			break
		}
		time.Sleep(100 * time.Millisecond)
	}
	time.Sleep(3 * time.Second) // let the first initialisation finish
	// The launcher (/usr/bin/brave-browser) is a shell script that does not forward signals.
	// So stop the actual Brave main processes and wait until all are gone —
	// otherwise Brave overwrites our changes when it exits late.
	debugf("Hauptprozesse vor SIGTERM: %v", MainPIDs(dataDir))
	for _, pid := range MainPIDs(dataDir) {
		_ = syscall.Kill(pid, syscall.SIGTERM)
	}
	go func() { _ = cmd.Wait() }()
	gone := false
	for i := 0; i < 200; i++ { // up to 20 s
		if !RunningFor(dataDir) {
			gone = true
			break
		}
		time.Sleep(100 * time.Millisecond)
	}
	if !gone {
		for _, pid := range MainPIDs(dataDir) {
			_ = syscall.Kill(pid, syscall.SIGKILL)
		}
		return "", errors.New("Brave hat sich nicht sauber beendet; Local State unverändert gelassen")
	}
	debugf("Brave beendet")
	time.Sleep(500 * time.Millisecond)
	if !ok {
		return "", errors.New("Brave hat das Profil nicht angelegt")
	}

	// The new profile folder was created; set display name and start behaviour.
	if err := patchJSON(lsPath, func(m map[string]any) error {
		p := obj(m, "profile")
		ic := obj(p, "info_cache")
		e := obj(ic, dir)
		e["name"] = o.Name
		e["is_using_default_name"] = false
		p["last_used"] = lastUsed
		p["show_picker_on_startup"] = false
		if lo, ok := p["last_active_profiles"].([]any); ok {
			var keep []any
			for _, x := range lo {
				if x != dir {
					keep = append(keep, x)
				}
			}
			if len(keep) == 0 {
				keep = []any{lastUsed}
			}
			p["last_active_profiles"] = keep
		}
		return nil
	}); err != nil {
		return "", fmt.Errorf("Local State anpassen: %w (Sicherung: %s)", err, backup)
	}
	if err := patchJSON(prefs, func(m map[string]any) error {
		p := obj(m, "profile")
		p["name"] = o.Name
		p["using_default_name"] = false
		return nil
	}); err != nil {
		return "", fmt.Errorf("Preferences anpassen: %w", err)
	}
	debugf("gepatcht")
	return dir, nil
}

func debugf(format string, a ...any) {
	if os.Getenv("SIAS_DEBUG") != "" {
		fmt.Fprintf(os.Stderr, time.Now().Format("15:04:05.000 ")+format+"\n", a...)
	}
}

func obj(m map[string]any, k string) map[string]any {
	if v, ok := m[k].(map[string]any); ok {
		return v
	}
	v := map[string]any{}
	m[k] = v
	return v
}

// patchJSON changes a JSON file losslessly (numbers stay exact) and writes atomically.
func patchJSON(path string, f func(map[string]any) error) error {
	b, err := os.ReadFile(path)
	if err != nil {
		return err
	}
	dec := json.NewDecoder(bytes.NewReader(b))
	dec.UseNumber()
	var m map[string]any
	if err := dec.Decode(&m); err != nil {
		return err
	}
	if err := f(m); err != nil {
		return err
	}
	var buf bytes.Buffer
	enc := json.NewEncoder(&buf)
	enc.SetEscapeHTML(false)
	if err := enc.Encode(m); err != nil {
		return err
	}
	fi, err := os.Stat(path)
	if err != nil {
		return err
	}
	tmp := path + ".sias-tmp"
	if err := os.WriteFile(tmp, bytes.TrimRight(buf.Bytes(), "\n"), fi.Mode().Perm()); err != nil {
		return err
	}
	return os.Rename(tmp, path)
}

func copyFileRaw(src, dst string) error {
	b, err := os.ReadFile(src)
	if err != nil {
		return err
	}
	return os.WriteFile(dst, b, 0o600)
}
