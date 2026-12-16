package drive

import (
	"strings"
	"time"

	"sias/internal/behavior"
	"sias/internal/calibrate"
	"sias/internal/defaults"
)

// Tabs (spec F-N4): people open links in the background (Ctrl+click), read on and switch there
// later; they sometimes reload and abort when a page takes too long to load. At most
// defaults.MaxBgTabs extra tabs (7.2: RAM). Every tab gets its own allow list rule in the
// extension before the first load.
// Shares and limits: defaults.MaxBgTabs, BgOpenRate, BgSwitch, BgKeepOld, ReloadRate, Patience*.

// tabRates: probabilities for background tab, switch and reload; Options.TabTest raises them
// for test sessions.
func (s *session) tabRates() (open, sw, reload float64) {
	if s.o.TabTest {
		return 0.6, 0.6, 0.15
	}
	return behavior.Get().BgOpenRate, behavior.Get().BgSwitch, behavior.Get().ReloadRate
}

type bgTab struct {
	id  any
	url string
}

// openBackground opens another suitable link of the page in the background. Visits nothing the
// filter does not allow; true on success.
func (s *session) openBackground(pg pageInfo, onSearch bool) bool {
	if len(s.bg) >= defaults.MaxBgTabs || s.srv == nil {
		return false
	}
	next := chooseLink(s.rng, s.p, s.topic, s.f, pg, onSearch)
	if next == "" || s.avoided(next) || s.f.CheckURL(next) != nil {
		return false
	}
	if err := s.f.Take(next, time.Now()); err != nil {
		return false
	}
	// Ctrl+click on the link (like openNewTab, but without switching): the old way (empty tab, then
	// tabs.update) carried the mark "from an extension" in the history and no opener.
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
		s.o.OnPage() // the page loads now, it is counted when opened
	}
	s.trace("    im Hintergrund geöffnet: %s", shortURL(next))
	return true
}

// switchBackground switches to the oldest background tab; the previous one is mostly closed.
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
	if len(s.bg) < defaults.MaxBgTabs && s.rng.Float64() < behavior.Get().BgKeepOld {
		s.bg = append(s.bg, bgTab{id: old})
		s.trace("    zum Hintergrund-Tab gewechselt (alter Tab bleibt offen)")
	} else {
		_, _ = s.srv.Call("closeTab", map[string]any{"tabId": old}, 10*time.Second)
		s.trace("    zum Hintergrund-Tab gewechselt, alter Tab geschlossen")
	}
	s.bgSwitched++
	return true
}

// reloadPage reloads the current page.
func (s *session) reloadPage() {
	if s.srv == nil {
		return
	}
	s.arrived = time.Now()
	_, _ = s.srv.Call("reloadTab", map[string]any{"tabId": s.tab}, 45*time.Second)
	s.reloads++
	s.trace("    neu geladen")
}

// patience: how long the persona waits for a clicked page to load (ms).
func (s *session) patience() int {
	return int((defaults.PatienceLo + time.Duration(s.rng.Int64N(int64(defaults.PatienceHi-defaults.PatienceLo)))).Milliseconds())
}

// inBackground: next is already open in a background tab – do not click it again.
func (s *session) inBackground(next string) bool {
	n := strings.SplitN(next, "#", 2)[0]
	for _, b := range s.bg {
		if b.url != "" && strings.SplitN(b.url, "#", 2)[0] == n {
			return true
		}
	}
	return false
}

// newTabRate: probability of opening link next from page cur in a new tab.
func (s *session) newTabRate(cur, next string) float64 {
	if calibrate.Site(cur) != calibrate.Site(next) {
		return s.o.Mix.NewTabOther
	}
	return s.o.Mix.NewTabSame
}

// openNewTab opens target in a new tab and switches there at once, like a click on a link that
// opens in a new tab. link=true: the link is on the page and gets clicked; otherwise (entry,
// search) the extension creates an invisible link. The old tab sometimes stays open (as
// background tab), otherwise it is closed. The caller has checked filter and rate limit.
// loaded: the target was visited even if the switch failed (ok = false) – then do not visit it
// again right away (F-X4).
func (s *session) openNewTab(target string, link bool) (ok, loaded bool) {
	if s.srv == nil || !s.started {
		return false, false
	}
	r, err := s.srv.Call("clickNew", map[string]any{"tabId": s.tab, "href": target, "create": !link || s.swallows(s.cur)}, 20*time.Second)
	if err == nil && r["tabId"] == nil && link && !s.swallows(s.cur) {
		// The page swallowed the click (games, web apps): once more with an invisible link it does not
		// see – the opener stays.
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
	// follow only increases the depth afterwards; entry and search set both values to 0.
	s.tabRoot = s.depth + 1
	if len(s.bg) < defaults.MaxBgTabs && s.rng.Float64() < behavior.Get().BgKeepOld {
		s.bg = append(s.bg, bgTab{id: old})
	} else {
		_, _ = s.srv.Call("closeTab", map[string]any{"tabId": old}, 10*time.Second)
	}
	s.newTabs++
	return true, true
}

// swallows: on this site clicks already went nowhere in this session.
func (s *session) swallows(page string) bool { return s.swallow[calibrate.Site(page)] }

// swallowed remembers that page's site swallows clicks on links. Every further click cost up
// to 10 s there (test 12.12.2026: three clicks on a game site).
func (s *session) swallowed(page string) {
	if s.swallow == nil {
		s.swallow = map[string]bool{}
	}
	if h := calibrate.Site(page); h != "" && !s.swallow[h] {
		s.swallow[h] = true
		s.trace("    Website verschluckt Klicks – ab jetzt direkt")
	}
}

// canBack: in the current tab there is a page "back" leads to. A fresh tab has none – there the
// persona stayed on the same page, which then counted twice (12.12.2026).
func (s *session) canBack() bool { return s.depth > s.tabRoot }
