package generator

import (
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"sias/internal/basis"
	"sias/internal/persona"
)

func catalog(t *testing.T) *basis.Catalog {
	t.Helper()
	k, err := basis.LoadCatalog()
	if err != nil {
		t.Fatal(err)
	}
	return k
}

var sample = Input{Keywords: []string{"Linux", "Rezepte", "Fußball", "Xylofonbau"},
	Languages: map[string]float64{"de": 0.7, "en": 0.3}, Region: "de", Profile: "Mia Kräuter"}

func TestGenerate(t *testing.T) {
	k := catalog(t)
	r, err := Generate(k, sample, Seed("a", sample), nil)
	if err != nil {
		t.Fatal(err)
	}
	p := r.Persona
	if p.Persona.ID != "mia-kraeuter" || p.Persona.AcceptLanguage != "de-DE,de;q=0.9,en;q=0.8" {
		t.Fatalf("Kopf: %q %q", p.Persona.ID, p.Persona.AcceptLanguage)
	}
	if !reflect.DeepEqual(r.Unmatched, []string{"Xylofonbau"}) {
		t.Fatalf("ohne Kategorie: %v", r.Unmatched)
	}
	got := map[string]bool{}
	for _, m := range r.Matches {
		got[m.Category] = true
	}
	for _, want := range []string{"linux-opensource", "kochen", "sport"} {
		if !got[want] {
			t.Errorf("Kategorie %s fehlt: %+v", want, r.Matches)
		}
	}
	if len(p.Areas) != 5 {
		t.Errorf("%d Bereiche, Standard 5", len(p.Areas))
	}
	sum := 0.0
	for _, a := range p.Areas {
		sum += a.Weight
		if a.Name == "kochen" && a.Kind != "fokus" {
			t.Errorf("eigenes Thema als %s statt fokus", a.Kind)
		}
		if _, ok := a.Searches["ar"]; ok {
			t.Error("Suchen in einer Sprache, die die Persona nicht spricht")
		}
	}
	if sum < 0.999 || sum > 1.001 {
		t.Errorf("Gewichte ergeben %v", sum)
	}
}

func TestSeedFixedPerInstallation(t *testing.T) {
	k := catalog(t)
	a, _ := Generate(k, sample, Seed("a", sample), nil)
	b, _ := Generate(k, sample, Seed("a", sample), nil)
	c, _ := Generate(k, sample, Seed("b", sample), nil)
	if !reflect.DeepEqual(a.Persona, b.Persona) {
		t.Error("gleiche Installation, gleiche Eingabe, anderer Entwurf")
	}
	if reflect.DeepEqual(a.Persona, c.Persona) {
		t.Error("andere Installation, gleicher Entwurf")
	}
	shuffled := sample
	shuffled.Keywords = []string{"rezepte", "Xylofonbau", "linux", "Fußball"}
	if Seed("a", shuffled) != Seed("a", sample) {
		t.Error("Reihenfolge und Schreibung der Stichworte ändern den Startwert")
	}
}

func TestEverydayFollowsShares(t *testing.T) {
	k := catalog(t)
	in := sample
	in.Breadth = 6 // 3 topics, 2 everyday areas, digression
	r, err := Generate(k, in, Seed("a", in), map[string]float64{"reisen": 0.4, "heim-garten": 0.3})
	if err != nil {
		t.Fatal(err)
	}
	if len(r.Everyday) == 0 || r.Everyday[0] != "reisen" {
		t.Fatalf("Alltag ohne Rücksicht auf die Anteile: %v", r.Everyday)
	}
}

func TestErrors(t *testing.T) {
	k := catalog(t)
	for _, in := range []Input{
		{Keywords: []string{"Xylofonbau"}, Profile: "X"},
		{Keywords: []string{"Linux"}, Profile: "!!"},
		{Keywords: []string{"Linux"}, Profile: "X", Languages: map[string]float64{"fr": 1}},
		{Profile: "X"},
	} {
		if _, err := Generate(k, in, Seed("a", in), nil); err == nil {
			t.Errorf("kein Fehler für %+v", in)
		}
	}
}

