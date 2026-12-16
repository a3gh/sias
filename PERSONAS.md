# Personas

Eine Persona ist ein erfundener Mensch, der in einem eigenen Brave-Profil surft. Sie steht in einer
TOML-Datei: Sprachen, Themenbereiche mit Gewichten, Startseiten, Suchbegriffe, Regeln. Beispiele:
[`testdata/personas/`](testdata/personas/).

## Eine passende Persona bauen

- **Passend zum eigenen Umfeld.** Rauschen tarnt nur, wenn es zu Sprache, Land und Haushalt passt.
  Eine Persona, deren Themen und Seiten nichts mit dir und deinem Umfeld zu tun haben, ist leichter
  als Rauschen zu erkennen.
- **Überlappung mit dir:** Ein Teil der Themen darf deinen eigenen ähneln, sonst trennt jemand
  Rauschen und echtes Surfen einfach nach Themen. `sias basis` erzeugt aus den Themen deines
  Verlaufs (nur Kategorie-Anteile, keine Adressen) eine solche Persona mit Seiten aus dem Katalog.
- **Keine fremden Personas übernehmen.** Viele Installationen mit derselben Persona erzeugen ein
  gemeinsames Muster, an dem man sie erkennt.
- **Große, belastbare Seiten** bevorzugen; kleine Seiten nur wenige.
- **Sensible Themen** (Religion, Politik, Gesundheit, Sexualität, Waffen) können in manchen Ländern
  gefährden statt tarnen. Überlege, wer deinen Verkehr sieht.
- **Profilname:** alltäglich und unauffällig, nicht der Name der Persona.

Jede Persona braucht ein eigenes Brave-Profil mit dem Namen aus `profile`
(`sias profile create <id>`) und dort die Erweiterung. `sias personas check` prüft alle Dateien.
Von den Startseiten aus entdeckt eine Persona selbstständig weitere Seiten; was dauerhaft passt und
die Prüfungen besteht, wird zur Stammseite.

## Format

Die Schlüssel sind englisch. Ältere deutsche Namen (`profil`, `sprachen`, `[[bereich]]`, `seiten`,
…) werden weiter gelesen; stehen alter und neuer Name für dasselbe Feld in einer Datei, ist das ein
Fehler.

```toml
[persona]
id, profile, avatar, description
languages       = { de = 0.6, en = 0.4 }        # Anteil der Sitzungen bzw. Suchen
accept_language = "de-DE,de;q=0.9,en;q=0.8"     # fest pro Brave-Profil
search_engines  = { "search.brave.com" = 0.6, … }
adult           = 0.0 … 1.0                     # Anteil der Sitzungen mit Erwachseneninhalten
                                                # (solange gesperrt, nimmt der Dienst Personas
                                                # mit nennenswertem Anteil nicht)
cookies         = "reject" | "accept"           # Antwort auf Cookie-Banner (Standard: reject)
places          = ["Café in der Nähe", …]        # Ortssuchen für Kartenausflüge (leer = keine)

[discovery]                                     # selbstständiges Browsing
core_sites   = 0.6    # Anteil der Aufrufe auf bekannten Seiten
new_in_topic = 0.3    # neue Seiten passend zum Thema
drift_away   = 0.1    # Ausflüge außerhalb des Profils
max_depth    = 12     # maximale Klicks pro Sitzung vom Einstieg aus
pdf          = true   # PDFs im Browser-Viewer öffnen erlaubt
paging       = 4      # optional: mittlere Länge eines Blätter-Laufs in Seiten (1–40)
topic_filter = true   # optional: Themenfilter (Standard an; aus = keine Entdeckung)

[[area]]                                        # beliebig viele
name, kind = "fokus" | "arbeit" | "alltag" | "abschweifung"
weight     = Anteil innerhalb der Persona
pages      = [Startseiten]
searches.de / searches.en / searches.ar = [Startsuchbegriffe; werden variiert und erweitert]
topics     = [mehrsprachige Schlüsselwörter für die Relevanzbewertung entdeckter Seiten]
```
