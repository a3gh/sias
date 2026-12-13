// Package budget zählt das Datenvolumen des Rauschens je Tag und Monat (Pflichtenheft 7.1).
// v1 schätzt: Seiten × PageBytes. Mit reinen Textseiten liegt das weit unter den Grenzen; echte
// Messung lohnt erst mit Video (P2). Gespeichert werden nur Zahlen.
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

// PageBytes: angenommenes Volumen je Seitenaufruf (bewusst großzügig).
const PageBytes = 3 << 20

// Standardgrenzen (Vorschlag aus 7.1).
const (
	DefaultDayMB   = vorgaben.DefaultDayMB
	DefaultMonthMB = vorgaben.DefaultMonthMB
)

// Usage ist der Zählerstand.
type Usage struct {
	Day        string `json:"day"` // 2006-01-02, Ortszeit
	DayBytes   int64  `json:"day_bytes"`
	Month      string `json:"month"` // 2006-01
	MonthBytes int64  `json:"month_bytes"`
	// Captchas des Rauschens (Abnahme 10.7: nicht häufiger als bei dir).
	DayCaptchas   int `json:"day_captchas,omitempty"`
	MonthCaptchas int `json:"month_captchas,omitempty"`
	MonthPages    int `json:"month_pages,omitempty"` // Seitenaufrufe (Captcha-Rate)
}

// roll setzt die Zähler an Tages-/Monatsgrenzen zurück.
func (u *Usage) roll(now time.Time) {
	if d := now.Format("2006-01-02"); u.Day != d {
		u.Day, u.DayBytes, u.DayCaptchas = d, 0, 0
	}
	if m := now.Format("2006-01"); u.Month != m {
		u.Month, u.MonthBytes, u.MonthCaptchas, u.MonthPages = m, 0, 0, 0
	}
}

// Add zählt n Bytes.
func (u *Usage) Add(n int64, now time.Time) {
	u.roll(now)
	u.DayBytes += n
	u.MonthBytes += n
}

// Exceeded: Grund, falls eine Grenze erreicht ist (MB; 0 = Standard).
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

// Today: Verbrauch heute und in diesem Monat (MB).
func (u Usage) Today(now time.Time) (dayMB, monthMB int64) {
	u.roll(now)
	return u.DayBytes >> 20, u.MonthBytes >> 20
}

func path(dir string) string { return filepath.Join(dir, "usage.json") }

// Load liest den Zählerstand aus dir (fehlt die Datei: leer).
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

// Save schreibt den Zählerstand atomar.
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

// Geschätzte Videorate je Qualität (Pflichtenheft 7.1: 480p ≈ 0,7–1 GB/h).
const (
	Video360 = 160 << 10 // Bytes/s, ≈ 0,55 GB/h
	Video480 = 260 << 10 // Bytes/s, ≈ 0,9 GB/h
)

// AddBytes zählt n Bytes zum gespeicherten Stand dazu.
func AddBytes(dir string, n int64, now time.Time) error {
	u, err := Load(dir)
	if err != nil {
		return err
	}
	u.Add(n, now)
	return Save(dir, u)
}

// AddPages zählt Seitenaufrufe zum gespeicherten Stand dazu.
func AddPages(dir string, pages int, now time.Time) error {
	u, err := Load(dir)
	if err != nil {
		return err
	}
	u.Add(int64(pages)*PageBytes, now)
	u.MonthPages += pages
	return Save(dir, u)
}

// AddCaptcha zählt ein Captcha zum gespeicherten Stand dazu.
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

// Captchas: Zahl der Captchas heute und in diesem Monat.
func (u Usage) Captchas(now time.Time) (day, month int) {
	u.roll(now)
	return u.DayCaptchas, u.MonthCaptchas
}

// MonthRate: Seitenaufrufe und Captchas in diesem Monat.
func (u Usage) MonthRate(now time.Time) (pages, captchas int) {
	u.roll(now)
	return u.MonthPages, u.MonthCaptchas
}