func TestDrafts(t *testing.T) {
	k := catalog(t)
	r, err := Generate(k, sample, Seed("a", sample), nil)
	if err != nil {
		t.Fatal(err)
	}
	tmp := t.TempDir()
	d := Drafts{Dir: filepath.Join(tmp, "drafts")}
	if _, err := d.Save(r.Persona, "Stichworte: Linux"); err != nil {
		t.Fatal(err)
	}
	ids, _ := d.List()
	if !reflect.DeepEqual(ids, []string{"mia-kraeuter"}) {
		t.Fatalf("Liste %v", ids)
	}
	// Dropping the only page of the digression removes the area; the weights stay at 1.
	dig := r.Persona.Areas[len(r.Persona.Areas)-1]
	var p = r.Persona
	for _, pg := range dig.Pages {
		if p, err = d.Drop("mia-kraeuter", pg); err != nil {
			t.Fatal(err)
		}
	}
	if len(p.Areas) != len(r.Persona.Areas)-1 {
		t.Fatalf("Bereich nicht entfernt: %d", len(p.Areas))
	}
	if _, err := d.Drop("mia-kraeuter", "example.org"); err == nil {
		t.Error("unbekannte Seite gestrichen")
	}
	pers := filepath.Join(tmp, "personas")
	if _, err := d.Accept("mia-kraeuter", pers, func(*persona.Persona) error { return errors.New("gesperrt") }); err == nil {
		t.Error("Prüfung abgelehnt, trotzdem übernommen")
	}
	dst, err := d.Accept("mia-kraeuter", pers, nil)
	if err != nil {
		t.Fatal(err)
	}
	if b, _ := os.ReadFile(dst); !strings.Contains(string(b), "Entwurf des Persona-Generators") {
		t.Error("übernommene Datei ohne Kopf")
	}
	if ids, _ := d.List(); len(ids) != 0 {
		t.Error("Entwurf nach accept noch da")
	}
	// Same ID again: never overwrite.
	if _, err := d.Save(r.Persona, ""); err != nil {
		t.Fatal(err)
	}
	if _, err := d.Accept("mia-kraeuter", pers, nil); err == nil {
		t.Error("vorhandene Persona überschrieben")
	}
	if err := d.Discard("mia-kraeuter"); err != nil {
		t.Fatal(err)
	}
	if err := d.Discard("../x"); err == nil {
		t.Error("Pfad außerhalb der Entwürfe angenommen")
	}
}

func TestSynonyms(t *testing.T) {
	k := catalog(t)
	names := map[string]basis.Category{}
	for _, c := range k.Categories {
		names[c.Name] = c
	}
	for cat := range synonyms {
		if _, ok := names[cat]; !ok {
			t.Errorf("keywords.toml: Kategorie %q gibt es im Katalog nicht", cat)
		}
	}
	for kw, want := range map[string]string{
		"Grillen": "kochen", "Rezepte": "kochen", "Serien": "film-serien-musik", "BMW E46": "auto-mobilitaet", "Formel 1": "sport", "Smart Home": "heim-garten",
		"Brettspiele": "gaming", "Raspberry Pi": "linux-opensource", "VW": "auto-mobilitaet",
		"Altersvorsorge": "finanzen", "Städtereisen": "reisen",
		// Arabic, with and without article and hamza.
		"الطبخ": "kochen", "وصفات": "kochen", "كرة القدم": "sport", "البرمجة": "softwareentwicklung",
		"أخبار": "nachrichten", "اخبار": "nachrichten", "السفر": "reisen", "ألعاب الفيديو": "gaming",
		"المسلسلات": "film-serien-musik", "لينكس": "linux-opensource", "السيارات": "auto-mobilitaet",
		"الطب": "gesundheit", "البورصة": "finanzen", "الحديقة": "heim-garten", "الفيزياء": "wissenschaft",
	} {
		if !matches(names[want], kw) {
			t.Errorf("%q findet %s nicht", kw, want)
		}
	}
	// Short words do not match by accident.
	if matches(names["auto-mobilitaet"], "Pi") || matches(names["sport"], "ab") || matches(names["film-serien-musik"], "Bandscheibe") || matches(names["auto-mobilitaet"], "Carbonara") {
		t.Error("Zufallstreffer bei kurzen Wörtern")
	}
	// Arabic words that only look similar.
	for kw, cat := range map[string]string{"طبيعة": "gesundheit", "مدينة": "kochen", "بدين": "heim-garten", "سهام": "finanzen"} {
		if matches(names[cat], kw) {
			t.Errorf("%q findet %s", kw, cat)
		}
	}
}

