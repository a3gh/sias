package main

import (
	"testing"
	"time"
)

func TestPruefseiten(t *testing.T) {
	t0 := time.Date(2026, 12, 13, 20, 0, 0, 0, time.Local)
	at := func(s int) time.Time { return t0.Add(time.Duration(s) * time.Second) }
	vs := []besuch{
		{at(0), "https://news.example/a", "Nachrichten"},
		// Cloudflare-Wartesperre, drei Einträge, dann die Seite selbst: ein Ereignis, durchgelassen
		{at(10), "https://cf.example/x?__cf_chl_tk=1", "Just a moment..."},
		{at(11), "https://cf.example/x", "Just a moment..."},
		{at(12), "https://cf.example/x?__cf_chl_rt_tk=2", "Nur einen Moment…"},
		{at(18), "https://cf.example/x", "Artikel"},
		// Prüfseite, die stehen bleibt (danach anderer Host)
		{at(100), "https://brill.example/b", "Let's confirm you are human"},
		{at(110), "https://news.example/c", "Nachrichten"},
		// Googles Prüfseite vor YouTube, danach erst nach 40 s wieder YouTube: geblieben
		{at(200), "https://www.google.com/sorry/index?continue=https://www.youtube.com/watch", "https://www.youtube.com/watch"},
		{at(240), "https://www.youtube.com/watch?v=1", "Video"},
		// derselbe Host nach mehr als einer Minute: neues Ereignis, durchgelassen
		{at(300), "https://cf.example/y?__cf_chl_tk=3", "Just a moment..."},
		{at(305), "https://cf.example/y", "Artikel"},
	}
	// ungeordnet übergeben: die Auswertung sortiert selbst
	vs[0], vs[5] = vs[5], vs[0]
	z := pruefseiten(vs)
	want := pruefZahlen{Besuche: 11, Ereignisse: 4, Stehen: 2, Google: 1}
	if z != want {
		t.Fatalf("%+v, erwartet %+v", z, want)
	}
}
