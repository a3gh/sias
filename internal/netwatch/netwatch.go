// Package netwatch misst Netzauslastung und Latenz zum Router (Pflichtenheft 7.1). sias fährt
// darauf nur auf Verhaltensebene zurück (keine Sitzung, Sitzung beenden) – nie per
// Paketdrosselung, die selbst ein erkennbares Muster wäre.
package netwatch

import (
	"context"
	"errors"
	"fmt"
	"math/rand/v2"
	"os"
	"os/exec"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"sias/internal/vorgaben"
)

// DefaultRoute liefert Schnittstelle und Gateway der Standardroute aus /proc/net/route.
func DefaultRoute() (iface, gw string, err error) {
	b, err := os.ReadFile("/proc/net/route")
	if err != nil {
		return "", "", err
	}
	return parseRoute(string(b))
}

func parseRoute(s string) (string, string, error) {
	best, bestMetric := -1, 0
	lines := strings.Split(s, "\n")
	var fields [][]string
	for _, l := range lines[1:] {
		f := strings.Fields(l)
		if len(f) < 8 || f[1] != "00000000" || f[7] != "00000000" {
			continue
		}
		m, _ := strconv.Atoi(f[6])
		if best < 0 || m < bestMetric {
			best, bestMetric = len(fields), m
		}
		fields = append(fields, f)
	}
	if best < 0 {
		return "", "", errors.New("keine Standardroute")
	}
	f := fields[best]
	v, err := strconv.ParseUint(f[2], 16, 32)
	if err != nil {
		return "", "", err
	}
	// Little-Endian: 01B2A8C0 → 192.168.178.1
	gw := fmt.Sprintf("%d.%d.%d.%d", v&0xff, v>>8&0xff, v>>16&0xff, v>>24&0xff)
	return f[0], gw, nil
}

// RxBytes liefert die empfangenen Bytes einer Schnittstelle aus /proc/net/dev.
func RxBytes(iface string) (uint64, error) {
	b, err := os.ReadFile("/proc/net/dev")
	if err != nil {
		return 0, err
	}
	return parseRx(string(b), iface)
}

func parseRx(s, iface string) (uint64, error) {
	for _, l := range strings.Split(s, "\n") {
		name, rest, ok := strings.Cut(l, ":")
		if !ok || strings.TrimSpace(name) != iface {
			continue
		}
		f := strings.Fields(rest)
		if len(f) == 0 {
			break
		}
		return strconv.ParseUint(f[0], 10, 64)
	}
	return 0, fmt.Errorf("Schnittstelle %s nicht gefunden", iface)
}

// RxRate misst die Empfangsrate (Bytes/s) über d.
func RxRate(ctx context.Context, iface string, d time.Duration) (float64, error) {
	a, err := RxBytes(iface)
	if err != nil {
		return 0, err
	}
	t0 := time.Now()
	select {
	case <-ctx.Done():
		return 0, ctx.Err()
	case <-time.After(d):
	}
	b, err := RxBytes(iface)
	if err != nil {
		return 0, err
	}
	return float64(b-a) / time.Since(t0).Seconds(), nil
}

var rttRe = regexp.MustCompile(`time[=<]([0-9.]+) ?ms`)

// RTT: Median aus drei Pings zum Gateway (WLAN-Latenz schwankt stark).
func RTT(ctx context.Context, gw string) (time.Duration, error) {
	out, err := exec.CommandContext(ctx, "ping", "-n", "-c", "3", "-i", "0.3", "-W", "1", gw).Output()
	ms := parsePing(string(out))
	if len(ms) == 0 {
		if err == nil {
			err = errors.New("keine Antwort")
		}
		return 0, fmt.Errorf("ping %s: %w", gw, err)
	}
	return median(ms), nil
}

func parsePing(s string) []float64 {
	var ms []float64
	for _, m := range rttRe.FindAllStringSubmatch(s, -1) {
		if v, err := strconv.ParseFloat(m[1], 64); err == nil {
			ms = append(ms, v)
		}
	}
	return ms
}

func median(ms []float64) time.Duration {
	sort.Float64s(ms)
	return time.Duration(ms[len(ms)/2] * float64(time.Millisecond))
}

// BusyRate: Empfangsrate vor einer Sitzung, ab der du offenbar einen großen Download laufen
// hast (4 MB/s). Ein Video-Stream (0,5–1,5 MB/s) soll Sitzungen nicht verhindern; Text-Rauschen
// liegt im Mittel bei wenigen 10 kB/s und fällt daneben nicht ins Gewicht.
const BusyRate = 4 << 20

// Slow meldet, ob die Latenz gegenüber der Basis deutlich gestiegen ist.
func Slow(base, now time.Duration) bool {
	return now > 3*base && now > base+40*time.Millisecond
}

// Watch beobachtet während einer Sitzung die Latenz zum Router in unregelmäßigen Abständen
// (20–40 s). Ist sie zweimal hintereinander deutlich höher als die Basis von vor der Sitzung,
// meldet Err einen Grund – die Sitzung endet dann.
type Watch struct {
	mu     sync.Mutex
	reason string
}

// StartWatch misst die Basis und beobachtet bis ctx endet. Ohne Gateway/Ping: nil (keine
// Beobachtung, kein Abbruch).
func StartWatch(ctx context.Context, gw string, rng *rand.Rand) *Watch {
	base, err := RTT(ctx, gw)
	if err != nil {
		return nil
	}
	base = max(base, time.Millisecond)
	w := &Watch{}
	go func() {
		high := 0
		for {
			d := time.Duration(vorgaben.NetzPruefMs+rng.IntN(vorgaben.NetzPruefSpanneMs)) * time.Millisecond
			select {
			case <-ctx.Done():
				return
			case <-time.After(d):
			}
			rtt, err := RTT(ctx, gw)
			if err != nil {
				continue
			}
			if Slow(base, rtt) {
				high++
			} else {
				high = 0
			}
			if high >= 2 {
				w.mu.Lock()
				w.reason = fmt.Sprintf("Latenz zum Router %v statt %v", rtt.Round(time.Millisecond), base.Round(time.Millisecond))
				w.mu.Unlock()
				return
			}
		}
	}()
	return w
}

// Err: nil, solange das Netz unauffällig ist. Nil-sicher.
func (w *Watch) Err() error {
	if w == nil {
		return nil
	}
	w.mu.Lock()
	defer w.mu.Unlock()
	if w.reason == "" {
		return nil
	}
	return errors.New(w.reason)
}
