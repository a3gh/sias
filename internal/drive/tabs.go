package drive

import (
	"strings"
	"time"

	"sias/internal/calibrate"
)

// Tabs (Pflichtenheft F-N4): Menschen öffnen Links im Hintergrund (Strg+Klick), lesen weiter
// und wechseln später dorthin; sie laden manchmal neu und brechen ab, wenn eine Seite zu lange
// lädt. Höchstens maxBgTabs zusätzliche Tabs (7.2: RAM). Jeder Tab bekommt in der Erweiterung
// vor dem ersten Laden seine eigene Positivlisten-Regel.
const (
	maxBgTabs  = 2
	bgOpenRate = 0.12 // beim Link-Folgen zusätzlich einen Link im Hintergrund öffnen
	bgSwitch   = 0.35 // nach dem Lesen zu einem offenen Hintergrund-Tab wechseln
	bgKeepOld  = 0.3  // den bisherigen Tab dabei offen lassen statt schließen
	reloadRate = 0.015
	patienceLo = 15 * time.Second // so lange wartet die Persona höchstens auf eine Seite …
	patienceHi = 35 * time.Second // … dann geht sie zurück (Abbruch während des Ladens)
)

// tabRates: Wahrscheinlichkeiten für Hintergrund-Tab, Wechsel und Neuladen; Options.TabTest
// erhöht sie für Testsitzungen.
func (s *session) tabRates() (open, sw, reload float64) {
	if s.o.TabTest {
		return 0.6, 0.6, 0.15
	}
	return bgOpenRate, bgSwitch, reloadRate
}

type bgTab struct {
	id  any
	url string
}

// openBackground öffnet einen weiteren passenden Link der Seite im Hintergrund. Ruft nichts auf,
// was der Filter nicht erlaubt; true bei Erfolg.
func (s *session) openBackground(pg pageInfo, onSearch bool) bool {
	if len(s.bg) >= maxBgTabs || s.srv == nil {
		return false
	}
	next := chooseLink(s.rng, s.p, s.topic, s.f, pg, onSearch)
	if next == "" || s.avoided(next) || s.f.CheckURL(next) != nil {
		return false
	}
	if err := s.f.Take(next, time.Now()); err != nil {
		return false
	}
	// Strg+Klick auf den Link (wie openNewTab, aber ohne Wechsel): Der alte Weg (leerer Tab, dann
	// tabs.update) trug in der History die Kennung „von einer Erweiterung“ und keinen Opener.
	r, err := s.srv.Call("clickNew", map[string]any{"tabId": s.tab, "href": next, "create": s.swallows(pg.URL)}, 20*time.Second)
	if err == nil && r["tabId"] == nil {
		s.swallowed(pg.URL)
	}
	if err != nil || r["tabId"] == nil {
		s.trace("    Hintergrund-Tab nicht geöffnet: %v", err)
		return false
	}
	s.bg = append(s.bg, bgTab{id: r["tabId"], url: next})
	s.bgOpened++
	if s.o.OnPage != nil {
		s.o.OnPage() // die Seite lädt jetzt, gezählt wird beim Öffnen
	}
	s.trace("    im Hintergrund geöffnet: %s", shortURL(next))
	return true
}

// switchBackground wechselt zum ältesten Hintergrund-Tab; der bisherige wird meist geschlossen.
func (s *session) switchBackground() bool {
	if len(s.bg) == 0 || s.srv == nil {
		return false
	}
	next := s.bg[0]
	s.bg = s.bg[1:]
	if _, err := s.srv.Call("switchTab", map[string]any{"tabId": next.id}, 25*time.Second); err != nil {
		s.trace("    Wechsel zum Hintergrund-Tab fehlgeschlagen: %v", err)
		return false
	}
	s.arrived = time.Now()
	old := s.tab
	s.tab = next.id
	s.depth, s.tabRoot, s.paging, s.pageRun = 0, 0, 0, false
	s.skipCount = true
	if len(s.bg) < maxBgTabs && s.rng.Float64() < bgKeepOld {
		s.bg = append(s.bg, bgTab{id: old})
		s.trace("    zum Hintergrund-Tab gewechselt (alter Tab bleibt offen)")
	} else {
		_, _ = s.srv.Call("closeTab", map[string]any{"tabId": old}, 10*time.Second)
		s.trace("    zum Hintergrund-Tab gewechselt, alter Tab geschlossen")
	}
	s.bgSwitched++
	return true
}

// reloadPage lädt die aktuelle Seite neu.
func (s *session) reloadPage() {
	if s.srv == nil {
		return
	}
	s.arrived = time.Now()
	_, _ = s.srv.Call("reloadTab", map[string]any{"tabId": s.tab}, 45*time.Second)
	s.reloads++
	s.trace("    neu geladen")
}

