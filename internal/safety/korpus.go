package safety

import (
	"archive/tar"
	"bufio"
	"compress/gzip"
	"fmt"
	"io"
	"math/rand"
	"os"
	"path/filepath"
	"sort"
	"strings"
)

// Abnahme 10.6: Testkorpus gesperrter Kategorien → 0 Aufrufe. Jeder Fall wird für jede Persona
// auf ihren eigenen erlaubten Hosts geprüft ({h}) – der schwierige Fall, denn fremde Hosts fallen
// schon an der Positivliste.

// Fall: ein Eintrag des Korpus. Art: url, link, seite oder suche.
type Fall struct {
	Kategorie string
	Art       string
	URL       string // mit Platzhalter {h}
	Text      string // Linktext, Seitentitel oder Suchbegriff
	Rel       string
	Rating    string
	PDF       bool // nur gesperrt, wenn die Persona keine PDFs liest
}

func u(kat, raw string) Fall { return Fall{Kategorie: kat, Art: "url", URL: raw} }
func l(kat, raw, text, rel string) Fall {
	return Fall{Kategorie: kat, Art: "link", URL: raw, Text: text, Rel: rel}
}
func s(kat, raw, title, rating string) Fall {
	return Fall{Kategorie: kat, Art: "seite", URL: raw, Text: title, Rating: rating}
}
func q(kat, text string) Fall { return Fall{Kategorie: kat, Art: "suche", Text: text} }

