package compat

import (
	"encoding/json"
	"strings"
	"testing"
	"time"
)

type inner struct {
	Hits int `json:"hits" alias:"treffer" toml:"hits"`
}

type outer struct {
	Session bool             `json:"session" alias:"sitzung"`
	When    time.Time        `json:"t"`
	Areas   []inner          `json:"areas" alias:"bereiche" toml:"areas"`
	ByHost  map[string]inner `json:"by_host" alias:"je_host"`
	Plain   int              `json:"plain"`
	Big     int64            `json:"big"`
	Name    string           `toml:"name" alias:"titel"`
}

func TestUnmarshalJSONAliases(t *testing.T) {
	old := `{"sitzung":true,"t":"2026-12-14T19:00:00+01:00","bereiche":[{"treffer":3}],
		"je_host":{"sitzung.example":{"treffer":2}},"plain":7,"big":9007199254740993}`
	var o outer
	if err := UnmarshalJSON([]byte(old), &o); err != nil {
		t.Fatal(err)
	}
	if !o.Session || o.Areas[0].Hits != 3 || o.Plain != 7 || o.Big != 9007199254740993 || o.When.IsZero() {
		t.Fatalf("alt falsch gelesen: %+v", o)
	}
	// map keys are data and stay as they are, their values are renamed
	if o.ByHost["sitzung.example"].Hits != 2 {
		t.Fatalf("Map-Schlüssel angefasst: %+v", o.ByHost)
	}
	b, _ := json.Marshal(o)
	if strings.Contains(string(b), "sitzung\"") || strings.Contains(string(b), "treffer") {
		t.Fatalf("schreibt alte Namen: %s", b)
	}
	var n outer
	if err := UnmarshalJSON(b, &n); err != nil {
		t.Fatal(err)
	}
	if !n.Session || n.Areas[0].Hits != 3 || n.ByHost["sitzung.example"].Hits != 2 {
		t.Fatalf("neu falsch gelesen: %+v", n)
	}
}

func TestUnmarshalJSONBothNames(t *testing.T) {
	var o outer
	if err := UnmarshalJSON([]byte(`{"sitzung":true,"session":false}`), &o); err == nil {
		t.Fatal("alter und neuer Name zugleich ohne Fehler")
	}
}

func TestUnmarshalJSONBroken(t *testing.T) {
	var o outer
	if err := UnmarshalJSON([]byte(`{"sitzung":`), &o); err == nil {
		t.Fatal("kaputtes JSON ohne Fehler")
	}
}

func TestDecodeTOMLAliases(t *testing.T) {
	type doc struct {
		Name  string  `toml:"name" alias:"titel"`
		Areas []inner `toml:"areas" alias:"bereiche"`
	}
	var d doc
	md, err := DecodeTOML("titel = \"x\"\n[[bereiche]]\ntreffer = 4\n", &d)
	if err != nil {
		t.Fatal(err)
	}
	if d.Name != "x" || len(d.Areas) != 1 || d.Areas[0].Hits != 4 {
		t.Fatalf("falsch gelesen: %+v", d)
	}
	if len(md.Undecoded()) != 0 {
		t.Fatalf("nicht zugeordnet: %v", md.Undecoded())
	}
	md, err = DecodeTOML("name = \"x\"\nunbekannt = 1\n", &d)
	if err != nil || len(md.Undecoded()) != 1 {
		t.Fatalf("unbekannter Schlüssel nicht gemeldet: %v %v", err, md.Undecoded())
	}
	if _, err := DecodeTOML("name = \"x\"\ntitel = \"y\"\n", &d); err == nil {
		t.Fatal("alter und neuer Name zugleich ohne Fehler")
	}
}
