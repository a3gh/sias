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

// CreateOptions steuern das Anlegen eines Rausch-Profils.
type CreateOptions struct {
	Name    string // Anzeigename, z. B. "Freizeit"
	Backup  string // Verzeichnis für die Sicherung von "Local State" (außerhalb des Brave-Ordners)
	Display string // X-Display für den unsichtbaren Erststart (Xvfb)
}

// CreateProfile legt ein neues Brave-Profil an. Brave muss dafür beendet sein, weil Brave
// "Local State" beim Beenden überschreibt. Ablauf:
//  1. Sicherung von "Local State"
//  2. Brave einmal unsichtbar mit --profile-directory=<neu> starten und sauber beenden
//  3. Anzeigenamen setzen, zuletzt genutztes Profil wiederherstellen, Profilauswahl beim Start aus
//
// Rückgabe: Ordnername des neuen Profils (z. B. "Profile 1").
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
		lastUsed = "Default"
	}

	lsPath := filepath.Join(dataDir, "Local State")
	// Sicherung außerhalb des Brave-Verzeichnisses: dort hinterlässt sias keine Spuren.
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

	// Erststart: Brave legt den Profilordner an und trägt ihn in "Local State" ein.
	args := []string{"--profile-directory=" + dir}
	if cfg, err := os.UserConfigDir(); err == nil && filepath.Clean(dataDir) != filepath.Join(cfg, "BraveSoftware", "Brave-Browser") {
		args = append(args, "--user-data-dir="+dataDir) // nur für Tests mit abweichendem Verzeichnis
	}
	cmd := exec.Command(bin, args...)
	cmd.Env = append(os.Environ(), "DISPLAY="+o.Display)
	if err := cmd.Start(); err != nil {
		return "", err
	}
	prefs := filepath.Join(dataDir, dir, "Preferences")
	ok := false
	for i := 0; i < 300; i++ { // bis 30 s
		if _, err := os.Stat(prefs); err == nil {
			ok = true
			break
		}
		time.Sleep(100 * time.Millisecond)
	}
	time.Sleep(3 * time.Second) // Erstinitialisierung abschließen lassen
	// Der Starter (/usr/bin/brave-browser) ist ein Shell-Skript, das Signale nicht weiterreicht.
	// Daher die eigentlichen Brave-Hauptprozesse beenden und warten, bis alle weg sind —
	// sonst überschreibt Brave beim späten Beenden unsere Änderungen.
	debugf("Hauptprozesse vor SIGTERM: %v", MainPIDs(dataDir))
	for _, pid := range MainPIDs(dataDir) {
		_ = syscall.Kill(pid, syscall.SIGTERM)
	}
	go func() { _ = cmd.Wait() }()
	gone := false
	for i := 0; i < 200; i++ { // bis 20 s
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

	// Neuer Profilordner wurde angelegt; Anzeigenamen und Startverhalten setzen.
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

// patchJSON ändert eine JSON-Datei verlustfrei (Zahlen bleiben exakt) und schreibt atomar.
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
