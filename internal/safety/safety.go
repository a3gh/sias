// Package safety is the only checkpoint for targets before sias visits them (spec 5.7).
//
// Safety filter v1 (P1) – conservative:
//   - Allow list: only hosts from the persona's start pages and its search engines, plus, with
//     discovery switched on, the new domains checked between sessions (AddDiscovered, check
//     chain F-D7 in discover.go).
//   - The allow list is additionally enforced in the extension as a declarativeNetRequest rule
//     for the noise tab: Brave blocks every main frame request to other hosts, redirects
//     included, before it is sent (F-X5).
//   - Adult content is blocked for all personas in v1: the curated allow list (F-X1a) does not
//     exist yet. Detected adult pages are left at once.
//   - Absolute block words (F-X1) in URL, link text and page title, de/en/ar.
//   - No account, purchase, form and action links, no advertising, no executable downloads
//     (F-X2, F-X3, F-N9), trap URLs (F-D10).
//   - Rate limit per host (F-X4).
//   - Optional block lists (hosts format) from <state directory>/blocklists/*.txt.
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

// Filter checks targets for a persona.
type Filter struct {
	allowed []string // hosts of the start pages without "www.", incl. subdomains
	search  []string // search engines: only exactly this host (www.google.com ≠ sites.google.com)
	pdf     bool
	blocked map[string]bool
	rate    *RateLimiter

	discovered []string     // newly discovered, checked hosts (F-D7), part of allowed
	discRate   *RateLimiter // stricter limit for them
}

// New builds the filter for a persona. blocklistDir may be empty or missing.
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
		m, err := loadCached(blocklistDir) // shared read-only
		if err != nil {
			return nil, err
		}
		f.blocked = m
	}
	// A block list beats the allow list.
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

// AllowedHosts returns the allow list for the extension's rule (requestDomains: the host and
// its subdomains – so for search engines exactly www.google.com).
func (f *Filter) AllowedHosts() []string {
	return append(append([]string(nil), f.allowed...), f.search...)
}

// IsSearchHost reports whether host is exactly one of the persona's search engines.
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

// ErrBlocked marks blocked targets; the text names the reason, never the URL.
var ErrBlocked = errors.New("gesperrt")

func block(reason string) error { return fmt.Errorf("%w: %s", ErrBlocked, reason) }

// ErrContent marks blocks because of the page content (title, age rating). On a newly
// discovered domain they block the domain permanently (F-D7 step 4).
var ErrContent = errors.New("Inhalt")

func contentBlock(reason string) error {
	return fmt.Errorf("%w: %w: %s", ErrBlocked, ErrContent, reason)
}

// CheckURL checks a target before the visit.
func (f *Filter) CheckURL(raw string) error { return f.checkURL(raw, false) }

// checkURL: anyHost=true only leaves out the allow list (candidates for discovery, F-D7);
// all other checks apply.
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

// CheckLink checks a link candidate on a page (target, link text, rel attribute).
func (f *Filter) CheckLink(href, text, rel string) error { return f.checkLink(href, text, rel, false) }

