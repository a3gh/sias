// Package testutil enthält Hilfen für Tests: kleine Sperrlisten im Format der echten Listen.
package testutil

import (
	"archive/tar"
	"compress/gzip"
	"os"
	"path/filepath"
	"strings"

	"sias/internal/safety"
)

// WriteLists legt in dir eine Malware-Liste (Name der ersten safety.Source) mit malware an und
// ein UT1-Archiv mit allen safety.UT1Kategorien; ut1 füllt einzelne Kategorien (auch andere,
// die nicht gesperrt sein dürfen). Die Malware-Liste wird auf die Mindestgröße aufgefüllt.
func WriteLists(dir string, malware []string, ut1 map[string][]string) error {
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return err
	}
	var b strings.Builder
	for _, h := range malware {
		b.WriteString(h + "\n")
	}
	for b.Len() < 200<<10 {
		b.WriteString("# Füllzeile für die Mindestgröße der echten Listen ....................................\n")
	}
	if err := os.WriteFile(filepath.Join(dir, safety.Sources[0].Name), []byte(b.String()), 0o600); err != nil {
		return err
	}
	f, err := os.Create(filepath.Join(dir, safety.UT1.Name))
	if err != nil {
		return err
	}
	defer f.Close()
	gz := gzip.NewWriter(f)
	tw := tar.NewWriter(gz)
	cats := map[string][]string{}
	for _, c := range safety.UT1Kategorien {
		cats[c] = nil
	}
	for c, ds := range ut1 {
		cats[c] = ds
	}
	for c, ds := range cats {
		body := strings.Join(ds, "\n")
		if body != "" {
			body += "\n"
		}
		if err := tw.WriteHeader(&tar.Header{Name: "blacklists/" + c + "/", Typeflag: tar.TypeDir, Mode: 0o755}); err != nil {
			return err
		}
		if err := tw.WriteHeader(&tar.Header{Name: "blacklists/" + c + "/domains", Typeflag: tar.TypeReg, Mode: 0o644, Size: int64(len(body))}); err != nil {
			return err
		}
		if _, err := tw.Write([]byte(body)); err != nil {
			return err
		}
	}
	if err := tw.Close(); err != nil {
		return err
	}
	return gz.Close()
}
