package drive

import (
	"reflect"
	"testing"
)

func TestResultHosts(t *testing.T) {
	pg := pageInfo{Links: []link{
		{Href: "https://search.brave.com/search?q=grillen+rezepte"},
		{Href: "https://search.brave.com/search?q=grillen+tipps"},
		{Href: "https://search.brave.com/search?q=grillen+tipps"},
		{Href: "https://www.grillsportverein.de/forum/"},
		{Href: "https://grillsportverein.de/x"},
		{Href: "https://www.weber.com/DE/de/"},
		{Href: "https://brave.com/download/", Place: ""},
		{Href: "https://www.youtube.com/watch?v=1"},
		{Href: "https://impressum.example.org/", Place: "fuss"},
		{Href: "javascript:void(0)"},
		{Href: "https://maps.google.com/x"},
	}}
	pg.URL = "https://search.brave.com/search?q=grillen+rezepte&source=desktop"
	hosts, texts, related := resultHosts(pg, "search.brave.com")
	if len(texts) != len(hosts) {
		t.Error("Texte passen nicht zu den Hosts")
	}
	if want := []string{"grillsportverein.de", "weber.com", "youtube.com"}; !reflect.DeepEqual(hosts, want) {
		t.Errorf("Hosts %v, erwartet %v", hosts, want)
	}
	if want := []string{"grillen tipps"}; !reflect.DeepEqual(related, want) {
		t.Errorf("verwandt %v, erwartet %v", related, want)
	}
}

func TestResultHostsDDG(t *testing.T) {
	pg := pageInfo{Links: []link{
		{Href: "https://duckduckgo.com/l/?uddg=https%3A%2F%2Fwww.angelsport.de%2Fforum%2F&rut=x", Text: "Angelsport Forum"},
		{Href: "https://html.duckduckgo.com/html/?q=angeln+tipps", Text: "angeln tipps"},
		{Href: "https://duckduckgo.com/y.js?ad_domain=shop.example", Text: "Anzeige"},
	}}
	pg.URL = "https://html.duckduckgo.com/html/?q=angeln"
	hosts, _, related := resultHosts(pg, ddgHTML)
	if !reflect.DeepEqual(hosts, []string{"angelsport.de"}) || !reflect.DeepEqual(related, []string{"angeln tipps"}) {
		t.Errorf("%v %v", hosts, related)
	}
}
