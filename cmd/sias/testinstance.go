package main

import (
	"encoding/json"
	"fmt"
	"hash/fnv"
	"os"
	"path/filepath"
	"sias/extension"
	"sias/internal/identity"
	"strings"
	"syscall"
	"time"

	"sias/internal/brave"
	"sias/internal/bridge"
	"sias/internal/state"
)

// Test instance: a separate Brave with its own data folder for test sessions (sias drive
// -testinstance). A crash or bug then never hits your own Brave, your tabs or logins. It loads
// the extension from its own copy at every start (--load-extension); that way other
// revisions can be tested without your Brave seeing other files.

const testProfile = "Default"

func testDataDir() (string, error) {
	sd, err := state.Dir()
	if err != nil {
		return "", err
	}
	return filepath.Join(sd, "test-brave"), nil
}

func testExtDir(dd string) string { return dd + "-extension" }

// syncTestExtension copies extension/ (working tree, otherwise embedded) into the test
// instance's copy. The copy gets its own version number derived from the content: with the
// same version Brave keeps the old service worker.
func syncTestExtension(dd string) error {
	dst := testExtDir(dd)
	if err := os.MkdirAll(dst, 0o700); err != nil {
		return err
	}
	// Working tree with extension/ (development, diagnostic builds), otherwise the embedded one.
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
		// The working tree carries the default identity; the test instance's host manifest is
		// written for this installation's identity (16.12.2026: after reidentify the copy still
		// had the old key and host name and never connected).
		if err := extension.Apply(identity.Current(), files); err != nil {
			return err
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

// resetTestInstance deletes the test profile's session and service worker cache before the
// start: otherwise Brave restores windows of earlier tests or starts old extension code.
func resetTestInstance(dd string) error {
	for _, d := range []string{"Sessions", "Sessions_Encrypted", "Service Worker"} {
		if err := os.RemoveAll(filepath.Join(dd, testProfile, d)); err != nil {
			return err
		}
	}
	return nil
}

// stopTestInstance stops a running test instance (only processes with exactly this data
// folder; never your Brave) and waits up to 10 s.
func stopTestInstance(dd string) {
	pids := brave.MainPIDs(dd)
	for _, pid := range pids {
		_ = syscall.Kill(pid, syscall.SIGTERM)
	}
	for i := 0; i < 50 && len(pids) > 0 && brave.RunningFor(dd); i++ {
		time.Sleep(200 * time.Millisecond)
	}
}

// testReady: do the test instance's data folder and native messaging host exist?
func testReady(dd string) bool {
	_, err := os.Stat(filepath.Join(dd, "NativeMessagingHosts", bridge.HostName()+".json"))
	return err == nil
}

// testBraveArgs: start parameters of the test instance (without first-run setup and prompts).
func testBraveArgs(dd string) []string {
	return []string{"--user-data-dir=" + dd, "--profile-directory=" + testProfile,
		"--no-first-run", "--no-default-browser-check", "--disable-sync",
		"--disable-features=DisableLoadExtensionCommandLineSwitch", "--load-extension=" + testExtDir(dd)}
}

func cmdTestInstance(args []string) error {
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
			fmt.Println("Test-Instanz: nicht eingerichtet – sias testinstance setup")
			return nil
		}
		fmt.Println("Test-Instanz:", dd)
		fmt.Println("  läuft:", brave.RunningFor(dd))
		return nil
	case "setup":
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
		fmt.Println("Testsitzung: sias drive <persona> -testinstance -steps 10 -fast")
		return nil
	}
	return fmt.Errorf("Aufruf: sias testinstance [status|einrichten]")
}
