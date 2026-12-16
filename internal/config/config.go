// Package config reads and writes the configuration file (OPEN-SOURCE.md chapter 5):
// settings of one installation that a person chooses – your real browser profile, data volume,
// guard thresholds, browser program and data folder. Runtime switches (on/off, pause, mode)
// stay in state.json.
//
// Every setting is a Key with a dotted name ("browser.real_profile"). The CLI (sias config)
// and a later graphical interface use the same table: list with value, default and origin,
// set one value, reset it – without editing the file by hand.
//
// Precedence per value: environment variable > config.toml > old field in state.json (read
// only, from before the file existed) > built-in default. Without a file everything behaves
// as before.
package config

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sias/internal/compat"
	"sias/internal/defaults"
	"sias/internal/guard"
	"sias/internal/state"
	"slices"
	"sort"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/BurntSushi/toml"
)

// Config is the effective configuration.
type Config struct {
	Browser Browser `toml:"browser"`
	Budget  Budget  `toml:"budget"`
	Guard   Guard   `toml:"guard"`
	Input   Input   `toml:"input"`
	Display Display `toml:"display"`
}

// Browser: program and folders of your browser.
type Browser struct {
	Binary      string `toml:"binary"`       // empty = search in PATH
	DataDir     string `toml:"data_dir"`     // empty = the browser's standard folder
	RealProfile string `toml:"real_profile"` // empty = "Default"
}

// Budget: estimated data volume of the noise, in MB.
type Budget struct {
	DayMB   int64 `toml:"day_mb"`
	MonthMB int64 `toml:"month_mb"`
}

// Display: the virtual monitor of the noise windows.
type Display struct {
	VirtualSize string `toml:"virtual_size"` // "WxH"; empty = drawn per installation
}

// ParseSize reads "WxH" (800x600 to 3840x2160).
func ParseSize(s string) (w, h int, err error) {
	if _, err := fmt.Sscanf(strings.ToLower(strings.TrimSpace(s)), "%dx%d", &w, &h); err != nil {
		return 0, 0, fmt.Errorf("%q: Größe als BreitexHöhe, z. B. 1440x900", s)
	}
	if w < 800 || h < 600 || w > 3840 || h > 2160 {
		return 0, 0, fmt.Errorf("%q: zwischen 800x600 und 3840x2160", s)
	}
	return w, h, nil
}

// Input: how the personas type.
type Input struct {
	Keyboard string `toml:"keyboard"` // auto (empty) | qwertz | qwerty | azerty
}

// Guard: when sias leaves the computer alone.
type Guard struct {
	MinBattery    int     `toml:"min_battery"`
	BatteryFactor float64 `toml:"battery_factor"`
	LoadPerCPU    float64 `toml:"load_per_cpu"`
}

// Limits returns the guard thresholds.
func (c Config) Limits() guard.Limits {
	return guard.Limits{MinBattery: c.Guard.MinBattery, BatteryFactor: c.Guard.BatteryFactor, LoadPerCPU: c.Guard.LoadPerCPU}
}

// Default returns the built-in values.
func Default() Config {
	return Config{
		Budget: Budget{DayMB: defaults.DefaultDayMB, MonthMB: defaults.DefaultMonthMB},
		Guard: Guard{
			MinBattery:    defaults.MinBattery,
			BatteryFactor: defaults.BatteryFactor,
			LoadPerCPU:    defaults.LoadPerCPU,
		},
	}
}

// Origin of a value.
const (
	FromDefault = "default"
	FromFile    = "file"
	FromState   = "state"
	FromEnv     = "env"
)

// Key describes one setting.
type Key struct {
	Name  string // dotted, e.g. "budget.day_mb"
	Kind  string // "string" | "int" | "float"
	Env   string // environment variable that overrides the value, or ""
	Desc  string // German, for CLI and interface
	get   func(*Config) any
	set   func(*Config, string) error
	check func(*Config) error
}

