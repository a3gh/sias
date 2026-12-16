# Persona-Generator (F-P6) – Entwurf

Stand 15.12.2026. Fahrplan-Schritt 4 in OPEN-SOURCE.md. Die Entscheidungen stehen in Abschnitt 7.
**G1 in Teilen, G2 und G3 gebaut** (Abschnitte 9–11).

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
2. **Suchernte (Phase G3, Standard an).** Die Stichworte werden in der Test-Instanz gesucht, in den
   Suchmaschinen der Persona und in ihren Sprachen. Aus den Ergebnisseiten kommen Domains, Titel und
   verwandte Suchanfragen. Das ist dieselbe Technik wie die Entdeckung (F-D1, F-D2): Kandidaten
   sammeln, Relevanz über Themenwörter, dann Prüfkette.
   - Vorteil: Jede Installation bekommt eigene, aktuelle Seiten.
   - Nachteil: Die Stichworte gehen an Suchmaschinen (entschieden: erlaubt, Abschnitt 7).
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
sias persona new [-json] -keywords "…" -languages de=0.7,en=0.3 -region DE [-profile "…"] [-offline]
      → Entwurf in <data>/personas/drafts/<id>.toml, Ausgabe: Bereiche, Seiten, Prüfergebnis
sias persona draft [-json] [show <id> | drop <id> <seite> | accept <id> | discard <id>]
      → ansehen, einzelne Seiten streichen, übernehmen (ins Persona-Verzeichnis) oder verwerfen