func TestRegions(t *testing.T) {
	k := catalog(t)
	names := map[string]bool{}
	for _, c := range k.Categories {
		names[c.Name] = true
	}
	for code, r := range regions {
		for cat := range r.Pages {
			if !names[cat] {
				t.Errorf("regions.toml %s: Kategorie %q gibt es nicht", code, cat)
			}
		}
		for _, l := range []string{"de", "en"} {
			if len(r.Places[l]) < 3 {
				t.Errorf("regions.toml %s: zu wenige Ortssuchen auf %s", code, l)
			}
		}
	}
	in := sample
	in.Region = "at"
	in.Keywords = []string{"Fußball", "Linux"}
	r, err := Generate(k, in, Seed("a", in), nil)
	if err != nil {
		t.Fatal(err)
	}
	if r.Region != "AT" || len(r.Persona.Persona.Places) != placesPerPersona {
		t.Fatalf("Region %q, %d Ortssuchen", r.Region, len(r.Persona.Persona.Places))
	}
	found := false
	for _, a := range r.Persona.Areas {
		for _, pg := range a.Pages {
			found = found || pg == "www.laola1.at"
		}
	}
	if !found {
		t.Error("österreichische Sportseite fehlt")
	}
	in.Region = "ZZ"
	in.Languages = map[string]float64{"ar": 1}
	r, err = Generate(k, in, Seed("a", in), nil)
	if err != nil {
		t.Fatal(err)
	}
	// Unknown country, Arabic persona: general place searches in Arabic.
	if r.Region != "" || len(r.Persona.Persona.Places) == 0 || !strings.Contains(r.Persona.Persona.Places[0], "قريب") {
		t.Errorf("unbekannte Region: %q %v", r.Region, r.Persona.Persona.Places)
	}
	// Country without Arabic place searches: English.
	in.Region = "FR"
	if r, err = Generate(k, in, Seed("a", in), nil); err != nil || r.Region != "FR" || !strings.Contains(r.Persona.Persona.Places[0], "near me") {
		t.Errorf("FR, arabisch: %v %+v", err, r.Persona.Persona.Places)
	}
	in.Region = "eg"
	if r, err = Generate(k, in, Seed("a", in), nil); err != nil || r.Region != "EG" {
		t.Fatalf("EG: %v", err)
	}
	found = false
	for _, a := range r.Persona.Areas {
		for _, pg := range a.Pages {
			found = found || pg == "www.filgoal.com"
		}
	}
	if !found {
		t.Error("ägyptische Sportseite fehlt")
	}
}

func TestCheck(t *testing.T) {
	k := catalog(t)
	r, err := Generate(k, sample, Seed("a", sample), nil)
	if err != nil {
		t.Fatal(err)
	}
	d := Drafts{Dir: t.TempDir()}
	if _, err := d.Save(r.Persona, ""); err != nil {
		t.Fatal(err)
	}
	id := r.Persona.Persona.ID
	if err := d.RequireTested(r.Persona); err == nil {
		t.Fatal("ungetestet angenommen")
	}
	var c Check
	for _, a := range r.Persona.Areas {
		for _, pg := range a.Pages {
			c.Results = append(c.Results, PageResult{pg, "ok (20 Links)", "ok"})
		}
	}
	c.Results[0] = PageResult{c.Results[0].Page, "FEHLERSEITE", "hard"}
	c.Results[1] = PageResult{c.Results[1].Page, "CAPTCHA", "soft"}
	if err := d.SaveCheck(id, c); err != nil {
		t.Fatal(err)
	}
	if err := d.RequireTested(r.Persona); err == nil || !strings.Contains(err.Error(), "durchgefallen") {
		t.Fatalf("harter Fehler nicht gemeldet: %v", err)
	}
	p, err := d.Drop(id, c.Results[0].Page)
	if err != nil {
		t.Fatal(err)
	}
	if err := d.RequireTested(p); err != nil {
		t.Fatalf("nach dem Streichen: %v", err)
	}
	if err := d.Discard(id); err != nil {
		t.Fatal(err)
	}
	if c, _ := d.LoadCheck(id); c != nil {
		t.Error("Testergebnis nach discard noch da")
	}
}