func (k Key) section() string { s, _, _ := strings.Cut(k.Name, "."); return s }
func (k Key) field() string   { _, f, _ := strings.Cut(k.Name, "."); return f }

// Keys lists all settings in a stable order.
var Keys = []Key{
	{Name: "browser.binary", Kind: "string", Env: "SIAS_BRAVE",
		Desc: "Browser-Programm (leer = im Suchpfad suchen)",
		get:  func(c *Config) any { return c.Browser.Binary },
		set:  func(c *Config, v string) error { c.Browser.Binary = v; return nil }},
	{Name: "browser.data_dir", Kind: "string", Env: "SIAS_BRAVE_DATA",
		Desc: "Datenordner des Browsers (leer = Standardordner)",
		get:  func(c *Config) any { return c.Browser.DataDir },
		set:  func(c *Config, v string) error { c.Browser.DataDir = v; return nil }},
	{Name: "browser.real_profile", Kind: "string",
		Desc: "Ordner deines eigenen Browser-Profils (leer = \"Default\")",
		get:  func(c *Config) any { return c.Browser.RealProfile },
		set:  func(c *Config, v string) error { c.Browser.RealProfile = v; return nil }},
	{Name: "budget.day_mb", Kind: "int",
		Desc:  "Datenvolumen des Rauschens pro Tag in MB",
		get:   func(c *Config) any { return c.Budget.DayMB },
		set:   func(c *Config, v string) error { return setInt(&c.Budget.DayMB, v) },
		check: func(c *Config) error { return positive(c.Budget.DayMB) }},
	{Name: "budget.month_mb", Kind: "int",
		Desc:  "Datenvolumen des Rauschens pro Monat in MB",
		get:   func(c *Config) any { return c.Budget.MonthMB },
		set:   func(c *Config, v string) error { return setInt(&c.Budget.MonthMB, v) },
		check: func(c *Config) error { return positive(c.Budget.MonthMB) }},
	{Name: "guard.min_battery", Kind: "int",
		Desc: "Akkustand in Prozent, unter dem im Akkubetrieb keine Sitzungen laufen",
		get:  func(c *Config) any { return c.Guard.MinBattery },
		set: func(c *Config, v string) error {
			var n int64
			err := setInt(&n, v)
			c.Guard.MinBattery = int(n)
			return err
		},
		check: func(c *Config) error { return between(float64(c.Guard.MinBattery), 0, 100) }},
	{Name: "guard.battery_factor", Kind: "float",
		Desc:  "Anteil der Sitzungen im Akkubetrieb (0 = keine, 1 = wie am Netz)",
		get:   func(c *Config) any { return c.Guard.BatteryFactor },
		set:   func(c *Config, v string) error { return setFloat(&c.Guard.BatteryFactor, v) },
		check: func(c *Config) error { return between(c.Guard.BatteryFactor, 0, 1) }},
	{Name: "guard.load_per_cpu", Kind: "float",
		Desc:  "Systemlast (5 Minuten) je Prozessorkern, ab der sias pausiert",
		get:   func(c *Config) any { return c.Guard.LoadPerCPU },
		set:   func(c *Config, v string) error { return setFloat(&c.Guard.LoadPerCPU, v) },
		check: func(c *Config) error { return between(c.Guard.LoadPerCPU, 0.05, 64) }},
	{Name: "display.virtual_size", Kind: "string",
		Desc: "Größe des virtuellen Monitors der Rausch-Fenster, z. B. 1440x900 (leer = je Installation gezogen); gilt beim nächsten Anlegen",
		get:  func(c *Config) any { return c.Display.VirtualSize },
		set: func(c *Config, v string) error {
			c.Display.VirtualSize = strings.ToLower(strings.TrimSpace(v))
			return nil
		},
		check: func(c *Config) error {
			if c.Display.VirtualSize == "" {
				return nil
			}
			_, _, err := ParseSize(c.Display.VirtualSize)
			return err
		}},
	{Name: "input.keyboard", Kind: "string",
		Desc: "Tastaturlayout für die Tippfehler der Personas: auto (vom System), qwertz, qwerty, azerty",
		get:  func(c *Config) any { return c.Input.Keyboard },
		set:  func(c *Config, v string) error { c.Input.Keyboard = strings.ToLower(strings.TrimSpace(v)); return nil },
		check: func(c *Config) error {
			if c.Input.Keyboard == "" || slices.Contains(keyboards, c.Input.Keyboard) {
				return nil
			}
			return fmt.Errorf("unbekannt: %q (%s)", c.Input.Keyboard, strings.Join(keyboards, ", "))
		}},
}

