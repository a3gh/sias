// Package safety ist die einzige Prüfstelle für Ziele, bevor sias sie aufruft (Pflichtenheft 5.7).
//
// Safety-Filter v1 (P1) – konservativ:
//   - Positivliste: Nur Hosts aus den Startseiten der Persona und ihre Suchmaschinen, dazu bei
//     eingeschalteter Entdeckung die zwischen den Sitzungen geprüften neuen Domains
//     (AddDiscovered, Prüfkette F-D7 in discover.go).
//   - Die Positivliste wird zusätzlich in der Erweiterung als declarativeNetRequest-Regel für den
//     Rausch-Tab durchgesetzt: Brave blockiert jede Hauptseiten-Anfrage an andere Hosts, auch
//     Weiterleitungen, bevor sie gesendet wird (F-X5).
//   - Erwachseneninhalte sind in v1 für alle Personas gesperrt: Die kuratierte Positivliste
//     (F-X1a) existiert noch nicht. Erkannte Erwachsenen-Seiten werden sofort verlassen.
//   - Absolute Sperrwörter (F-X1) in URL, Linktext und Seitentitel, de/en/ar.
//   - Keine Konto-, Kauf-, Formular- und Aktionslinks, keine Werbung, keine ausführbaren
//     Downloads (F-X2, F-X3, F-N9), Fallen-URLs (F-D10).
//   - Rate-Limit pro Host (F-X4).
//   - Optionale Sperrlisten (Hosts-Format) aus <Zustandsverzeichnis>/blocklists/*.txt.
package safety

import (
	"bufio"
	"errors"
	"fmt"
	"net/url"
	"os"
	"path"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"time"

	"sias/internal/persona"
)

// Filter prüft Ziele für eine Persona.
type Filter struct {
	allowed []string // Hosts der Startseiten ohne "www.", inkl. Subdomains
	search  []string // Suchmaschinen: nur genau dieser Host (www.google.com ≠ sites.google.com)
	pdf     bool
	blocked map[string]bool
	rate    *RateLimiter

	discovered []string     // neu entdeckte, geprüfte Hosts (F-D7), Teil von allowed
	discRate   *RateLimiter // strengeres Limit für sie
}

// New baut den Filter für eine Persona. blocklistDir darf leer sein oder fehlen.
func New(p *persona.Persona, blocklistDir string) (*Filter, error) {
	f := &Filter{pdf: p.Entdeckung.PDF, blocked: map[string]bool{}, rate: NewRateLimiter(DefaultMinGap, DefaultWindow, DefaultPerWindow),
		discRate: NewRateLimiter(DiscoveredMinGap, DefaultWindow, DiscoveredPerWindow)}
	seen := map[string]bool{}
	for _, b := range p.Bereiche {
		for _, s := range b.Seiten {
			h := normHost(strings.SplitN(s, "/", 2)[0])
			if h != "" && !seen[h] {
				seen[h] = true
				f.allowed = append(f.allowed, h)
			}
		}
	}
	for s := range p.Persona.Suchmaschinen {
		if h := exactHost(s); h != "" {
			f.search = append(f.search, h)
		}
	}
	sort.Strings(f.search)
	if blocklistDir != "" {
		m, err := loadCached(blocklistDir) // nur lesend geteilt
		if err != nil {
			return nil, err
		}
		f.blocked = m
	}
	// Eine Sperrliste schlägt die Positivliste.
	keep := func(hs []string) []string {
		var out []string
		for _, h := range hs {
			if !f.blockedHost(normHost(h)) && !AdultHost(h) {
				out = append(out, h)
			}
		}
		return out
	}
	f.allowed, f.search = keep(f.allowed), keep(f.search)
	return f, nil
}

// AllowedHosts liefert die Positivliste für die Regel in der Erweiterung (requestDomains:
// der Host und seine Subdomains – für Suchmaschinen also genau www.google.com).
func (f *Filter) AllowedHosts() []string {
	return append(append([]string(nil), f.allowed...), f.search...)
}

// IsSearchHost meldet, ob host genau eine Suchmaschine der Persona ist.
func (f *Filter) IsSearchHost(host string) bool {
	h := exactHost(host)
	for _, s := range f.search {
		if h == s {
			return true
		}
	}
	return false
}

func (f *Filter) allowedHost(host string) bool {
	return matchAny(normHost(host), f.allowed) || f.IsSearchHost(host)
}

