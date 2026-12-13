package brave

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"sort"
	"strings"
)

// SyncKeys sind die Einstellungen, die das Netzverhalten oder den Fingerabdruck betreffen und im
// Rausch-Profil genau wie in deinem Profil sein müssen (F-B5). Fehlt ein Schlüssel in deinem
// Profil, gilt dort der Brave-Standard – dann wird er auch im Rausch-Profil entfernt.
// Ganze Teilbäume werden als Einheit verglichen. Die globalen Shields-Stufen (Tracker, Werbung,
// Fingerprinting, Cookies, HTTPS) speichert Brave dagegen als Wildcard-Ausnahmen – siehe
// globalExceptions. Rein optische Einstellungen gehören nicht hierher.
// Die Sprachen (intl.*) kommen nicht aus deinem Profil, sondern aus der Persona: LangKeys.
var SyncKeys = []string{
	"brave.de_amp.enabled",
	"brave.debounce.enabled",
	"brave.reduce_language",
	"profile.cookie_controls_mode",
	"profile.block_third_party_cookies",
	"profile.default_content_setting_values",
	"enable_do_not_track",
	"net.network_prediction_options",
	"webrtc.ip_handling_policy",
	"webrtc.multiple_routes_enabled",
	"webrtc.nonproxied_udp_enabled",
	"https_only_mode_enabled",
	"https_upgrades",
	"safebrowsing.enabled",
	"safebrowsing.enhanced",
	"search.suggest_enabled",
}

// LangKeys: Spracheinstellungen, die Brave für Accept-Language nutzt. Sie werden je Rausch-Profil
// auf die Sprachen seiner Persona gesetzt (F-P7), Format „de-DE,de,en“.
var LangKeys = []string{"intl.accept_languages", "intl.selected_languages"}

// CompareLanguages meldet, wo die Sprachen eines Rausch-Profils von langs abweichen. Liest nur.
func CompareLanguages(dataDir, dir, langs string) ([]Diff, error) {
	n, err := readPrefs(filepath.Join(dataDir, dir, "Preferences"))
	if err != nil {
		return nil, err
	}
	var out []Diff
	for _, k := range LangKeys {
		if nv := get(n, k); !equal(nv, langs) {
			out = append(out, Diff{Key: k, User: langs, Noise: nv, Persona: true})
		}
	}
	return out, nil
}

// SetLanguages setzt die LangKeys der Rausch-Profile (Ordner → Sprachen). Nur bei beendetem
// Brave. Rückgabe: Zahl geänderter Profile.
func SetLanguages(dataDir string, langs map[string]string) (int, error) {
	if RunningFor(dataDir) {
		return 0, errors.New("Brave läuft")
	}
	changed := 0
	for _, dir := range sortedDirs(langs) {
		l := langs[dir]
		if l == "" {
			continue
		}
		err := patchJSON(filepath.Join(dataDir, dir, "Preferences"), func(m map[string]any) error {
			did := false
			for _, k := range LangKeys {
				if !equal(get(m, k), l) {
					set(m, k, l)
					did = true
				}
			}
			if !did {
				return errUnchanged
			}
			return nil
		})
		if errors.Is(err, errUnchanged) {
			continue
		}
		if err != nil {
			return changed, fmt.Errorf("%s: %w", dir, err)
		}
		changed++
	}
	return changed, nil
}

func sortedDirs(m map[string]string) []string {
	ks := make([]string, 0, len(m))
	for k := range m {
		ks = append(ks, k)
	}
	sort.Strings(ks)
	return ks
}

// Diff ist eine abweichende Einstellung. Extension=true: Erweiterung, die nur in deinem Profil
// installiert ist (kann sias nicht selbst installieren).
type Diff struct {
	Key       string
	User      any
	Noise     any
	Extension bool
	Persona   bool // Sollwert kommt aus der Persona, nicht aus deinem Profil
}

