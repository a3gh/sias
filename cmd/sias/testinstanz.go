package main

import (
	"encoding/json"
	"fmt"
	"hash/fnv"
	"os"
	"path/filepath"
	"sias/extension"
	"strings"
	"syscall"
	"time"

	"sias/internal/brave"
	"sias/internal/bridge"
	"sias/internal/state"
)

// Test-Instanz: ein eigenes Brave mit eigenem Datenordner für Testsitzungen (sias drive
// -testinstanz). Ein Absturz oder Fehler trifft dann nie dein eigenes Brave, deine Tabs oder
// Anmeldungen. Die Erweiterung lädt sie bei jedem Start aus einer eigenen Kopie
// (--load-extension); so lassen sich andere Stände testen, ohne dass dein Brave andere Dateien
// sieht.

const testProfile = "Default"

func testDataDir() (string, error) {
	sd, err := state.Dir()
	if err != nil {
		return "", err
	}
	return filepath.Join(sd, "test-brave"), nil
}

func testExtDir(dd string) string { return dd + "-extension" }

// syncTestExtension kopiert extension/ (Arbeitsverzeichnis, sonst eingebettet) in die Kopie der Test-Instanz. Die
// Kopie bekommt eine eigene Versionsnummer aus dem Inhalt: Bei gleicher Version hält Brave am
// alten Service Worker fest.
func syncTestExtension(dd string) error {
	dst := testExtDir(dd)
	if err := os.MkdirAll(dst, 0o700); err != nil {
		return err
	}
	// Arbeitsverzeichnis mit extension/ (Entwicklung, Diagnose-Builds), sonst die eingebettete.
	files, names, err := extension.Files()
	if err != nil {
		return err
	}
	if es, err := os.ReadDir("extension"); err == nil {
		files, names = map[string][]byte{}, nil
		for _, e := range es {
			if e.IsDir() || strings.HasSuffix(e.Name(), ".go") {
				continue
			}
			b, err := os.ReadFile(filepath.Join("extension", e.Name()))
			if err != nil {
				return err
			}
			files[e.Name()] = b
			names = append(names, e.Name())
		}
	}
	h := fnv.New32a()
	for _, n := range names {
		h.Write(files[n])
	}
	var man map[string]any
	if err := json.Unmarshal(files["manifest.json"], &man); err != nil {
		return fmt.Errorf("extension/manifest.json: %w", err)
	}
	man["version"] = fmt.Sprintf("0.1.%d", h.Sum32()%65535+1)
	if files["manifest.json"], err = json.MarshalIndent(man, "", "  "); err != nil {
		return err
	}
	for name, b := range files {
		if err := os.WriteFile(filepath.Join(dst, name), b, 0o600); err != nil {
			return err
		}
	}
	return nil
}

// resetTestInstance löscht vor dem Start Sitzung und Service-Worker-Cache des Testprofils:
// sonst stellt Brave Fenster früherer Tests wieder her oder startet alten Erweiterungscode.
func resetTestInstance(dd string) error {
	for _, d := range []string{"Sessions", "Sessions_Encrypted", "Service Worker"} {
		if err := os.RemoveAll(filepath.Join(dd, testProfile, d)); err != nil {
			return err
		}
	}
	return nil
}

// stopTestInstance beendet eine laufende Test-Instanz (nur Prozesse mit genau diesem
// Datenordner; dein Brave nie) und wartet bis zu 10 s.
func stopTestInstance(dd string) {
	pids := brave.MainPIDs(dd)
	for _, pid := range pids {
		_ = syscall.Kill(pid, syscall.SIGTERM)
	}
	for i := 0; i < 50 && len(pids) > 0 && brave.RunningFor(dd); i++ {
		time.Sleep(200 * time.Millisecond)
	}
}

// testReady: Datenordner und Native-Messaging-Host der Test-Instanz vorhanden?
func testReady(dd string) bool {
	_, err := os.Stat(filepath.Join(dd, "NativeMessagingHosts", bridge.HostName+".json"))
	return err == nil
}

// testBraveArgs: Startparameter der Test-Instanz (ohne Ersteinrichtung und Nachfragen).
func testBraveArgs(dd string) []string {
	return []string{"--user-data-dir=" + dd, "--profile-directory=" + testProfile,
		"--no-first-run", "--no-default-browser-check", "--disable-sync",
		"--disable-features=DisableLoadExtensionCommandLineSwitch", "--load-extension=" + testExtDir(dd)}
}

func cmdTestinstanz(args []string) error {
	dd, err := testDataDir()
	if err != nil {
		return err
	}
	sub := ""
	if len(args) > 0 {
		sub = args[0]
	}
	switch sub {
	case "", "status":
		if !testReady(dd) {
			fmt.Println("Test-Instanz: nicht eingerichtet – sias testinstanz einrichten")
			return nil
		}
		fmt.Println("Test-Instanz:", dd)
		fmt.Println("  läuft:", brave.RunningFor(dd))
		return nil
	case "einrichten", "setup":
		if err := os.MkdirAll(dd, 0o700); err != nil {
			return err
		}
		exe, err := os.Executable()
		if err != nil {
			return err
		}
		exe, _ = filepath.EvalSymlinks(exe)
		if _, err := bridge.Install(dd, exe); err != nil {
			return err
		}
		if err := syncTestExtension(dd); err != nil {
			return err
		}
		fmt.Println("Test-Instanz eingerichtet:", dd)
		fmt.Println("Testsitzung: sias drive <persona> -testinstanz -steps 10 -fast")
		return nil
	}
	return fmt.Errorf("Aufruf: sias testinstanz [status|einrichten]")
}
