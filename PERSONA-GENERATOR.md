# Persona-Generator (F-P6) – Entwurf zur Abstimmung

Stand 14.12.2026. Fahrplan-Schritt 4 in OPEN-SOURCE.md. **Noch kein Code.** Dieses Dokument
sammelt Vorschlag und offene Entscheidungen, bevor gebaut wird.

## 1. Warum

- **Tarnung durch Vielfalt (OPEN-SOURCE.md 1.2):** Ausgelieferte Personas wären in allen
  Installationen gleich. Ein Angreifer könnte sie mit einer Liste erkennen, und das betrifft Domains,
  Suchbegriffe und Profilnamen. Erzeugte Personas sind je Installation verschieden.
- **Passung (Kapitel 2):** Die beste Tarnung ist eine Persona, die zum eigenen Umfeld passt: Land,
  Sprachen, Alter, Interessen. Der heutige Katalog passt zu einem Haushalt in Deutschland.
- **Laien (Vorgabe Rust-UI):** Niemand soll TOML von Hand schreiben müssen. Der Generator ist ein
  Assistent mit wenigen Fragen, dessen Ergebnis man ansieht und bestätigt.

## 2. Eingaben

| Eingabe | Beispiel | Pflicht |
|---------|----------|---------|
| Stichworte (Interessen) | „Autoteile, BMW E46, Foren, Grillen“ | ja, 3–20 |
| Sprachen mit Anteil | de 0.7, en 0.3 | ja, Standard aus dem System (`LANG`) |
| Land/Region | DE, Raum Köln | ja (Seiten, Ortssuchen, Suchmaschinen) |
| Profilname in Brave | Vorschlag aus alltäglichen Namen, änderbar | ja |
| Lebensumstand | Schichtarbeit, Eltern, Studium … | nein (Gewicht von „alltag“) |
| Umfang | schmal (3 Bereiche) … breit (6) | nein, Standard 4–5 |
| Erwachseneninhalte | immer 0, nicht abfragbar (F-X1a fehlt) | – |

Nicht abgefragt werden Religion, Herkunft, Gesundheit und Politik als eigene Achsen. Wer solche
Themen will, gibt sie als Stichwort ein. Dann greift die Prüfung aus Abschnitt 5 mit Warnhinweis.

## 3. Woher die Startseiten kommen

Drei Quellen, kombinierbar. Die Reihenfolge ist auch der Vorschlag für die Bauphasen:

1. **Offline-Katalog (Phase G1).** Kategorien wie `internal/basis/katalog.toml`, aber mehrsprachig
   und breiter: je Kategorie Seiten, Suchbegriffe, Themenwörter. Die Stichworte werden über die
   `detect_words` und Synonyme den Kategorien zugeordnet.
   - Vorteil: kein Netz, sofort, reproduzierbar, gut testbar.
   - Nachteil: Der Katalog ist öffentlich, also wieder eine Liste. Er taugt nur als Gerüst.
2. **Suchernte (Phase G2).** Die Stichworte werden in der Test-Instanz gesucht, in den
   Suchmaschinen der Persona und in ihren Sprachen. Aus den Ergebnisseiten kommen Domains, Titel und
   verwandte Suchanfragen. Das ist dieselbe Technik wie die Entdeckung (F-D1, F-D2): Kandidaten
   sammeln, Relevanz über Themenwörter, dann Prüfkette.
   - Vorteil: Jede Installation bekommt eigene, aktuelle Seiten.
   - Nachteil: Die Stichworte gehen an Suchmaschinen (Abschnitt 7, Frage 1).
3. **Gedächtnis (läuft schon).** Die Entdeckung (F-D5) macht aus dem Startbestand über Wochen einen
   eigenen. Der Generator muss nicht perfekt sein, nur gut genug zum Anlaufen.

## 4. Was der Generator erzeugt

Eine normale Persona-Datei (Format: `personas/README.md`) als **Entwurf**:

- **Bereiche:** je Stichwortgruppe ein Bereich der Art `fokus` oder `arbeit`, dazu 1–2 Bereiche
  `alltag` aus dem Katalog (Nachrichten, Wetter, Einkaufen der Region) und einer `abschweifung`.
  Die Gewichte folgen festen Regeln, z. B. fokus 0.5, alltag 0.3, abschweifung 0.1, Rest arbeit.
  Kleine Zufallsstreuung je Installation (Fahrplan Schritt 5).
- **Seiten:** 8–20 je Bereich. Große, belastbare Seiten bevorzugen, kleine nur wenige (Kapitel 1.3:
  Last auf Nischen-Seiten).
- **Suchbegriffe** je Sprache aus Stichworten, Titeln und verwandten Suchen; **Themenwörter**
  für die Relevanz.
- **Persona-Kopf:** `accept_language` aus den Sprachen, Suchmaschinen nach Land, `places` für
  Maps-Ausflüge aus Region und Lebensumstand, `cookies = "reject"`, `adult = 0`.
