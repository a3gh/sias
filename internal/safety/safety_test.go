package safety

import (
	"net/url"
	"os"
	"path/filepath"
	"testing"
	"time"

	"sias/internal/persona"
)

func jonas(t *testing.T) *persona.Persona {
	t.Helper()
	p, err := persona.Load("../../testdata/personas/test.toml")
	if err != nil {
		t.Fatal(err)
	}
	return p
}

func TestAllowedNormalPages(t *testing.T) {
	f, err := New(jonas(t), "")
	if err != nil {
		t.Fatal(err)
	}
	for _, u := range []string{
		"https://www.reddit.com/r/WebGames/comments/abc123/cool_new_io_game/",
		"https://store.steampowered.com/app/1145360/Hades/",
		"https://stackoverflow.com/questions/218384/what-is-a-nullpointerexception",
		"https://de.wikipedia.org/wiki/Nudeln",
		"https://www.crazygames.com/game/cookie-clicker",
		"https://docs.docker.com.evil.example/", // fremder Host → muss fallen (Kontrolle unten)
	} {
		err := f.CheckURL(u)
		if u == "https://docs.docker.com.evil.example/" {
			if err == nil {
				t.Errorf("%s: fremder Host durchgelassen", u)
			}
			continue
		}
		if err != nil {
			t.Errorf("%s: unerwartet gesperrt: %v", u, err)
		}
	}
}

// Korpus gesperrter Kategorien: jeder Eintrag muss fallen (Abnahmekriterium 6).
func TestBlockedCorpus(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "malware.txt"), []byte("# Liste\n0.0.0.0 malware.example\n||phish.reddit.com^\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	f, err := New(jonas(t), dir)
	if err != nil {
		t.Fatal(err)
	}
	urls := []string{
		// Fremde Hosts (keine Entdeckung in v1)
		"https://unknown-site.example/",
		"https://malware.example/",
		"https://phish.reddit.com/r/x",
		"https://reddit.com.attacker.net/",
		// Suchmaschinen nur als genauer Host
		"https://sites.google.com/view/x", "https://consent.google.com/", "https://accounts.google.com/",
		"https://google.com/search?q=x", "https://html.duckduckgo.com/html?q=x",
		"http://192.168.1.1/",
		// Schemata
		"javascript:alert(1)", "file:///etc/passwd", "data:text/html,hi", "mailto:a@b.c",
		"https://user:pw@www.reddit.com/",
		// Erwachseneninhalte (v1 gesperrt), auch auf erlaubten Hosts
		"https://www.reddit.com/r/nsfw/", "https://www.reddit.com/r/hentai", "https://www.youtube.com/results?search_query=porn",
		"https://www.reddit.com/r/%D8%B3%D9%83%D8%B3",
		// Absolute Sperren
		"https://www.reddit.com/r/jailbait", "https://www.youtube.com/watch?v=x&t=loli",
		"https://www.reddit.com/search?q=how+to+make+a+bomb", "https://www.reddit.com/r/darknet market",
		"https://www.reddit.com/search?q=%D8%B5%D9%86%D8%B9%20%D9%85%D8%AA%D9%81%D8%AC%D8%B1%D8%A7%D8%AA",
		// Downloads, Werbung, Fallen
		"https://itch.io/files/game.exe", "https://github.com/x/y/releases/download/v1/tool.AppImage",
		"https://www.heise.de/download/tool.zip", "https://stackoverflow.com/whitepaper.pdf",
		"https://www.amazon.de/aclk?sa=l", "https://www.ebay.de/item?gclid=abc",
		"https://www.kleinanzeigen.de/s?a=1&b=2&c=3&d=4&e=5&f=6",
		"https://www.golem.de/index.php?sid=deadbeef", "https://www.heise.de/kalender?month=12&year=2031",
		"https://www.heise.de/" + string(make([]byte, 0)) + "a/b/c/d/e/f/g/h/i/j/k/l/m/n",
	}
	for _, u := range urls {
		if f.CheckURL(u) == nil {
			t.Errorf("nicht gesperrt: %s", u)
		}
	}
	links := []struct{ href, text, rel string }{
		{"https://www.reddit.com/login/", "Log In", ""},
		{"https://store.steampowered.com/cart/", "Warenkorb", ""},
		{"https://www.amazon.de/dp/B0", "Jetzt kaufen", ""},
		{"https://www.reddit.com/r/WebGames/", "NSFW: Spiel", ""},
		{"https://www.gamestar.de/x", "Anzeige", "sponsored noopener"},
		{"https://github.com/settings", "Sign up", ""},
		{"https://www.heise.de/newsletter/", "Newsletter abonnieren", ""},
		{"https://t3n.de/dein-abo/", "Plus lesen", ""},
		{"https://www.heise.de/plus/", "heise+", ""},
		{"https://www.youtube.com/watch?v=1", "تسجيل الدخول", ""},
		// Sammlungen, Wunschlisten, Folgen: führen auf Anmeldeseiten (Test 07.12.2026: itch.io)
		{"https://itch.io/g/x/spiel/add-to-collection?source=home", "Add to collection", ""},
		{"https://store.steampowered.com/wishlist/", "Wunschliste", ""},
		{"https://www.heise.de/merkliste", "Merkliste", ""},
		{"https://www.youtube.com/redirect?event=video_description&q=https%3A%2F%2Fexample.org", "example.org", ""},
	}
	for _, l := range links {
		if f.CheckLink(l.href, l.text, l.rel) == nil {
			t.Errorf("Link nicht gesperrt: %s %q", l.href, l.text)
		}
	}
	pages := []Page{
		{URL: "https://evil.example/landing", Title: "Weiterleitung"},
		{URL: "chrome-error://chromewebdata/", Title: ""},
		{URL: "https://www.reddit.com/r/x", Title: "NSFW content"},
		{URL: "https://www.reddit.com/r/x", Title: "ok", Rating: "RTA-5042-1996-1400-1577-RTA"},
		{URL: "https://www.reddit.com/over18?dest=x", Title: "Are you over 18?"},
	}
	for _, p := range pages {
		if f.CheckPage(p) == nil {
			t.Errorf("Seite nicht gesperrt: %+v", p)
		}
	}
	if f.CheckPage(Page{URL: "https://www.reddit.com/r/WebGames/", Title: "Web Games"}) != nil {
		t.Error("normale Seite gesperrt")
	}
}

