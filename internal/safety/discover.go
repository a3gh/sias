package safety

import (
	"archive/tar"
	"bufio"
	"compress/gzip"
	"context"
	"fmt"
	"io"
	"net"
	"net/url"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"
)

// Prüfkette für neu entdeckte Domains (Pflichtenheft F-D7). Neue Domains werden nie während
// einer Sitzung zugelassen: Die Sitzung sammelt nur Kandidaten (Candidate), die Prüfung läuft
// offline dazwischen (BlockedBy, CategoryHits, HostWords), zugelassene Domains kommen erst in den
// Filter der nächsten Sitzung (AddDiscovered) und damit in die Regel der Erweiterung.

// UT1 sind die Kategorie-Listen der Université Toulouse Capitole (CC BY-SA 4.0), ein tar.gz mit
// einem Ordner je Kategorie. sias liest daraus nur die Dateien <Kategorie>/domains der
// UT1Kategorien, direkt aus dem Archiv (nichts wird entpackt). Sie gelten nur für neu entdeckte
// Domains, nie für die Startseiten der Personas (die sind kuratiert; UT1 führt z. B. auch große
// Foren und Shops).
var UT1 = Source{"ut1-blacklists.tar.gz", "https://dsi.ut-capitole.fr/blacklists/download/blacklists.tar.gz",
	"UT1 Toulouse (CC BY-SA 4.0): Kategorien für neu entdeckte Domains"}

// UT1Kategorien: Kategorien, deren Domains nie neu aufgenommen werden (F-X1, F-X1a, F-X2, F-X3,
// F-D10). Erwachsenen-Domains kämen laut F-D8 in eine Vorschlagsliste; solange die Positivliste
// F-X1a fehlt, werden sie einfach gesperrt.
var UT1Kategorien = []string{
	// Erwachsene (F-X1a, F-D8)
	"adult", "mixed_adult", "lingerie", "dating",
	// strafbar oder gefährlich (F-X1)
	"agressif", "dangerous_material", "drogue", "sect", "hacking", "warez", "ddos", "stalkerware",
	"malware", "phishing", "cryptojacking", "dialer", "remote-control", "fakenews",
	// Glücksspiel, Betrug, Schummeln
	"gambling", "arjel", "tricheur", // nicht tricheur_pix: laut UT1 nur für eine französische Prüfung

	// Umgehung, Weiterleitung, Downloads, Werbung (F-D10, F-X2, F-X3)
	"redirector", "strict_redirector", "strong_redirector", "shortener", "residential-proxies",
	"vpn", "filehosting", "publicite", "marketingware", "reaffected", "dynamic-dns",
}

// Grenzen für neu entdeckte Hosts (F-X4, F-D11): deutlich vorsichtiger als für Startseiten.
const (
	DiscoveredMinGap    = 20 * time.Second
	DiscoveredPerWindow = 6
)

// UpdateUT1 lädt die UT1-Listen nach dir.
func UpdateUT1(ctx context.Context, dir string) error {
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return err
	}
	ctx, cancel := context.WithTimeout(ctx, 10*time.Minute)
	defer cancel()
	return fetch(ctx, UT1.URL, filepath.Join(dir, UT1.Name))
}

// UT1Age: Alter der UT1-Listen; ok=false, wenn sie fehlen.
func UT1Age(dir string) (time.Duration, bool) {
	st, err := os.Stat(filepath.Join(dir, UT1.Name))
	if err != nil {
		return 0, false
	}
	return time.Since(st.ModTime()), true
}

