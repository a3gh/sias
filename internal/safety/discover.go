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

// Check chain for newly discovered domains (spec F-D7). New domains are never admitted during
// a session: the session only collects candidates (Candidate), the check runs offline in
// between (BlockedBy, CategoryHits, HostWords), admitted domains only enter the filter of the
// next session (AddDiscovered) and thus the extension's rule.

// UT1 are the category lists of Université Toulouse Capitole (CC BY-SA 4.0), a tar.gz with one
// folder per category. sias only reads the files <category>/domains of UT1Kategorien from it,
// directly from the archive (nothing is unpacked). They only apply to newly discovered domains,
// never to the personas' start pages (those are curated; UT1 also lists e.g. big forums and
// shops).
var UT1 = Source{"ut1-blacklists.tar.gz", "https://dsi.ut-capitole.fr/blacklists/download/blacklists.tar.gz",
	"UT1 Toulouse (CC BY-SA 4.0): Kategorien für neu entdeckte Domains"}

// UT1Kategorien: categories whose domains are never admitted (F-X1, F-X1a, F-X2, F-X3,
// F-D10). According to F-D8 adult domains would go into a suggestion list; as long as the
// allow list F-X1a is missing, they are simply blocked.
var UT1Kategorien = []string{
	// adult (F-X1a, F-D8)
	"adult", "mixed_adult", "lingerie", "dating",
	// criminal or dangerous (F-X1)
	"agressif", "dangerous_material", "drogue", "sect", "hacking", "warez", "ddos", "stalkerware",
	"malware", "phishing", "cryptojacking", "dialer", "remote-control", "fakenews",
	// gambling, fraud, cheating
	"gambling", "arjel", "tricheur", // not tricheur_pix: according to UT1 only for a French exam

	// circumvention, redirection, downloads, advertising (F-D10, F-X2, F-X3)
	"redirector", "strict_redirector", "strong_redirector", "shortener", "residential-proxies",
	"vpn", "filehosting", "publicite", "marketingware", "reaffected", "dynamic-dns",
}

// Limits for newly discovered hosts (F-X4, F-D11): clearly more careful than for start pages.
const (
	DiscoveredMinGap    = 20 * time.Second
	DiscoveredPerWindow = 6
)

// UpdateUT1 downloads the UT1 lists to dir.
func UpdateUT1(ctx context.Context, dir string) error {
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return err
	}
	ctx, cancel := context.WithTimeout(ctx, 10*time.Minute)
	defer cancel()
	return fetch(ctx, UT1.URL, filepath.Join(dir, UT1.Name))
}

// UT1Age: age of the UT1 lists; ok=false if they are missing.
func UT1Age(dir string) (time.Duration, bool) {
	st, err := os.Stat(filepath.Join(dir, UT1.Name))
	if err != nil {
		return 0, false
	}
	return time.Since(st.ModTime()), true
}

// CategoryHits matches hosts (and their parent domains) against UT1Kategorien and returns
// host → category for every hit. Reads the archive as a stream; if it is missing or one of
// the categories is not in it, that is an error (then nothing is admitted).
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
	want := map[string]string{} // path in the archive → category
	for _, c := range UT1Kategorien {
		want["blacklists/"+c+"/domains"] = c
	}
	// All domains covering one of the hosts: a.b.example.org → a.b.example.org, b.example.org,
	// example.org (without the bare suffix).
	suffix := map[string]bool{}
	for _, h := range hosts {
		for d := normHost(h); strings.Contains(d, "."); d = d[strings.IndexByte(d, '.')+1:] {
			suffix[d] = true
		}
	}
	found := map[string]string{} // domain → category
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

// BlockedBy matches hosts against the malware/phishing lists (Sources): host → entry.
// Missing lists are an error.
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

// HostWords checks a host name for block and adult words; returns the reason or "".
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

// Candidate returns the host of a link to a foreign domain if the link passes all checks
// except the allow list; otherwise "". Nothing is visited.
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

// AddDiscovered adds checked new hosts to this session's allow list (before the noise tab is
// opened, so that they are in the extension's rule). Hosts on a block list stay out.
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

// DiscoveredHost: the newly discovered host h belongs to (h itself or a parent), otherwise "".
func (f *Filter) DiscoveredHost(h string) string {
	h = normHost(h)
	for _, d := range f.discovered {
		if h == d || strings.HasSuffix(h, "."+d) {
			return d
		}
	}
	return ""
}

// RemoveDiscovered removes a blocked new host from the session's allow list at once.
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
