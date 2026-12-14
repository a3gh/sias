package main

import (
	"bufio"
	"flag"
	"fmt"
	"os"
	"path/filepath"
	"sias/internal/compat"
	"sort"
	"strings"
	"time"

	"sias/internal/calibrate"
	"sias/internal/drive"
	"sias/internal/metrics"
	"sias/internal/state"
)

// pageTimeEntry: one line of seitenzeit/*.jsonl.
type pageTimeEntry struct {
	T      time.Time    `json:"t"`
	Timing drive.Timing `json:"timing" alias:"zeit"`
}

// cmdPageTime shows per real session where the time on the pages went: planned versus
// actual reading time, loading, reading in, banner, video. Numbers only.
func cmdPageTime(args []string) error {
	fs := flag.NewFlagSet("seitenzeit", flag.ExitOnError)
	days := fs.Int("days", 7, "Zeitraum in Tagen")
	alias(fs, "tage", "days")
	asJSON, args := jsonFlag(args)
	_ = fs.Parse(args)
	sd, err := state.Dir()
	if err != nil {
		return err
	}
	es, err := readPageTimes(metrics.PageTimeDir(sd), time.Now().AddDate(0, 0, -*days))
	if err != nil {
		return err
	}
	if len(es) == 0 && !asJSON {
		fmt.Println("Noch keine Zeiten – sie entstehen in echten Sitzungen ab Build 38.")
		return nil
	}
	var ss [][]pageTimeEntry
	a := 0
	for i := 1; i <= len(es); i++ {
		if i == len(es) || es[i].T.Sub(es[i-1].T) > calibrate.SessionGap {
			ss = append(ss, es[a:i])
			a = i
		}
	}
	if asJSON {
		out := struct {
			Sessions []pageTimeStats `json:"sessions"`
			Together *pageTimeStats  `json:"together,omitempty"`
			Aborts   []pageAbort     `json:"aborts"`
		}{Sessions: []pageTimeStats{}, Aborts: []pageAbort{}}
		for _, s := range ss {
			st := computePageTime(s)
			t := s[0].T
			st.Start = &t
			out.Sessions = append(out.Sessions, st)
		}
		if len(ss) > 0 {
			st := computePageTime(es)
			out.Together = &st
		}
		for _, e := range es {
			if e.Timing.Abort != "" {
				out.Aborts = append(out.Aborts, pageAbort{e.T, e.Timing.Kind, e.Timing.Total.Seconds(), e.Timing.Abort})
			}
		}
		return printJSON(out)
	}
	fmt.Printf("%-13s%7s%7s%8s%8s%9s%7s%9s%8s%7s%6s%8s%8s%10s\n", "Beginn", "Seiten", "Plan", "gelesen", "Über", "Über>5s", "Laden", "Einlesen", "Banner", "Video", "Weg", "Spiele", "Pausen", "Ansichten")
	for _, s := range ss {
		pageTimeLine(s[0].T.Format("02.01. 15:04"), s)
	}
	if len(ss) > 1 {
		pageTimeLine("zusammen", es)
	}
	fmt.Println(`
Plan, gelesen  Median der geplanten und der tatsächlichen Lesezeit (nur gelesene Seiten, in s)
Über           Median der Zeit über dem Plan (bzw. über der Pause); im Plan liegt sie bei etwa -1 s,
               die letzte Sekunde gehört dem Klick auf die nächste Seite. Über>5s: Anteil der Seiten
Laden ...      Median in s; Laden: vom Aufruf bis „fertig“ (oder Ladegrenze); Weg: vom Ende des
               Lesens bis zum Aufruf der nächsten Seite (Klick, neuer Tab, Rate-Limit)
Ansichten      Seiten, die nur eine neue Ansicht derselben Seite waren (Web-App, ohne neues Laden):
               kurze eigene Zeit statt voller Lesezeit; sie zählen bei Plan und gelesen mit`)
	for _, e := range es {
		if e.Timing.Abort != "" {
			fmt.Printf("Abgebrochen %s auf einer Seite (%s, nach %.0f s): %s\n", e.T.Format("02.01. 15:04"), e.Timing.Kind, e.Timing.Total.Seconds(), e.Timing.Abort)
		}
	}
	return nil
}