// keyboards: the values of input.keyboard.
var keyboards = []string{"auto", "qwertz", "qwerty", "azerty"}

// Lookup finds a key by its dotted name.
func Lookup(name string) (Key, bool) {
	for _, k := range Keys {
		if k.Name == name {
			return k, true
		}
	}
	return Key{}, false
}

func setInt(p *int64, v string) error {
	n, err := strconv.ParseInt(strings.TrimSpace(v), 10, 64)
	if err != nil {
		return fmt.Errorf("%q ist keine ganze Zahl", v)
	}
	*p = n
	return nil
}

func setFloat(p *float64, v string) error {
	f, err := strconv.ParseFloat(strings.TrimSpace(strings.ReplaceAll(v, ",", ".")), 64)
	if err != nil {
		return fmt.Errorf("%q ist keine Zahl", v)
	}
	*p = f
	return nil
}

func positive(n int64) error {
	if n <= 0 {
		return fmt.Errorf("muss größer als 0 sein, ist %d", n)
	}
	return nil
}

func between(v, lo, hi float64) error {
	if v < lo || v > hi {
		return fmt.Errorf("muss zwischen %g und %g liegen, ist %g", lo, hi, v)
	}
	return nil
}

// Path returns the location of the file: $SIAS_CONFIG, otherwise
// $XDG_CONFIG_HOME/<state.Name()>/config.toml (in tests a folder that does not exist).
func Path() (string, error) {
	if p := os.Getenv("SIAS_CONFIG"); p != "" {
		return p, nil
	}
	if testing.Testing() {
		// Tests never read the real file; whoever needs one sets SIAS_CONFIG.
		return filepath.Join(os.TempDir(), fmt.Sprintf("sias-test-%d", os.Getpid()), "config.toml"), nil
	}
	d, err := os.UserConfigDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(d, state.Name(), "config.toml"), nil
}

// Loaded is the result of Load: the values and where each one comes from.
type Loaded struct {
	Config
	Path   string
	Exists bool
	Origin map[string]string // key name → From*
}

// Load reads the configuration. A missing file is no error (built-in defaults); a file with
// syntax errors, unknown keys or values out of range is. With an error the result still holds
// the defaults plus environment variables, for callers that must keep working (kill switch,
// native messaging host, finding Brave); the service refuses sessions on the error.
func Load() (Loaded, error) {
	p, err := Path()
	if err != nil {
		return Loaded{}, err
	}
	b, rerr := os.ReadFile(p)
	if rerr != nil && !errors.Is(rerr, os.ErrNotExist) {
		return Loaded{Path: p}, rerr
	}
	l, err := parse(string(b))
	l.Path, l.Exists = p, rerr == nil
	if err != nil {
		l.Config = Default()
		for _, k := range Keys {
			l.Origin[k.Name] = FromDefault
		}
		env(&l)
		return l, fmt.Errorf("%s: %w", p, err)
	}
	legacy(&l)
	env(&l)
	return l, nil
}