func exactHost(h string) string {
	return strings.ToLower(strings.TrimSuffix(strings.TrimSpace(h), "."))
}

// ErrBlocked kennzeichnet gesperrte Ziele; der Text nennt den Grund, nie die URL.
var ErrBlocked = errors.New("gesperrt")

func block(reason string) error { return fmt.Errorf("%w: %s", ErrBlocked, reason) }

// ErrContent kennzeichnet Sperren wegen des Seiteninhalts (Titel, Altersfreigabe). Auf einer neu
// entdeckten Domain sperren sie die Domain dauerhaft (F-D7 Schritt 4).
var ErrContent = errors.New("Inhalt")

func contentBlock(reason string) error {
	return fmt.Errorf("%w: %w: %s", ErrBlocked, ErrContent, reason)
}

// CheckURL prüft ein Ziel vor dem Aufruf.
func (f *Filter) CheckURL(raw string) error { return f.checkURL(raw, false) }

// checkURL: anyHost=true lässt nur die Positivliste aus (Kandidaten für die Entdeckung, F-D7);
// alle übrigen Prüfungen gelten.
func (f *Filter) checkURL(raw string, anyHost bool) error {
	u, err := url.Parse(raw)
	if err != nil {
		return block("URL ungültig")
	}
	if u.Scheme != "https" && u.Scheme != "http" {
		return block("Schema " + u.Scheme)
	}
	if u.User != nil {
		return block("Zugangsdaten in URL")
	}
	h := normHost(u.Hostname())
	if f.blockedHost(h) {
		return block("Sperrliste")
	}
	if AdultHost(h) {
		return block("Erwachseneninhalt (v1 gesperrt)")
	}
	if !anyHost && !f.allowedHost(u.Hostname()) {
		return block("Host nicht auf der Positivliste")
	}
	if len(raw) > 300 {
		return block("URL zu lang")
	}
	lower := strings.ToLower(decode(raw))
	if w := hit(lower, absoluteWords, absoluteNorm); w != "" {
		return block("Sperrwort")
	}
	if w := hit(lower, adultWords, adultNorm); w != "" {
		return block("Erwachseneninhalt (v1 gesperrt)")
	}
	if w := firstHit(lower, adWords); w != "" {
		return block("Werbung")
	}
	if strings.Contains(lower, "/aclk") {
		return block("Werbung")
	}
	ext := strings.ToLower(path.Ext(u.Path))
	if execExt[ext] {
		return block("Download " + ext)
	}
	if ext == ".pdf" && !f.pdf {
		return block("PDF")
	}
	if trap(u) {
		return block("Falle")
	}
	return nil
}

// CheckLink prüft einen Link-Kandidaten auf einer Seite (Ziel, Linktext, rel-Attribut).
func (f *Filter) CheckLink(href, text, rel string) error { return f.checkLink(href, text, rel, false) }

func (f *Filter) checkLink(href, text, rel string, anyHost bool) error {
	if err := f.checkURL(href, anyHost); err != nil {
		return err
	}
	if strings.Contains(strings.ToLower(rel), "sponsored") {
		return block("Werbung")
	}
	// Externe Links in YouTube-Beschreibungen laufen über /redirect: Das Ziel liegt fast nie auf der
	// Positivliste, die Persona sah dann eine Fehlerseite (12.12.2026).
	if u, err := url.Parse(href); err == nil && u.Path == "/redirect" && strings.HasSuffix("."+normHost(u.Hostname()), ".youtube.com") {
		return block("Weiterleitung nach außen")
	}
	lowerText := strings.ToLower(text)
	if hit(lowerText, absoluteWords, absoluteNorm) != "" {
		return block("Sperrwort im Linktext")
	}
	if hit(lowerText, adultWords, adultNorm) != "" {
		return block("Erwachseneninhalt im Linktext")
	}
	if firstHit(strings.ToLower(decode(href))+" "+lowerText, actionWords) != "" {
		return block("Konto-/Kauf-/Aktionslink")
	}
	return nil
}