func TestMerge(t *testing.T) {
	k := catalog(t)
	r, err := Generate(k, sample, Seed("a", sample), nil)
	if err != nil {
		t.Fatal(err)
	}
	p := r.Persona
	kws := sample.Keywords // Linux, Rezepte, Fußball, Xylofonbau
	qs := Queries(p, kws)
	if len(qs) != 5 || qs[4].Query != "xylofonbau forum" {
		t.Fatalf("Suchen: %+v", qs)
	}
	res := []Harvested{
		{Keyword: "Linux", Hosts: []string{"linuxmint.com", "youtube.com", "www.debian.org", "debian.org", "itsfoss.com", "bad.example", "omgubuntu.co.uk", "wikidata.org", "unrelated.example", "linuxize.com", "extra.example"},
			Texts:   []string{"linux mint", "linux auf youtube", "debian linux", "debian linux", "it's foss: linux", "linux", "omg! ubuntu linux", "linux /entity/q1", "kochrezepte /", "linuxize", "linux extra"},
			Related: []string{"linux für anfänger", "linux mint vs ubuntu"}},
		{Keyword: "Xylofonbau", Hosts: []string{"xylo-werkstatt.de", "instrumentenbau-forum.de"}, Texts: []string{"xylofon bauen", "forum /xylofonbau"}},
		{Keyword: "Xylofonbau", Hosts: []string{"xylo-werkstatt.de", "holz-klang.de", "Bad Host!", "d-nb.info"}, Texts: []string{"xylofon", "xylofone aus holz", "xylofon", " /gnd/123"}},
		{Keyword: "Fußball", Hosts: []string{"reddit.com"}, Texts: []string{"fußball"}},
	}
	rep, err := Merge(p, kws, res, map[string]string{"bad.example": "Sperrliste"}, k.Neutral)
	if err != nil {
		t.Fatal(err)
	}
	lin := p.Areas[areaOf(p, "Linux")]
	want := []string{"linuxmint.com", "itsfoss.com", "omgubuntu.co.uk", "linuxize.com"}
	if !reflect.DeepEqual(rep.Added[lin.Name], want) {
		t.Errorf("Linux: %v, erwartet %v (ohne Plattform, Vorhandenes, Gesperrtes)", rep.Added[lin.Name], want)
	}
	if !strings.Contains(strings.Join(lin.Searches["de"], "|"), "linux für anfänger") {
		t.Error("verwandte Suche fehlt")
	}
	if rep.Blocked != 1 {
		t.Errorf("%d gesperrt", rep.Blocked)
	}
	i := areaIndex(p, "xylofonbau")
	if i < 0 || len(p.Areas[i].Pages) != 3 || p.Areas[i].Weight <= 0 {
		t.Fatalf("neuer Bereich: %+v", rep)
	}
	sum, everyday := 0.0, 0.0
	for _, a := range p.Areas {
		sum += a.Weight
		if a.Kind == "alltag" || a.Kind == "abschweifung" {
			everyday += a.Weight
		}
	}
	if sum < 0.999 || sum > 1.001 {
		t.Errorf("Gewichte %v", sum)
	}
	if everyday < 0.38 || everyday > 0.42 {
		t.Errorf("Alltag und Abschweifung zusammen %.2f statt 0.4", everyday)
	}
	// Too few results: no area.
	r2, _ := Generate(k, sample, Seed("a", sample), nil)
	rep2, err := Merge(r2.Persona, kws, res[:2], nil, k.Neutral)
	if err != nil || len(rep2.Skipped) != 1 || rep2.Skipped[0] != "Xylofonbau" {
		t.Errorf("übersprungen: %+v %v", rep2, err)
	}
}
