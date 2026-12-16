package wm

import (
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

// Fake i3-msg and xrandr: they log their arguments and answer from a small fixed world (one real
// monitor, a park window, a stray window on the virtual workspace). PATH holds only them, so no
// test ever reaches the real window manager or screen; DISPLAY is empty (no real barrier).
const stubI3 = `#!/bin/sh
D=%[1]s
echo "i3-msg $*" >> $D/log
case "$*" in
"-t get_version") echo '{"major":4}';;
"-t get_tree") printf '%%s' '%[2]s';;
"-t get_workspaces")
  if [ -e $D/ready ]; then printf '%%s' '[{"name":"1","output":"eDP-1","visible":true,"focused":true},{"name":"rh","output":"rh-virt","visible":true}]'
  elif [ -e $D/virt ]; then printf '%%s' '[{"name":"1","output":"eDP-1","visible":true,"focused":true},{"name":"3","output":"rh-virt","visible":true}]'
  else printf '%%s' '[{"name":"1","output":"eDP-1","visible":true,"focused":true}]'; fi;;
"rename workspace"*) : > $D/ready; echo '[{"success":true}]';;
*"id=999"*) exit 2;;
*) echo '[{"success":true}]';;
esac
`

const stubXrandr = `#!/bin/sh
D=%[1]s
echo "xrandr $*" >> $D/log
case "$1" in
--listmonitors)
  echo "Monitors: 1"
  echo " 0: +*eDP-1 1920/344x1080/194+0+0  eDP-1"
  if [ -e $D/virt ]; then echo " 1: rh-virt 1366/1x768/1+1920+0  none"; fi;;
--setmonitor) : > $D/virt;;
--delmonitor) : > $D/gone;;
esac
`

const goldenTree = `{"id":1,"type":"root","nodes":[{"id":2,"type":"output","name":"eDP-1","nodes":[
{"id":10,"type":"workspace","name":"1","nodes":[
 {"id":11,"type":"con","window":101,"name":"Reading Helper – Start","window_properties":{"class":"Brave-browser"}},
 {"id":12,"type":"con","window":102,"name":"Eine Seite","focused":true,"window_properties":{"class":"Brave-browser"}}]}]},
{"id":3,"type":"output","name":"rh-virt","nodes":[
{"id":20,"type":"workspace","name":"rh","nodes":[
 {"id":21,"type":"con","window":201,"name":"Bild","window_properties":{"class":"Gimp"}}],
 "floating_nodes":[{"id":22,"type":"floating_con","nodes":[
 {"id":23,"type":"con","window":202,"name":"Reading Helper – Seite","window_properties":{"class":"Brave-browser"}}]}]}]}]}`

// golden runs a fixed scenario through every function of the package that talks to i3 or the X
// server and returns the log of commands and results.
func golden(t *testing.T) string {
	d := t.TempDir()
	for name, body := range map[string]string{"i3-msg": stubI3, "xrandr": stubXrandr} {
		if err := os.WriteFile(filepath.Join(d, name), []byte(fmt.Sprintf(body, d, goldenTree)), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	t.Setenv("PATH", d)
	t.Setenv("DISPLAY", "")
	t.Setenv("XDG_STATE_HOME", t.TempDir())
	t.Setenv("XDG_DATA_HOME", t.TempDir())
	logf := func(f string, a ...any) {
		fh, _ := os.OpenFile(filepath.Join(d, "log"), os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o600)
		fmt.Fprintf(fh, "= "+f+"\n", a...)
		fh.Close()
	}
	sorted := func(m map[int64]string) string {
		var s []string
		for k, v := range m {
			s = append(s, fmt.Sprintf("%d:%s", k, v))
		}
		slices.Sort(s)
		return strings.Join(s, " ")
	}
	logf("Available %v", Available())
	now, err := Windows()
	logf("Windows %s %v", sorted(now), err)
	ids := NewIDs(map[int64]string{101: NoiseClass}, now, NoiseClass)
	slices.Sort(ids)
	logf("NewIDs %v", ids)
	logf("Show %d", Show([]int64{101, 999}))
	logf("KillNewParks %d", KillNewParks(map[int64]string{102: NoiseClass}, NoiseClass, "Reading Helper"))
	logf("Focused %d", Focused())
	FocusBack(102)
	FocusBack(0)
	logf("VirtReady %v", VirtReady())
	logf("MoveToVirt %d", MoveToVirt([]int64{101}))
	made, err := SetupVirt()
	logf("SetupVirt %v %v", made, err)
	logf("VirtReady %v", VirtReady())
	logf("MoveToVirt %d", MoveToVirt([]int64{101, 102}))
	logf("RescueStrays %v", RescueStrays())
	ms, err := monitors()
	x, h, ok := barrierLine(ms)
	logf("barrierLine %d %d %v %v", x, h, ok, err)
	b, err := BlockVirt()
	logf("BlockVirt %v %v", b == nil, err)
	logf("Refresh/PointerInside nil %v", b.PointerInside())
	removed, err := TeardownVirt()
	logf("TeardownVirt %v %v", removed, err)
	cfg := filepath.Join(t.TempDir(), "config")
	_ = os.WriteFile(cfg, []byte(RuleSnippet("Reading Helper")+"\n"), 0o600)
	logf("RuleInstalled %v %v", RuleInstalled(cfg, "Reading Helper"), RuleInstalled(cfg, "Page.Saver"))
	logf("RuleSnippet %s", RuleSnippet("Page.Saver"))
	out, _ := os.ReadFile(filepath.Join(d, "log"))
	return string(out)
}

// Everything the package does under i3 stays exactly as before the window manager interface
// (testdata/i3-golden.log, written by the version before it).
func TestI3Golden(t *testing.T) {
	got := golden(t)
	if os.Getenv("WRITE_GOLDEN") != "" {
		_ = os.WriteFile("testdata/i3-golden.log", []byte(got), 0o600)
		return
	}
	want, err := os.ReadFile("testdata/i3-golden.log")
	if err != nil {
		t.Fatal(err)
	}
	if got != string(want) {
		t.Errorf("i3 behaviour changed:\n%s", got)
	}
}
