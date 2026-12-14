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
		// Cloudflare waiting wall, three entries, then the page itself: one event, let through
		{at(10), "https://cf.example/x?__cf_chl_tk=1", "Just a moment..."},
		{at(11), "https://cf.example/x", "Just a moment..."},
		{at(12), "https://cf.example/x?__cf_chl_rt_tk=2", "Nur einen Moment…"},
		{at(18), "https://cf.example/x", "Artikel"},
		// check page that stays (another host afterwards)
		{at(100), "https://brill.example/b", "Let's confirm you are human"},
		{at(110), "https://news.example/c", "Nachrichten"},
		// Google's check page in front of YouTube, YouTube again only after 40 s: stayed
		{at(200), "https://www.google.com/sorry/index?continue=https://www.youtube.com/watch", "https://www.youtube.com/watch"},
		{at(240), "https://www.youtube.com/watch?v=1", "Video"},
		// same host after more than a minute: new event, let through
		{at(300), "https://cf.example/y?__cf_chl_tk=3", "Just a moment..."},
		{at(305), "https://cf.example/y", "Artikel"},
		// redirect from www. to the bare host, both block pages: one event, stayed
		{at(400), "https://www.gov.example/", "Attention Required! | Cloudflare"},
		{at(400), "https://gov.example/", "Attention Required! | Cloudflare"},
		{at(410), "https://news.example/d", "Nachrichten"},
	}
	// passed unordered: the evaluation sorts by itself
	vs[0], vs[5] = vs[5], vs[0]
	z := pruefseiten(vs)
	want := pruefZahlen{Besuche: 14, Ereignisse: 5, Stehen: 3, Google: 1}
	if z != want {
		t.Fatalf("%+v, erwartet %+v", z, want)
	}
}