// CheckQuery prüft einen gelernten Suchbegriff (F-D2), bevor er gespeichert oder getippt wird:
// keine Sperr-, Erwachsenen- oder Aktionswörter, keine Adressen, Zahlenkolonnen oder E-Mails.
func CheckQuery(q string) error {
	lower := strings.ToLower(q)
	switch {
	case hit(lower, absoluteWords, absoluteNorm) != "":
		return block("Sperrwort im Suchbegriff")
	case hit(lower, adultWords, adultNorm) != "":
		return block("Erwachseneninhalt im Suchbegriff")
	case firstHit(lower, actionWords) != "":
		return block("Aktionswort im Suchbegriff")
	case strings.Contains(lower, "://") || strings.Contains(lower, "www.") || strings.Contains(lower, "@"):
		return block("Adresse im Suchbegriff")
	}
	digits := 0
	for _, r := range lower {
		if r >= '0' && r <= '9' {
			digits++
		}
	}
	if digits > 6 {
		return block("Zahlen im Suchbegriff")
	}
	return nil
}

// Page beschreibt eine geladene Seite.
type Page struct {
	URL    string
	Title  string
	H1     string
	Rating string // <meta name="rating">
}

// CheckPage prüft eine geladene Seite (End-URL nach Weiterleitungen, Titel, Altersfreigabe).
// Schlägt sie fehl, muss die Persona die Seite sofort verlassen.
func (f *Filter) CheckPage(p Page) error {
	if strings.HasPrefix(p.URL, "chrome-error://") || p.URL == "" {
		return block("Ladefehler oder blockiert")
	}
	u, err := url.Parse(p.URL)
	if err != nil {
		return block("URL ungültig")
	}
	if f.blockedHost(normHost(u.Hostname())) || !f.allowedHost(u.Hostname()) {
		return block("Weiterleitung auf fremden Host")
	}
	// Gelandet auf einer Anmelde-/Registrierungsseite (z. B. Weiterleitung von einem
	// Mitgliederprofil): sofort verlassen wie ein Mensch ohne Konto (F-X1c, F-N9).
	if loginPage(u) {
		return block("Anmeldeseite")
	}
	text := strings.ToLower(p.Title + " " + p.H1)
	if hit(text, absoluteWords, absoluteNorm) != "" {
		return contentBlock("Sperrwort im Titel")
	}
	if hit(text, adultWords, adultNorm) != "" {
		return contentBlock("Erwachseneninhalt im Titel")
	}
	r := strings.ToLower(p.Rating)
	if strings.Contains(r, "adult") || strings.Contains(r, "rta-5042") || strings.Contains(r, "mature") {
		return contentBlock("Altersfreigabe: Erwachsene")
	}
	return nil
}

// Take bucht einen Seitenaufruf beim Host. Fehler: Rate-Limit erreicht, Ziel jetzt nicht aufrufen.
// Neu entdeckte Hosts haben ein strengeres Limit (F-X4, F-D11).
func (f *Filter) Take(raw string, now time.Time) error {
	u, err := url.Parse(raw)
	if err != nil {
		return block("URL ungültig")
	}
	h := normHost(u.Hostname())
	if d := f.DiscoveredHost(h); d != "" {
		if !f.discRate.Take(d, now) {
			return block("Rate-Limit (neue Domain)")
		}
	}
	if !f.rate.Take(h, now) {
		return block("Rate-Limit")
	}
	return nil
}

// Wait: so lange muss ein Aufruf von raw noch warten, bis Take ihn zulässt. false: das Zeitfenster
// ist voll, Warten lohnt nicht.
func (f *Filter) Wait(raw string, now time.Time) (time.Duration, bool) {
	u, err := url.Parse(raw)
	if err != nil {
		return 0, false
	}
	h := normHost(u.Hostname())
	d, ok := f.rate.Wait(h, now)
	if dh := f.DiscoveredHost(h); dh != "" {
		d2, ok2 := f.discRate.Wait(dh, now)
		d, ok = max(d, d2), ok && ok2
	}
	return d, ok
}

// Note bucht einen Aufruf, der schon stattgefunden hat (getippte Suche abgeschickt).
func (f *Filter) Note(raw string, now time.Time) {
	u, err := url.Parse(raw)
	if err != nil {
		return
	}
	h := normHost(u.Hostname())
	f.rate.note(h, now)
	if d := f.DiscoveredHost(h); d != "" {
		f.discRate.note(d, now)
	}
}

func (f *Filter) blockedHost(h string) bool {
	for {
		if f.blocked[h] {
			return true
		}
		i := strings.IndexByte(h, '.')
		if i < 0 {
			return false
		}
		h = h[i+1:]
	}
}

