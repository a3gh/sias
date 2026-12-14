// Package budget counts the noise's data volume per day and month (spec 7.1).
// v1 estimates: pages × PageBytes. With plain text pages that stays far below the limits; real
// measuring only pays off with video (P2). Only numbers are stored.
package budget

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"time"

	"sias/internal/vorgaben"
)

// PageBytes: assumed volume per page visit (deliberately generous).
const PageBytes = 3 << 20

// Default limits (proposal from 7.1).
const (
	DefaultDayMB   = vorgaben.DefaultDayMB
	DefaultMonthMB = vorgaben.DefaultMonthMB
)

// Usage is the counter state.
type Usage struct {
	Day        string `json:"day"` // 2006-01-02, local time
	DayBytes   int64  `json:"day_bytes"`
	Month      string `json:"month"` // 2006-01
	MonthBytes int64  `json:"month_bytes"`
	// captchas of the noise (acceptance 10.7: not more often than for you).
	DayCaptchas   int `json:"day_captchas,omitempty"`
	MonthCaptchas int `json:"month_captchas,omitempty"`
	MonthPages    int `json:"month_pages,omitempty"` // page visits (captcha rate)
}

// roll resets the counters at day/month boundaries.
func (u *Usage) roll(now time.Time) {
	if d := now.Format("2006-01-02"); u.Day != d {
		u.Day, u.DayBytes, u.DayCaptchas = d, 0, 0
	}
	if m := now.Format("2006-01"); u.Month != m {
		u.Month, u.MonthBytes, u.MonthCaptchas, u.MonthPages = m, 0, 0, 0
	}
}

// Add counts n bytes.
func (u *Usage) Add(n int64, now time.Time) {
	u.roll(now)
	u.DayBytes += n
	u.MonthBytes += n
}

// Exceeded: reason if a limit is reached (MB; 0 = default).
func (u Usage) Exceeded(now time.Time, dayMB, monthMB int64) string {
	u.roll(now)
	if dayMB <= 0 {
		dayMB = DefaultDayMB
	}
	if monthMB <= 0 {
		monthMB = DefaultMonthMB
	}
	switch {
	case u.DayBytes >= dayMB<<20:
		return fmt.Sprintf("Tagesbudget %d MB erreicht", dayMB)
	case u.MonthBytes >= monthMB<<20:
		return fmt.Sprintf("Monatsbudget %d MB erreicht", monthMB)
	}
	return ""
}

// Today: usage today and this month (MB).
func (u Usage) Today(now time.Time) (dayMB, monthMB int64) {
	u.roll(now)
	return u.DayBytes >> 20, u.MonthBytes >> 20
}

func path(dir string) string { return filepath.Join(dir, "usage.json") }

// Load reads the counter state from dir (file missing: empty).
func Load(dir string) (Usage, error) {
	var u Usage
	b, err := os.ReadFile(path(dir))
	if errors.Is(err, os.ErrNotExist) {
		return u, nil
	}
	if err != nil {
		return u, err
	}
	return u, json.Unmarshal(b, &u)
}

// Save writes the counter state atomically.
func Save(dir string, u Usage) error {
	b, err := json.Marshal(u)
	if err != nil {
		return err
	}
	tmp := path(dir) + ".tmp"
	if err := os.WriteFile(tmp, b, 0o600); err != nil {
		return err
	}
	return os.Rename(tmp, path(dir))
}

// Estimated video rate per quality (spec 7.1: 480p ≈ 0.7–1 GB/h).
const (
	Video360 = 160 << 10 // bytes/s, ≈ 0.55 GB/h
	Video480 = 260 << 10 // bytes/s, ≈ 0.9 GB/h
)

// AddBytes adds n bytes to the stored state.
func AddBytes(dir string, n int64, now time.Time) error {
	u, err := Load(dir)
	if err != nil {
		return err
	}
	u.Add(n, now)
	return Save(dir, u)
}

// AddPages adds page visits to the stored state.
func AddPages(dir string, pages int, now time.Time) error {
	u, err := Load(dir)
	if err != nil {
		return err
	}
	u.Add(int64(pages)*PageBytes, now)
	u.MonthPages += pages
	return Save(dir, u)
}

// AddCaptcha adds one captcha to the stored state.
func AddCaptcha(dir string, now time.Time) error {
	u, err := Load(dir)
	if err != nil {
		return err
	}
	u.roll(now)
	u.DayCaptchas++
	u.MonthCaptchas++
	return Save(dir, u)
}

// Captchas: number of captchas today and this month.
func (u Usage) Captchas(now time.Time) (day, month int) {
	u.roll(now)
	return u.DayCaptchas, u.MonthCaptchas
}

// MonthRate: page visits and captchas this month.
func (u Usage) MonthRate(now time.Time) (pages, captchas int) {
	u.roll(now)
	return u.MonthPages, u.MonthCaptchas
}