func (d Diff) String() string {
	if d.Extension {
		return fmt.Sprintf("Erweiterung %s fehlt im Rausch-Profil", d.Key)
	}
	if d.Persona {
		return fmt.Sprintf("%s: Persona %s, Rausch-Profil %s", d.Key, show(d.User), show(d.Noise))
	}
	return fmt.Sprintf("%s: dein Profil %s, Rausch-Profil %s", d.Key, show(d.User), show(d.Noise))
}

func show(v any) string {
	if v == nil {
		return "Standard"
	}
	b, _ := json.Marshal(v)
	s := string(b)
	if len(s) > 60 {
		s = s[:57] + "..."
	}
	return s
}

// CompareSettings vergleicht die Datenschutz-Einstellungen von deinem Profil (userDir) mit
// einem Rausch-Profil. Liest nur.
func CompareSettings(dataDir, userDir, noiseDir string) ([]Diff, error) {
	u, err := readPrefs(filepath.Join(dataDir, userDir, "Preferences"))
	if err != nil {
		return nil, err
	}
	n, err := readPrefs(filepath.Join(dataDir, noiseDir, "Preferences"))
	if err != nil {
		return nil, err
	}
	return compare(u, n), nil
}

func compare(u, n map[string]any) []Diff {
	var out []Diff
	for _, k := range SyncKeys {
		uv, nv := get(u, k), get(n, k)
		if !equal(uv, nv) {
			out = append(out, Diff{Key: k, User: uv, Noise: nv})
		}
	}
	ug, ng := globalExceptions(u), globalExceptions(n)
	for _, k := range unionKeys(ug, ng) {
		uv, nv := setting(ug[k]), setting(ng[k])
		if !equal(uv, nv) {
			out = append(out, Diff{Key: "Shields " + strings.Replace(k, "\x00", " ", 1), User: uv, Noise: nv})
		}
	}
	ue, ne := userExtensions(u), userExtensions(n)
	var missing []string
	for id, name := range ue {
		if _, ok := ne[id]; !ok {
			missing = append(missing, id+" ("+name+")")
		}
	}
	sort.Strings(missing)
	for _, m := range missing {
		out = append(out, Diff{Key: m, Extension: true})
	}
	return out
}

// SyncSettings übernimmt die SyncKeys aus deinem Profil in die Rausch-Profile. Nur bei
// beendetem Brave (sonst überschreibt Brave die Datei). Rückgabe: Zahl geänderter Profile.
func SyncSettings(dataDir, userDir string, noise []string) (int, error) {
	if RunningFor(dataDir) {
		return 0, errors.New("Brave läuft")
	}
	u, err := readPrefs(filepath.Join(dataDir, userDir, "Preferences"))
	if err != nil {
		return 0, err
	}
	changed := 0
	for _, nd := range noise {
		if nd == userDir {
			continue
		}
		did := false
		err := patchJSON(filepath.Join(dataDir, nd, "Preferences"), func(m map[string]any) error {
			did = applySettings(u, m)
			if !did {
				return errUnchanged
			}
			return nil
		})
		if errors.Is(err, errUnchanged) {
			continue
		}
		if err != nil {
			return changed, fmt.Errorf("%s: %w", nd, err)
		}
		changed++
	}
	return changed, nil
}

// applySettings überträgt die SyncKeys von u nach n. Rückgabe: true, wenn n geändert wurde.
func applySettings(u, n map[string]any) bool {
	did := false
	for _, k := range SyncKeys {
		uv, nv := get(u, k), get(n, k)
		if equal(uv, nv) {
			continue
		}
		set(n, k, deepCopy(uv))
		did = true
	}
	ug, ng := globalExceptions(u), globalExceptions(n)
	for _, k := range unionKeys(ug, ng) {
		if equal(setting(ug[k]), setting(ng[k])) {
			continue
		}
		name, pattern, _ := strings.Cut(k, "\x00")
		ex, _ := get(n, "profile.content_settings.exceptions").(map[string]any)
		if ex == nil {
			ex = map[string]any{}
			set(n, "profile.content_settings.exceptions", ex)
		}
		m, _ := ex[name].(map[string]any)
		if m == nil {
			m = map[string]any{}
			ex[name] = m
		}
		if e, ok := ug[k]; ok {
			m[pattern] = deepCopy(e)
		} else {
			delete(m, pattern)
		}
		did = true
	}
	return did
}

