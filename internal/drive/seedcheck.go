package drive

import (
	"context"
	"errors"
	"fmt"
	"net/url"
	"strings"
	"time"

	"sias/internal/bridge"
	"sias/internal/defaults"
)

// Start page check (test instance only): visits every start page of the persona once and
// reports what comes out – so that dead, blocked or HTTP-only pages stand out.
// No lingering, no links, no counting as captcha and no avoiding.

type seedResult struct {
	Seed, Status string
}

func (s *session) checkSeeds(ctx context.Context) []seedResult {
	var out []seedResult
	seen := map[string]bool{}
	for _, b := range s.p.Areas {
		for _, seed := range b.Pages {
			if seen[seed] {
				continue
			}
			seen[seed] = true
			if ctx.Err() != nil || s.checkStop(ctx) != nil {
				return out
			}
			st := s.checkSeed(ctx, seed)
			s.o.Log("  %-45s %s", seed, st)
			if s.o.OnSeed != nil && !strings.HasPrefix(st, "abgebrochen") {
				s.o.OnSeed(seed, st)
			}
			out = append(out, seedResult{seed, st})
			if strings.HasPrefix(st, "abgebrochen") {
				return out
			}
		}
	}
	return out
}

func (s *session) checkSeed(ctx context.Context, seed string) string {
	target := "https://" + seed
	if err := s.f.CheckURL(target); err != nil {
		return "vom Filter gesperrt: " + err.Error()
	}
	// Keep the rate limit per host (F-X4): wait instead of skipping.
	for i := 0; s.f.Take(target, time.Now()) != nil; i++ {
		if i >= 12 {
			return "Rate-Limit – übersprungen"
		}
		if err := sleep(ctx, 5*time.Second, s.checkStop); err != nil {
			return "abgebrochen"
		}
	}
	r, err := s.srv.Call("navigate", map[string]any{"tabId": s.tab, "url": target, "timeout": 30000}, 45*time.Second)
	if errors.Is(err, bridge.ErrLost) {
		return "abgebrochen: " + err.Error()
	}
	if err != nil {
		return "Fehler: " + err.Error()
	}
	if s.o.OnPage != nil {
		s.o.OnPage()
	}
	_ = sleep(ctx, time.Duration(defaults.CheckLoadMs+s.rng.IntN(defaults.CheckLoadSpanMs))*time.Millisecond, s.checkStop)
	pg, err := s.page()
	consented := ""
	// Answer the consent page as in operation (7.4), then read again.
	if err == nil && s.consent(pg.URL) {
		consented = ", nach Einwilligung"
		_ = sleep(ctx, 2*time.Second, s.checkStop)
		pg, err = s.page()
	}
	if s.wall {
		s.wall = false
		return "ZUSTIMMEN ODER ABO – die Persona lehnt Cookies ab und verlässt die Seite"
	}
	switch {
	case err != nil && strings.Contains(err.Error(), "error page"):
		return "FEHLERSEITE (nicht erreichbar, nur HTTP oder Weiterleitung außerhalb der Positivliste)"
	case err != nil:
		return "nicht lesbar: " + err.Error()
	case pg.BlockPage != "":
		return fmt.Sprintf("SPERRSEITE (%q)", pg.BlockPage)
	}
	note := consented
	if k := s.captchaOf(pg); k != "" {
		p2, ok := s.waitChallenge(ctx)
		if !ok {
			return "CAPTCHA (" + k + ", nach 12 s noch da)"
		}
		pg, note = p2, ", nach Prüfseite"
	}
	if r["loaded"] == false {
		note = ", lädt langsam"
	}
	if u, err := url.Parse(pg.URL); err == nil {
		want := strings.SplitN(seed, "/", 2)[0]
		if h := strings.ToLower(u.Hostname()); h != want {
			note += ", weitergeleitet auf " + h
		}
	}
	if len(pg.Links) == 0 && strings.TrimSpace(pg.Title) == "" {
		return "LEER (kein Titel, keine Links)" + note
	}
	if len(pg.Links) < 10 && !pg.Game {
		return fmt.Sprintf("KAUM LINKS (%d%s) – Einwilligungsseite oder Seite lädt per Skript nach?", len(pg.Links), note)
	}
	return fmt.Sprintf("ok (%d Links%s)", len(pg.Links), note)
}

// SeedVerdict sorts a start page result: "ok"; "hard" = the page is unusable for every profile
// (error page, block page, empty, filter, consent-or-subscribe wall); "soft" = possibly due to the
// fresh test profile or a slow page (captcha, few links, rate limit, read errors).
func SeedVerdict(status string) string {
	switch {
	case strings.HasPrefix(status, "ok"):
		return "ok"
	case strings.HasPrefix(status, "FEHLERSEITE"), strings.HasPrefix(status, "SPERRSEITE"),
		strings.HasPrefix(status, "LEER"), strings.HasPrefix(status, "vom Filter gesperrt"),
		strings.HasPrefix(status, "ZUSTIMMEN ODER ABO"):
		return "hard"
	}
	return "soft"
}
