package main

import (
	"bufio"
	"encoding/json"
	"flag"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"sias/internal/calibrate"
	"sias/internal/drive"
	"sias/internal/messung"
	"sias/internal/state"
)

// seitenzeitEintrag: eine Zeile aus seitenzeit/*.jsonl.
type seitenzeitEintrag struct {
	T    time.Time  `json:"t"`
	Zeit drive.Zeit `json:"zeit"`
}

// cmdSeitenzeit zeigt je echter Sitzung, wofür die Zeit auf den Seiten draufging: geplante gegen
// tatsächliche Lesezeit, Laden, Einlesen, Banner, Video. Nur Zahlen.
func cmdSeitenzeit(args []string) error {
	fs := flag.NewFlagSet("seitenzeit", flag.ExitOnError)
	tage := fs.Int("tage", 7, "Zeitraum in Tagen")
	_ = fs.Parse(args)
	sd, err := state.Dir()
	if err != nil {
		return err
	}
	es, err := leseSeitenzeit(messung.SeitenzeitDir(sd), time.Now().AddDate(0, 0, -*tage))
	if err != nil {
		return err
	}
	if len(es) == 0 {
		fmt.Println("Noch keine Zeiten – sie entstehen in echten Sitzungen ab Build 38.")
		return nil
	}
	var ss [][]seitenzeitEintrag
	a := 0
	for i := 1; i <= len(es); i++ {
		if i == len(es) || es[i].T.Sub(es[i-1].T) > calibrate.SessionGap {
			ss = append(ss, es[a:i])
			a = i
		}
	}
	fmt.Printf("%-13s%7s%7s%8s%8s%9s%7s%9s%8s%7s%6s%8s%8s%10s\n", "Beginn", "Seiten", "Plan", "gelesen", "Über", "Über>5s", "Laden", "Einlesen", "Banner", "Video", "Weg", "Spiele", "Pausen", "Ansichten")
	for _, s := range ss {
		seitenzeitZeile(s[0].T.Format("02.01. 15:04"), s)
	}
	if len(ss) > 1 {
		seitenzeitZeile("zusammen", es)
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
		if e.Zeit.Abbruch != "" {
			fmt.Printf("Abgebrochen %s auf einer Seite (%s, nach %.0f s): %s\n", e.T.Format("02.01. 15:04"), e.Zeit.Art, e.Zeit.Gesamt.Seconds(), e.Zeit.Abbruch)
		}
	}
	return nil
}

func leseSeitenzeit(dir string, seit time.Time) ([]seitenzeitEintrag, error) {
	files, _ := filepath.Glob(filepath.Join(dir, "*.jsonl"))
	var out []seitenzeitEintrag
	for _, f := range files {
		fh, err := os.Open(f)
		if err != nil {
			return nil, err
		}
		sc := bufio.NewScanner(fh)
		for sc.Scan() {
			var e seitenzeitEintrag
			if json.Unmarshal(sc.Bytes(), &e) == nil && !e.T.Before(seit) {
				out = append(out, e)
			}
		}
		fh.Close()
	}
	sort.Slice(out, func(i, j int) bool { return out[i].T.Before(out[j].T) })
	return out, nil
}

func seitenzeitZeile(name string, es []seitenzeitEintrag) {
	var plan, gel, ueber, laden, ein, ban, vid, weg []float64
	spiele, pausen, lang, ansichten := 0, 0, 0, 0
	for _, e := range es {
		z := e.Zeit
		if z.Laden >= 0 {
			laden = append(laden, z.Laden.Seconds())
		}
		ein, ban, vid = append(ein, z.Einlesen.Seconds()), append(ban, z.Banner.Seconds()), append(vid, z.Video.Seconds())
		if z.Weg > 0 {
			weg = append(weg, z.Weg.Seconds())
		}
		switch z.Art {
		case "spiel":
			spiele++
		case "lesen", "ansicht":
			if z.Art == "ansicht" {
				ansichten++
			}
			if z.Pause > 0 {
				pausen++
			}
			if z.Abbruch != "" {
				continue
			}
			plan, gel = append(plan, z.Plan.Seconds()), append(gel, z.Gesamt.Seconds())
			u := (z.Gesamt - max(z.Plan, z.Pause)).Seconds()
			ueber = append(ueber, u)
			if u > 5 {
				lang++
			}
		}
	}
	anteil := "–"
	if len(ueber) > 0 {
		anteil = fmt.Sprintf("%.0f %%", 100*float64(lang)/float64(len(ueber)))
	}
	fmt.Printf("%-13s%7d%7s%8s%8s%9s%7s%9s%8s%7s%6s%8d%8d%10d\n", name, len(es), med(plan), med(gel), med(ueber), anteil, med(laden), med(ein), med(ban), med(vid), med(weg), spiele, pausen, ansichten)
}

// med: Median mit einer Nachkommastelle, „–“ ohne Werte.
func med(xs []float64) string {
	if len(xs) == 0 {
		return "–"
	}
	s := append([]float64(nil), xs...)
	sort.Float64s(s)
	m := s[len(s)/2]
	if len(s)%2 == 0 {
		m = (s[len(s)/2-1] + s[len(s)/2]) / 2
	}
	return strings.TrimSuffix(fmt.Sprintf("%.1f", m), ".0")
}
