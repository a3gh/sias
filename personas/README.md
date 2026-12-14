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

Die Schlüssel heißen seit 14.12.2026 englisch. Die alten deutschen Namen (`profil`, `sprachen`,
`[[bereich]]`, `seiten`, …) werden weiter gelesen. Stehen alter und neuer Name für dasselbe Feld in
einer Datei, ist das ein Fehler.

```toml
[persona]
id, profile, avatar, description
languages       = { de = 0.6, en = 0.4 }        # Anteil der Sitzungen bzw. Suchen
accept_language = "de-DE,de;q=0.9,en;q=0.8"     # fest pro Brave-Profil
search_engines  = { "search.brave.com" = 0.6, … }
adult           = 0.0 … 1.0                     # Anteil der Sitzungen mit Erwachseneninhalten
cookies         = "reject" | "accept"           # Antwort auf Cookie-Banner (Standard: reject;
                                                # "ablehnen"/"akzeptieren" gehen auch)
places          = ["Döner in der Nähe", …]       # Ortssuchen für Maps-Ausflüge (leer = keine)

[discovery]                                     # selbstständiges Browsing, Pflichtenheft 5.8
core_sites   = 0.6    # Anteil der Aufrufe auf bekannten Seiten
new_in_topic = 0.3    # neue Seiten passend zum Thema
drift_away   = 0.1    # Ausflüge außerhalb des Profils
max_depth    = 12     # maximale Klicks pro Sitzung vom Einstieg aus
pdf          = true   # PDFs im Browser-Viewer öffnen erlaubt
paging       = 4      # optional: mittlere Länge eines Blätter-Laufs in Seiten (1–40)

[[area]]                                        # beliebig viele
name, kind = "fokus" | "arbeit" | "alltag" | "abschweifung"
weight     = Anteil innerhalb der Persona
pages      = [Startseiten]
searches.de / searches.en / searches.ar = [Startsuchbegriffe; werden variiert und erweitert]
topics     = [mehrsprachige Schlüsselwörter für die Relevanzbewertung entdeckter Seiten]
```

Stand der Listen: Entwurf. In Phase P2 werden alle Domains automatisch geprüft (erreichbar, keine
Weiterleitung auf fremde Ziele, Sperrlisten-Abgleich). Tote Einträge werden ersetzt.
