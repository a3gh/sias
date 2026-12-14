// Package extension embeds the Brave extension into the program: after the move (P3) it lives
// under a neutral name and must match the program in every build.
package extension

import (
	"embed"
	"io/fs"
	"os"
	"path/filepath"
)

//go:embed manifest.json background.js park.html park.js
var files embed.FS

// Files returns file name → content, readable in fixed order via Names.
func Files() (map[string][]byte, []string, error) {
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
