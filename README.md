# sias – Rauschen im eigenen Browser

sias lässt in deinem eigenen Brave erfundene Menschen surfen, die „Personas“. Jede surft in einem
eigenen Brave-Profil, zu Zeiten, die zu deinem eigenen Surfen passen, und so, wie Menschen surfen:
suchen, lesen, scrollen, Links folgen, Tabs öffnen, abbrechen. Wer deinen Verkehr oder deinen Rechner
auswertet, soll dein echtes Surfen nicht mehr sauber vom Rauschen trennen können.

sias versteckt nichts und verschlüsselt nichts. Es überlagert. Es ersetzt weder VPN noch Tor und
schützt nicht vor jemandem, der deinen Rechner mit Root-Rechten kontrolliert.

**Vor dem Einsatz lesen:** [THREAT-MODEL.md](THREAT-MODEL.md) – wovor sias schützen soll, wovor nicht
und welche Spuren es selbst hinterlässt. Schwachstellen bitte vertraulich melden:
[SECURITY.md](SECURITY.md).

## Für wen

- Du nutzt Linux mit **X11 und i3** und surfst mit **Brave**.
- Du willst, dass Internetanbieter, DNS-Resolver, Tracker oder Schadsoftware mit deinen Rechten aus
  deinem Verlauf kein klares Bild von dir bekommen.
- Du kommst mit der Kommandozeile zurecht. Eine grafische Oberfläche ist geplant; dafür kann jeder
  Befehl mit `-json` maschinenlesbar antworten.

**Noch nicht unterstützt:** Wayland und Sway, andere Fenstermanager, KDE und GNOME, andere Browser.
Die Stellen dafür sind im Code getrennt (`internal/wm`, `internal/activity`), es fehlen die Adapter.

## Grenzen

- **Grenze der Erweiterung:** Getippte Adressen, Lesezeichen-Klicks und Suchen aus der Adressleiste
  kann keine Erweiterung erzeugen. Wer die Übergangsarten im Verlauf eines Rausch-Profils mit deinem
  vergleicht, sieht einen Unterschied.
- **Der Code ist öffentlich.** Damit nicht jede Installation gleich aussieht, zieht sias bei der
  Einrichtung eine eigene Identität: Name und Schlüssel der Erweiterung, Name des Programms, des
  Dienstes und der Ordner, Größe des virtuellen Monitors, Verhaltenswerte. Wer gezielt nach sias
  sucht, findet es trotzdem (THREAT-MODEL.md).
- **Datenvolumen:** Das Rauschen verbraucht Volumen (Grenzen einstellbar) und läuft nur, während dein
  Rechner läuft. sias startet Brave nie selbst.
- **Inhalte:** Ein Safety-Filter sperrt Illegales, Schadseiten und Erwachseneninhalte. Was die
  Personas aufrufen, kommt trotzdem aus deinem Brave und über deine Leitung.

## Voraussetzungen

- Linux mit systemd (User-Dienste), X11, i3, `xrandr`
- Brave, mit einem eigenen Profil je Persona
- Go ab 1.27 zum Bauen

## Bauen und testen

```sh
go build -o bin/sias ./cmd/sias
go test ./...
```

Die Tests brauchen weder Brave noch einen X-Server und lesen keine Dateien deines Rechners.

## Einrichtung

`sias setup` zeigt alle Schritte mit Stand und dem, was fehlt. `sias setup run <schritt>` erledigt
einen automatischen Schritt; für die übrigen steht die Anleitung dabei. Ohne `run` ändert `setup`
nichts. Die Reihenfolge:

1. **Identität** (`sias setup run identity`): Schlüssel und ID der Erweiterung, ihr Name, der Name
   des Native-Messaging-Hosts und der Name der Installation werden zufällig gezogen. Einen eigenen
   Namen für die Erweiterung wählst du vorher mit `sias setup name "<Name>"`.
2. **Installation** (`sias move -apply`): Programm, Erweiterung und Personas wandern unter dem Namen
   der Installation nach `~/.local/lib/<name>`, `~/.local/share/<name>` und `~/.local/state/<name>`.
   Ein Ordner oder Prozess namens „sias“ entsteht dabei nicht. Ohne `-apply` ist es ein Probelauf;
   `-undo` macht es rückgängig.
3. **Native Messaging** (`sias setup run bridge`): Brave darf das Programm starten, wenn die
   Erweiterung es ruft.
4. **Rausch-Profile:** Für jede aktive Persona ein eigenes Brave-Profil, Name wie in der
   Persona-Datei (`sias profile create <id>`, Brave muss dafür geschlossen sein).