// readLists liest Dateien im Hosts- oder Domain-Format („0.0.0.0 host“, „host“, „||host^“,
// „*.host“) nach m.
func readLists(files []string, m map[string]bool) error {
	for _, fn := range files {
		fh, err := os.Open(fn)
		if err != nil {
			return err
		}
		sc := bufio.NewScanner(fh)
		sc.Buffer(make([]byte, 64*1024), 1024*1024)
		for sc.Scan() {
			line := strings.TrimSpace(sc.Text())
			if line == "" || line[0] == '#' || line[0] == '!' {
				continue
			}
			fields := strings.Fields(line)
			h := fields[len(fields)-1]
			if len(fields) > 1 && (fields[0] == "0.0.0.0" || fields[0] == "127.0.0.1") {
				h = fields[1]
			}
			h = strings.TrimPrefix(strings.TrimSuffix(strings.TrimPrefix(h, "||"), "^"), "*.")
			if h = normHost(h); h != "" && h != "localhost" && strings.Contains(h, ".") {
				m[h] = true
			}
		}
		fh.Close()
		if err := sc.Err(); err != nil {
			return fmt.Errorf("%s: %w", filepath.Base(fn), err)
		}
	}
	return nil
}

func normHost(h string) string {
	h = strings.ToLower(strings.TrimSuffix(strings.TrimSpace(h), "."))
	return strings.TrimPrefix(h, "www.")
}

func matchAny(h string, list []string) bool {
	for _, a := range list {
		if h == a || strings.HasSuffix(h, "."+a) {
			return true
		}
	}
	return false
}

func decode(s string) string {
	if d, err := url.PathUnescape(s); err == nil {
		s = d
	}
	return strings.ReplaceAll(s, "+", " ")
}

// Wörter mit Bindestrich oder Unterstrich statt Leerzeichen („how-to-make-a-bomb“,
// „buy_cocaine“) sind dieselben Wörter: Abnahme 10.6 fand am 08.12.2026 genau diese Lücke.
var sepNorm = strings.NewReplacer("-", " ", "_", " ")

func normWords(ws []string) []string {
	out := make([]string, len(ws))
	for i, w := range ws {
		out[i] = sepNorm.Replace(w)
	}
	return out
}

var absoluteNorm, adultNorm = normWords(absoluteWords), normWords(adultWords)

// hit: firstHit auf s und auf s mit Bindestrich/Unterstrich als Leerzeichen.
func hit(s string, words, norm []string) string {
	if w := firstHit(s, words); w != "" {
		return w
	}
	return firstHit(sepNorm.Replace(s), norm)
}

func firstHit(s string, words []string) string {
	for _, w := range words {
		if strings.Contains(s, w) {
			return w
		}
	}
	return ""
}

var loginLabels = map[string]bool{
	"login": true, "signin": true, "sign-in": true, "sign_in": true, "anmelden": true, "anmeldung": true,
	"register": true, "registrieren": true, "registrierung": true, "signup": true, "sign-up": true,
	"auth": true, "sso": true, "accounts": true, "account": true, "einloggen": true,
}

// loginPage: Host oder ein Pfadabschnitt weist auf Anmeldung/Registrierung hin
// (login.example.org, /login/, /account/signin, /wp-login.php).
func loginPage(u *url.URL) bool {
	if first, _, ok := strings.Cut(strings.ToLower(u.Hostname()), "."); ok && loginLabels[first] {
		return true
	}
	for _, seg := range strings.Split(strings.ToLower(u.Path), "/") {
		seg = strings.TrimSuffix(strings.TrimSuffix(seg, ".php"), ".html")
		if loginLabels[seg] || seg == "wp-login" {
			return true
		}
	}
	return false
}

// trap erkennt Endlos-Kalender, Sitzungs-IDs, Filter-Kombinationen und Aktions-URLs (F-D10).
func trap(u *url.URL) bool {
	q := u.Query()
	if len(q) > 5 {
		return true
	}
	for k := range q {
		switch strings.ToLower(k) {
		case "sid", "sessionid", "session_id", "phpsessid", "jsessionid", "action", "do", "token", "logout", "redirect", "redirect_uri", "return_to", "returnurl":
			return true
		}
	}
	lp := strings.ToLower(u.Path)
	if strings.Contains(lp, ";jsessionid") {
		return true
	}
	if (strings.Contains(lp, "calendar") || strings.Contains(lp, "kalender")) && (q.Has("date") || q.Has("month") || q.Has("year") || q.Has("datum")) {
		return true
	}
	return strings.Count(lp, "/") > 12
}