// parse decodes the file text over the defaults and checks it.
func parse(text string) (Loaded, error) {
	l := Loaded{Config: Default(), Origin: map[string]string{}}
	for _, k := range Keys {
		l.Origin[k.Name] = FromDefault
	}
	md, err := compat.DecodeTOML(text, &l.Config)
	if err != nil {
		return l, err
	}
	if und := md.Undecoded(); len(und) > 0 {
		var names []string
		for _, u := range und {
			names = append(names, u.String())
		}
		sort.Strings(names)
		return l, fmt.Errorf("unbekannte Einstellung %s (sias config zeigt alle)", strings.Join(names, ", "))
	}
	for _, k := range Keys {
		if md.IsDefined(k.section(), k.field()) {
			l.Origin[k.Name] = FromFile
		}
		if k.check != nil {
			if err := k.check(&l.Config); err != nil {
				return l, fmt.Errorf("%s %v", k.Name, err)
			}
		}
	}
	return l, nil
}

// legacy takes over values that `sias profiles real` stored in state.json before 14.12.2026,
// as long as the file does not set them. Read only; the state folder is not created.
func legacy(l *Loaded) {
	if testing.Testing() && os.Getenv("XDG_STATE_HOME") == "" {
		return // tests never read the real state
	}
	base, err := state.StateBase()
	if err != nil {
		return
	}
	b, err := os.ReadFile(filepath.Join(base, state.Name(), "state.json"))
	if err != nil {
		return
	}
	var st state.State
	if compat.UnmarshalJSON(b, &st) != nil {
		return
	}
	if st.RealProfileDir != "" && l.Origin["browser.real_profile"] == FromDefault {
		l.Browser.RealProfile = st.RealProfileDir
		l.Origin["browser.real_profile"] = FromState
	}
	if st.BudgetDayMB > 0 && l.Origin["budget.day_mb"] == FromDefault {
		l.Budget.DayMB = st.BudgetDayMB
		l.Origin["budget.day_mb"] = FromState
	}
	if st.BudgetMonthMB > 0 && l.Origin["budget.month_mb"] == FromDefault {
		l.Budget.MonthMB = st.BudgetMonthMB
		l.Origin["budget.month_mb"] = FromState
	}
}

func env(l *Loaded) {
	for _, k := range Keys {
		if k.Env == "" {
			continue
		}
		if v := os.Getenv(k.Env); v != "" {
			_ = k.set(&l.Config, v)
			l.Origin[k.Name] = FromEnv
		}
	}
}

// Reset moves the file aside (config.toml.bak-<time>) so that the defaults apply again – the
// way out of a broken file without an editor. Returns the backup path ("" if there was no file).
func Reset() (string, error) {
	p, err := Path()
	if err != nil {
		return "", err
	}
	if _, err := os.Stat(p); errors.Is(err, os.ErrNotExist) {
		return "", nil
	}
	bak := p + ".bak-" + time.Now().Format("20060102-150405")
	return bak, os.Rename(p, bak)
}

// Set writes one value into the file (created if missing). Only the line of this key changes;
// comments and order stay. The value is checked before anything is written.
func Set(name, value string) error { return edit(name, &value) }

// Unset removes the key from the file: the default applies again.
func Unset(name string) error { return edit(name, nil) }

func edit(name string, value *string) error {
	k, ok := Lookup(name)
	if !ok {
		return fmt.Errorf("unbekannte Einstellung %q (sias config zeigt alle)", name)
	}
	p, err := Path()
	if err != nil {
		return err
	}
	old, err := os.ReadFile(p)
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		return err
	}
	if value == nil && old == nil {
		return nil
	}
	if _, err := parse(string(old)); err != nil {
		return fmt.Errorf("%s ist fehlerhaft (berichtigen oder sias config reset): %w", p, err)
	}
	var line string
	if value != nil {
		var c Config
		if err := k.set(&c, *value); err != nil {
			return fmt.Errorf("%s: %w", name, err)
		}
		line = k.field() + " = " + literal(k.get(&c))
	}
	text := replaceLine(string(old), k.section(), k.field(), line)
	if _, err := parse(text); err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(p), 0o700); err != nil {
		return err
	}
	tmp := p + ".tmp"
	if err := os.WriteFile(tmp, []byte(text), 0o600); err != nil {
		return err
	}
	return os.Rename(tmp, p)
}

