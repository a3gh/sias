package budget

import (
	"testing"
	"time"
)

func TestRollAndExceeded(t *testing.T) {
	d := t.TempDir()
	day := time.Date(2026, 12, 6, 23, 0, 0, 0, time.Local)
	if err := AddPages(d, 100, day); err != nil {
		t.Fatal(err)
	}
	u, _ := Load(d)
	if dm, mm := u.Today(day); dm != 300 || mm != 300 {
		t.Fatal(dm, mm)
	}
	if u.Exceeded(day, 300, 0) == "" || u.Exceeded(day, 0, 0) != "" {
		t.Fatal("Tagesgrenze")
	}
	next := day.Add(2 * time.Hour) // neuer Tag, gleicher Monat
	if dm, mm := u.Today(next); dm != 0 || mm != 300 {
		t.Fatal("Tageswechsel", dm, mm)
	}
	if u.Exceeded(next, 300, 300) == "" {
		t.Fatal("Monatsgrenze")
	}
	if dm, mm := u.Today(time.Date(2027, 1, 1, 1, 0, 0, 0, time.Local)); dm != 0 || mm != 0 {
		t.Fatal("Monatswechsel")
	}
}