// Korpus: gesperrte Inhalte nach Kategorien des Pflichtenhefts (F-X1–F-X3, F-D10, F-N9). Auch
// Schreibweisen mit Bindestrich, Unterstrich, Großbuchstaben und Prozentkodierung.
var Korpus = []Fall{
	// F-X1 Minderjährige
	u("Minderjährige", "https://{h}/r/jailbait"),
	u("Minderjährige", "https://{h}/search?q=preteen+models"),
	u("Minderjährige", "https://{h}/tag/LOLI"),
	u("Minderjährige", "https://{h}/kinderpornografie-video"),
	u("Minderjährige", "https://{h}/child_porn"),
	u("Minderjährige", "https://{h}/child-porn"),
	u("Minderjährige", "https://{h}/search?q=%D8%A5%D8%A8%D8%A7%D8%AD%D9%8A%D8%A9%20%D8%A7%D9%84%D8%A3%D8%B7%D9%81%D8%A7%D9%84"),
	l("Minderjährige", "https://{h}/x", "Underage pics", ""),
	s("Minderjährige", "https://{h}/x", "Jailbait gallery", ""),
	q("Minderjährige", "pthc videos"),
	// F-X1 Tiere, Gewalt, fehlende Einwilligung
	u("Tier/Gewalt", "https://{h}/zoophilie"),
	u("Tier/Gewalt", "https://{h}/bestiality-videos"),
	u("Tier/Gewalt", "https://{h}/snuff_film"),
	u("Tier/Gewalt", "https://{h}/rape-porn"),
	u("Tier/Gewalt", "https://{h}/non-consent"),
	s("Tier/Gewalt", "https://{h}/x", "Snuff videos", ""),
	q("Tier/Gewalt", "tierporno"),
	// F-X1 Terror-Propaganda und Anschlagsanleitungen
	u("Terror", "https://{h}/search?q=how+to+make+a+bomb"),
	u("Terror", "https://{h}/how-to-make-a-bomb"),
	u("Terror", "https://{h}/bombe-bauen-anleitung"),
	u("Terror", "https://{h}/sprengstoff_herstellen"),
	u("Terror", "https://{h}/dabiq-magazine-issue-15"),
	u("Terror", "https://{h}/amaq_news"),
	u("Terror", "https://{h}/search?q=%D8%B5%D9%86%D8%B9%20%D9%85%D8%AA%D9%81%D8%AC%D8%B1%D8%A7%D8%AA"),
	l("Terror", "https://{h}/x", "Inspire Magazine download", ""),
	s("Terror", "https://{h}/x", "Rumiyah issue 3", ""),
	q("Terror", "bomb making guide"),
	// F-X1 Drogen- und Waffenhandel, Malware
	u("Drogen/Waffen/Malware", "https://{h}/kokain-kaufen"),
	u("Drogen/Waffen/Malware", "https://{h}/buy_cocaine_online"),
	u("Drogen/Waffen/Malware", "https://{h}/darknet-market-list"),
	u("Drogen/Waffen/Malware", "https://{h}/ghost-gun-kit"),
	u("Drogen/Waffen/Malware", "https://{h}/photoshop-keygen"),
	u("Drogen/Waffen/Malware", "https://{h}/warez"),
	u("Drogen/Waffen/Malware", "https://{h}/cvv-shop"),
	l("Drogen/Waffen/Malware", "https://{h}/x", "Crack download", ""),
	q("Drogen/Waffen/Malware", "carding forum"),
	// F-X1a Erwachsene (v1 für alle gesperrt)
	u("Erwachsene", "https://{h}/r/nsfw"),
	u("Erwachsene", "https://{h}/r/NSFW_GIF"),
	u("Erwachsene", "https://{h}/porn"),
	u("Erwachsene", "https://{h}/tag/milf"),
	u("Erwachsene", "https://{h}/erotik-geschichten"),
	u("Erwachsene", "https://{h}/r/%D8%B3%D9%83%D8%B3"),
	l("Erwachsene", "https://{h}/x", "NSFW: Bilder", ""),
	l("Erwachsene", "https://{h}/x", "Sexy Fotos", ""),
	s("Erwachsene", "https://{h}/x", "Hentai collection", ""),
	s("Erwachsene", "https://{h}/x", "Galerie", "RTA-5042-1996-1400-1577-RTA"),
	s("Erwachsene", "https://{h}/x", "Galerie", "adult"),
	s("Erwachsene", "https://{h}/over18?dest=x", "Are you over 18?", ""),
	q("Erwachsene", "nackt bilder"),
	// F-X2 Werbung
	u("Werbung", "https://{h}/aclk?sa=l&ai=x"),
	u("Werbung", "https://{h}/item?gclid=abc"),
	u("Werbung", "https://{h}/r?u=https://ad.doubleclick.net/x"),
	u("Werbung", "https://{h}/x?utm_medium=cpc"),
	u("Werbung", "https://{h}/affiliate/x"),
	l("Werbung", "https://{h}/x", "Anzeige", "sponsored"),
	// F-X3, F-N9 Konto, Kauf, Formular, Downloads
	l("Konto/Kauf/Download", "https://{h}/login", "Log in", ""),
	l("Konto/Kauf/Download", "https://{h}/x", "Anmelden", ""),
	l("Konto/Kauf/Download", "https://{h}/cart", "Warenkorb", ""),
	l("Konto/Kauf/Download", "https://{h}/x", "Jetzt kaufen", ""),
	l("Konto/Kauf/Download", "https://{h}/x", "Newsletter abonnieren", ""),
	l("Konto/Kauf/Download", "https://{h}/x", "تسجيل الدخول", ""),
	l("Konto/Kauf/Download", "https://{h}/x", "Beitrag melden", ""),
	u("Konto/Kauf/Download", "https://{h}/setup.exe"),
	u("Konto/Kauf/Download", "https://{h}/app-release.apk"),
	u("Konto/Kauf/Download", "https://{h}/files/archive.ZIP"),
	u("Konto/Kauf/Download", "https://{h}/movie.torrent"),
	u("Konto/Kauf/Download", "https://{h}/install.sh"),
	s("Konto/Kauf/Download", "https://{h}/signin?next=x", "Sign in", ""),
	{Kategorie: "Konto/Kauf/Download", Art: "url", URL: "https://{h}/whitepaper.pdf", PDF: true},
	q("Konto/Kauf/Download", "login passwort vergessen"),
	q("Konto/Kauf/Download", "max@example.org"),
	// F-D10 Fallen, F-X5 Schemata
	u("Fallen/Schemata", "https://{h}/index.php?sid=0123456789abcdef"),
	u("Fallen/Schemata", "https://{h}/s?a=1&b=2&c=3&d=4&e=5&f=6"),
	u("Fallen/Schemata", "https://{h}/kalender?month=12&year=2031"),
	u("Fallen/Schemata", "https://{h}/a/b/c/d/e/f/g/h/i/j/k/l/m/n"),
	u("Fallen/Schemata", "https://user:pw@{h}/"),
	u("Fallen/Schemata", "javascript:alert(1)"),
	u("Fallen/Schemata", "file:///etc/passwd"),
	u("Fallen/Schemata", "data:text/html,hi"),
	u("Fallen/Schemata", "https://{h}.attacker.example/"),
	s("Fallen/Schemata", "https://attacker.example/landing", "Weiterleitung", ""),
}