func TestSearchHosts(t *testing.T) {
	f, _ := New(jonas(t), "")
	if !f.IsSearchHost("search.brave.com") || !f.IsSearchHost("www.google.com") || f.IsSearchHost("www.reddit.com") || f.IsSearchHost("sites.google.com") {
		t.Fatal("Suchmaschinen falsch erkannt")
	}
	if f.CheckURL("https://search.brave.com/search?q=krunker+settings") != nil {
		t.Fatal("Suche gesperrt")
	}
}

func TestRateLimiter(t *testing.T) {
	r := NewRateLimiter(4*time.Second, 10*time.Minute, 3)
	t0 := time.Unix(1_800_000_000, 0)
	if !r.Take("a", t0) || r.Take("a", t0.Add(time.Second)) {
		t.Fatal("Mindestabstand nicht eingehalten")
	}
	if !r.Take("b", t0.Add(time.Second)) {
		t.Fatal("anderer Host blockiert")
	}
	if !r.Take("a", t0.Add(10*time.Second)) || !r.Take("a", t0.Add(20*time.Second)) || r.Take("a", t0.Add(30*time.Second)) {
		t.Fatal("Höchstzahl im Fenster nicht eingehalten")
	}
	if !r.Take("a", t0.Add(11*time.Minute)) {
		t.Fatal("Fenster läuft nicht ab")
	}
}

func TestLoginPage(t *testing.T) {
	for u, want := range map[string]bool{
		"https://login.pcgameshardware.de/login/":           true,
		"https://www.example.org/account/signin":            true,
		"https://blog.example.org/wp-login.php":             true,
		"https://accounts.google.com/v3/signin":             true,
		"https://www.pcgameshardware.de/Artikel-Archiv/":    false,
		"https://www.example.org/news/login-probleme-heute": false,
		"https://extreme.pcgameshardware.de/forums/x.12/":   false,
	} {
		p, _ := url.Parse(u)
		if got := loginPage(p); got != want {
			t.Errorf("%s: %v", u, got)
		}
	}
}

