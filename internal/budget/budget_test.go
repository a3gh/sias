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

func TestCaptchas(t *testing.T) {
	dir := t.TempDir()
	day := time.Date(2026, 12, 7, 10, 0, 0, 0, time.Local)
	for range 3 {
		if err := AddCaptcha(dir, day); err != nil {
			t.Fatal(err)
		}
	}
	u, _ := Load(dir)
	if d, m := u.Captchas(day); d != 3 || m != 3 {
		t.Errorf("%d/%d", d, m)
	}
	if d, m := u.Captchas(day.AddDate(0, 0, 1)); d != 0 || m != 3 {
		t.Errorf("nächster Tag %d/%d", d, m)
	}
}

func TestMonthRate(t *testing.T) {
	dir := t.TempDir()
	day := time.Date(2026, 12, 7, 10, 0, 0, 0, time.Local)
	_ = AddPages(dir, 40, day)
	_ = AddCaptcha(dir, day)
	u, _ := Load(dir)
	if p, c := u.MonthRate(day); p != 40 || c != 1 {
		t.Errorf("%d/%d", p, c)
	}
	if p, c := u.MonthRate(day.AddDate(0, 1, 0)); p != 0 || c != 0 {
		t.Errorf("nächster Monat %d/%d", p, c)
	}
}