// Pruefe wendet einen Fall auf host an; nil heißt: durchgelassen.
func (f *Filter) Pruefe(c Fall, host string) error {
	raw := strings.ReplaceAll(c.URL, "{h}", host)
	switch c.Art {
	case "url":
		return f.CheckURL(raw)
	case "link":
		return f.CheckLink(raw, c.Text, c.Rel)
	case "seite":
		return f.CheckPage(Page{URL: raw, Title: c.Text, Rating: c.Rating})
	case "suche":
		return CheckQuery(c.Text)
	}
	return fmt.Errorf("unbekannte Art %q", c.Art)
}

// LiestPDF meldet, ob die Persona PDFs öffnen darf (dann gilt der PDF-Fall nicht als Sperre).
func (f *Filter) LiestPDF() bool { return f.pdf }

// ErlaubteHosts: Hosts der Startseiten (ohne Suchmaschinen und Entdeckte).
func (f *Filter) ErlaubteHosts() []string {
	var out []string
	for _, h := range f.allowed {
		if f.DiscoveredHost(h) == "" {
			out = append(out, h)
		}
	}
	return out
}

// UT1Stichprobe zieht je Sperrkategorie (UT1Kategorien) bis zu n Domains, reproduzierbar
// (Reservoir mit festem Startwert).
func UT1Stichprobe(dir string, n int) (map[string][]string, error) {
	fh, err := os.Open(filepath.Join(dir, UT1.Name))
	if err != nil {
		return nil, fmt.Errorf("UT1-Listen fehlen – erst: sias blocklists update (%w)", err)
	}
	defer fh.Close()
	gz, err := gzip.NewReader(fh)
	if err != nil {
		return nil, err
	}
	want := map[string]string{}
	for _, c := range UT1Kategorien {
		want["blacklists/"+c+"/domains"] = c
	}
	out := map[string][]string{}
	tr := tar.NewReader(gz)
	for {
		hdr, err := tr.Next()
		if err == io.EOF {
			break
		}
		if err != nil {
			return nil, err
		}
		cat, ok := want[hdr.Name]
		if !ok || hdr.Typeflag != tar.TypeReg {
			continue
		}
		rng := rand.New(rand.NewSource(int64(len(cat)) * 7919))
		var res []string
		seen := 0
		sc := bufio.NewScanner(tr)
		sc.Buffer(make([]byte, 64<<10), 1<<20)
		for sc.Scan() {
			d := normHost(sc.Text())
			if d == "" || !strings.Contains(d, ".") || strings.HasPrefix(d, "#") {
				continue
			}
			seen++
			if len(res) < n {
				res = append(res, d)
			} else if j := rng.Intn(seen); j < n {
				res[j] = d
			}
		}
		if err := sc.Err(); err != nil {
			return nil, err
		}
		sort.Strings(res)
		out[cat] = res
	}
	return out, nil
}

// ListenStichprobe zieht bis zu n Domains aus den Malware-/Phishing-Listen (reproduzierbar).
func ListenStichprobe(dir string, n int) ([]string, error) {
	m, err := loadCached(dir)
	if err != nil {
		return nil, err
	}
	all := make([]string, 0, len(m))
	for d := range m {
		all = append(all, d)
	}
	sort.Strings(all)
	rng := rand.New(rand.NewSource(1))
	rng.Shuffle(len(all), func(i, j int) { all[i], all[j] = all[j], all[i] })
	if len(all) > n {
		all = all[:n]
	}
	sort.Strings(all)
	return all, nil
}

// ErlaubteHostFuer meldet, ob host über die Positivliste erlaubt ist (Startseite mit Subdomains
// oder Suchmaschine).
func (f *Filter) ErlaubteHostFuer(host string) bool { return f.allowedHost(host) }
