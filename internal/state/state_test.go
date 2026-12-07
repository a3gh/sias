package state

import (
	"testing"
	"time"
)

func TestLoadDefaultIsOff(t *testing.T) {
	t.Setenv("XDG_STATE_HOME", t.TempDir())
	s, err := Load()
	if err != nil {
		t.Fatal(err)
	}
	if s.Enabled || s.Active(time.Now()) || s.Describe(time.Now()) != "AUS" {
		t.Fatalf("ohne Datei nicht AUS: %+v", s)
	}
}

func TestSaveLoadPause(t *testing.T) {
	t.Setenv("XDG_STATE_HOME", t.TempDir())
	now := time.Now()
	if err := Save(State{Enabled: true, Mode: "parallel", PausedUntil: now.Add(time.Hour)}); err != nil {
		t.Fatal(err)
	}
	s, err := Load()
	if err != nil {
		t.Fatal(err)
	}
	if !s.Enabled || s.Mode != "parallel" || s.Active(now) || !s.Active(now.Add(2*time.Hour)) {
		t.Fatalf("Pause falsch: %+v", s)
	}
}

func TestLockSessionExclusive(t *testing.T) {
	t.Setenv("XDG_RUNTIME_DIR", t.TempDir())
	unlock, err := LockSession()
	if err != nil {
		t.Fatal(err)
	}
	if _, err := LockSession(); err == nil {
		t.Fatal("zweite Sitzung erlaubt")
	}
	unlock()
	unlock2, err := LockSession()
	if err != nil {
		t.Fatalf("nach Freigabe gesperrt: %v", err)
	}
	unlock2()
}

func TestModeAt(t *testing.T) {
	now := time.Date(2026, 12, 7, 12, 0, 0, 0, time.UTC)
	s := State{Enabled: true, Mode: "gemischt", TempMode: "parallel", TempModeUntil: now.Add(2 * time.Hour)}
	if s.ModeAt(now) != "parallel" || s.ModeAt(now.Add(3*time.Hour)) != "gemischt" {
		t.Errorf("ModeAt: %s / %s", s.ModeAt(now), s.ModeAt(now.Add(3*time.Hour)))
	}
	if d := s.Describe(now); d != "AN (Modus: parallel bis 07.12. 14:00, danach gemischt)" {
		t.Errorf("Describe: %s", d)
	}
}