// literal formats a value as TOML.
func literal(v any) string {
	var buf bytes.Buffer
	_ = toml.NewEncoder(&buf).Encode(map[string]any{"v": v})
	_, s, _ := strings.Cut(strings.TrimSpace(buf.String()), "= ")
	return s
}

// replaceLine sets (line != "") or deletes (line == "") key in [section] and keeps every other
// line. A missing section is appended.
func replaceLine(text, section, key, line string) string {
	lines := strings.Split(text, "\n")
	if text == "" {
		lines = nil
	}
	cur, secEnd, found := "", -1, -1
	for i, l := range lines {
		t := strings.TrimSpace(l)
		if strings.HasPrefix(t, "[") && !strings.HasPrefix(t, "[[") {
			cur = strings.TrimSpace(strings.Trim(strings.SplitN(t, "#", 2)[0], " []"))
			if cur == section {
				secEnd = i + 1
			}
			continue
		}
		if cur != section {
			continue
		}
		if k, _, ok := strings.Cut(t, "="); ok && !strings.HasPrefix(t, "#") && strings.Trim(strings.TrimSpace(k), `"`) == key {
			found = i
		}
		if t != "" && !strings.HasPrefix(t, "#") {
			secEnd = i + 1
		}
	}
	switch {
	case found >= 0 && line == "":
		lines = append(lines[:found], lines[found+1:]...)
	case found >= 0:
		lines[found] = line
	case line == "":
	case secEnd >= 0:
		lines = append(lines[:secEnd], append([]string{line}, lines[secEnd:]...)...)
	default:
		for len(lines) > 0 && lines[len(lines)-1] == "" {
			lines = lines[:len(lines)-1]
		}
		if len(lines) > 0 {
			lines = append(lines, "")
		}
		lines = append(lines, "["+section+"]", line)
	}
	out := strings.Join(lines, "\n")
	if out != "" && !strings.HasSuffix(out, "\n") {
		out += "\n"
	}
	return out
}

// Entry is one key as the CLI (-json) and an interface see it.
type Entry struct {
	Key         string `json:"key"`
	Kind        string `json:"kind"`
	Value       any    `json:"value"`
	Default     any    `json:"default"`
	Origin      string `json:"origin"`
	Env         string `json:"env,omitempty"`
	Description string `json:"description"`
}

// Report is the complete view: file, error, all keys.
type Report struct {
	Path    string  `json:"path"`
	Exists  bool    `json:"exists"`
	Error   string  `json:"error,omitempty"`
	Entries []Entry `json:"entries"`
}

// Describe builds the report from the result of Load (also if Load failed).
func Describe(l Loaded, err error) Report {
	r := Report{Path: l.Path, Exists: l.Exists}
	if err != nil {
		r.Error = err.Error()
	}
	def := Default()
	for _, k := range Keys {
		e := Entry{Key: k.Name, Kind: k.Kind, Default: k.get(&def), Origin: l.Origin[k.Name], Env: k.Env, Description: k.Desc}
		if err == nil {
			e.Value = k.get(&l.Config)
		}
		r.Entries = append(r.Entries, e)
	}
	return r
}

// JSON renders the report for programs.
func (r Report) JSON() ([]byte, error) { return json.MarshalIndent(r, "", "  ") }

// Template returns a commented file with every key at its default (for `sias config template`).
func Template() string {
	var b strings.Builder
	b.WriteString("# Konfiguration von sias. Jede Zeile ist optional; fehlt sie, gilt der Standardwert.\n")
	b.WriteString("# Ändern geht auch ohne Editor: sias config set <schlüssel> <wert>\n")
	def := Default()
	sec := ""
	for _, k := range Keys {
		if k.section() != sec {
			sec = k.section()
			b.WriteString("\n[" + sec + "]\n")
		}
		b.WriteString("# " + k.Desc + "\n")
		b.WriteString("# " + k.field() + " = " + literal(k.get(&def)) + "\n")
	}
	return b.String()
}