sias profile create <id>  (wie heute) → Rausch-Profil, dann Erweiterung laden (sias setup)
```

- Für eine Oberfläche ist jeder Schritt einzeln aufrufbar und liefert `-json`. Der Assistent
  wiederholt die Kette: Fragen, Entwurf, Liste mit Häkchen, Übernehmen.
- Ein Entwurf wird nie automatisch aktiv. Erst `accept` und danach `persona use`/`mix` machen ihn
  zu Rauschen.
- Die Suchernte ist Standard; `-offline` schaltet sie ab (Entscheidung 1).

## 7. Entscheidungen (14.12.2026)

1. **Suchernte: ja, Standard an.** Ein neuer Entwurf sucht die Stichworte aus der Test-Instanz in
   den Suchmaschinen und Sprachen der Persona. Abschalten mit `-offline`, dann nur Katalog. Ohne
   Netz oder Test-Instanz fällt der Generator auf den Katalog zurück und sagt das.
2. **Katalog und Sprachdaten: alles im Repo.** Ein Katalog, auch sensible Kategorien (Religion,
   Politik, Gesundheit …), öffentlich. Bewusst in Kauf genommen: Der Katalog ist eine bekannte Liste.
   Die Suchernte und das Gedächtnis sorgen für den eigenen Bestand. Unverändert gilt: Erwachsenen-
   inhalte bleiben gesperrt (F-X1a), und sensible Stichworte zeigen den Warnhinweis aus Abschnitt 5,
   der ausdrücklich bestätigt werden muss.
3. **Die heutigen Personas bleiben lokal.** Bei einer Veröffentlichung stehen im Repo nur neutrale,
   vom Generator erzeugte Beispiele. Jonas, Frank, Rana usw. gehören zur Installation des Entwicklers
   (Fahrplan Schritt 8: Historie prüfen bzw. frisches Repo).
4. **Streuung je Installation fest.** Der Zufall startet mit einem Wert aus der Installation
   (`identity.json`). Gleiche Installation und gleiche Eingabe ergeben denselben Entwurf, eine andere
   Installation einen anderen. Die Suchernte bringt ohnehin Abweichungen über die Zeit.
5. **Überlappung mit dir: ja, nur Anteile.** Die `alltag`-Bereiche richten sich nach deinen
   Kategorie-Anteilen aus der Kalibrierung (wie die Basis-Persona, F-P5): keine Adressen, keine
   Titel, nur die Anteile je Kategorie.

## 8. Bauphasen

| Phase | Inhalt | Netz | Abhängig von |
|-------|--------|------|--------------|
| G1 | Katalog mehrsprachig (alle Kategorien im Repo), `persona new -offline`, Entwurf, `draft show/drop/accept`, Überlappung aus der Kalibrierung, Tests mit `testdata/` | nein | – |
| G2 | Startseiten-Test der Entwürfe in der Test-Instanz (vorhandene Technik) | ja, Test-Instanz | G1 |
| G3 | Suchernte (Standard) über die Entdeckungs-Technik | ja, Test-Instanz | G2 |
| G4 | Hinweise bei sensiblen Stichworten aus Sprachdaten, Streuung mit Startwert aus `identity.json` (gebaut, Abschnitt 12) | nein | Schritt 5 |
| G5 | Assistent in der Oberfläche (Rust-UI) über die `-json`-Schritte | – | 7b |

## 9. Stand G1 (15.12.2026)

Gebaut (`internal/generator`, `cmd/sias/generator.go`, Tests in `internal/generator`):

- `sias persona new -keywords "…" -profile "…" [-languages de=0.7,en=0.3] [-region DE] [-breadth 5]
  [-offline] [-json]`: Stichworte werden Wort für Wort mit Name, Themen, Titelwörtern und Domains der
  Kategorien des eingebauten Katalogs (`internal/basis/katalog.toml`) abgeglichen. Gewichte: Themen
  0.6 (nach Zahl der Treffer), Alltag 0.3, Abschweifung 0.1, je ±15 % Streuung.
- Startwert aus dem Schlüssel in `identity.json` und der Eingabe (Entscheidung 4); ohne eigene
  Identität der von `Default`, also wie bei allen alten Installationen gleich.
- Alltag nach deinen Kategorie-Anteilen aus dem Verlauf (Entscheidung 5, nur Anteile), sonst zufällig
  mit festem Startwert.
- Entwürfe in `<daten>/personas/drafts/` (vor dem Umzug: Zustand/drafts). `sias persona draft
  [show | drop <id> <seite> | accept | discard]`, alles mit `-json`. `accept` überschreibt nie eine
  vorhandene Persona und lehnt ein schon vergebenes Profil ab; aktiv wird nichts.
- Wörterbuch `internal/generator/keywords.toml` (nur Generator, die Basis-Persona bleibt
  unberührt): Synonyme deutsch/englisch je Kategorie, „*“ für Wortanfang, sonst ganze Wörter mit
  einfachen Pluralendungen. „Grillen“ findet Kochen, „BMW E46“ Auto, „Formel 1“ Sport.
- Region (`internal/generator/regions.toml`): `accept_language` mit Land (de-AT, en-GB …), 5
  Ortssuchen für Maps in der Hauptsprache, zusätzliche Startseiten des Landes für Nachrichten, Sport,
  Einkaufen, Reisen, Auto (AT, CH, GB, US; DE nutzt den Katalog). Unbekanntes Land: allgemeine
  Ortssuchen und ein Hinweis. Suchmaschinen bleiben überall gleich (die Erweiterung kann Brave Search,
  Google, DuckDuckGo; Braves Standard ist überall Brave Search).
- Ohne `-offline` steht ein Hinweis, dass die Suchernte (G3) noch fehlt.
- Sperrlisten-Prüfung (lokal, wie `sias blocklists check`): `persona new` entfernt gesperrte Seiten
  sofort, `draft show` zeigt Treffer, `accept` verweigert bei Treffern und ohne Sperrlisten. Geprüft
  werden die Malware-/Phishing-Listen und die gesperrten UT1-Kategorien (Entwürfe bringen neue
  Domains). Der Startseiten-Test in der Test-Instanz folgt mit G2.

Offen in G1:

- **Katalog breiter und mehrsprachig.** Heute 15 Kategorien, deutsch/englisch, ohne sensible Themen;
  Stichworte wie „Fotografie“, „Angeln“, „Hund“ oder „Kinder“ finden noch nichts. Neue Kategorien
  gehören in den Katalog und klassifizieren dann auch die Basis-Persona (F-P5) – das verschiebt dort
  die Anteile und braucht Abstimmung. Arabische Wörter im Wörterbuch: seit 16.12.2026 (Abschnitt 12).
- **Weitere Länder** in `regions.toml` (DE, AT, CH, GB, US; seit 16.12.2026 auch FR, NL, BE, IT, ES,
  PL sowie AE, EG, SA mit arabischen Ortssuchen; arabische auch für DE und unbekannte Länder) und
  Länderseiten für mehr Kategorien. Ortssuchen gibt es nur auf Deutsch, Englisch und Arabisch, den
  Sprachen der Personas. Die Länderseiten sind gegen die Sperrlisten geprüft; aufgerufen werden sie
  mit `draft test` (G2) bei jedem Entwurf, der sie enthält.

## 10. Stand G2 (15.12.2026)

- `sias persona draft test <id> [-drop]` ruft jede Startseite des Entwurfs einmal in der Test-Instanz
  auf (dieselbe Prüfung wie `sias drive <persona> -testinstance -startpages`, jetzt auch mit
  `-draft`). Das Ergebnis liegt als `<id>.check.json` neben dem Entwurf; ein neuer Test ergänzt den
  alten (nicht erreichte Seiten behalten ihr Ergebnis).
- Einordnung (`drive.SeedVerdict`): **hart** = Fehlerseite, Sperrseite, leer, vom Filter gesperrt,
  „Zustimmen oder Abo“ – die Seite taugt für kein Profil. **Weich** = Captcha, kaum Links,
  Rate-Limit, Lesefehler – kann am frischen Test-Profil liegen und wird nur angezeigt.
- `-drop` streicht die hart durchgefallenen Seiten gleich. `draft show` zeigt den Test.
- `draft accept` verlangt einen Test ohne harte Fehler und ohne ungetestete Seiten; `-untested`
  übergeht das bewusst.
- Ein Entwurf surft nie: Mit `-draft` gibt es keine Entdeckung und keine gelernten Suchbegriffe, nur
  den einen Aufruf je Startseite. Die Aufrufe zählen wie jede Test-Sitzung ins Budget.
- Live geprüft am 15.12.2026: Entwurf mit 21 Startseiten in gut einer Minute, 20 ok, 1 weich
  (kaum Links).

## 11. Stand G3 (15.12.2026)

- `persona new` ohne `-offline` erntet gleich nach dem Erzeugen; `sias persona draft harvest <id>`
  wiederholt das (die Eingaben liegen als `<id>.input.json` neben dem Entwurf).
- Ablauf in der Test-Instanz (`sias drive <id> -draft -testinstance -harvest`): jedes Stichwort
  einmal suchen, Stichworte ohne Katalog-Kategorie zusätzlich mit „forum“. Gelesen wird nur die
  Ergebnisseite, kein Treffer wird geöffnet.
- **Quelle:** zuerst die skriptfreie HTML-Seite von DuckDuckGo (`html.duckduckgo.com`, nur für die
  Ernte zugelassen), dann Brave Search. Brave Search lieferte im Test kaum Treffer: die Ergebnisse
  laden per Skript nach, sichtbar waren vor allem Normdaten-Links des Infokastens (wikidata, d-nb …).
- **Auswahl:** nur Treffer, deren Linktext oder Pfad das Stichwort nennt (Wortstamm, 5 Buchstaben);
  ohne Plattformen (Katalog-Liste „neutral“ plus Pinterest, GitHub, IMDb, Wörterbücher …), ohne
  schon vorhandene Seiten, dann die Prüfkette für neue Domains (`discover.CheckChain`: Sperrlisten,
  UT1-Kategorien, Wörter im Hostnamen).
- **Einbau:** Stichwort mit Katalog-Bereich: bis zu 4 Seiten dazu. Stichwort ohne: eigener Bereich
  `fokus` mit bis zu 8 Seiten (mindestens 3, sonst „zu wenig brauchbare Treffer“). Neue Bereiche
  teilen sich den Themenanteil; Alltag und Abschweifung bleiben, wie sie waren.
- Die geernteten Seiten sind ungetestet, bis `draft test` sie aufruft; `accept` verlangt das.
- Live geprüft am 15.12.2026 mit „Grillen, Fotografie, Angeln“: 5 Suchen, 18 neue Seiten (Foto- und
  Angelforen, Grillseiten), Startseiten-Test 44 Seiten, 1 hart durchgefallen und gestrichen.

Offen: verwandte Suchen liefert die HTML-Seite von DuckDuckGo nicht (Brave Search schon, ohne
Treffer); Suchbegriffe kommen daher aus Stichworten und Katalog. Ohne `duckduckgo.com` in den
Suchmaschinen der Persona fällt die Ernte auf Brave Search zurück.

## 12. Stand G4 (16.12.2026)

- Wortliste `internal/generator/sensitive.toml` (Sprachdaten, nicht im Code), deutsch und englisch,
  sechs Themen: Religion, Politik, Gesundheit (Diagnosen), Sexualität und Geschlecht, Waffen, Drogen.
  Gleiche Regeln wie das Wörterbuch (`*` = Wortanfang, sonst ganzes Wort mit Pluralendung).
- Geprüft werden nur deine Stichworte, nicht die Katalog-Bereiche: die harmlose Kategorie
  `gesundheit` (Fitness, Apotheke) löst nichts aus. Mehrdeutige Wörter fehlen bewusst (Messer, Demo,
  Union, Party, Pilze, konvertieren); `TestSensitive` hält harmlose Gegenbeispiele fest.
- Nichts wird gesperrt. `persona new` und `draft show` zeigen die Warnung oben und unten:
  „Diese Persona besucht Seiten zu X. In manchen Ländern kann das dich gefährden statt dich zu
  tarnen.“ Mit `-json` als Liste `sensitive` (Thema, Bezeichnung, Stichworte, Warntext) für die UI.
- `draft accept` lehnt ab, solange nicht `-confirm-sensitive` (Alias `-sensibel-bestaetigt`)
  dabeisteht. Ältere Entwürfe ohne `<id>.input.json` werden über die Bereichsnamen geprüft.
- Die Streuung mit Startwert aus `identity.json` (zweiter Teil von G4) steht seit G1.

- Seit 16.12.2026 prüft der Entwurf auch seine Startseiten über Host und Pfad
  („islamportal.de“, „…/forum/kirchenmusik“): Die Suchernte kann solche Seiten auch zu einem harmlosen
  Stichwort bringen. Katalog- und Länderseiten lösen nichts aus (`TestSensitiveCatalog`, 434 Seiten).
  Im JSON nennt `pages` die betroffenen Seiten.

- Seit 16.12.2026 auch arabische Wörter. Der Abgleich nimmt den Artikel ab („الإسلام“ findet
  „إسلام“, auch „والسياسة“, „للإسلام“) und behandelt Hamza-Formen des Alif, Tā' marbūṭa und Alif
  maqṣūra als gleich. Einzelne Buchstaben als Vorsilbe werden nicht abgetrennt („بدين“, dick, wäre
  sonst „دين“, Religion). Das gilt auch für das Wörterbuch: seit 16.12.2026 hat jede Kategorie
  arabische Wörter („الطبخ“ → kochen, „كرة القدم“ → sport, „البرمجة“ → softwareentwicklung).

Offen: Seiteninhalte werden nicht geprüft, nur Host und Pfad; die arabischen Listen sollte jemand mit
Arabisch als Muttersprache durchsehen.
