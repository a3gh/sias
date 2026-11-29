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
| `sias profile create <id>` | Rausch-Profil für eine Persona anlegen (Brave muss geschlossen sein) |
| `sias bridge install` | Native-Messaging-Host für die Erweiterung registrieren |
| `sias drive <id> [-steps N] [-fast] [-hide]` | Test-Sitzung einer Persona in ihrem Profil (S2) |
| `sias probe fingerprint [-display xvfb\|current]` | S1-Testinstanz von Brave, Netzwerk-Fingerprint abrufen |
| `sias probe compare <echt.json> <test.json>` | Fingerprint deines Brave mit dem der Testinstanz vergleichen |

Zustand und Ergebnisse liegen in `~/.local/state/sias/`.

## Fingerprint-Vergleich (P0)

1. `sias probe fingerprint -display current` – startet eine separate Brave-Instanz (eigenes,
   temporäres Profil), ruft `https://tls.peet.ws/api/all` auf und speichert das Ergebnis.
   Mit installiertem `xvfb` (`sudo apt install xvfb`) läuft das unsichtbar (`-display xvfb`).
2. In **deinem** Brave `https://tls.peet.ws/api/all` öffnen, mit `Strg+S` z. B. als `~/echt.json` speichern.
3. `sias probe compare ~/echt.json ~/.local/state/sias/probe/test-….json`

## Erweiterung (Stufe S2)

Die Erweiterung in `extension/` läuft **nur in den Rausch-Profilen** und tut nichts ohne den sias-Daemon.
Bricht die Verbindung ab (Kill-Switch, Absturz), schließt sie sofort alle Fenster, die sie geöffnet hat.

Einmalig pro Rausch-Profil:
1. `sias bridge install`
2. In Brave ins Profil wechseln (z. B. „Freizeit“) → `brave://extensions` → Entwicklermodus an →
   „Entpackte Erweiterung laden“ → Ordner `extension/` wählen. Erwartete ID: `encejepfeoefekmmfcnpcaejjlhemdnb`.

Test: `sias enable && sias drive jonas -fast -steps 5 -hide`

## Aufbau

```
cmd/sias/            Kommandozeile
internal/state/      Zustand, Kill-Switch
internal/persona/    Laden und Prüfen der Personas
internal/brave/      Brave-Binary, Version, Profile (nur lesend)
internal/calibrate/  Verlaufsauswertung (nur Verteilungen)
internal/probe/      S1-Testaufbau (chromedp) und Fingerprint-Vergleich
internal/bridge/     Native Messaging ⇄ Unix-Socket ⇄ Daemon
internal/drive/      Test-Sitzung einer Persona (Link-Folgen, Scrollen, Verweilen)
internal/wm/         i3: Rausch-Fenster ins Scratchpad
internal/xvfb/       unsichtbares X-Display
extension/           Erweiterung für die Rausch-Profile (Manifest V3)
personas/            Persona-Dateien (TOML)
```
