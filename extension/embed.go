// Package extension bettet die Brave-Erweiterung ins Programm ein: Nach dem Umzug (P3) liegt sie
// unter einem neutralen Namen und muss bei jedem Build zum Programm passen.
package extension

import (
	"embed"
	"io/fs"
	"os"
	"path/filepath"
)

//go:embed manifest.json background.js park.html park.js
var files embed.FS

// Files liefert Dateiname → Inhalt, in fester Reihenfolge lesbar über Names.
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

// Write schreibt die Erweiterung nach dir (atomar je Datei).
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

// Matches meldet, ob dir genau die eingebettete Erweiterung enthält.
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