5. **Erweiterung laden** (siehe [Erweiterung](#erweiterung)).
6. **Rausch-Fenster verstecken** (siehe [Rausch-Fenster](#rausch-fenster)).
7. **Kalibrierung** (`sias calibrate`): sias wertet den Verlauf deines eigenen Profils aus, aber nur
   als Verteilungen (wann, wie lange, wie viele Tabs), nie Adressen. Daraus entsteht der Zeitplan.
8. **Sperrlisten** (`sias blocklists update`) und **Dienst** (`sias service install`).

Zum Schluss muss `sias selftest` „Alles bereit“ melden.

### Erweiterung

Die Erweiterung läuft **nur in den Rausch-Profilen** und tut nichts ohne den Dienst. Bricht die
Verbindung ab, schließt sie sofort alle Fenster, die sie geöffnet hat.

In jedem Rausch-Profil einmal: `brave://extensions` → Entwicklermodus an → „Entpackte Erweiterung
laden“ → den Ordner `~/.local/share/<name>/extension` wählen. Die erwartete ID nennt
`sias selftest`. Fehlt die Erweiterung, sagt `sias selftest` auch, warum: anderes Profil,
ausgeschaltet, eine alte Erweiterung aus einem gelöschten Ordner, oder Brave hat noch nicht
gespeichert.

Neue Fassungen lädt der Dienst bei der nächsten Sitzung selbst neu.

### Rausch-Fenster

Die Rausch-Fenster sollen für Websites sichtbar sein (sonst drosselt Brave sie, und Seiten sehen
„hidden“), aber nicht vor deinen Augen. Dafür legt der Dienst einen **virtuellen Monitor** rechts neben
deinen echten an. Am rechten Rand setzt er eine Zeigerbarriere, damit die Maus nicht hineinwandert,
und fremde Fenster, die dort landen, holt er zurück. Ändern sich deine Monitore, rückt er den
virtuellen Monitor nach. Den Mauszeiger bewegt sias nie.

Damit die Fenster beim Öffnen nicht kurz aufblitzen, braucht i3 eine Regel. `sias setup` zeigt die
genauen Zeilen für deine Installation; sie haben diese Form:

```
for_window [class="Brave-browser" title="^<Name der Erweiterung>"] move scratchpad
no_focus [class="Brave-browser" title="^<Name der Erweiterung>"]
exec --no-startup-id systemctl --user import-environment DISPLAY XAUTHORITY && systemctl --user start <name>.service
```

Beschränke außerdem die i3-Bar auf deine echten Ausgänge, sonst landen Bar und Tray auf dem
unsichtbaren Monitor:

```
bar {
        …
        output <ausgang>
        tray_output <ausgang>
}
```

## Bedienung

```
sias status                 AN / PAUSIERT / AUS und Zustand des Dienstes
sias enable                 einschalten
sias pause 2h               pausieren (30m, 2h, …); sias resume hebt die Pause auf
sias kill                   sofort alles beenden und dauerhaft ausschalten
sias plan                   Vorschau, wann sias surfen würde
sias selftest               prüfen, ob alles bereit ist
sias config                 Einstellungen ansehen und ändern (config set <schlüssel> <wert>)
sias traces                 zeigen, was ein Programm mit deinen Rechten von sias sieht
sias help                   alle Befehle
```

**Betriebsmodi** (`sias mode`): `parallel` surft nur, während du selbst aktiv bist; `mixed`
(Standard) surft dann häufiger; `autonomous` folgt nur dem Zeitplan. Laufende Sitzungen enden bei
Bildschirmsperre, Videocall, Vollbild, hoher Last oder niedrigem Akku.

**Testen ohne Risiko:** `sias drive <persona> -testinstance -virt` fährt eine Sitzung in einem
eigenen Brave mit eigenem Datenordner. Dein Brave, deine Tabs und Anmeldungen bleiben unberührt.

## Personas

Eine Persona ist eine TOML-Datei: Sprachen, Themen mit Gewichten, Startseiten, Suchbegriffe,
Filterregeln. Von den Startseiten aus entdeckt sie selbstständig weitere Seiten. Format und
Anleitung: [PERSONAS.md](PERSONAS.md), Beispiele in `testdata/personas/`. Aufbau und Begründungen:
[DESIGN.md](DESIGN.md).

**Baue Personas, die zu deinem Umfeld passen,** und übernimm keine fremden: Rauschen tarnt nur, wenn
es zu Sprache, Land und Themen deines Haushalts passt. `sias basis` erzeugt aus den Themen deines
Verlaufs (nur Kategorie-Anteile) eine Persona, deren Seiten aus dem mitgelieferten Katalog kommen.

## Deinstallation

```sh
sias kill
sias service uninstall
```

Danach in jedem Rausch-Profil die Erweiterung entfernen und die i3-Zeilen löschen. Die Ordner
`~/.local/{lib,share,state}/<name>` und `~/.config/<name>` kannst du löschen; die Rausch-Profile
entfernst du in Brave.

## Aufbau

```
cmd/sias/             Kommandozeile
internal/daemon/      Dauerbetrieb, Wahl der Persona
internal/schedule/    Zeitmodell aus der Kalibrierung
internal/drive/       eine Sitzung: Suche, Lesen, Scrollen, Links, Tabs
internal/bridge/      Native Messaging zwischen Erweiterung und Dienst
internal/identity/    Identität der Installation
internal/behavior/    Verhaltenswerte je Installation
internal/defaults/    Startwerte des Verhaltens an einer Stelle
internal/config/      Konfigurationsdatei
internal/safety/      Safety-Filter
internal/guard/       Ressourcen-Wächter (Videocall, Vollbild, Last, Akku)
internal/wm/          Fenstermanager-Adapter (i3) und virtueller Monitor (X11)
internal/activity/    Leerlauf und Sperrbildschirm
internal/calibrate/   Verlaufsauswertung (nur Verteilungen)
internal/publiccheck/ Spurentest für den öffentlichen Baum
extension/            Erweiterung für die Rausch-Profile (Manifest V3)
testdata/             Testdaten, darunter Beispiel-Personas
```

Mitmachen: [CONTRIBUTING.md](CONTRIBUTING.md) · Lizenz: gemeinfrei ([LICENSE](LICENSE), Unlicense)
