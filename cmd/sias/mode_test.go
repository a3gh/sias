package main

import (
	"testing"
	"time"
)

func TestModeUntil(t *testing.T) {
	now := time.Date(2026, 12, 7, 12, 0, 0, 0, time.Local)
	cases := []struct {
		args []string
		want time.Time
	}{
		{[]string{"2h"}, now.Add(2 * time.Hour)},
		{[]string{"bis", "18:00"}, time.Date(2026, 12, 7, 18, 0, 0, 0, time.Local)},
		{[]string{"bis", "08:30"}, time.Date(2026, 12, 8, 8, 30, 0, 0, time.Local)}, // tomorrow
	}
	for _, c := range cases {
		got, err := modeUntil(c.args, now)
		if err != nil || !got.Equal(c.want) {
			t.Errorf("modeUntil(%v) = %v, %v", c.args, got, err)
		}
	}
	for _, bad := range [][]string{{"-1h"}, {"bis", "25:00"}, {"morgen"}, {"bis"}} {
		if _, err := modeUntil(bad, now); err == nil {
			t.Errorf("modeUntil(%v) ohne Fehler", bad)
		}
	}
}