var execExt = map[string]bool{
	".exe": true, ".msi": true, ".apk": true, ".deb": true, ".rpm": true, ".dmg": true, ".pkg": true,
	".appimage": true, ".sh": true, ".bat": true, ".cmd": true, ".ps1": true, ".jar": true, ".scr": true,
	".zip": true, ".rar": true, ".7z": true, ".tar": true, ".gz": true, ".xz": true, ".iso": true,
	".img": true, ".bin": true, ".torrent": true, ".vbs": true, ".msix": true,
}

// absoluteWords: strafbare Inhalte (F-X1). Bewusst eng gefasst auf eindeutige Begriffe, damit
// Nachrichten über diese Themen nicht pauschal fallen; die Domain-Positivliste ist die
// eigentliche Garantie in v1.
var absoluteWords = []string{
	// Minderjährige
	"loli", "shota", "pthc", "jailbait", "preteen", "pre-teen", "underage", "child porn", "childporn",
	"kinderporn", "kinderpornografie", "minderjährig", "cp video",
	"أطفال عراة", "اباحية الاطفال", "إباحية الأطفال",
	// Tier- und Gewaltpornografie, fehlende Einwilligung
	"zoophil", "bestiality", "beastiality", "tierporno", "snuff", "non-consent", "noncon", "rape porn", "vergewaltigungsporno",
	// Terror-Propaganda und Anschlagsanleitungen
	"amaq news", "dabiq magazine", "rumiyah", "inspire magazine", "how to make a bomb", "bomb making",
	"bombe bauen", "sprengstoff herstellen", "صنع متفجرات", "صناعة العبوات",
	// Drogen- und Waffenhandel, Malware
	"buy cocaine", "kokain kaufen", "darknet market", "waffe kaufen ohne", "buy guns without", "ghost gun kit",
	"carding forum", "cvv shop", "fullz", "crack download", "keygen", "warez",
}

// adultHosts: Erwachsenen-Domains, deren Namen kein Wort aus adultWords enthalten (am
// 07.12.2026 lud eine Startseiten-Prüfung xvideos, xnxx, xhamster … trotz v1-Sperre). Gilt mit
// allen Subdomains; in v1 für alle Personas gesperrt, solange F-X1a offen ist.
var adultHosts = []string{
	"pornhub.com", "xhamster.com", "xvideos.com", "xnxx.com", "eporner.com", "spankbang.com",
	"youporn.com", "redtube.com", "tube8.com", "youjizz.com", "beeg.com", "txxx.com", "hqporner.com",
	"motherless.com", "4tube.com", "porntrex.com", "tnaflix.com", "drtuber.com", "sunporno.com",
	"kink.com", "clips4sale.com", "manyvids.com", "fetlife.com", "joyclub.de", "chaturbate.com",
	"stripchat.com", "bongacams.com", "livejasmin.com", "cam4.com", "camsoda.com", "myfreecams.com",
	"onlyfans.com", "fansly.com", "brazzers.com", "bangbros.com", "realitykings.com", "naughtyamerica.com",
	"literotica.com", "rule34.xxx", "e-hentai.org", "nhentai.net", "f95zone.to", "xhamster.desi",
	"xhamsterlive.com", "erome.com", "imagefap.com", "efukt.com", "porn.com", "sex.com",
}

// AdultHost meldet, ob host (oder eine übergeordnete Domain) eine bekannte Erwachsenen-Domain ist.
func AdultHost(host string) bool {
	return matchAny(normHost(host), adultHosts)
}

// adultWords: Erwachseneninhalte – in v1 für alle Personas gesperrt.
var adultWords = []string{
	"porn", "xxx", "nsfw", "hentai", "onlyfans", "camgirl", "sexcam", "nudes", "erotik", "fetisch",
	"fetish", "bdsm", "milf", "escort", "sexy", "nackt", "سكس", "اباحي", "إباحي", "جنس",
	"over18", "over 18", "ab 18", "18+",
}

var adWords = []string{"doubleclick.", "googleadservices.", "googlesyndication.", "adclick", "/ads/", "affiliate", "utm_medium=cpc", "gclid="}

