package daemon

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"testing"
	"time"

	"sias/internal/calibrate"
	"sias/internal/state"
)

func TestRunExitsWhenOff(t *testing.T) {
	t.Setenv("XDG_STATE_HOME", t.TempDir())
	var lines []string
	err := Run(context.Background(), Config{Log: func(f string, a ...any) { lines = append(lines, f) }})
	if err != nil || len(lines) != 1 {
		t.Fatalf("Run bei AUS: %v %v", err, lines)
	}
}

func TestWaitUntilStopsOnKill(t *testing.T) {
	t.Setenv("XDG_STATE_HOME", t.TempDir())
	if err := state.Save(state.State{Enabled: true}); err != nil {
		t.Fatal(err)
	}
	go func() {
		time.Sleep(200 * time.Millisecond)
		_ = state.Save(state.State{Enabled: false})
	}()
	t0 := time.Now()
	err := waitUntil(context.Background(), t0.Add(time.Minute))
	if !errors.Is(err, errOff) || time.Since(t0) > 5*time.Second {
		t.Fatalf("waitUntil: %v nach %v", err, time.Since(t0))
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if err := waitUntil(ctx, time.Now().Add(time.Minute)); !errors.Is(err, context.Canceled) {
		t.Fatalf("Abbruch nicht erkannt: %v", err)
	}
}

func TestStatusFile(t *testing.T) {
	t.Setenv("XDG_RUNTIME_DIR", t.TempDir())
	if _, ok := ReadStatus(); ok {
		t.Fatal("Status ohne Datei")
	}
	writeStatus("wartet", time.Now())
	s, ok := ReadStatus()
	if !ok || s.PID != os.Getpid() || s.Phase != "wartet" {
		t.Fatalf("Status: %+v %v", s, ok)
	}
	p, _ := StatusFile()
	_ = os.WriteFile(p, []byte(`{"pid":999999999,"phase":"Sitzung"}`), 0o600)
	if _, ok := ReadStatus(); ok {
		t.Fatal("toter Prozess als laufend gemeldet")
	}
}

func TestCalibrationRoundTrip(t *testing.T) {
	d := t.TempDir()
	t.Setenv("XDG_STATE_HOME", d)
	if _, err := LoadCalibration(); err == nil {
		t.Fatal("fehlende Kalibrierung nicht gemeldet")
	}
	in := calibrate.Stats{Tage: 90, Besuche: 1234}
	in.Wochenprofil[2][14] = 0.5
	if err := SaveCalibration(in); err != nil {
		t.Fatal(err)
	}
	out, err := LoadCalibration()
	if err != nil || out.Besuche != 1234 || out.Wochenprofil[2][14] != 0.5 {
		t.Fatalf("Kalibrierung: %+v %v", out, err)
	}
	if fi, err := os.Stat(filepath.Join(d, "sias", "calibration.json")); err != nil || fi.Mode().Perm() != 0o600 {
		t.Fatalf("Dateirechte: %v %v", fi, err)
	}
}