// globalExceptions: Inhaltseinstellungen für alle Seiten (Muster „*,…“), z. B. die globale
// Fingerprinting-Stufe. Schlüssel: Name\x00Muster. Ausnahmen für einzelne Seiten bleiben außen vor.
func globalExceptions(p map[string]any) map[string]any {
	out := map[string]any{}
	ex, _ := get(p, "profile.content_settings.exceptions").(map[string]any)
	for name, v := range ex {
		m, ok := v.(map[string]any)
		if !ok {
			continue
		}
		for pattern, e := range m {
			if _, ok := e.(map[string]any); ok && isGlobalPattern(pattern) {
				out[name+"\x00"+pattern] = e
			}
		}
	}
	return out
}

// isGlobalPattern: „*,*“ oder „*,https://firstparty/*“ (Brave-Markierung für Erstanbieter);
// „*,https://example.org/*“ wäre eine Ausnahme für eine einzelne Seite.
func isGlobalPattern(p string) bool {
	first, second, ok := strings.Cut(strings.ToLower(p), ",")
	return ok && first == "*" && (second == "*" || second == "https://firstparty/*")
}

// setting: der Wert einer Ausnahme ohne Zeitstempel.
func setting(e any) any {
	m, _ := e.(map[string]any)
	if m == nil {
		return nil
	}
	return m["setting"]
}

func unionKeys(a, b map[string]any) []string {
	var ks []string
	for k := range a {
		ks = append(ks, k)
	}
	for k := range b {
		if _, ok := a[k]; !ok {
			ks = append(ks, k)
		}
	}
	sort.Strings(ks)
	return ks
}

// UserDir wählt dein Profil: das eingestellte (wish, sias profiles echt), sonst "Default", sonst
// das zuletzt genutzte, falls es kein Rausch-Profil ist, sonst das erste Nicht-Rausch-Profil.
//
// „Default“ hat Vorrang vor dem zuletzt genutzten Profil: Hast du weitere eigene Profile (am
// 11.12.2026 „Lesen“, leer), würde sonst das zuletzt geöffnete zur Vorlage der Einstellungen und
// zum Vergleich des Klassifikators.
func UserDir(profs []Profile, lastUsed string, noise []string, wish string) string {
	isNoise := map[string]bool{}
	for _, n := range noise {
		isNoise[n] = true
	}
	var first string
	has := map[string]bool{}
	for _, p := range profs {
		if isNoise[p.Dir] {
			continue
		}
		has[p.Dir] = true
		if first == "" {
			first = p.Dir
		}
	}
	for _, d := range []string{wish, DefaultProfile, lastUsed} {
		if d != "" && has[d] {
			return d
		}
	}
	return first
}

// NoiseDirs: die Rausch-Profile unter profs. Ein Profil gilt nur dann als Rausch-Profil, wenn
// es den Namen einer Persona trägt UND die Erweiterung extID darin installiert ist (aktiviert
// oder nicht). Der Name allein genügt nicht: Am 11.12.2026 hieß ein eigenes Profil des Nutzers
// wie das der Persona Ahmad („Lesen“) – sias hat darin Sprachen und Einstellungen überschrieben.
func NoiseDirs(dataDir string, profs []Profile, personaNames map[string]bool, extID string) []string {
	var out []string
	for _, p := range profs {
		if personaNames[p.Name] && ExtensionInstalled(dataDir, p.Dir, extID) {
			out = append(out, p.Dir)
		}
	}
	return out
}

// ExtensionInstalled: Erweiterung id ist im Profil installiert, gleich ob aktiviert.
func ExtensionInstalled(dataDir, dir, id string) bool {
	p, err := readPrefs(filepath.Join(dataDir, dir, "Preferences"))
	if err != nil {
		return false
	}
	ext, _ := get(p, "extensions.settings").(map[string]any)
	_, ok := ext[id].(map[string]any)
	return ok
}

