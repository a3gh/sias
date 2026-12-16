package main

import (
	"bytes"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"sias/extension"
	"sias/internal/bridge"
	"sias/internal/identity"
	"sias/internal/service"
	"sias/internal/state"
	"sias/internal/wm"
)

// snapshot: every file under root (path → content), without the backup folders.
func snapshot(t *testing.T, root string) map[string]string {
	t.Helper()
	out := map[string]string{}
	_ = filepath.WalkDir(root, func(p string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() || strings.Contains(p, "/backup/") {
			return nil
		}
		b, _ := os.ReadFile(p)
		rel, _ := filepath.Rel(root, p)
		out[rel] = string(b)
		return nil
	})
	return out
}

// An installation as it stood on 16.12.2026 (default identity, "reading-helper") gets its own
// identity: afterwards no old name is left; undo restores every file byte for byte.
func TestReidentify(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("XDG_STATE_HOME", filepath.Join(home, ".local", "state"))
	t.Setenv("XDG_DATA_HOME", filepath.Join(home, ".local", "share"))
	t.Setenv("XDG_CONFIG_HOME", filepath.Join(home, ".config"))
	t.Setenv("XDG_CACHE_HOME", filepath.Join(home, ".cache"))
	t.Setenv("XDG_RUNTIME_DIR", t.TempDir())
	t.Setenv("SIAS_BRAVE_DATA", filepath.Join(home, "brave"))
	t.Setenv("PATH", t.TempDir()) // no systemctl, i3-msg or xrandr: nothing real is touched
	identity.Forget()
	defer identity.Forget()

	// Today's installation.
	n := state.NewName
	st := filepath.Join(home, ".local", "state", n)
	must := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	must(os.MkdirAll(filepath.Join(st, "test-brave"), 0o700))
	must(os.WriteFile(filepath.Join(st, state.MarkerFor(n)), []byte(`{"old_program":"/x/sias","old_extension":"/x/extension"}`), 0o600))
	must(os.WriteFile(filepath.Join(st, "calibration.json"), []byte(`{"pages":3}`), 0o600))
	must(os.MkdirAll(filepath.Join(home, "brave"), 0o700))
	must(os.WriteFile(filepath.Join(home, "brave", "Local State"), []byte(`{}`), 0o600))
	if id := identity.Current(); id.Key != identity.Default.Key {
		t.Fatal("start must be the default identity")
	}
	prog, _ := state.ProgramPathFor(n)
	exe, _ := os.Executable()
	must(os.MkdirAll(filepath.Dir(prog), 0o755))
	must(copyAtomic(exe, prog, 0o755))
	data := filepath.Join(home, ".local", "share", n)
	must(extension.Write(filepath.Join(data, "extension")))
	must(os.MkdirAll(filepath.Join(data, "personas"), 0o700))
	must(os.WriteFile(filepath.Join(data, "personas", "p.toml"), []byte("id = \"p\"\n"), 0o600))
	for _, dd := range []string{filepath.Join(home, "brave"), filepath.Join(st, "test-brave")} {
		_, err := bridge.Install(dd, prog)
		must(err)
	}
	unit := filepath.Join(home, ".config", "systemd", "user", n+".service")
	must(os.MkdirAll(filepath.Dir(unit), 0o755))
	must(os.WriteFile(unit, []byte(service.Unit(prog, "", "")), 0o644))
	i3 := filepath.Join(home, ".config", "i3", "config")
	must(os.MkdirAll(filepath.Dir(i3), 0o755))
	must(os.WriteFile(i3, []byte("set $mod Mod4\n"+wm.RuleSnippet(bridge.ParkTitle())+"\nexec --no-startup-id "+service.StartCmd()+"\nbar {\n  output eDP-1\n}\n"), 0o644))
	rt := filepath.Join(os.Getenv("XDG_RUNTIME_DIR"), n)
	must(os.MkdirAll(rt, 0o700))
	must(os.WriteFile(filepath.Join(rt, "daemon.json"), []byte("{}"), 0o600))
	before := snapshot(t, home)

	// Change.
	r, err := planReid("Page Saver", "")
	must(err)
	if r.to.name != "page-saver" {
		t.Fatalf("name %q", r.to.name)
	}
	rep := &moveReport{}
	must(applyReid(r, rep, func(...any) {}))
	if got, moved, err := state.Status(); got != "page-saver" || !moved || err != nil {
		t.Fatalf("after: %q %v %v", got, moved, err)
	}
	id := identity.Current()
	if id.Name != "Page Saver" || id.Key == identity.Default.Key {
		t.Fatalf("identity: %+v", id)
	}
	if _, err := os.Stat(rt); err == nil {
		t.Error("old runtime folder left")
	}
	if b, _ := os.ReadFile(filepath.Join(home, ".local", "state", "page-saver", "calibration.json")); string(b) != `{"pages":3}` {
		t.Error("state not taken along")
	}
	old := []string{identity.Default.ExtensionID, identity.Default.HostName, identity.Default.Name,
		"reading-helper", "reading helper", "sias"}
	_ = filepath.WalkDir(home, func(p string, d fs.DirEntry, err error) error {
		if err != nil || strings.Contains(p, "/backup/") {
			return nil
		}
		rel, _ := filepath.Rel(home, p)
		for _, o := range old {
			if strings.Contains(strings.ToLower(rel), strings.ToLower(o)) || strings.HasSuffix(rel, state.Marker) {
				t.Errorf("path %s still has %q", rel, o)
			}
		}
		// The program is this test binary (it contains every name of the code).
		if d.IsDir() || strings.HasPrefix(rel, filepath.Join(".local", "lib")) {
			return nil
		}
		b, _ := os.ReadFile(p)
		for _, o := range old {
			if bytes.Contains(bytes.ToLower(b), []byte(strings.ToLower(o))) {
				t.Errorf("file %s still contains %q", rel, o)
			}
		}
		return nil
	})
	cfg, _ := os.ReadFile(i3)
	if !strings.Contains(string(cfg), "title=\"^Page Saver\"] move scratchpad") || !strings.Contains(string(cfg), "page-saver.service") {
		t.Errorf("i3 configuration not changed:\n%s", cfg)
	}
	if !strings.Contains(string(cfg), "output eDP-1") {
		t.Error("other i3 lines lost")
	}
	// move -undo must not run on a changed installation.
	mp, err := planMove("page-saver")
	must(err)
	if err := moveBack(mp, true, &moveReport{}, func(...any) {}, func(string, ...any) {}); err == nil {
		t.Error("move -undo after reidentify")
	}

	// Undo.
	info, err := readReid(filepath.Join(home, ".local", "state", "page-saver"))
	must(err)
	must(applyReidBack(info, &moveReport{}, func(...any) {}))
	after := snapshot(t, home)
	for k, v := range before {
		if after[k] != v {
			t.Errorf("after undo %s differs", k)
		}
	}
	for k := range after {
		if _, ok := before[k]; !ok {
			t.Errorf("after undo %s is new", k)
		}
	}
	if identity.Current().Key != identity.Default.Key {
		t.Error("identity not back")
	}
}