// patience: wie lange die Persona auf das Laden einer angeklickten Seite wartet (ms).
func (s *session) patience() int {
	return int((patienceLo + time.Duration(s.rng.Int64N(int64(patienceHi-patienceLo)))).Milliseconds())
}

// inBackground: next ist schon in einem Hintergrund-Tab offen – nicht noch einmal anklicken.
func (s *session) inBackground(next string) bool {
	n := strings.SplitN(next, "#", 2)[0]
	for _, b := range s.bg {
		if b.url != "" && strings.SplitN(b.url, "#", 2)[0] == n {
			return true
		}
	}
	return false
}

// newTabRate: Wahrscheinlichkeit, den Link next von der Seite cur in einem neuen Tab zu öffnen.
func (s *session) newTabRate(cur, next string) float64 {
	if calibrate.Site(cur) != calibrate.Site(next) {
		return s.o.Mix.NeuerTabFremd
	}
	return s.o.Mix.NeuerTabGleich
}

// openNewTab öffnet target in einem neuen Tab und wechselt sofort dorthin, wie ein Klick auf
// einen Link, der sich in einem neuen Tab öffnet. link=true: der Link steht auf der Seite und
// wird angeklickt; sonst (Einstieg, Suche) legt die Erweiterung einen unsichtbaren Link an. Der
// alte Tab bleibt manchmal offen (als Hintergrund-Tab), sonst wird er geschlossen. Filter und
// Rate-Limit hat der Aufrufer geprüft. loaded: Das Ziel wurde aufgerufen, auch wenn der Wechsel
// scheiterte (ok = false) – dann nicht gleich noch einmal aufrufen (F-X4).
func (s *session) openNewTab(target string, link bool) (ok, loaded bool) {
	if s.srv == nil || !s.started {
		return false, false
	}
	r, err := s.srv.Call("clickNew", map[string]any{"tabId": s.tab, "href": target, "create": !link || s.swallows(s.cur)}, 20*time.Second)
	if err == nil && r["tabId"] == nil && link && !s.swallows(s.cur) {
		// Die Seite hat den Klick verschluckt (Spiele, Web-Apps): mit einem unsichtbaren Link, den
		// sie nicht sieht, noch einmal – der Opener bleibt.
		s.swallowed(s.cur)
		r, err = s.srv.Call("clickNew", map[string]any{"tabId": s.tab, "href": target, "create": true}, 20*time.Second)
	}
	if err != nil || r["tabId"] == nil {
		s.trace("    neuer Tab nicht geöffnet: %v", err)
		return false, false
	}
	id := r["tabId"]
	s.arrived = time.Now()
	if _, err := s.srv.Call("switchTab", map[string]any{"tabId": id, "timeout": s.patience()}, 45*time.Second); err != nil {
		s.trace("    Wechsel zum neuen Tab fehlgeschlagen: %v", err)
		_, _ = s.srv.Call("closeTab", map[string]any{"tabId": id}, 10*time.Second)
		return false, true
	}
	old := s.tab
	s.tab = id
	// follow erhöht die Tiefe erst danach; Einstieg und Suche setzen beide Werte auf 0.
	s.tabRoot = s.depth + 1
	if len(s.bg) < maxBgTabs && s.rng.Float64() < bgKeepOld {
		s.bg = append(s.bg, bgTab{id: old})
	} else {
		_, _ = s.srv.Call("closeTab", map[string]any{"tabId": old}, 10*time.Second)
	}
	s.newTabs++
	return true, true
}

// swallows: Auf dieser Website gingen in der Sitzung schon Klicks ins Leere.
func (s *session) swallows(page string) bool { return s.swallow[calibrate.Site(page)] }

// swallowed merkt sich, dass die Website von page Klicks auf Links verschluckt. Jeder weitere Klick
// kostete dort bis zu 10 s (Test 12.12.2026: drei Klicks auf einer Spielewebsite).
func (s *session) swallowed(page string) {
	if s.swallow == nil {
		s.swallow = map[string]bool{}
	}
	if h := calibrate.Site(page); h != "" && !s.swallow[h] {
		s.swallow[h] = true
		s.trace("    Website verschluckt Klicks – ab jetzt direkt")
	}
}

// canBack: Im aktuellen Tab gibt es eine Seite, zu der „zurück“ führt. Ein frischer Tab hat keine –
// dort blieb die Persona auf derselben Seite, die dann doppelt zählte (12.12.2026).
func (s *session) canBack() bool { return s.depth > s.tabRoot }