func readPageTimes(dir string, since time.Time) ([]pageTimeEntry, error) {
	files, _ := filepath.Glob(filepath.Join(dir, "*.jsonl"))
	var out []pageTimeEntry
	for _, f := range files {
		fh, err := os.Open(f)
		if err != nil {
			return nil, err
		}
		sc := bufio.NewScanner(fh)
		for sc.Scan() {
			var e pageTimeEntry
			if compat.UnmarshalJSON(sc.Bytes(), &e) == nil && !e.T.Before(since) {
				out = append(out, e)
			}
		}
		fh.Close()
	}
	sort.Slice(out, func(i, j int) bool { return out[i].T.Before(out[j].T) })
	return out, nil
}

// pageTimeStats: one line of sias pagetime as numbers (medians in s, null without values).
type pageTimeStats struct {
	Start     *time.Time `json:"start,omitempty"`
	Pages     int        `json:"pages"`
	PlanSec   *float64   `json:"plan_sec"`
	ReadSec   *float64   `json:"read_sec"`
	OverSec   *float64   `json:"over_sec"`
	OverLong  *float64   `json:"over_5s_share"`
	LoadSec   *float64   `json:"load_sec"`
	ReadInSec *float64   `json:"read_in_sec"`
	BannerSec *float64   `json:"banner_sec"`
	VideoSec  *float64   `json:"video_sec"`
	GapSec    *float64   `json:"gap_sec"`
	Games     int        `json:"games"`
	Pauses    int        `json:"pauses"`
	Views     int        `json:"views"`
}

// pageAbort: a page on which a session broke off.
type pageAbort struct {
	T        time.Time `json:"t"`
	Kind     string    `json:"kind"`
	AfterSec float64   `json:"after_sec"`
	Reason   string    `json:"reason"`
}

func computePageTime(es []pageTimeEntry) pageTimeStats {
	var plan, total, over, loading, readIn, ban, vid, weg []float64
	r := pageTimeStats{Pages: len(es)}
	lang := 0
	for _, e := range es {
		z := e.Timing
		if z.Loading >= 0 {
			loading = append(loading, z.Loading.Seconds())
		}
		readIn, ban, vid = append(readIn, z.ReadIn.Seconds()), append(ban, z.Banner.Seconds()), append(vid, z.Video.Seconds())
		if z.Gap > 0 {
			weg = append(weg, z.Gap.Seconds())
		}
		switch z.Kind {
		case "spiel":
			r.Games++
		case "lesen", "ansicht":
			if z.Kind == "ansicht" {
				r.Views++
			}
			if z.Pause > 0 {
				r.Pauses++
			}
			if z.Abort != "" {
				continue
			}
			plan, total = append(plan, z.Plan.Seconds()), append(total, z.Total.Seconds())
			u := (z.Total - max(z.Plan, z.Pause)).Seconds()
			over = append(over, u)
			if u > 5 {
				lang++
			}
		}
	}
	if len(over) > 0 {
		x := float64(lang) / float64(len(over))
		r.OverLong = &x
	}
	r.PlanSec, r.ReadSec, r.OverSec, r.LoadSec = median(plan), median(total), median(over), median(loading)
	r.ReadInSec, r.BannerSec, r.VideoSec, r.GapSec = median(readIn), median(ban), median(vid), median(weg)
	return r
}

func pageTimeLine(name string, es []pageTimeEntry) {
	r := computePageTime(es)
	share := "–"
	if r.OverLong != nil {
		share = fmt.Sprintf("%.0f %%", 100**r.OverLong)
	}
	fmt.Printf("%-13s%7d%7s%8s%8s%9s%7s%9s%8s%7s%6s%8d%8d%10d\n", name, r.Pages, medText(r.PlanSec), medText(r.ReadSec),
		medText(r.OverSec), share, medText(r.LoadSec), medText(r.ReadInSec), medText(r.BannerSec), medText(r.VideoSec),
		medText(r.GapSec), r.Games, r.Pauses, r.Views)
}

// median of xs, nil without values.
func median(xs []float64) *float64 {
	if len(xs) == 0 {
		return nil
	}
	s := append([]float64(nil), xs...)
	sort.Float64s(s)
	m := s[len(s)/2]
	if len(s)%2 == 0 {
		m = (s[len(s)/2-1] + s[len(s)/2]) / 2
	}
	return &m
}

// medText: median with one decimal, "–" without values.
func medText(m *float64) string {
	if m == nil {
		return "–"
	}
	return strings.TrimSuffix(fmt.Sprintf("%.1f", *m), ".0")
}
