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

// SyncKeys are the settings that affect network behaviour or the fingerprint and must be in the
// noise profile exactly as in your profile (F-B5). If a key is missing in your profile, the
// Brave default applies there – then it is removed from the noise profile too.
// Whole subtrees are compared as a unit. The global Shields levels (trackers, ads,
// fingerprinting, cookies, HTTPS), however, are stored by Brave as wildcard exceptions – see
// globalExceptions. Purely visual settings do not belong here.
// The languages (intl.*) come not from your profile but from the persona: LangKeys.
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

// LangKeys: language settings Brave uses for Accept-Language. They are set per noise profile
// to the languages of its persona (F-P7), format "de-DE,de,en".
var LangKeys = []string{"intl.accept_languages", "intl.selected_languages"}

// CompareLanguages reports where the languages of a noise profile differ from langs. Read-only.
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

// SetLanguages sets the LangKeys of the noise profiles (folder → languages). Only while Brave
// is not running. Returns the number of changed profiles.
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

// Diff is a differing setting. Extension=true: extension installed only in your profile
// (sias cannot install it by itself).
type Diff struct {
	Key       string
	User      any
	Noise     any
	Extension bool
	Persona   bool // target value comes from the persona, not from your profile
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

// CompareSettings compares the privacy settings of your profile (userDir) with a noise
// profile. Read-only.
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
	userGlobal, ng := globalExceptions(u), globalExceptions(n)
	for _, k := range unionKeys(userGlobal, ng) {
		uv, nv := setting(userGlobal[k]), setting(ng[k])
		if !equal(uv, nv) {
			out = append(out, Diff{Key: "Shields " + strings.Replace(k, "\x00", " ", 1), User: uv, Noise: nv})
		}
	}
	userExt, ne := userExtensions(u), userExtensions(n)
	var missing []string
	for id, name := range userExt {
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

// SyncSettings copies the SyncKeys from your profile into the noise profiles. Only while Brave
// is not running (otherwise Brave overwrites the file). Returns the number of changed profiles.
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

// applySettings transfers the SyncKeys from u to n. Returns true if n was changed.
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
	userGlobal, ng := globalExceptions(u), globalExceptions(n)
	for _, k := range unionKeys(userGlobal, ng) {
		if equal(setting(userGlobal[k]), setting(ng[k])) {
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
		if e, ok := userGlobal[k]; ok {
			m[pattern] = deepCopy(e)
		} else {
			delete(m, pattern)
		}
		did = true
	}
	return did
}

// globalExceptions: content settings for all sites (pattern "*,…"), e.g. the global
// fingerprinting level. Key: name\x00pattern. Exceptions for single sites are left out.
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

// isGlobalPattern: "*,*" or "*,https://firstparty/*" (Brave's marker for first party);
// "*,https://example.org/*" would be an exception for a single site.
func isGlobalPattern(p string) bool {
	first, second, ok := strings.Cut(strings.ToLower(p), ",")
	return ok && first == "*" && (second == "*" || second == "https://firstparty/*")
}

// setting: the value of an exception without timestamp.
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

// UserDir picks your profile: the configured one (wish, sias profiles echt), otherwise
// "Default", otherwise the last used one if it is not a noise profile, otherwise the first
// non-noise profile.
//
// "Default" takes precedence over the last used profile: if you have further profiles of your
// own (on 11.12.2026 "Lesen", empty), the last opened one would otherwise become the template
// for the settings and the classifier's comparison.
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

// NoiseDirs: the noise profiles among profs. A profile only counts as a noise profile if it
// carries the name of a persona AND the extension extID is installed in it (enabled or not).
// The name alone is not enough: on 11.12.2026 one of the user's own profiles had the same name
// as persona Ahmad's ("Lesen") – sias overwrote languages and settings in it.
func NoiseDirs(dataDir string, profs []Profile, personaNames map[string]bool, extID string) []string {
	var out []string
	for _, p := range profs {
		if personaNames[p.Name] && ExtensionInstalled(dataDir, p.Dir, extID) {
			out = append(out, p.Dir)
		}
	}
	return out
}

// ExtensionInstalled: extension id is installed in the profile, enabled or not.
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

// userExtensions: extensions installed by the user (without components, without unpacked ones
// like the sias extension). id → name.
func userExtensions(p map[string]any) map[string]string {
	out := map[string]string{}
	ext, _ := get(p, "extensions.settings").(map[string]any)
	for id, v := range ext {
		e, _ := v.(map[string]any)
		loc, _ := e["location"].(json.Number)
		switch loc.String() {
		case "1", "6", "7", "8", "9": // installed internally/by policy/externally
		default:
			continue // 4 = unpacked, 5/10 = component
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

// set sets key; v == nil removes it (Brave default).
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

// norm makes numbers comparable (1 and 1.0 equal).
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

// HasExtension reports whether extension id is registered and enabled in profile dir (unpacked
// ones are also listed in Preferences under extensions.settings). Read-only.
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
	// Disabled: disable_reasons set (number ≠ 0 or non-empty list).
	switch r := e["disable_reasons"].(type) {
	case json.Number:
		return r.String() == "0"
	case []any:
		return len(r) == 0
	}
	return true
}

// Languages returns the language setting (intl.accept_languages, e.g. "de-DE,de,en") of a
// profile, empty if Brave stored nothing there (then the system language applies).
func Languages(dataDir, dir string) (string, error) {
	p, err := readPrefs(filepath.Join(dataDir, dir, "Preferences"))
	if err != nil {
		return "", err
	}
	s, _ := get(p, "intl.accept_languages").(string)
	return s, nil
}
