package brave

import (
	"reflect"
	"testing"
)

func TestFixProfileState(t *testing.T) {
	noise := []string{"Profile 1", "Profile 4"}
	p := map[string]any{"last_used": "Profile 1", "last_active_profiles": []any{"Default", "Profile 1"},
		"info_cache": map[string]any{"Default": map[string]any{}, "Profile 1": map[string]any{}}}
	if !fixProfileState(p, noise) {
		t.Fatal("keine Änderung")
	}
	if p["last_used"] != "Default" || !reflect.DeepEqual(p["last_active_profiles"], []any{"Default"}) {
		t.Fatalf("falsch: %v", p)
	}
	if fixProfileState(p, noise) {
		t.Fatal("zweiter Lauf ändert noch etwas")
	}

	// only the noise profile active, user profile is not called Default
	p = map[string]any{"last_used": "Profile 4", "last_active_profiles": []any{"Profile 4"},
		"info_cache": map[string]any{"Profile 2": map[string]any{}, "Profile 4": map[string]any{}}}
	fixProfileState(p, noise)
	if p["last_used"] != "Profile 2" || !reflect.DeepEqual(p["last_active_profiles"], []any{"Profile 2"}) {
		t.Fatalf("falsch: %v", p)
	}

	// user last in their own profile, but noise profile still active
	p = map[string]any{"last_used": "Default", "last_active_profiles": []any{"Profile 1", "Default"}}
	if !fixProfileState(p, noise) || !reflect.DeepEqual(p["last_active_profiles"], []any{"Default"}) {
		t.Fatalf("falsch: %v", p)
	}
}