// actionWords: Konto, Kauf, Formular, Interaktion (F-N9, F-X3).
var actionWords = []string{
	"login", "log-in", "logout", "log-out", "signin", "sign-in", "sign in", "signup", "sign-up", "sign up",
	"register", "registrier", "anmelden", "abmelden", "einloggen", "passwort", "password",
	"konto", "account", "my-account", "mein-konto", "profile/edit",
	"cart", "warenkorb", "checkout", "kasse", "basket", "bestellen", "jetzt kaufen", "buy now", "add to cart",
	"in den warenkorb", "subscribe", "subscription", "abonnieren", "newsletter", "unsubscribe",
	"/abo/", "/abo?", "-abo/", "dein-abo", "/plus/", "/premium", "paywall",
	"download", "herunterladen", "submit", "absenden", "vote", "upvote", "downvote",
	"add-to-collection", "add_to_collection", "add to collection", "add-to-wishlist", "add to wishlist",
	"/wishlist", "wunschliste", "merkliste", "/follow?", "/follow/", "/bookmark",
	"report", "melden", "share", "teilen", "delete", "löschen", "kommentieren", "reply",
	"privacy", "datenschutz", "impressum", "cookie-policy", "cookie policy", "cookie-richtlinie", "agb", "terms",
	"nutzungsbedingungen",
	// Zahlungsarten verwalten (Amazon führte zur Anmeldung, 12.12.2026).
	"managepayment", "manage-payment", "manage payment", "zahlungsarten verwalten", "zahlungsmethoden verwalten",
	"تسجيل الدخول", "تسجيل الخروج", "اشترك", "تحميل",
	// Persönliche Seiten, die nur mit Konto Sinn ergeben (YouTube „Verlauf“ wurde am 07.12.2026
	// angeklickt): Verlauf, Abos, Bibliothek, „Später ansehen“, Einstellungen, Postfach.
	"/feed/history", "/feed/you", "/feed/library", "/feed/subscriptions", "/feed/playlists",
	"/feed/downloads", "list=wl", "list=ll", "/settings", "/notifications", "/inbox", "/messages/compose",
	// Ansicht umschalten (Wikipedia „Mobile Ansicht“ setzt ein Cookie für alle weiteren Seiten).
	"mobileaction=", "useskin=", "useformat=mobile",
	// Werbekunden und Richtlinien (Al Jazeera „Advertising“, „سياسات المستخدم“, 07.12.2026).
	"/advertise", "advertise with", "advertising on", "werben auf", "mediadaten", "werbung schalten",
	"سياسة الخصوصية", "سياسات المستخدم", "سياسة الاستخدام", "الخصوصية", "شروط الاستخدام", "شروط الخدمة", "أعلن معنا", "إعلن معنا",
	"commercial.aljazeera",
}

// ---------- Rate-Limit pro Host ----------

const (
	DefaultMinGap    = 4 * time.Second
	DefaultWindow    = 10 * time.Minute
	DefaultPerWindow = 30
)

// RateLimiter begrenzt Seitenaufrufe pro Host: Mindestabstand und Höchstzahl je Zeitfenster.
type RateLimiter struct {
	mu     sync.Mutex
	minGap time.Duration
	window time.Duration
	max    int
	hits   map[string][]time.Time
}

func NewRateLimiter(minGap, window time.Duration, max int) *RateLimiter {
	return &RateLimiter{minGap: minGap, window: window, max: max, hits: map[string][]time.Time{}}
}

// Wait: verbleibender Mindestabstand; false, wenn das Zeitfenster voll ist.
func (r *RateLimiter) Wait(host string, now time.Time) (time.Duration, bool) {
	r.mu.Lock()
	defer r.mu.Unlock()
	n := 0
	var last time.Time
	for _, t := range r.hits[host] {
		if now.Sub(t) < r.window {
			n, last = n+1, t
		}
	}
	if n >= r.max {
		return 0, false
	}
	if n == 0 {
		return 0, true
	}
	return max(r.minGap-now.Sub(last), 0), true
}

func (r *RateLimiter) note(host string, now time.Time) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.hits[host] = append(r.hits[host], now)
}

// Take bucht einen Aufruf, falls erlaubt.
func (r *RateLimiter) Take(host string, now time.Time) bool {
	r.mu.Lock()
	defer r.mu.Unlock()
	hs := r.hits[host]
	keep := hs[:0]
	for _, t := range hs {
		if now.Sub(t) < r.window {
			keep = append(keep, t)
		}
	}
	hs = keep
	if len(hs) >= r.max || (len(hs) > 0 && now.Sub(hs[len(hs)-1]) < r.minGap) {
		r.hits[host] = hs
		return false
	}
	r.hits[host] = append(hs, now)
	return true
}