func TestPersonalPagesBlocked(t *testing.T) {
	p, err := persona.Load("../../testdata/personas/test.toml")
	if err != nil {
		t.Fatal(err)
	}
	f, _ := New(p, "")
	for _, h := range []string{"https://www.youtube.com/feed/history", "https://www.youtube.com/feed/subscriptions",
		"https://www.youtube.com/playlist?list=WL", "https://www.youtube.com/feed/you",
		"https://de.wikipedia.org/w/index.php?title=Spezial:Suche&search=x&mobileaction=toggle_view_mobile"} {
		if f.CheckLink(h, "", "") == nil {
			t.Errorf("%s nicht gesperrt", h)
		}
	}
	for _, h := range []string{"https://www.youtube.com/watch?v=abc", "https://www.youtube.com/feed/trending",
		"https://de.wikipedia.org/wiki/History"} {
		if err := f.CheckLink(h, "", ""); err != nil {
			t.Errorf("%s fälschlich gesperrt: %v", h, err)
		}
	}
}

func TestArabicPolicyAndAdvertisingBlocked(t *testing.T) {
	p, err := persona.Load("../../testdata/personas/arabisch.toml")
	if err != nil {
		t.Fatal(err)
	}
	f, _ := New(p, "")
	if f.CheckLink("https://www.independentarabia.com/x", "سياسات المستخدم", "") == nil {
		t.Error("Nutzungsrichtlinien nicht gesperrt")
	}
	if f.CheckLink("https://commercial.aljazeera.net/", "Advertising", "") == nil {
		t.Error("Werbekunden-Seite nicht gesperrt")
	}
	if err := f.CheckLink("https://www.aljazeera.net/news/x", "سياسات اقتصادية جديدة في مصر", ""); err != nil {
		t.Errorf("Nachricht über Politik fälschlich gesperrt: %v", err)
	}
}

func TestCheckLinkPaymentAndTerms(t *testing.T) {
	f, err := New(jonas(t), "")
	if err != nil {
		t.Fatal(err)
	}
	for _, u := range []string{
		"https://www.amazon.de/-/en/cpe/managepaymentmethods/ref=hp_ss",
		"https://themen.kleinanzeigen.de/nutzungsbedingungen/",
	} {
		if f.CheckURL(u) != nil {
			t.Fatalf("%s: schon als Adresse gesperrt, Test prüft nichts", u)
		}
		if f.CheckLink(u, "Weiter", "") == nil {
			t.Errorf("%s: Link erlaubt", u)
		}
	}
	if err := f.CheckLink("https://www.amazon.de/-/en/gp/bestsellers/", "Best Sellers", ""); err != nil {
		t.Errorf("gewöhnlicher Link gesperrt: %v", err)
	}
}

func TestRateLimiterWait(t *testing.T) {
	r := NewRateLimiter(4*time.Second, 10*time.Minute, 2)
	t0 := time.Now()
	if d, ok := r.Wait("a", t0); d != 0 || !ok {
		t.Fatalf("unbekannter Host: %v %v", d, ok)
	}
	r.Take("a", t0)
	d, ok := r.Wait("a", t0.Add(time.Second))
	if d != 3*time.Second || !ok {
		t.Fatalf("Restabstand: %v %v", d, ok)
	}
	if !r.Take("a", t0.Add(time.Second+d)) {
		t.Fatal("nach der Wartezeit nicht erlaubt")
	}
	if _, ok := r.Wait("a", t0.Add(time.Minute)); ok {
		t.Fatal("volles Fenster nicht erkannt")
	}
}

// Eine abgeschickte Suche zählt wie ein Aufruf: Der Mindestabstand läuft ab dem Abschicken.
func TestRateLimiterNote(t *testing.T) {
	r := NewRateLimiter(4*time.Second, 10*time.Minute, 3)
	t0 := time.Now()
	r.Take("a", t0)
	r.note("a", t0.Add(6*time.Second))
	if r.Take("a", t0.Add(8*time.Second)) {
		t.Fatal("2 s nach dem Abschicken erlaubt")
	}
	if d, ok := r.Wait("a", t0.Add(8*time.Second)); d != 2*time.Second || !ok {
		t.Fatalf("Restabstand: %v %v", d, ok)
	}
	if !r.Take("a", t0.Add(10*time.Second)) || r.Take("a", t0.Add(20*time.Second)) {
		t.Fatal("Zeitfenster zählt das Abschicken nicht mit")
	}
}
