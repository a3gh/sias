# sias – Browser-Traffic-Simulator

Erzeugt Web-Traffic mit echtem Brave, der von menschlichem Browsen nicht zu unterscheiden sein soll.
Anforderungen und Design: [PFLICHTENHEFT.md](PFLICHTENHEFT.md) · Personas: [personas/](personas/README.md)

**Stand: Phase P0 (Machbarkeit).** Es läuft noch kein Daemon, der selbstständig Traffic erzeugt.

## Bauen und testen

```sh
go build -o bin/sias ./cmd/sias
go test ./...
```

## Befehle

| Befehl | Zweck |
|--------|-------|
| `sias status` | AN / PAUSIERT / AUS |
| `sias enable` · `sias kill` | Ein- bzw. sofort und dauerhaft ausschalten (beendet alle sias-Prozesse) |
| `sias pause 2h` · `sias resume` | Pausieren |
| `sias mode parallel\|autonom\|gemischt` | Betriebsmodus |
| `sias personas check` | Persona-Dateien prüfen |
| `sias profiles` | Brave-Profile und Persona-Zuordnung |
| `sias calibrate [-days 90]` | Dein Verlauf → nur Verteilungen (Uhrzeiten, Sitzungen, Verweildauer); keine URLs |
| `sias probe fingerprint [-display xvfb\|current]` | S1-Testinstanz von Brave, Netzwerk-Fingerprint abrufen |
| `sias probe compare <echt.json> <test.json>` | Fingerprint deines Brave mit dem der Testinstanz vergleichen |

Zustand und Ergebnisse liegen in `~/.local/state/sias/`.

## Fingerprint-Vergleich (P0)

1. `sias probe fingerprint -display current` – startet eine separate Brave-Instanz (eigenes,
   temporäres Profil), ruft `https://tls.peet.ws/api/all` auf und speichert das Ergebnis.
   Mit installiertem `xvfb` (`sudo apt install xvfb`) läuft das unsichtbar (`-display xvfb`).
2. In **deinem** Brave `https://tls.peet.ws/api/all` öffnen, mit `Strg+S` z. B. als `~/echt.json` speichern.
3. `sias probe compare ~/echt.json ~/.local/state/sias/probe/test-….json`

## Aufbau

```
cmd/sias/            Kommandozeile
internal/state/      Zustand, Kill-Switch
internal/persona/    Laden und Prüfen der Personas
internal/brave/      Brave-Binary, Version, Profile (nur lesend)
internal/calibrate/  Verlaufsauswertung (nur Verteilungen)
internal/probe/      S1-Testaufbau (chromedp) und Fingerprint-Vergleich
personas/            Persona-Dateien (TOML)
```
