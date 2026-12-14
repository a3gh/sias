package safety

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"time"

	"sias/internal/persona"
)

// Block lists for malware, phishing and fraud (F-D7 step 1). They are in hosts or domain
// format in the block list folder and beat the allow list (New). URLhaus has required an API
// key since October 2026 and is therefore not included; own lists (*.txt) can be added at any
// time.
type Source struct {
	Name string // file name in the block list folder
	URL  string
	Info string
}

var Sources = []Source{
	{"hagezi-tif.txt", "https://raw.githubusercontent.com/hagezi/dns-blocklists/main/wildcard/tif-onlydomains.txt",
		"hagezi Threat Intelligence Feeds: Malware, Phishing, Betrug, C2"},
}

// UpdateAfter: age from which the daemon reloads the lists.
const UpdateAfter = 7 * 24 * time.Hour

// Update downloads all Sources to dir (atomically per file). A file below minSize counts as
// faulty and does not replace the old one.
func Update(ctx context.Context, dir string) error {
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return err
	}
	var errs []error
	for _, s := range Sources {
		if err := fetch(ctx, s.URL, filepath.Join(dir, s.Name)); err != nil {
			errs = append(errs, fmt.Errorf("%s: %w", s.Name, err))
		}
	}
	return errors.Join(errs...)
}

const minSize = 100 << 10

func fetch(ctx context.Context, url, dst string) error {
	ctx, cancel := context.WithTimeout(ctx, 3*time.Minute)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return err
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("HTTP %s", resp.Status)
	}
	tmp, err := os.CreateTemp(filepath.Dir(dst), ".dl-*")
	if err != nil {
		return err
	}
	defer os.Remove(tmp.Name())
	n, err := io.Copy(tmp, io.LimitReader(resp.Body, 200<<20))
	if cerr := tmp.Close(); err == nil {
		err = cerr
	}
	if err != nil {
		return err
	}
	if n < minSize {
		return fmt.Errorf("nur %d Bytes – verworfen", n)
	}
	return os.Rename(tmp.Name(), dst)
}

// Age returns the age of the oldest list from Sources; ok=false if one is missing.
func Age(dir string) (age time.Duration, ok bool) {
	for _, s := range Sources {
		st, err := os.Stat(filepath.Join(dir, s.Name))
		if err != nil {
			return 0, false
		}
		age = max(age, time.Since(st.ModTime()))
	}
	return age, true
}

// Loaded lists stay in the process as long as the files do not change: the daemon rebuilds
// the filter for every session, and the lists hold hundreds of thousands of entries.
var cache struct {
	sync.Mutex
	key     string
	blocked map[string]bool
}

func loadCached(dir string) (map[string]bool, error) {
	files, _ := filepath.Glob(filepath.Join(dir, "*.txt"))
	sort.Strings(files)
	var key strings.Builder
	key.WriteString(dir)
	for _, fn := range files {
		st, err := os.Stat(fn)
		if err != nil {
			return nil, err
		}
		fmt.Fprintf(&key, "|%s %d %d", fn, st.Size(), st.ModTime().UnixNano())
	}
	cache.Lock()
	defer cache.Unlock()
	if cache.key == key.String() && cache.blocked != nil {
		return cache.blocked, nil
	}
	m := map[string]bool{}
	if err := readLists(files, m); err != nil {
		return nil, err
	}
	cache.key, cache.blocked = key.String(), m
	return m, nil
}

// Hit is a hit of the check: a persona's start page or search engine on a block list.
type Hit struct {
	Persona, Bereich, Seite, Eintrag string
}

// CheckPersonas matches all start pages and search engines against the block lists in dir.
// Purely local, no network requests. Also returns the number of checked hosts and entries.
func CheckPersonas(ps []*persona.Persona, dir string) (hits []Hit, hosts, entries int, err error) {
	blocked, err := loadCached(dir)
	if err != nil {
		return nil, 0, 0, err
	}
	seen := map[string]bool{}
	check := func(pid, bereich, seite string) {
		h := normHost(strings.SplitN(seite, "/", 2)[0])
		if !seen[pid+h] {
			seen[pid+h] = true
			hosts++
		}
		if e := blockedBy(blocked, h); e != "" {
			hits = append(hits, Hit{pid, bereich, seite, e})
		}
	}
	for _, p := range ps {
		for _, b := range p.Bereiche {
			for _, s := range b.Seiten {
				check(p.Persona.ID, b.Name, s)
			}
		}
		for s := range p.Persona.Suchmaschinen {
			check(p.Persona.ID, "suchmaschinen", s)
		}
	}
	return hits, hosts, len(blocked), nil
}

// blockedBy: the entry that blocks h (h itself or a parent domain), otherwise "".
func blockedBy(blocked map[string]bool, h string) string {
	for {
		if blocked[h] {
			return h
		}
		i := strings.IndexByte(h, '.')
		if i < 0 {
			return ""
		}
		h = h[i+1:]
	}
}