- **ID** aus dem Profilnamen, nicht aus einer festen Liste.

## 5. Prüfung, bevor etwas gesurft wird

- Alle Seiten durchlaufen die Prüfkette F-D7, so wie heute bei entdeckten Domains:
  - Sperrlisten (Malware/Phishing)
  - UT1-Kategorien gegen F-X1
  - Hostname-Regeln
  - Erwachsenen-Domains (F-X1a)
- **Startseiten-Test in der Test-Instanz**, wie am 08.12.2026 für den Katalog: erreichbar, keine
  Weiterleitung auf fremde Ziele, keine Sperrseite oder Captcha. Was durchfällt, wird ersetzt oder
  gestrichen.
- `sias personas check` muss den Entwurf annehmen.
- **Sensible Stichworte** (Religion, Politik, Gesundheit, Sexualität, Waffen …) werden erkannt und
  nicht blockiert. Der Nutzer sieht einen deutlichen Hinweis: „Diese Persona besucht Seiten zu X.
  In manchen Ländern kann das dich gefährden statt dich zu tarnen.“ Er muss ausdrücklich bestätigen.
  Die Wortlisten dafür stehen in den Sprachdaten (Kapitel 5), nicht im Code.

## 6. Ablauf und Schnittstelle (CLI zuerst, UI-tauglich)

```
sias persona new [-json] -keywords "…" -languages de=0.7,en=0.3 -region DE [-profile "…"] [-harvest]
      → Entwurf in <data>/personas/drafts/<id>.toml, Ausgabe: Bereiche, Seiten, Prüfergebnis
sias persona draft [-json] [show <id> | drop <id> <seite> | accept <id> | discard <id>]
      → ansehen, einzelne Seiten streichen, übernehmen (ins Persona-Verzeichnis) oder verwerfen
sias profile create <id>  (wie heute) → Rausch-Profil, dann Erweiterung laden (sias setup)
```

- Für eine Oberfläche ist jeder Schritt einzeln aufrufbar und liefert `-json`. Der Assistent
  wiederholt die Kette: Fragen, Entwurf, Liste mit Häkchen, Übernehmen.
- Ein Entwurf wird nie automatisch aktiv. Erst `accept` und danach `persona use`/`mix` machen ihn
  zu Rauschen.
- `-harvest` (Suchernte) ist ein eigener, sichtbarer Schalter, siehe Frage 1.

## 7. Offene Entscheidungen

1. **Dürfen die Stichworte an Suchmaschinen gehen (Suchernte)?** Sie gehen aus der Test-Instanz,
   nicht aus deinem Profil, und gleichen den Suchen, die die Persona später ohnehin macht. Die
   Stichworte sagen aber etwas über die gewünschte Tarnung aus. Vorschlag: erlaubt, aber als eigener
   Schalter, Standard aus. G1 funktioniert ohne.
2. **Wo liegen Katalog und Sprachdaten?** Im Hauptrepo (öffentlich, also Liste) oder als eigenes
   Daten-Repo, das jede Installation einmal lädt? Vorschlag: neutraler Grundkatalog im Repo, sensible
   Kategorien als Opt-in-Paket (Kapitel 2).
3. **Was passiert mit den heutigen neun Personas?** Vorschlag: Sie bleiben deine lokalen Personas.
   Im öffentlichen Repo stehen nur neutrale Beispiele, die der Generator selbst erzeugt hat, als Test.
4. **Wie stark soll ein Entwurf streuen?** Zwei Läufe mit denselben Stichworten: gleiche Persona
   (reproduzierbar, testbar) oder verschiedene (weniger Muster)? Vorschlag: Zufall mit Startwert aus
   der Installation (`identity.json`). Gleiche Installation, gleiche Eingabe, gleiches Ergebnis.
   Eine andere Installation ergibt ein anderes.
5. **Basis-Persona (F-P5) einbeziehen?** Der Generator kennt deine Kategorie-Anteile aus der
   Kalibrierung. Er könnte die `alltag`-Bereiche danach wählen, damit sich Rauschen und du thematisch
   überlappen. Nur Kategorie-Anteile, keine Adressen, wie heute.

## 8. Bauphasen

| Phase | Inhalt | Netz | Abhängig von |
|-------|--------|------|--------------|
| G1 | Katalog mehrsprachig, `persona new` offline, Entwurf, `draft show/drop/accept`, Tests mit `testdata/` | nein | Frage 2, 3 |
| G2 | Startseiten-Test der Entwürfe in der Test-Instanz (vorhandene Technik) | ja, Test-Instanz | G1 |
| G3 | Suchernte `-harvest` über die Entdeckungs-Technik | ja, Test-Instanz | Frage 1, G2 |
| G4 | Hinweise bei sensiblen Stichworten aus Sprachdaten, Streuung je Installation | nein | Frage 4, Schritt 5 |
| G5 | Assistent in der Oberfläche (Rust-UI) über die `-json`-Schritte | – | 7b |