// CategoryHits gleicht hosts (und ihre übergeordneten Domains) gegen die UT1Kategorien ab und
// liefert Host → Kategorie für jeden Treffer. Liest das Archiv als Datenstrom; fehlt es oder ist
// eine der Kategorien nicht darin, ist das ein Fehler (dann wird nichts zugelassen).
func CategoryHits(dir string, hosts []string) (map[string]string, error) {
	fh, err := os.Open(filepath.Join(dir, UT1.Name))
	if err != nil {
		return nil, fmt.Errorf("UT1-Listen fehlen – erst: sias blocklists update (%w)", err)
	}
	defer fh.Close()
	gz, err := gzip.NewReader(fh)
	if err != nil {
		return nil, err
	}
	want := map[string]string{} // Pfad im Archiv → Kategorie
	for _, c := range UT1Kategorien {
		want["blacklists/"+c+"/domains"] = c
	}
	// Alle Domains, die einen der Hosts abdecken: a.b.example.org → a.b.example.org, b.example.org,
	// example.org (ohne die Endung allein).
	suffix := map[string]bool{}
	for _, h := range hosts {
		for d := normHost(h); strings.Contains(d, "."); d = d[strings.IndexByte(d, '.')+1:] {
			suffix[d] = true
		}
	}
	found := map[string]string{} // Domain → Kategorie
	seen := map[string]bool{}
	tr := tar.NewReader(gz)
	for {
		hdr, err := tr.Next()
		if err == io.EOF {
			break
		}
		if err != nil {
			return nil, fmt.Errorf("UT1-Archiv: %w", err)
		}
		cat, ok := want[hdr.Name]
		if !ok || hdr.Typeflag != tar.TypeReg {
			continue
		}
		seen[cat] = true
		sc := bufio.NewScanner(tr)
		sc.Buffer(make([]byte, 64<<10), 1<<20)
		for sc.Scan() {
			d := normHost(sc.Text())
			if suffix[d] {
				if _, dup := found[d]; !dup {
					found[d] = cat
				}
			}
		}
		if err := sc.Err(); err != nil {
			return nil, fmt.Errorf("UT1 %s: %w", cat, err)
		}
	}
	var missing []string
	for _, c := range UT1Kategorien {
		if !seen[c] {
			missing = append(missing, c)
		}
	}
	if len(missing) > 0 {
		return nil, fmt.Errorf("UT1-Archiv ohne Kategorie(n) %s", strings.Join(missing, ", "))
	}
	out := map[string]string{}
	for _, h := range hosts {
		if c := blockedByCat(found, normHost(h)); c != "" {
			out[h] = c
		}
	}
	return out, nil
}

func blockedByCat(found map[string]string, h string) string {
	for {
		if c, ok := found[h]; ok {
			return c
		}
		i := strings.IndexByte(h, '.')
		if i < 0 {
			return ""
		}
		h = h[i+1:]
	}
}

// BlockedBy gleicht hosts gegen die Malware-/Phishing-Listen (Sources) ab: Host → Eintrag.
// Fehlen die Listen, ist das ein Fehler.
func BlockedBy(dir string, hosts []string) (map[string]string, error) {
	if _, ok := Age(dir); !ok {
		return nil, fmt.Errorf("Sperrlisten fehlen in %s – erst: sias blocklists update", dir)
	}
	blocked, err := loadCached(dir)
	if err != nil {
		return nil, err
	}
	out := map[string]string{}
	for _, h := range hosts {
		if e := blockedBy(blocked, normHost(h)); e != "" {
			out[h] = e
		}
	}
	return out, nil
}

// HostWords prüft einen Hostnamen auf Sperr- und Erwachsenenwörter; Rückgabe: Grund oder "".
func HostWords(h string) string {
	h = strings.ReplaceAll(normHost(h), "-", " ")
	if hit(h, absoluteWords, absoluteNorm) != "" {
		return "Sperrwort im Hostnamen"
	}
	if hit(h, adultWords, adultNorm) != "" {
		return "Erwachseneninhalt im Hostnamen"
	}
	return ""
}

// Candidate liefert den Host eines Links auf eine fremde Domain, wenn der Link alle Prüfungen
// außer der Positivliste besteht; sonst "". Aufgerufen wird nichts.
func (f *Filter) Candidate(href, text, rel string) string {
	u, err := url.Parse(href)
	if err != nil {
		return ""
	}
	h := normHost(u.Hostname())
	if h == "" || !strings.Contains(h, ".") || net.ParseIP(h) != nil || f.allowedHost(h) || f.blockedHost(h) {
		return ""
	}
	if f.checkLink(href, text, rel, true) != nil || HostWords(h) != "" {
		return ""
	}
	return h
}

// AddDiscovered nimmt geprüfte neue Hosts in die Positivliste dieser Sitzung auf (vor dem
// Öffnen des Rausch-Tabs, damit sie in der Regel der Erweiterung stehen). Hosts auf einer
// Sperrliste bleiben draußen.
func (f *Filter) AddDiscovered(hosts []string) {
	for _, h := range hosts {
		h = normHost(h)
		if h == "" || f.blockedHost(h) || matchAny(h, f.allowed) {
			continue
		}
		f.allowed = append(f.allowed, h)
		f.discovered = append(f.discovered, h)
	}
	sort.Strings(f.discovered)
}

// DiscoveredHost: der neu entdeckte Host, zu dem h gehört (h selbst oder übergeordnet), sonst "".
func (f *Filter) DiscoveredHost(h string) string {
	h = normHost(h)
	for _, d := range f.discovered {
		if h == d || strings.HasSuffix(h, "."+d) {
			return d
		}
	}
	return ""
}

// RemoveDiscovered nimmt einen gesperrten neuen Host sofort aus der Positivliste der Sitzung.
func (f *Filter) RemoveDiscovered(h string) {
	h = normHost(h)
	drop := func(xs []string) []string {
		out := xs[:0]
		for _, x := range xs {
			if x != h {
				out = append(out, x)
			}
		}
		return out
	}
	f.allowed = drop(f.allowed)
	f.discovered = drop(f.discovered)
}