func readPrefs(path string) (map[string]any, error) {
	b, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	dec := json.NewDecoder(bytes.NewReader(b))
	dec.UseNumber()
	var m map[string]any
	if err := dec.Decode(&m); err != nil {
		return nil, fmt.Errorf("%s: %w", path, err)
	}
	return m, nil
}

// userExtensions: vom Nutzer installierte Erweiterungen (ohne Komponenten, ohne entpackt
// geladene wie die sias-Erweiterung). id → Name.
func userExtensions(p map[string]any) map[string]string {
	out := map[string]string{}
	ext, _ := get(p, "extensions.settings").(map[string]any)
	for id, v := range ext {
		e, _ := v.(map[string]any)
		loc, _ := e["location"].(json.Number)
		switch loc.String() {
		case "1", "6", "7", "8", "9": // intern/Policy/extern installiert
		default:
			continue // 4 = entpackt, 5/10 = Komponente
		}
		name := id
		if m, ok := e["manifest"].(map[string]any); ok {
			if s, ok := m["name"].(string); ok && !strings.HasPrefix(s, "__MSG_") {
				name = s
			}
		}
		out[id] = name
	}
	return out
}

func get(m map[string]any, key string) any {
	var cur any = m
	for _, part := range strings.Split(key, ".") {
		mm, ok := cur.(map[string]any)
		if !ok {
			return nil
		}
		cur, ok = mm[part]
		if !ok {
			return nil
		}
	}
	return cur
}

// set setzt key; v == nil entfernt ihn (Brave-Standard).
func set(m map[string]any, key string, v any) {
	parts := strings.Split(key, ".")
	cur := m
	for _, p := range parts[:len(parts)-1] {
		next, ok := cur[p].(map[string]any)
		if !ok {
			if v == nil {
				return
			}
			next = map[string]any{}
			cur[p] = next
		}
		cur = next
	}
	last := parts[len(parts)-1]
	if v == nil {
		delete(cur, last)
	} else {
		cur[last] = v
	}
}

func equal(a, b any) bool {
	return reflect.DeepEqual(norm(a), norm(b))
}

// norm macht Zahlen vergleichbar (1 und 1.0 gleich).
func norm(v any) any {
	switch x := v.(type) {
	case json.Number:
		f, err := x.Float64()
		if err != nil {
			return x.String()
		}
		return f
	case map[string]any:
		out := make(map[string]any, len(x))
		for k, e := range x {
			out[k] = norm(e)
		}
		return out
	case []any:
		out := make([]any, len(x))
		for i, e := range x {
			out[i] = norm(e)
		}
		return out
	}
	return v
}

func deepCopy(v any) any {
	switch x := v.(type) {
	case map[string]any:
		out := make(map[string]any, len(x))
		for k, e := range x {
			out[k] = deepCopy(e)
		}
		return out
	case []any:
		out := make([]any, len(x))
		for i, e := range x {
			out[i] = deepCopy(e)
		}
		return out
	}
	return v
}

// HasExtension meldet, ob im Profil dir die Erweiterung id eingetragen und aktiviert ist (auch
// entpackt geladene stehen in Preferences unter extensions.settings). Liest nur.
func HasExtension(dataDir, dir, id string) bool {
	p, err := readPrefs(filepath.Join(dataDir, dir, "Preferences"))
	if err != nil {
		return false
	}
	ext, _ := get(p, "extensions.settings").(map[string]any)
	e, ok := ext[id].(map[string]any)
	if !ok {
		return false
	}
	// Deaktiviert: disable_reasons gesetzt (Zahl ≠ 0 oder nicht leere Liste).
	switch r := e["disable_reasons"].(type) {
	case json.Number:
		return r.String() == "0"
	case []any:
		return len(r) == 0
	}
	return true
}

// Languages liefert die Spracheinstellung (intl.accept_languages, z. B. „de-DE,de,en“) eines
// Profils, leer, wenn Brave dort nichts gespeichert hat (dann gilt die Sprache des Systems).
func Languages(dataDir, dir string) (string, error) {
	p, err := readPrefs(filepath.Join(dataDir, dir, "Preferences"))
	if err != nil {
		return "", err
	}
	s, _ := get(p, "intl.accept_languages").(string)
	return s, nil
}
