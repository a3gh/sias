package drive

import (
	"context"
	"errors"
	"fmt"
	"net/url"
	"strings"
	"time"

	"sias/internal/bridge"
	"sias/internal/vorgaben"
)

// Startseiten-Prüfung (nur Test-Instanz): ruft jede Startseite der Persona einmal auf und meldet,
// was dabei herauskommt – damit tote, gesperrte oder nur per HTTP erreichbare Seiten auffallen.
// Kein Verweilen, keine Links, keine Zählung als Captcha und kein Meiden.

type seedResult struct {
	Seed, Status string
}

func (s *session) checkSeeds(ctx context.Context) []seedResult {
	var out []seedResult
	seen := map[string]bool{}
	for _, b := range s.p.Bereiche {
		for _, seed := range b.Seiten {
			if seen[seed] {
				continue
			}
			seen[seed] = true
			if ctx.Err() != nil || s.checkStop(ctx) != nil {
				return out
			}
			st := s.checkSeed(ctx, seed)
			s.o.Log("  %-45s %s", seed, st)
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
	// Rate-Limit je Host einhalten (F-X4): warten statt überspringen.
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
	_ = sleep(ctx, time.Duration(vorgaben.PruefLadenMs+s.rng.IntN(vorgaben.PruefLadenSpanneMs))*time.Millisecond, s.checkStop)
	pg, err := s.page()
	consented := ""
	// Einwilligungsseite wie im Betrieb beantworten (7.4), dann neu lesen.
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
