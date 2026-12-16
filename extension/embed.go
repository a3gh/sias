// Package extension embeds the Brave extension into the program: after the move (P3) it lives
// under a neutral name and must match the program in every build.
//
// The files in the repo carry the default identity (identity.Default). Render replaces key,
// name, description and host name with those of the installation; with the default identity
// the result is byte-identical to the files in the repo.
package extension

import (
	"bytes"
	"embed"
	"encoding/json"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"sias/internal/identity"
)

//go:embed manifest.json background.js park.html park.js
var files embed.FS

// Files returns the extension of this installation (identity.Current): file name → content,
// readable in fixed order via names.
func Files() (map[string][]byte, []string, error) { return Render(identity.Current()) }

// Render returns the extension for identity id.
func Render(id identity.Identity) (map[string][]byte, []string, error) {
	out, names, err := Raw()
	if err != nil {
		return nil, nil, err
	}
	if err := Apply(id, out); err != nil {
		return nil, nil, err
	}
	return out, names, nil
}

// Apply puts identity id into files that carry the default identity (the embedded ones or the
// working tree's extension/, as the test instance loads them). Changes files in place.
func Apply(id identity.Identity, files map[string][]byte) error {
	if err := id.Check(); err != nil {
		return err
	}
	d := identity.Default
	for _, r := range []struct{ file, old, new string }{
		{"manifest.json", `"name": ` + quote(d.Name), `"name": ` + quote(id.Name)},
		{"manifest.json", `"description": ` + quote(d.Description), `"description": ` + quote(id.Description)},
		{"manifest.json", `"key": ` + quote(d.Key), `"key": ` + quote(id.Key)},
		{"background.js", `const HOST = ` + quote(d.HostName) + `;`, `const HOST = ` + quote(id.HostName) + `;`},
		{"background.js", `[chrome.runtime.id, ` + quote(d.Name) + `, "park.html"]`, `[chrome.runtime.id, ` + quote(id.Name) + `, "park.html"]`},
		{"park.html", `<title>` + d.Name + `</title>`, `<title>` + id.Name + `</title>`},
	} {
		b := files[r.file]
		if n := bytes.Count(b, []byte(r.old)); n != 1 {
			return fmt.Errorf("Erweiterung: %s enthält %q %d-mal statt einmal", r.file, r.old, n)
		}
		files[r.file] = bytes.Replace(b, []byte(r.old), []byte(r.new), 1)
	}
	return nil
}

// quote: JSON/JS string literal without HTML escaping (Check keeps <, >, & and quotes out).
func quote(s string) string {
	var buf bytes.Buffer
	enc := json.NewEncoder(&buf)
	enc.SetEscapeHTML(false)
	_ = enc.Encode(s)
	return string(bytes.TrimSpace(buf.Bytes()))
}

// Raw returns the files as they are in the repo (default identity).
func Raw() (map[string][]byte, []string, error) {
	es, err := fs.ReadDir(files, ".")
	if err != nil {
		return nil, nil, err
	}
	out := map[string][]byte{}
	var names []string
	for _, e := range es {
		b, err := files.ReadFile(e.Name())
		if err != nil {
			return nil, nil, err
		}
		out[e.Name()] = b
		names = append(names, e.Name())
	}
	return out, names, nil
}

// Write writes the extension to dir (atomically per file).
func Write(dir string) error {
	fs, names, err := Files()
	if err != nil {
		return err
	}
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return err
	}
	for _, n := range names {
		tmp := filepath.Join(dir, "."+n+".tmp")
		if err := os.WriteFile(tmp, fs[n], 0o600); err != nil {
			return err
		}
		if err := os.Rename(tmp, filepath.Join(dir, n)); err != nil {
			return err
		}
	}
	return nil
}

// Matches reports whether dir contains exactly the embedded extension.
func Matches(dir string) bool {
	fs, names, err := Files()
	if err != nil {
		return false
	}
	for _, n := range names {
		b, err := os.ReadFile(filepath.Join(dir, n))
		if err != nil || string(b) != string(fs[n]) {
			return false
		}
	}
	return true
}