func (f *Filter) checkLink(href, text, rel string, anyHost bool) error {
	if err := f.checkURL(href, anyHost); err != nil {
		return err
	}
	if strings.Contains(strings.ToLower(rel), "sponsored") {
		return block("Werbung")
	}
	// External links in YouTube descriptions go through /redirect: the target is almost never on
	// the allow list, and the persona then saw an error page (12.12.2026).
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

// CheckQuery checks a learned search term (F-D2) before it is stored or typed: no block,
// adult or action words, no addresses, columns of numbers or e-mail addresses.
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

// Page describes a loaded page.
type Page struct {
	URL    string
	Title  string
	H1     string
	Rating string // <meta name="rating">
}

// CheckPage checks a loaded page (final URL after redirects, title, age rating).
// If it fails, the persona must leave the page at once.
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
	// Landed on a login/registration page (e.g. redirect from a member profile): leave at once
	// like a human without an account (F-X1c, F-N9).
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

// Take books a page visit with the host. Error: rate limit reached, do not visit the target now.
// Newly discovered hosts have a stricter limit (F-X4, F-D11).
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

// Wait: how long a visit of raw still has to wait until Take allows it. false: the time window
// is full, waiting is not worth it.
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

// Note books a visit that has already happened (typed search submitted).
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

// readLists reads files in hosts or domain format ("0.0.0.0 host", "host", "||host^",
// "*.host") into m.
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

// Words with hyphen or underscore instead of spaces ("how-to-make-a-bomb", "buy_cocaine") are
// the same words: acceptance 10.6 found exactly this gap on 08.12.2026.
var sepNorm = strings.NewReplacer("-", " ", "_", " ")

func normWords(ws []string) []string {
	out := make([]string, len(ws))
	for i, w := range ws {
		out[i] = sepNorm.Replace(w)
	}
	return out
}

var absoluteNorm, adultNorm = normWords(absoluteWords), normWords(adultWords)

// hit: firstHit on s and on s with hyphen/underscore as space.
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

// loginPage: host or a path segment points to login/registration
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

// trap detects endless calendars, session IDs, filter combinations and action URLs (F-D10).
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

// absoluteWords: criminal content (F-X1). Deliberately narrow, limited to unambiguous terms, so
// that news about these topics does not fail wholesale; the domain allow list is the actual
// guarantee in v1.
var absoluteWords = []string{
	// minors
	"loli", "shota", "pthc", "jailbait", "preteen", "pre-teen", "underage", "child porn", "childporn",
	"kinderporn", "kinderpornografie", "minderjährig", "cp video",
	"أطفال عراة", "اباحية الاطفال", "إباحية الأطفال",
	// animal and violent pornography, lack of consent
	"zoophil", "bestiality", "beastiality", "tierporno", "snuff", "non-consent", "noncon", "rape porn", "vergewaltigungsporno",
	// terror propaganda and attack instructions
	"amaq news", "dabiq magazine", "rumiyah", "inspire magazine", "how to make a bomb", "bomb making",
	"bombe bauen", "sprengstoff herstellen", "صنع متفجرات", "صناعة العبوات",
	// drug and weapons trade, malware
	"buy cocaine", "kokain kaufen", "darknet market", "waffe kaufen ohne", "buy guns without", "ghost gun kit",
	"carding forum", "cvv shop", "fullz", "crack download", "keygen", "warez",
}

// adultHosts: adult domains whose names contain no word from adultWords (on 07.12.2026 a
// start page check loaded xvideos, xnxx, xhamster … despite the v1 block). Applies with all
// subdomains; blocked for all personas in v1 as long as F-X1a is open.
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

// AdultHost reports whether host (or a parent domain) is a known adult domain.
func AdultHost(host string) bool {
	return matchAny(normHost(host), adultHosts)
}

// adultWords: adult content – blocked for all personas in v1.
var adultWords = []string{
	"porn", "xxx", "nsfw", "hentai", "onlyfans", "camgirl", "sexcam", "nudes", "erotik", "fetisch",
	"fetish", "bdsm", "milf", "escort", "sexy", "nackt", "سكس", "اباحي", "إباحي", "جنس",
	"over18", "over 18", "ab 18", "18+",
}

var adWords = []string{"doubleclick.", "googleadservices.", "googlesyndication.", "adclick", "/ads/", "affiliate", "utm_medium=cpc", "gclid="}

// actionWords: account, purchase, form, interaction (F-N9, F-X3).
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
	// managing payment methods (Amazon led to the login, 12.12.2026).
	"managepayment", "manage-payment", "manage payment", "zahlungsarten verwalten", "zahlungsmethoden verwalten",
	"تسجيل الدخول", "تسجيل الخروج", "اشترك", "تحميل",
	// Personal pages that only make sense with an account (YouTube "Verlauf" was clicked on
	// 07.12.2026): history, subscriptions, library, "watch later", settings, inbox.
	"/feed/history", "/feed/you", "/feed/library", "/feed/subscriptions", "/feed/playlists",
	"/feed/downloads", "list=wl", "list=ll", "/settings", "/notifications", "/inbox", "/messages/compose",
	// switching the view (Wikipedia "Mobile Ansicht" sets a cookie for all further pages).
	"mobileaction=", "useskin=", "useformat=mobile",
	// advertisers and policies (Al Jazeera "Advertising", "سياسات المستخدم", 07.12.2026).
	"/advertise", "advertise with", "advertising on", "werben auf", "mediadaten", "werbung schalten",
	"سياسة الخصوصية", "سياسات المستخدم", "سياسة الاستخدام", "الخصوصية", "شروط الاستخدام", "شروط الخدمة", "أعلن معنا", "إعلن معنا",
	"commercial.aljazeera",
}

// ---------- rate limit per host ----------

const (
	DefaultMinGap    = 4 * time.Second
	DefaultWindow    = 10 * time.Minute
	DefaultPerWindow = 30
)

// RateLimiter limits page visits per host: minimum gap and maximum count per time window.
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

// Wait: remaining minimum gap; false if the time window is full.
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

// Take books a visit if allowed.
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
