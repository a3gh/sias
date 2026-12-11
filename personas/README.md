# Personas

Jede Datei beschreibt eine Persona. Jede Persona surft in einem eigenen Brave-Profil, und es ist immer
nur eines gleichzeitig aktiv (Pflichtenheft 3.1 und 3.4).

**Die Seitenlisten sind Startpunkte, keine Grenzen.** Von dort aus entdeckt jede Persona selbstständig
neue Seiten: Sie folgt Links, wertet Suchergebnisse aus und nimmt Empfehlungen auf. Was dauerhaft gut
zum Profil passt, wird zur Stammseite. Regeln dafür: Pflichtenheft 5.8.

| Datei | Brave-Profil | Persona |
|-------|--------------|---------|
| `jonas.toml` | Freizeit | Jonas, 26, Fachinformatiker, Gamer |
| `frank.toml` | Projekte | Frank, 47, Kfz-Mechatroniker & Maker |
| `rana.toml` | Dokumente | Rana, 34, Pflegefachkraft, deutsch-syrisch |
| `karim.toml` | Privat | Karim, 29, Schichtarbeiter Logistik |
| `elias.toml` | Arbeit | Elias, 31, Backend-Entwickler |
| `ahmad.toml` | Lesen | Ahmad, 41, Lehrer, klassische islamische Literatur |
| `daniel.toml` | Finanzen | Daniel, 33, Vertrieb, Finanzen |
| `familie.toml` | Familie | Lea & Tim, 38, Eltern |
| `nico.toml` | Persönlich | Nico, 35, Grafikdesigner, Fetisch-Profil |

## Format (Kurzreferenz)

```toml
[persona]
id, profil, avatar, beschreibung
sprachen        = { de = 0.6, en = 0.4 }        # Anteil der Sitzungen bzw. Suchen
accept_language = "de-DE,de;q=0.9,en;q=0.8"     # fest pro Brave-Profil
suchmaschinen   = { "search.brave.com" = 0.6, … }
erwachsen       = 0.0 … 1.0                     # Anteil der Sitzungen mit Erwachseneninhalten
cookies         = "ablehnen" | "akzeptieren"    # Antwort auf Cookie-Banner (Standard: ablehnen)
orte            = ["Döner in der Nähe", …]       # Ortssuchen für Maps-Ausflüge (leer = keine)

[entdeckung]                                    # selbstständiges Browsing, Pflichtenheft 5.8
stammseiten  = 0.6    # Anteil der Aufrufe auf bekannten Seiten
neu_im_thema = 0.3    # neue Seiten passend zum Thema
abdriften    = 0.1    # Ausflüge außerhalb des Profils
max_tiefe    = 12     # maximale Klicks pro Sitzung vom Einstieg aus
pdf          = true   # PDFs im Browser-Viewer öffnen erlaubt
blaettern    = 4      # optional: mittlere Länge eines Blätter-Laufs in Seiten (1–40)

[[bereich]]                                     # beliebig viele
name, art  = "fokus" | "arbeit" | "alltag" | "abschweifung"
gewicht    = Anteil innerhalb der Persona
seiten     = [Startseiten]
suchen.de / suchen.en / suchen.ar = [Startsuchbegriffe; werden variiert und erweitert]
themen     = [mehrsprachige Schlüsselwörter für die Relevanzbewertung entdeckter Seiten]
```

Stand der Listen: Entwurf. In Phase P2 werden alle Domains automatisch geprüft (erreichbar, keine
Weiterleitung auf fremde Ziele, Sperrlisten-Abgleich). Tote Einträge werden ersetzt.
