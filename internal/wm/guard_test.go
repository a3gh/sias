package wm

import (
	"encoding/json"
	"reflect"
	"testing"
)

func TestStrays(t *testing.T) {
	tree := `{"type":"root","nodes":[
	  {"type":"output","name":"HDMI-A-0","nodes":[{"type":"con","nodes":[
	    {"type":"workspace","name":"4","nodes":[{"id":1,"window":11,"window_properties":{"class":"st-256color"}}]}]}]},
	  {"type":"output","name":"rh-virt","nodes":[{"type":"con","nodes":[
	    {"type":"workspace","name":"rh","nodes":[
	      {"id":2,"window":12,"window_properties":{"class":"Brave-browser"}},
	      {"id":3,"type":"con","nodes":[{"id":4,"window":14,"window_properties":{"class":"Gimp"}}]}],
	     "floating_nodes":[{"id":5,"type":"floating_con","nodes":[{"id":6,"window":16,"window_properties":{"class":"st-256color"}}]}]}]}]},
	  {"type":"output","name":"__i3","nodes":[{"type":"con","nodes":[
	    {"type":"workspace","name":"__i3_scratch","floating_nodes":[{"id":7,"window":17,"window_properties":{"class":"Gimp"}}]}]}]}]}`
	var root node
	if err := json.Unmarshal([]byte(tree), &root); err != nil {
		t.Fatal(err)
	}
	got := strays(root)
	want := []stray{{4, "Gimp"}, {6, "st-256color"}}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("%v, erwartet %v", got, want)
	}
}

func TestTarget(t *testing.T) {
	ws := []workspace{
		{Name: "rh", Output: VirtOutput, Visible: true, Focused: true},
		{Name: "1", Output: "HDMI-A-0"},
		{Name: "4", Output: "HDMI-A-0", Visible: true},
	}
	if got := target(ws); got != "4" {
		t.Fatalf("Ziel %q, erwartet den sichtbaren echten Workspace 4", got)
	}
	ws[2].Focused = true
	ws = append(ws, workspace{Name: "9", Output: "DP-1", Visible: true})
	if got := target(ws); got != "4" {
		t.Fatalf("Ziel %q, erwartet den fokussierten 4", got)
	}
	if got := target([]workspace{{Name: "rh", Output: VirtOutput, Visible: true}}); got != "" {
		t.Fatalf("ohne echten Monitor: %q", got)
	}
}
