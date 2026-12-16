# Mitmachen

Danke für dein Interesse. Vorher bitte [THREAT-MODEL.md](THREAT-MODEL.md) lesen: Jede Änderung
wird daran gemessen, ob sie Rauschen leichter oder schwerer von echtem Surfen trennbar macht.

## Grundsätze

- **Echter Browser, keine Nachahmung.** Kein eigener HTTP-Client für Aufrufe der Personas, kein
  Headless-Browser.
- **Keine Eingriffe in die Sitzung des Nutzers.** Keine künstlichen Eingaben auf X-Ebene (XTEST),
  den Mauszeiger nie bewegen, Fenster und Profil des Nutzers nicht anfassen.
- **Safety-Filter und Rate-Limits bleiben.** Keine Werbeklicks, keine Formulare, Logins, Käufe oder
  Downloads ausführbarer Dateien. Änderungen, die einen dieser Grundsätze aufweichen, werden nicht
  übernommen.
- **Daten des Nutzers bleiben lokal.** Auswertungen des Verlaufs speichern Zahlen, keine Adressen
  oder Titel. Nichts geht an Dritte.
- **Was eine Installation auszeichnet, entsteht bei ihr** (OPEN-SOURCE.md 1.2). Keine festen Namen,
  Listen oder Konstanten, die alle Installationen gleich aussehen lassen, ohne Variation je Installation.

## Code

- Go, Version aus `go.mod`. Vor dem Einreichen: `gofmt`, `go vet ./...`, `go test ./...`.
- Tests dürfen weder Brave noch einen X-Server brauchen und keine Dateien des Rechners lesen
  (Zustand über `XDG_STATE_HOME` usw. in ein Testverzeichnis umleiten).
- Kommentare, Bezeichner, Konfigurationsschlüssel und Befehlsnamen auf Englisch; deutsche Namen nur
  als Alias. Ausgaben und Doku sind derzeit deutsch.
- Werte, die das Verhalten bestimmen, gehören nach `internal/defaults` (einmal, mit Begründung);
  sichtbares Verhalten wird je Installation über `internal/behavior` gezogen.
- Jede Änderung an der Erweiterung (`extension/`) braucht eine neue Build-Nummer.
- Testsitzungen nur in der Test-Instanz (`sias drive <persona> -testinstance`), nie im eigenen Brave.

## Sicherheitslücken

Nicht als Issue, sondern vertraulich: [SECURITY.md](SECURITY.md).
