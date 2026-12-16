# sias – Browser-Traffic-Simulator

Erzeugt Web-Traffic mit echtem Brave, der von menschlichem Browsen nicht zu unterscheiden sein soll.
Anforderungen und Design: [PFLICHTENHEFT.md](PFLICHTENHEFT.md) · Personas: [personas/](personas/README.md) · Weg zum Open-Source-Projekt: [OPEN-SOURCE.md](OPEN-SOURCE.md)

**Was sias schützt und was nicht:** [THREAT-MODEL.md](THREAT-MODEL.md) – bitte vor dem Einsatz lesen.
Schwachstellen vertraulich melden: [SECURITY.md](SECURITY.md).

**Messwerte:** Zahlen mit „beim Entwickler“ und Datum stammen vom Rechner und Verlauf des Entwicklers.
Sie begründen Vorgaben und zeigen, wie gut sias trifft, gelten aber nicht allgemein. sias rechnet
mit den Werten der eigenen Installation: `sias calibrate` misst deinen Verlauf, `sias sessions`
und `sias captchas` vergleichen sias mit dir. Beispiele wie Ausgangsnamen (`HDMI-A-0`) oder
Profilnamen („Freizeit“) sind ebenfalls die des Entwicklers.

**Stand 08.12.2026: P1–P3 umgesetzt, P4 (Validierung) läuft.** Ein Daemon surft als
systemd-User-Dienst (`reading-helper.service`) nach deinem kalibrierten Tagesprofil mit der Persona
Jonas im Rausch-Profil „Freizeit“. Einen 24-h-Dauertest gibt es nicht: Der Rechner ist nachts aus
(Entscheidung 08.12.2026).

## Bauen und testen

```sh
go build -o bin/sias ./cmd/sias
go test ./...
```

Die Tests brauchen weder Brave noch einen X-Server und lesen keine Dateien deines Rechners. Die CI
(`.github/workflows/ci.yml`) prüft `gofmt`, `go vet` und `go test` und baut für amd64 und arm64.

## Befehle

| Befehl | Zweck |
|--------|-------|
| `sias status [-json]` | AN / PAUSIERT / AUS, Zustand des Dienstes |
| `sias selftest [-json]` (auch `sias doctor`) | Prüft, ob alles bereit ist: Dienst-Programm auf dem Stand des Repos (sonst neu bauen), Konfiguration, Native-Messaging-Host, in den Rausch-Profilen geladenes Erweiterungsskript und stehen gebliebene Popup-Ausnahmen, aktive Personas, i3-Regel, Kalibrierung, Sperrlisten |
| `sias enable` · `sias kill` | Einschalten (startet den Dienst) bzw. sofort und dauerhaft ausschalten (beendet alle sias-Prozesse) |
| `sias pause 2h` · `sias resume` | Pausieren |
| `sias persona [use <id> \| mix <id>=<gewicht> …]` | Aktive Persona bzw. Mischung anzeigen/setzen (ab der nächsten Sitzung), mit Bereitschaft jeder Persona |
| `sias inspect [id]` | Pausieren und das Rausch-Profil sichtbar mit dem Verlauf öffnen; danach `sias resume` |
| `sias mode parallel\|autonom\|gemischt [2h \| bis 18:00]` | Betriebsmodus, dauerhaft oder befristet (F-S1; danach gilt wieder der vorige) |
| `sias personas [check] [-json]` | Persona-Dateien auflisten bzw. prüfen |
| `sias profiles [-json]` | Brave-Profile und Persona-Zuordnung |
| `sias profiles real <Ordner\|auto>` | Dein echtes Profil festlegen, aus dem sias kalibriert und Einstellungen übernimmt (Vorgabe `Default`; steht als `browser.real_profile` in der Konfiguration) |
| `sias setup [-json] [run <schritt> \| name <name> [beschreibung]]` | Einrichtung Schritt für Schritt (siehe [Einrichtung und Identität](#einrichtung-und-identität)) |
| `sias config [-json] [check \| set <schlüssel> <wert> \| unset <schlüssel> \| reset \| template \| path]` | Einstellungen anzeigen und ändern (siehe [Konfiguration](#konfiguration)) |
| `sias blocklists [update\|check]` | Sperrlisten (Malware/Phishing, UT1-Kategorien) laden bzw. alle Startseiten offline dagegen prüfen |
| `sias discovery [an\|aus\|pruefen\|zeigen <id>]` | Entdeckung neuer Domains und Suchbegriffe (Standard aus): Status, Schalter, Offline-Prüfung, gefundene Domains und gelernte Begriffe einer Persona (auch `sias discoveries <id>`) |
| `sias calibrate [-days 90]` | Dein Verlauf → nur Verteilungen (Uhrzeiten, Sitzungen, Verweildauer); keine URLs |
| `sias basis [-days 90] [-unknown N]` | Basis-Persona aus deinen Themen erzeugen (F-P5); `-unknown` zeigt nur an, welche deiner Seiten der Katalog nicht kennt |
| `sias profile create <id>` | Rausch-Profil für eine Persona anlegen (Brave muss geschlossen sein) |
| `sias bridge install` | Native-Messaging-Host für die Erweiterung registrieren |
| `sias drive <id> [-steps N] [-minutes M] [-fast] [-virt] [-search] [-omnibox an\|aus] [-start seite]` | Test-Sitzung einer Persona in ihrem Profil (S2), zeigt alle URLs |
| `sias plan [-days 7] [-mode M]` | Vorschau, wann der Scheduler surfen würde |
| `sias behavior [-json]` | Verhaltenswerte dieser Installation (Tabs, Linkwahl, Tippen …), je Installation aus `identity.json` gezogen; ohne eigene Identität die Standardwerte |
| `sias service install [-persona jonas]` · `uninstall` | systemd-User-Dienst einrichten/entfernen |
| `sias metrics [-days 30]` | Abnahme 10.5: Datenvolumen und Arbeitsspeicher aus den Stichproben des Dienstes |
| `sias corpus [-samples 40]` | Abnahme 10.6: gesperrte Kategorien gegen den Filter aller Personas (offline) |
| `sias pagetime [-days 7]` | Je echter Sitzung: geplante gegen tatsächliche Lesezeit, Laden, Einlesen, Cookie-Banner, Video, Spiele, Pausen; Seiten, auf denen eine Sitzung abbrach (nur Zahlen) |
| `sias sessions [-since DATUM] [-days 90] [-test]` | Jede Rausch-Sitzung seit der letzten Verhaltensänderung (`lastChange` in `cmd/sias/sessions.go`) neben deinen Werten: Seiten, Abstände, Pausen, Lesezeit, neue Tabs, Suchen, Maps (nur lesend, nur Zahlen) |
| `sias move [-apply] [-name <name>] [-undo]` | Auf den eigenen Namen der Installation umziehen bzw. danach aktualisieren (ohne `-apply` Probelauf; Name aus dem Erweiterungsnamen, sonst `-name`) |
| `sias virt setup\|remove` | Virtuellen Monitor mit eigenem Workspace anlegen/entfernen (der Daemon macht das selbst, solange er läuft). Namen folgen dem Installationsnamen (`lesezeichen-plus` → `lp-4`/`lp`); ältere Installationen: `rh-virt`/`rh` |
| `sias run [-persona jonas] [-v] [-debug]` | Der Daemon selbst (startet der Dienst) |
| `sias probe fingerprint [-display xvfb\|current]` | S1-Testinstanz von Brave, Netzwerk-Fingerprint abrufen |
| `sias probe compare <echt.json> <test.json>` | Fingerprint deines Brave mit dem der Testinstanz vergleichen |

Zustand und Ergebnisse liegen in `~/.local/state/sias/`.

**Für Programme (`-json`):** `status`, `enable`, `kill`, `pause`, `resume`, `mode`, `persona` (auch
`use`/`mix`), `personas`, `profiles`, `discovery` (auch `on`/`off`/`check`/`show`), `selftest`
(`doctor`), `setup`, `config`, `plan`, `blocklists`, `service`, `basis`, `calibrate`, `profile create`, `move` und die
Auswertungen `sessions`, `pagetime`, `captchas`, `metrics`, `traces` geben mit `-json` dasselbe maschinenlesbar aus (Auswertungen: nur Zahlen, Anteile 0–1,
`null` wo nichts zu zählen ist): englische, stabile
Schlüssel, Modi als `parallel`/`autonomous`/`mixed`, Zeiten in RFC 3339, Dienst-Aktivität als
`waiting`/`session`, Persona-Wahl als `mix`/`single`/`default` mit Anteilen 0–1. Fehler: Exit-Code
1, Meldung auf stderr. `enable`, `pause`, `resume` und `mode` antworten mit dem neuen Status, `kill`
mit der Zahl beendeter Prozesse. Grundlage für eine spätere grafische Oberfläche (OPEN-SOURCE.md Kapitel 4).

## Einrichtung und Identität

`sias setup` zeigt die Einrichtung als Liste von Schritten, jeweils mit Stand und dem, was fehlt:
Identität, Name der Erweiterung (empfohlen, überspringbar), Brave, Native Messaging, Erweiterung bereitlegen, Rausch-Profil mit Erweiterung je
aktiver Persona, Fensterregel (i3), Kalibrierung, Sperrlisten, Dienst. `sias setup run <schritt>`
erledigt einen automatischen Schritt; für die übrigen (Erweiterung in Brave laden, i3-Regel) steht
die Anleitung dabei. Ohne `run` ändert `setup` nichts. `-json` liefert die Liste für Programme.

**Identität (OPEN-SOURCE.md 1.2):** Erweiterungsschlüssel und damit Erweiterungs-ID, Name der
Erweiterung (zugleich Fenstertitel der Startseite und Titel in der i3-Regel), Beschreibung und Name
des Native-Messaging-Hosts. Sie steht in `identity.json` im Zustandsordner. Eine neue Installation
erzeugt mit `sias setup run identity` eine eigene (der private Schlüssel wird nicht gebraucht und
nicht gespeichert); `sias move -apply` und `setup run extension` schreiben die Erweiterung dann mit
diesen Werten. Ohne `identity.json` gilt die bisherige Identität („Reading Helper“,
`encejepfeoefekmmfcnpcaejjlhemdnb`, `local.reading.helper`), bestehende Installationen bleiben
also unverändert. Eine vorhandene Identität überschreibt sias nie: Ein Wechsel hieße für Brave eine
neue Erweiterung.

Den Namen zieht sias aus einer Liste im Quelltext; besser ist ein eigener:
`sias setup name "Lesezeichen Plus" ["Beschreibung"]`. Erlaubt sind 3–45 Zeichen aus Buchstaben
(auch Umlaute), Ziffern, einzelnen Leerzeichen und `- ' . , : !`; „Reading Helper“ nicht. Schlüssel,
ID und Host-Name bleiben. Das geht nur, solange Brave die Erweiterung noch nicht geladen hat; danach
`setup run extension` und die i3-Regel mit dem neuen Titel (zeigt `sias setup`, Sonderzeichen wie
`.` maskiert).

## Konfiguration

Einstellungen, die du wählst, stehen in `~/.config/<name>/config.toml` (`<name>` ist `sias`, nach
`sias move` der Name der Installation, bei älteren Installationen `reading-helper`; `sias config path` zeigt den Ort, `$SIAS_CONFIG` ersetzt ihn). Die
Datei ist optional: Fehlt sie oder eine Zeile, gilt der Standardwert. Ein Editor ist nicht nötig:

```
sias config                              alle Einstellungen mit Wert, Herkunft und Erklärung
sias config set budget.day_mb 5000       einen Wert setzen (wird vorher geprüft)
sias config unset budget.day_mb          zurück zum Standard
sias config check                        Datei prüfen
sias config reset                        Datei beiseitelegen (Sicherung), alles auf Standard
sias config template                     kommentierte Vorlage mit allen Schlüsseln ausgeben
sias config -json [set …]                dasselbe maschinenlesbar, für Programme und eine spätere Oberfläche
```

| Schlüssel | Standard | Bedeutung |
|-----------|----------|-----------|
| `browser.binary` | im Suchpfad | Brave-Programm (`$SIAS_BRAVE` hat Vorrang) |
| `browser.data_dir` | `~/.config/BraveSoftware/Brave-Browser` | Datenordner von Brave (`$SIAS_BRAVE_DATA` hat Vorrang) |
| `browser.real_profile` | `Default` | Dein eigenes Profil (`sias profiles real`) |
| `budget.day_mb` · `budget.month_mb` | 10240 · 204800 | Datenvolumen des Rauschens |
| `guard.min_battery` | 30 | Akkustand in Prozent, unter dem im Akkubetrieb keine Sitzungen laufen |
| `guard.battery_factor` | 0.5 | Anteil der Sitzungen im Akkubetrieb |
| `guard.load_per_cpu` | 0.85 | 5-Minuten-Last je Kern, ab der sias pausiert |
| `display.virtual_size` | je Installation | Größe des virtuellen Monitors der Rausch-Fenster (`BreitexHöhe`), sonst aus einer Liste üblicher Auflösungen je Installation gezogen; ältere Installationen 1366x768. Gilt beim nächsten Anlegen des Monitors |
| `input.keyboard` | auto | Tastaturlayout für die Tippfehler der Personas (Nachbartasten): `auto` liest `setxkbmap -query` (erstes Layout; ohne X oder Ergebnis QWERTZ), sonst `qwertz`, `qwerty`, `azerty` |

`set` ändert nur die eine Zeile, Kommentare bleiben. Unbekannte Schlüssel und Werte außerhalb des
erlaubten Bereichs sind Fehler; solange die Datei fehlerhaft ist, startet der Dienst keine Sitzungen
(`sias status` und `sias selftest` sagen das; `sias config reset` hilft ohne Editor heraus). Der Dienst liest die Datei vor jeder Sitzung neu.
Ein echtes Profil oder Budget, das vor dem 14.12.2026 in `state.json` stand, gilt weiter, bis die
Datei es setzt. Ein-/Ausschalten, Pause und Modus bleiben Laufzeitschalter in `state.json`.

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

Test: `sias enable && sias drive jonas -fast -steps 5 -virt`

### Test-Instanz

`sias drive <persona> -testinstance -startpages` ruft jede Startseite der Persona einmal auf und
meldet: ok, Fehlerseite (nicht erreichbar, nur HTTP, Weiterleitung außerhalb der Positivliste),
Sperrseite, Captcha, Weiterleitung auf einen anderen Host oder kaum Links (Einwilligungsseite?).
Nur in der Test-Instanz: Die schnelle Aufruf-Folge passt nicht zu deinem Brave. Sperren und
Captchas können dort am frischen Profil liegen; Reddit etwa sperrte die Test-Instanz am
07.12.2026, in deinem Brave funktioniert es.

Testsitzungen besser in einem eigenen Brave mit eigenem Datenordner
(`~/.local/state/sias/test-brave`): Ein Absturz oder Fehler trifft dann nie dein Brave, deine
Tabs oder Anmeldungen (am 07.12.2026 stürzte bei einem Test mit `-virt` das ganze Brave ab).
```
sias testinstance setup          # einmalig: Datenordner, Native-Messaging-Host
sias drive jonas -testinstance -fast -steps 10
```
Die Test-Instanz lädt die Erweiterung bei jedem Start aus einer eigenen Kopie des Ordners
`extension/` (per `--load-extension`, nichts von Hand). Vor jeder Testsitzung beendet sias eine
noch laufende Test-Instanz und startet sie frisch: Eine so geladene Erweiterung meldet sich nach
dem Neuladen nicht wieder. Dabei löscht sias Sitzung und Service-Worker-Cache des Testprofils
(sonst stellt Brave alte Fenster wieder her oder startet alten Erweiterungscode), und die Kopie
bekommt eine eigene Versionsnummer. Persona-Einstellungen (Sprachen, Fingerprint-Schutz) hat die
Test-Instanz nicht; sie dient dem Testen der Abläufe, nicht dem Rauschen.

## Daemon (P1)

Voraussetzungen: `sias calibrate` (Zeitmodell), Rausch-Profil „Freizeit“ mit Erweiterung (oben),
i3-Regel für Rausch-Fenster, virtueller Monitor.

```sh
sias service install                 # Unit nach ~/.config/systemd/user/sias.service (nach dem Umzug reading-helper.service)
sias plan                            # Vorschau des Zeitplans aus deiner Kalibrierung
sias enable                          # einschalten, Dienst startet
sias kill                            # alles aus, kein Neustart bis 'sias enable'
```

Start beim Anmelden – Zeile für `~/.config/i3/config`:
`exec --no-startup-id systemctl --user import-environment DISPLAY XAUTHORITY && systemctl --user start sias.service`.

**Virtueller Monitor:** Der Daemon legt `rh-virt` beim Start an und entfernt ihn beim Beenden
(auch `sias kill` räumt ihn ab). Er liegt rechts neben den echten Monitoren, die X-Bildfläche wird
dafür breiter. Damit Maus und eigene Fenster dort nicht landen (15.12.2026: GIMP und ein Terminal
öffneten unsichtbar auf `rh`, weil der Zeiger über den rechten Rand gewandert war und i3 den Fokus
der Maus folgen ließ), setzt der Daemon eine Zeigerbarriere (XFixes) am rechten Rand der echten
Monitore. Zusätzlich holt er alle 2 s Fenster anderer Programme von `rh` auf deinen sichtbaren
Workspace zurück (Journal: „fremde(s) Fenster … zurückgeholt“). Den Mauszeiger bewegt sias nie; ist er
doch im Bereich, steht das nur im Journal, nach links lässt die Barriere ihn durch. Ändern sich die
Monitore, wandert die Barriere mit; reicht ein echter Monitor in den Bereich, entfällt sie. Brave-Fenster bleiben dort, weil sich Rausch-Fenster und eigene Brave-Fenster an
dieser Stelle nicht unterscheiden lassen. `sias drive -virt` ohne laufenden Dienst macht dasselbe,
`sias virt setup` allein nicht. Die i3-Bar muss auf die echten Ausgänge beschränkt sein, sonst
landen Bar und Tray auf dem unsichtbaren Monitor (besonders, wenn der primäre Ausgang abgeschaltet ist):

```
bar {
        …
        output HDMI-A-0
        output eDP
        tray_output HDMI-A-0
        tray_output eDP
}
```
Ist sias AUS, beendet sich der Daemon sofort von selbst (`Restart=no`, F-U2).

**Ablauf:** Der Daemon wacht nach exponentiell verteilten Pausen auf und beginnt mit der
Wahrscheinlichkeit „Sitzungsrate jetzt / Höchstrate“ eine Sitzung (inhomogener Poisson-Prozess
aus deinem Wochenprofil, geglättet über ±1 h; keine festen Takte, keine vollen Minuten).
**Rate je Betriebsstunde** (seit 13.12.2026): Aus der Bootliste des Journals (`internal/uptime`)
kennt sias, wann dein Rechner in den 90 Tagen lief; je Wochentag und Stunde ist die Rate deine Zahl
an Sitzungsstarts (an diesem Rechner, ohne Sync) geteilt durch die Laufzeit, zur Gesamtrate hin
geglättet. Beim Entwickler (13.12.2026) 0,61 Sitzungen je Betriebsstunde, in Sitzungen 51 % der Laufzeit. Vorher verteilte
das Wochenprofil deine Sitzungen auf alle Stunden, in denen du je gesurft hast – bei wenigen Stunden
Laufzeit am Tag kam sias so auf halb so viele Sitzungen wie der Entwickler (11 gegen 24 vom 8. bis 13.12.2026).
Ohne Bootliste oder unter 20 h Laufzeit gilt wieder das Wochenprofil.
Sitzungsdauer: gezogen durch die Quantile deiner Sitzungsdauern (3–150 min). Modi:
`autonom` folgt nur der Rate, `gemischt` (Standard) surft während deiner Aktivität häufiger,
`parallel` beginnt nur, solange du aktiv bist (X11-Leerlauf < 5 min, Bildschirm nicht gesperrt), und
gleicht das mit 1/Anteil deiner Surfzeit aus (beim Entwickler knapp 2×). Eine laufende Sitzung endet bei
Sperre sofort, ohne Eingabe aber erst nach 15 min: Wer liest oder ein Video sieht, tippt minutenlang
nichts (mit 5 min endeten Sitzungen beim Entwickler im Median nach 15 statt nach geplanten 31 min, 13.12.2026).
Läuft Brave nicht oder fehlt der virtuelle Monitor, fällt die Sitzung aus – sias startet Brave nie
selbst. Nur eine Sitzung gleichzeitig (Sperre, auch gegen `sias drive`).

**Ressourcen-Wächter (`internal/guard`):** Keine neue Sitzung, laufende wird beendet bei
Videocall (ein Mikrofon nimmt auf, `/proc/asound`), Vollbild (fokussiertes Fenster, i3), hoher
Last (5-min-Last > 0,85 je CPU) und Akku unter 30 %. Im Akkubetrieb halb so viele Sitzungen.
Die Schwellen sind einstellbar (`guard.*`, [Konfiguration](#konfiguration)).
**Bandbreite (7.1):** Vor jeder Sitzung prüft der Daemon das Budget (Standard 10 GB/Tag,
200 GB/Monat; `budget.day_mb`/`budget.month_mb` in der [Konfiguration](#konfiguration)) und misst 10 s lang die
Empfangsrate – über 4 MB/s (großer Download) entfällt die Sitzung. Während der Sitzung pingt er alle
20–40 s den Router (Median aus 3 Pings); liegt die Latenz zweimal hintereinander deutlich über dem
Wert von vor der Sitzung, endet sie. Nur Verhalten, keine Paketdrosselung. Das Volumen ist
geschätzt (3 MB je Seite, Video nach Zuschauzeit, `usage.json`, nur Zahlen). Ob
deine Ladezeiten um höchstens 10–20 % leiden, zeigt erst der Langzeittest.

**Startprofil (3.3):** Sobald Brave beendet ist, setzt der Daemon in `Local State` das zuletzt
genutzte Profil auf deins zurück und streicht die Rausch-Profile aus den wiederherzustellenden
Profilen – sonst öffnete Brave beim nächsten Start „Freizeit“. Auch `sias kill` und `sias profiles`
tun das, wenn Brave nicht läuft.

**Gleiche Einstellungen (F-B5/F-B7):** Bei beendetem Brave übernimmt der Daemon (und
`sias profiles`/`sias status`) die netzrelevanten Einstellungen deines Profils in die
Rausch-Profile: De-AMP, Debounce, Cookie-Modus, globale Shields-Stufen (Tracker/Werbung,
Fingerprinting, HTTPS – Brave speichert sie als Wildcard-Ausnahmen `*,*`), Do-Not-Track, WebRTC,
Vorschläge u. a. (Liste: `brave.SyncKeys`). **Sprachen** (`intl.accept_languages`,
`intl.selected_languages`) kommen dagegen aus der Persona (`accept_language`, F-P7), z. B. Rana
`ar,de-DE,de,en` – sie bestimmen den `Accept-Language`-Header des Profils. Erweiterungen kann sias nicht installieren –
fehlende werden in `sias profiles` gemeldet. DNS/DoH steht in Brave in `Local State` und gilt für
alle Profile gemeinsam, ist also automatisch gleich. Pro-Seite-Ausnahmen (Shields aus für eine
Seite) werden nicht übernommen.

**Neukalibrierung (F-K3):** Ist `calibration.json` älter als 7 Tage, wertet der Daemon deinen
Verlauf (Profil `Default`, 90 Tage) neu aus.

**Was aus der Kalibrierung kommt:** wann (Wochenprofil, Sitzungen/Tag) und wie lange
(Sitzungsdauer), dazu die Anteile Suche und getippter Einstieg sowie wie oft du Links in einem
neuen Tab öffnest (siehe Tabs). Verweildauer und Abstände im
Verlauf sind durch Tabs, Weiterleitungen und Reloads verzerrt (Median 2–4 s) und werden nicht
übernommen. Stattdessen zählt seit 12.12.2026 die **Lesezeit**: Brave merkt sich je Besuch, wie lange
die Seite wirklich vorn war. Daraus kommen Median und Streuung (Log-Normal) je Seitentyp (F-N2); beim
Entwickler (12.12.2026) 6,4 s auf Ergebnisseiten, 22,5 s auf Startseiten, 9 s auf übrigen Seiten. Artikel, Threads und
Buchseiten (tiefer Pfad, sprechender Titel) liest die Persona etwas länger als andere (1,1 gegen 0,9),
wie der Entwickler (tiefe Seiten 1,2-mal so lange vorn). Das Scrollen ist
eingerechnet. Dazu kommen **Pausen**: Beim Entwickler vergehen vor 12 % der neuen Seiten mehr als 2 Minuten
(Median 4,5 min), im Mittel kommen deshalb nur 0,6 neue Seiten pro Minute. Die Persona macht nach 9 % der
Seiten eine solche Pause (2–20 min, höchstens bis zum Sitzungsende); der Rest steckt schon in langen
Lesezeiten. Unter 50 Seiten je Typ gelten die alten Vorgaben: Median 9 s, 15 s, 25 s (Artikel 35 s).
**Ansichten** (13.12.2026): Wechselt eine Web-App nur die Ansicht (neue Adresse, kein neues Laden),
rechnet Brave deren Zeit dem ersten Besuch zu. Mit einer vollen Lesezeit je Ansicht kamen Seiten mit
Ansichten bei sias auf 58 s, beim Entwickler auf 18 s. Die Erweiterung meldet deshalb das Dokument der Seite
(`performance.timeOrigin`); ist es dasselbe wie zuvor im Tab, verweilt die Persona nur so lange wie
du auf einer Ansicht (Abstand zwischen zwei Ansichten ab 1 s, beim Entwickler Median 4 s). Kürzere Abstände
sind Adressänderungen per Skript. Die Lesezeit der Seiten bleibt die ganze Vordergrundzeit: Viele
Seiten ändern ihre Adresse nach Sekunden von selbst, bis zur ersten Ansicht gemessen fiele die
Startseite beim Entwickler von 22 s auf 7 s.
Die Lesezeit läuft ab dem Erscheinen der Seite (Laden zählt mit, höchstens 8 s); wer schnell
weiterklickt, scrollt nicht. Fehlt noch Mindestabstand beim selben Host (4 s), wartet die Persona genau
den Rest. Auch das **Suchverhalten** kommt aus deinem Verlauf: wie oft gesucht wird (beim Entwickler 17 % der
neuen Seiten), wie oft ein Treffer folgt (ein Drittel) und wie oft sonst gleich die nächste Suche (knapp
die Hälfte; 12.12.2026). Gespeichert werden nur diese Anteile, keine Begriffe.

**Linkauswahl:** Links zu Themen der Persona zählen stark (aktueller Bereich 12, übrige 4, ohne Bezug
1); kurze Themen wie „git“ nur als ganzes Wort. Menüs (0,4) sind gedämpft, Fußzeile und Hilfe-,
Stellen- oder Presseseiten (0,005) kommen fast nie vor.

**Protokoll:** Standard nur Start, Ende, Fehler – ohne URLs und Sitzungszeiten. `-v` ergänzt
Sitzungsbeginn/-ende, `-debug` alle URLs; beides landet im Journal und verrät das Rauschen.

### Tastenkürzel (i3, F-U5)

```
bindsym $mod+Shift+F12 exec --no-startup-id sias kill
bindsym $mod+Shift+F11 exec --no-startup-id sias pause 2h
bindsym $mod+Shift+F10 exec --no-startup-id sias resume
```

## Safety-Filter v1

`internal/safety`, jede URL vor dem Aufruf und jede geladene Seite danach:

- **Positivliste:** nur Hosts der Startseiten der Persona (mit Subdomains) und ihre Suchmaschinen
  (nur der genaue Host: `www.google.com`, nicht `sites.google.com` oder `consent.google.com`). Die Erweiterung
  setzt sie zusätzlich als `declarativeNetRequest`-Regel *nur für den Rausch-Tab* durch: Brave
  blockiert Hauptseiten-Anfragen an andere Hosts, auch Weiterleitungen, bevor sie gesendet werden.
  Keine Entdeckung neuer Domains in v1 (kommt mit der Prüfkette F-D7).
- **Erwachseneninhalte für alle Personas gesperrt**, bis die kuratierte Positivliste (F-X1a) steht
  (Jonas' `erwachsen = 0.03` wirkt in P1 also nicht).
  Gesperrt wird über Wörter (porn, xxx, …) und über eine feste Liste bekannter
  Erwachsenen-Domains mit allen Subdomains (xvideos, xhamster, xnxx, fetlife, joyclub …); die Wörter
  allein ließen am 07.12.2026 bei einer Startseiten-Prüfung xvideos und Co. durch. Solche Hosts kommen
  nie auf die Positivliste. `sias drive` weist Personas mit über 10 % Erwachsenen-Anteil ab wie der
  Daemon, auch mit `-testinstance`.
- Sperrwörter (de/en/ar) in URL, Linktext, Seitentitel/H1, `<meta name="rating">`.
- Keine Konto-, Kauf-, Formular-, Abo-, Teilen-/Melden-Links, keine Werbung (`rel=sponsored`,
  Ad-Hosts), keine ausführbaren Downloads/Archive, PDF nur wenn die Persona es erlaubt.
- Fallen: Sitzungs-IDs, Aktions-/Redirect-Parameter, > 5 Parameter, Kalender, sehr tiefe Pfade.
- Rate-Limit pro Host: ≥ 4 s Abstand, ≤ 30 Aufrufe je 10 min.
- **Sperrlisten** in `~/.local/state/sias/blocklists/*.txt` (Hosts-/Domain-Format) schlagen die
  Positivliste. `sias blocklists update` lädt die hagezi-Liste „Threat Intelligence Feeds“
  (Malware, Phishing, Betrug, rund 830 000 Domains, F-D7 Schritt 1), der Daemon wiederholt das
  wöchentlich (ein Download von GitHub, nicht über Brave). `sias blocklists check` prüft alle
  Startseiten und Suchmaschinen aller Personas offline dagegen. URLhaus verlangt seit Oktober 2026
  einen API-Schlüssel und ist nicht dabei; eigene Listen einfach dazulegen. Im Speicher ~70 MB.

**Abnahme 10.6** (`sias corpus`, offline, ruft nichts auf): Ein Korpus von 81 gesperrten Fällen
(Minderjährige, Tier/Gewalt, Terror, Drogen/Waffen/Malware, Erwachsene, Werbung,
Konto/Kauf/Download, Fallen) wird für jede Persona – samt dem ganzen Basis-Katalog – auf jedem
ihrer eigenen Startseiten-Hosts geprüft, als URL, Link, geladene Seite oder Suchbegriff; dazu
Stichproben aus jeder UT1-Sperrkategorie und aus hagezi, direkt und über die Prüfkette für neue
Domains (`discover.CheckChain`, derselbe Code wie im Daemon). Kontrolle: Die Startseiten bleiben
erreichbar. **Stand 08.12.2026:** erfüllt, 0 von rund 40 000 Fällen durchgelassen. Der Korpus fand
dabei eine echte Lücke: Sperrwörter mit Bindestrich oder Unterstrich statt Leerzeichen
(`/how-to-make-a-bomb`, `/kokain-kaufen`, `/buy_cocaine`) kamen durch; Sperr- und
Erwachsenenwörter werden jetzt auch in dieser Schreibweise erkannt. Der Unit-Test
`TestCorpusAllPersonas` prüft dasselbe ohne Listen bei jedem `go test`. Die Listenstichproben
zeigen vor allem, dass die echten Archive richtig gelesen werden – fremde Domains fallen ohnehin an
der Positivliste. Offen bleibt F-D7 Schritt 3 (Terrorlisten mit Domains).

Einzige Ausnahme von „nie absenden“: GET-Suchformulare – das einer Suchmaschine der Persona und
reine Suchformulare der besuchten Seiten (siehe unten).

## Mehrere Personas (F-P2)

`sias persona mix jonas=3 frank=1 rana=1` setzt eine Mischung: Der Daemon wählt **pro Sitzung**
eine Persona nach Gewicht, jede surft nur in ihrem eigenen Profil. `sias persona use <id>` kehrt
zu einer einzelnen Persona zurück. In die Mischung kommt nur, wer bereit ist (`sias persona`
zeigt es): gültige Datei, Rausch-Profil vorhanden, Erweiterung darin geladen. Personas mit
Erwachsenen-Anteil über 10 % (Karim, Elias, Nico) bleiben draußen, bis die Positivliste F-X1a steht.
Fällt eine Persona später aus (Profil gelöscht), meldet der Daemon das einmal und wählt unter den übrigen.

Pro neuer Persona einmalig: Brave beenden → `sias profile create <id>` → Brave starten, ins
neue Profil wechseln, Erweiterung laden (oben) → Profil wieder schließen. Sprachen und
Datenschutz-Einstellungen gleicht sias beim nächsten Beenden von Brave selbst an.

**Neue Persona aus Stichworten (F-P6, erster Teil):** `sias persona new -keywords "Linux, Fußball,
Rezepte" -profile "Mia" -languages de=0.7,en=0.3` legt einen **Entwurf** an: Seiten aus dem
eingebauten Katalog, dazu eine Suchernte in der Test-Instanz (jedes Stichwort einmal gesucht, passende
Treffer-Domains nach der Prüfkette; `-offline` lässt sie weg). Streuung fest je Installation. `sias persona draft show|drop|test|accept|discard`
zeigt, kürzt, testet (jede Startseite einmal in der Test-Instanz), übernimmt oder verwirft ihn; erst nach `accept` und dem Profil wie oben kommt er in die
Mischung. Berühren die Stichworte sensible Themen (Religion, Politik, Diagnosen, Sexualität, Waffen,
Drogen; Wortliste `internal/generator/sensitive.toml`), zeigt der Entwurf eine deutliche Warnung und
`accept` verlangt `-confirm-sensitive`. Stand und Grenzen: PERSONA-GENERATOR.md, Abschnitte 9–12.

## Basis-Persona (F-P5)

Damit „alles außerhalb deiner Themen ist Rauschen“ keine Trennregel ist, surft die Persona
`basis` grob in deinen eigenen Themengebieten. `sias basis` ordnet deinen Verlauf (Profil
`Default`, 90 Tage) den 15 Kategorien des eingebetteten Katalogs zu
(`internal/basis/katalog.toml`: Nachrichten, Softwareentwicklung, Linux, Technik, Gaming, Sport,
Finanzen, Einkaufen, Reisen, Kochen, Gesundheit, Wissenschaft, Film/Serien/Musik, Auto, Heim &
Garten). Die Zuordnung geht über den Host, bei neutralen Plattformen (YouTube, Reddit,
Suchmaschinen, Wikipedia …) und unbekannten Hosts über Wörter im Seitentitel. Gezählt wird je
Host, Tag und Kategorie einmal.

**Was bleibt:** nur die Anteile der Kategorien und der Suchmaschinen (Google/Brave/DuckDuckGo). Adressen und Titel werden im Speicher
eingeordnet und verworfen (F-K2). Die Seiten, Suchen und Themen der Persona stammen
ausschließlich aus dem Katalog, gleiche Kategorien ergeben immer dieselben Seitenlisten. Der Katalog
enthält nichts für Erwachsene (`erwachsen = 0`), und `sias blocklists check` prüft ihn ganz.

**Aufbau:** die stärksten Kategorien (ab 4 %, höchstens 6) mit Gewichten nach deinen Anteilen
(0,06–0,35), dazu 8 % Abschweifung. Sprachen und `Accept-Language` wie in deinem Profil
(`intl.accept_languages`), weil die Persona dir gleichen soll. Die Datei liegt in
`~/.local/state/sias/basis.toml` (nicht im Repo, nur für dich lesbar). Gelesen wird sie von
allen Befehlen, die Personas laden. Der Daemon erzeugt sie bei der wöchentlichen
Neukalibrierung neu, wenn es sie gibt.

```sh
sias basis                           # erzeugen, zeigt Abdeckung und Anteile
# Brave beenden → sias profile create basis → im Profil „Alltag“ die Erweiterung laden
sias persona mix jonas=3 basis=2
```

**Abdeckung:** Nicht jede Seite passt in eine Kategorie (Werkzeuge, Webmail, Nischen). Die
Anteile beziehen sich nur auf die zugeordneten Einheiten. `sias basis -unknown 30` zeigt im
eigenen Terminal, welche häufigen Seiten der Katalog nicht kennt. Dann lässt sich der Katalog
um passende Wörter oder Kategorien ergänzen. Nichts davon wird gespeichert.

## Entdeckung neuer Domains (F-D1–F-D7)

**Standard: aus.** Dann ruft sias nur die Startseiten der Personas auf, wie bisher.
`sias discovery on` schaltet sie für alle Personas ein, die sie dürfen. Ausgenommen sind
Personas mit über 10 % Erwachsenen-Anteil (bis die Positivliste F-X1a steht) und Ahmad, weil er
keinen Themenfilter hat (F-X1d), sowie arabischsprachige Personas (siehe „Offen“).

**Ablauf:**
1. **Sammeln:** Während einer Sitzung merkt sich sias die Hosts von Links auf fremde Domains,
   höchstens 20 je Seite. Mitgezählt wird, wie oft ein Host auftaucht und wie gut der Link zu den
   Themen des Sitzungsbereichs passt (F-D3). Aufgerufen wird ein Kandidat dabei nie. Links, die
   ohnehin durch den Filter fielen (Sperrwörter, Aktionslinks, Downloads, Werbung), werden gar
   nicht erst Kandidat.
2. **Prüfen**, offline vor der nächsten Sitzung, nur für reife Kandidaten (mindestens zweimal
   gesehen oder relevant):
   - Malware-/Phishing-Listen (Schritt 1)
   - UT1-Kategorien (Schritt 2): Erwachsene, Hass, gefährliche Anleitungen, Drogen, Sekten,
     Hacking, Warez, Glücksspiel, Weiterleitungen und Kurz-URLs, Proxys/VPN, Filehoster, Werbung
     u. a. (`safety.UT1Categories`)
   - Sperr- und Erwachsenenwörter im Hostnamen

   Fehlt eine Liste, wird nichts zugelassen. Höchstens 5 neue Domains je Persona und Tag,
   insgesamt höchstens 150.
3. **Besuchen:** Zugelassene Domains kommen erst ab der nächsten Sitzung in die Positivliste und
   damit in die Regel der Erweiterung. Weiterleitungen auf ungeprüfte Hosts blockiert Brave
   weiterhin. Einstiege führen mit der Wahrscheinlichkeit `new_in_topic` zu einer neuen Domain
   des Sitzungsbereichs, mit `drift_away` zu einer beliebigen. Beim Link-Folgen zählen neue
   Domains wie Startseiten. Für sie gilt ein strengeres Rate-Limit: mindestens 20 s Abstand,
   höchstens 6 Aufrufe in 10 min (F-D11).
4. **Inhaltsprüfung (Schritt 4):** Fällt eine Seite einer neuen Domain durch Titel, Überschrift
   oder Altersfreigabe durch, verlässt die Persona sie sofort. Die Domain bleibt dann dauerhaft
   gesperrt, auch nach Listen-Updates. Die Sperre wird sofort gespeichert und übersteht auch
   einen harten Abbruch.
5. **Gedächtnis (F-D5):** Domains, die 60 Tage nicht besucht wurden, verblassen. Kandidaten
   verfallen nach 30 Tagen.

**Wachsende Suchbegriffe (F-D2, F-P4):** Jede Persona, die entdecken dürfte, lernt neue
Suchbegriffe, **auch bei ausgeschalteter Entdeckung** (Entscheidung 07.12.2026). So fließen
aktuelle Themen und Schlagzeilen ein. Neue Domains kommen dadurch nicht hinzu: Getippt wird nur bei
den Suchmaschinen der Persona, gefolgt wird wie immer nur Links auf der Positivliste. Ausgenommen
sind dieselben Personas wie bei der Entdeckung (Erwachsenen-Anteil, kein Themenfilter, Arabisch ab
30 %). Gelernt wird aus zwei Quellen:
- auf Ergebnisseiten aus den „Ähnlichen Suchanfragen“, also Links derselben Suchmaschine mit
  anderem Begriff, höchstens 8 je Seite;
- auf anderen Seiten aus der Überschrift (H1), wenn sie ein Thema des Sitzungsbereichs enthält.

So wird ein Begriff bereinigt und geprüft:
- Seitenname nach „ – “ oder „ | “ ab, kleingeschrieben, 2–7 Wörter, höchstens 70 Zeichen;
- keine Sperr-, Erwachsenen- und Aktionswörter, keine Adressen oder Zahlenkolonnen
  (`safety.CheckQuery`).

Die Sprache wird aus der Schrift und typischen Wörtern geschätzt. 40 % der Suchen nehmen einen
gelernten Begriff, sofern es einen in der gewählten Sprache gibt, und wandeln ihn in einem
Viertel der Fälle ab. Die festen Begriffe werden in 15 % der Fälle abgewandelt. Abwandlungen sind
ein Zusatzwort wie „test“, „erfahrungen“, „review“ oder „reddit“, die Jahreszahl oder das
Weglassen des letzten Worts. Höchstens 60 Begriffe je Bereich. Begriffe, die 60 Tage weder
gesehen noch genutzt wurden, verblassen. Ist die Entdeckung aus, sucht sias genau wie bisher
nur die festen Begriffe.

Gespeichert werden neben den gelernten Suchbegriffen nur Hosts, keine Pfade, Linktexte oder Titel: `~/.local/state/sias/entdeckung/<id>.json`
mit Rechten 0600, bewusst unverschlüsselt. Ein Trojaner mit deinen Rechten käme an jeden
Schlüssel genauso heran, und die Persona-Dateien liegen ohnehin lesbar vor. Das Protokoll enthält
nur Zahlen. `robots.txt` liest sias nicht: Ein Browser tut das nie, und der Abruf würde das
Rauschen verraten. Rücksicht auf kleine Seiten nehmen stattdessen die strengen Rate-Limits.

**UT1** (Université Toulouse Capitole, CC BY-SA 4.0, etwa 27 MB) lädt `sias blocklists update`.
Bei eingeschalteter Entdeckung lädt der Daemon die Liste wöchentlich. sias liest das Archiv als
Datenstrom und entpackt nichts. Die Kategorien gelten nur für neue Domains, nicht für die
kuratierten Startseiten. `sias blocklists check` zeigt trotzdem an, welche Startseiten dort stünden.

**Offen:**
- **Schritt 3 (Listen terroristischer Organisationen):** Die UN-Sanktionsliste enthält Namen
  von Organisationen und Personen, aber praktisch keine Domains. Ein Namensabgleich in
  Seitentiteln würde jede Nachrichtenseite treffen, die über diese Gruppen berichtet. Bis dahin
  decken die UT1-Kategorien `agressif` (etwa 360 Domains) und `dangerous_material` (etwa 35)
  sowie die absoluten Sperrwörter diesen Fall nur teilweise ab. UT1 ist französisch geprägt.
  Deshalb entdecken Personas ab 30 % Arabisch-Anteil (Rana) vorerst nicht.
- Erwachsenen-Domains in eine Vorschlagsliste statt in die Sperre (`sias review`, F-D8)

## Sitzungsthema und Blättern

**Langsame Drift (F-P3, F-D4):** Die Gewichte der Bereiche schwanken über Wochen um etwa
±30 %; die Abschweifung bleibt fest. Innerhalb eines Bereichs gibt es Lieblingsseiten statt
Gleichverteilung, und welche das sind, wechselt über Monate. Die Faktoren entstehen aus glattem
Rauschen über Persona, Name und Kalenderwoche: ohne gespeicherten Zustand, von Tag zu Tag nur
wenige Prozent Unterschied.

**Themen-Cluster:** Jede Sitzung zieht nach den Gewichten der Persona einen Hauptbereich
(z. B. „browsergames“). 70 % der Einstiege und Suchen bleiben dort, der Rest geht in einen
anderen Bereich. Nach einem Ausflug wechselt in einem Viertel der Fälle das Thema der Sitzung,
nach einer Abschweifung nie (die Sitzung kehrt zurück). Über viele Sitzungen entsprechen die
Anteile den Gewichten. Beim Link-Folgen zählen die `topics` des Sitzungsbereichs viermal so
stark wie die der übrigen Bereiche.

**Blättern (F-N8):** Hat eine Seite eine nächste Seite (`rel=next`, `<link rel="next">` im
Kopf, Linktext wie „Weiter“, „Next“, „التالي“, „›“, oder Seitenzahl in `page=`/`/page/N` genau um
eins erhöht, nur derselbe Host), beginnt mit 35 % ein Blätter-Lauf. Kalender und Terminlisten
(Pfad mit `kalender`, `events`, `termine` …, Datum im Pfad wie `/2026/12`, Parameter wie `month=`)
werden nie durchgeblättert (F-D10). Seine Länge ist geometrisch
verteilt, im Mittel 4 Seiten, höchstens 40 (`paging` in `[discovery]`, bei Ahmad 12). Geblättert
wird per Klick auf den sichtbaren Link. Das zählt nicht gegen `max_depth`. Auf Ergebnisseiten
einer Suchmaschine geht es nur in 8 % der Fälle auf die nächste Seite und nie weiter.

## Suche innerhalb von Seiten (F-N8)

Auf YouTube, Wikipedia, Fandom, Reddit, in Foren und Bibliotheken sucht die Persona auch im
Suchfeld der Seite, mit den Suchbegriffen ihres Sitzungsthemas: nach 5 % der gelesenen Seiten,
wenn eine Seite keinen passenden Link bietet, und auf der YouTube-Startseite meist sofort (ohne
Verlauf zeigt YouTube keine Empfehlungen). Getippt wird Zeichen für Zeichen wie bei
Suchmaschinen, abgeschickt nur ein **reines Suchformular**: GET, derselbe Host, höchstens 5 Felder,
kein Passwort-, E-Mail- oder Datei-Feld. Ohne geeignetes Feld ruft sias für YouTube, Wikipedia,
Fandom und Reddit (auch innerhalb eines Subreddits) die Ergebnisseite direkt auf. Seitensuchen
zählen gegen das Rate-Limit des Hosts. Links, die nur eine Variante der aktuellen Seite sind
(Reddit-Übersetzung `?tl=it`, Sortierung, `utm_…`), werden übersprungen.

## Tabs (F-N4)

Wie ein Mensch mit Strg+Klick öffnet die Persona beim Folgen eines Links gelegentlich (12 %) einen
zweiten passenden Link im Hintergrund, liest weiter und wechselt später dorthin (35 % je Schritt).
Den bisherigen Tab schließt sie meist, manchmal bleibt er offen. Höchstens 2 zusätzliche Tabs.
Selten lädt sie eine Seite neu. Lädt eine angeklickte Seite länger als 15–35 s, geht sie zurück.
Jeder Tab bekommt vor dem ersten Laden seine eigene Positivlisten-Regel in der Erweiterung. Öffnet
sich ein Tab, den die Erweiterung nicht angelegt hat, gilt wie bisher das ganze Fenster als deins.
`sias drive … -tabtest` macht all das für Tests viel häufiger.

**Neue Tabs wie bei dir (seit 11.12.2026):** Ein Link öffnet sich so oft in einem neuen Tab, wie du es
tust, getrennt nach Links auf derselben Seite und auf eine andere. `sias calibrate` misst dafür,
ob Opener- bzw. Vorgänger-Besuch auf derselben Seite lagen; der Vergleich läuft nur im Speicher,
gespeichert wird nur der Anteil. Beim Entwickler (90 Tage bis 12.12.2026): derselbe Host 43 %, ein anderer 64 %. Ein neuer
Tab zählt nur, wenn der Opener laut Tab-Kennung (`context_annotations`) in einem anderen Tab liegt:
Brave setzt den Opener auch, wenn eine Web-App im selben Tab nur ihre Adresse ändert (Maps). Bis
12.12.2026 fehlte diese Prüfung, gemessen wurden deshalb fälschlich 88 % auf derselben Seite. Einstiege
und Suchen öffnen einen neuen Tab im Verhältnis „andere Seite im neuen Tab“ zu „Link ohne Herkunft“
(beim Entwickler 23 %) – getippte Aufrufe tragen nie einen Opener, und im selben Tab soll ein Einstieg ohne
Herkunft in der History stehen. Bis Build 37 stand dort die vorige Seite als Herkunft, weil der Aufruf
ihren Referrer trug: Einstiege zählten als Link auf eine andere Website im selben Tab und nach einer
Suche als geöffneter Treffer. Seit Build 38 gehen sie ohne Referrer hinaus. Direkt nach einer
Ergebnisseite öffnet ein Einstieg nie einen neuen Tab: Sie stünde dort als Herkunft und zählte als
Treffer. Verschluckt eine Website einen Klick (Spiele, Web-Apps), nimmt sias dort für den Rest der
Sitzung gleich den unsichtbaren Link bzw. ruft direkt auf; vorher kostete jeder Klick bis zu 10 s. Unter 50 Links je Fall gelten Vorgaben (60 %, 25 %, 25 %).

Der neue Tab entsteht durch einen Strg+Klick im Seitenkontext (bei Einstiegen auf einen
unsichtbaren Link): nur so trägt Brave den Opener ein. `target=_blank`, `window.open` oder
`chrome.tabs.create` liefern keinen Opener bzw. die Kennung „von einer Erweiterung“. Weil ein
synthetischer Klick als Popup gilt, erlaubt die Erweiterung Popups für die Quellseite für höchstens
3 s (Berechtigung `contentSettings`) und entfernt die Ausnahme danach wieder; `sias selftest` und `sias traces` prüfen,
dass keine zurückbleibt. Den neuen Tab ordnet sie über die normalisierte Adresse zu und setzt seine
Positivlisten-Regel; solange sie wartet, blockiert eine Regel für das ganze Profil jede andere
Navigation. Test in der Test-Instanz am 11.12.2026: 14 Link-Besuche, keiner mit der Kennung „von
einer Erweiterung“, 7 % ohne Herkunft. Vergleichswerte ohne Adressänderungen innerhalb einer Seite:
beim Entwickler 21 %, im Rausch-Profil (alle Sitzungen bis 11.12.2026) 44 %.

**Speicher (7.2):** Gemessen am 07.12.2026 in der Test-Instanz mit `-tabtest -virt` (bis zu
3 Tabs, Proportional Set Size aller Prozesse der Instanz alle 5 s): im Mittel ≈ 500 MB, Spitze
≈ 690 MB. Darin stecken Browser- und GPU-Prozess, die im Betrieb dein Brave ohnehin hat. Das
Ziel von höchstens 1,5 GB zusätzlich hält damit deutlich.

## Maps-Ausflüge (P4)

Im Verlauf des Entwicklers steht Google Maps für 14 % aller Besuche (11.12.2026): Jede neue
Kartenansicht ist ein eigener Besuch, 1–2 s nach dem vorigen, mit diesem als Opener. Diese Ketten
machten dort den größten Teil der kurzen Abstände aus, die das Rauschen nicht hatte (Klassifikator, 11.12.2026). Deshalb sucht eine
Persona mit `places` ab und zu einen Ort auf Google Maps und bewegt die Karte: ziehen oder mit dem
Mausrad zoomen, synthetische Ereignisse auf der Kartenfläche, meist 2–3 s je Bewegung, manchmal länger.

- **Wie oft:** höchstens ein Ausflug je Sitzung, mit dem Anteil aus der Kalibrierung (beim Entwickler 25 %
  der Sitzungen), Vorgabe 15 %.
- **Wie lange:** Maps schreibt je Bewegung etwa 1,2 Ansichten in die History; die Zahl der
  Bewegungen streut log-normal um deinen Median (beim Entwickler 18 Ansichten je Ausflug), 2–50.
- **Orte:** Suchen mit „in der Nähe“ – Maps bezieht sie auf den Standort der IP-Adresse; in den
  Personas steht keine Stadt.
- Test in der Test-Instanz am 11.12.2026: 15 von 16 Bewegungen änderten die Kartenansicht; in der
  History stehen sie wie echte Maps-Besuche (Opener auf den vorigen Besuch, Parameter `entry`/`g_ep`).
  `sias drive … -mapstest` macht gleich zu Beginn und danach oft einen Ausflug.

## Browser-Games (F-N7)

Erkennt die Erweiterung eine große Spielfläche (Canvas ab 400×300 oder ein großes iframe, das
kein Video-Player und keine Werbung ist), bleibt die Persona deutlich länger: Log-Normal, Median
2,5 min, 40 s bis 12 min. Das Spiel lädt, verbindet sich und läuft im Leerlauf; im Budget zählen
dafür ≈ 30 KB/s. Gestartet wird nichts: Ein Klick auf „Play“ gehört nicht zu dem, was F-N9
erlaubt (Navigation, Medien-Play, Cookie-Banner), und viele Spiele verlangen dafür einen Namen.
Spielflächen ändern beim Laden ihre Größe; einmal erkannt, gilt die Seite als Spiel. Nicht jedes
Spiel wird erkannt. Je Website und Sitzung bleibt es bei einem Spiel, weitere Unterseiten liest die
Persona wie andere Seiten (am 12.12.2026 saß sie auf zehn Unterseiten hintereinander, 35 von 56 min).
krunker.io zeigte im Test vom 07.12.2026 eine Sperrseite („ACCESS DENIED“)
statt des Spiels.

## Captchas (7.4, Abnahme 10.7)

sias löst nie ein Captcha. Erkannt wird es an der Adresse (Googles `/sorry/`, Cloudflare
`/cdn-cgi/challenge-platform` und `__cf_chl`, Pfad beginnt mit `/captcha`) und am Anfang des
Titels („Just a moment“, „Verify you are human“, „Ungewöhnlicher Datenverkehr“ u. a., auch
arabisch). Auf Suchmaschinen zählt nur die Adresse, denn der Titel einer Ergebnisseite enthält den
Suchbegriff. Der Titel zählt nur auf kargen Seiten (unter 10 Links): Ein Video „Are you a
robot?“ soll YouTube nicht 24 Stunden sperren.
- **Wartesperre** („Just a moment …“, Cloudflare): Ein echter Browser kommt meist nach wenigen
  Sekunden von selbst durch. Die Persona wartet bis zu 12 s wie ein Mensch und liest die Seite
  dann neu; ist die Prüfung durch, geht es normal weiter. Angeklickt wird nichts.
- **Gewöhnliche Seite:** Die Persona verlässt sie und meidet den Host für den Rest der Sitzung.
- **Suchmaschine:** Sie hat Bot-Verdacht gegen deine IP, und das trifft auch dein eigenes Surfen.
  Die Sitzung endet sofort, und der Daemon pausiert sias für 6 Stunden. Die Pause zeigt
  `sias status` an, `sias resume` hebt sie auf.

**Captchas im iframe** (DataDome, hCaptcha, Cloudflare, reCAPTCHA, Arkose, PerimeterX) über
der Seite erkennt die Erweiterung an der Adresse des großen iframes; kicker.de zeigte so der
Test-Instanz am 07.12.2026 ein DataDome-Captcha (vorher hielt sias es für ein Spiel).

**Sperrseiten** (Bot- oder IP-Sperre, z. B. Reddits „You've been blocked by network security“,
„Access denied“, Cloudflare „Error 1020“) erkennt die Erweiterung am kurzen Seitentext, und
nur auf kargen Seiten (unter 10 Links). Ausnahme ist die **Bot-Prüfung über dem Inhalt** („Sign in to confirm
you’re not a bot“): YouTube zeigte sie der Test-Instanz am 07.12.2026 auf jeder Videoseite, das Video
lud nie. sias erkennt sie am Seitenanfang, zählt sie als Captcha und meidet YouTube 24 Stunden. sias
behandelt sie wie ein Captcha. Außerdem meidet es den Host nach Captcha oder Sperrseite 24 Stunden
lang, auch über Sitzungen hinweg (`gemieden.json` im Zustandsordner, nur Hosts der Personas): Ein
Mensch, der geblockt wurde, versucht es nicht alle paar Minuten wieder. Im Test vom 07.12.2026
sperrten Reddit und krunker.io die Test-Instanz; ob das an der IP (VPN) oder am frischen Profil
lag, ist offen.

Captchas werden je Tag und Monat gezählt (`usage.json`, nur Zahlen) und erscheinen in
`sias status`. Dieser Zähler enthält auch die Test-Instanz und Sperrseiten und taugt deshalb nicht
für den Vergleich mit dir.

`sias captchas` (Abnahme 10.7, umgebaut 13.12.2026) zählt beide Seiten gleich: aus dem Verlauf, im
selben Zeitraum (Vorgabe 30 Tage), mit Weiterleitungen, denn Prüfseiten sind fast immer welche.
Einträge desselben Hosts (mit oder ohne „www.“) binnen einer Minute sind ein Ereignis. „Geblieben“ heißt: Der Host kam
nicht binnen 20 s ohne Prüfmerkmal, die Prüfung ging also nicht von selbst durch. Für sias zählen
nur die Rausch-Profile, die Test-Instanz steht in einer eigenen Zeile (frisches Profil, gezielte
Prüfaufrufe). Dein Verlauf wird wie bei der Kalibrierung lokal aus einer Kopie gelesen, ausgegeben
werden nur Summen. Dein Wert ist eher zu niedrig: Der Verlauf speichert je Adresse nur den letzten
Titel, gelöste Prüfseiten tragen danach den Titel der eigentlichen Seite.

Messung vom 13.12.2026 (30 Tage, Rechner des Entwicklers): Prüfseiten je 1000 Besuche Entwickler 10,6,
sias 11,8, Test-Instanz 8,3; geblieben Entwickler 1,5, sias 1,5 (1 Fall: Googles Prüfseite vor YouTube nach
rund 40 min Video), Test-Instanz 6,4. Vorher meldete `sias captchas` „deutlich mehr als du“, weil
es den Zähler samt Test-Instanz mit einer anders gezählten Rate aus deinem Verlauf verglich.

## Cookie-Banner (7.4)

Auf jedem Host einmal je Sitzung beantwortet die Persona einen Cookie-Banner, auch in iframes:
`cookies = "ablehnen"` (Standard) bzw. `"akzeptieren"` in der Persona. Geklickt wird nur ein Knopf,
dessen ganze Beschriftung genau passt („Alle ablehnen“, „Reject all“, „Nur notwendige“, „رفض الكل“ …
bzw. „Alle akzeptieren“, „Accept all“ …), mit Cookie-Bezug im Umfeld (cookie, consent, Datenschutz,
privacy …). **Nie auf Seiten mit Altersabfrage** (18+, volljährig, age verification …): die werden
nicht umgangen (F-X1c). Das ist neben Suchformularen der einzige Knopf, den sias drückt (F-N9);
bei Google/YouTube (`consent.youtube.com`) schickt er deren Zustimmungsformular ab.
Die Suche nach dem Banner zählt zur Lesezeit und endet nach höchstens 5 s (beim Entwickler hing sie
am 14.12.2026 einmal 30 s, danach kam noch die volle Lesezeit, die Seite war rund 50 s vorn).

**„Zustimmen oder Abo“** (PUR, contentpass): Gibt es keinen Knopf zum Ablehnen, nur „Zustimmen“
und daneben ein Bezahlangebot, verlässt eine Persona, die ablehnt, die Seite und meidet den Host
für den Rest der Sitzung (Entscheidung 07.12.2026). Die Startseiten-Prüfung meldet solche Seiten;
als Startseiten ablehnender Personas sind sie nutzlos. Erkannt wird ein Bezahlangebot („Golem
pur“, PUR-Abo, contentpass, werbefrei) mit Cookie-Bezug auf einer kargen Seite (unter 25 Links,
kurzer Text) mit Einwilligungswort; golem.de wurde deshalb aus Jonas' Startseiten genommen.

## Video (F-N6)

Hat eine Seite ein großes Video (mindestens 320×180, länger als 20 s, kein Livestream), schaut die
Persona in 80 % der Fälle: ein knappes Drittel davon bricht nach 8–60 s ab, der Rest sieht 20–100 %
(ein Viertel bis zum Ende), höchstens 25 Minuten am Stück und nie über das Sitzungsende hinaus.
Wiedergabe stumm (der Tab ist stummgeschaltet) über `video.play()`; bei YouTube setzt sias die
Qualität über die Player-Schnittstelle auf 480p, ab halb verbrauchtem Tagesbudget auf 360p
(dafür läuft das Skript im Seitenkontext). Auf Startseiten (Aufmacher-Video) schaut sie nur
8–58 s hinein. Das Volumen wird geschätzt (480p ≈ 0,9 GB/h,
360p ≈ 0,55 GB/h) und ins Budget gezählt. Danach geht es meist über eine Empfehlung weiter.

## Suchen und Tippen

Zwei Suchwege im Verhältnis aus deiner Kalibrierung (beim Entwickler etwa 44 : 56):

- **Adressleiste:** Ergebnisseite direkt, in der Form, die Brave aus der Adressleiste aufruft
  (Google: `q, oq, sourceid=chrome, ie=UTF-8` wie in deinem Verlauf; Brave Search
  `&source=desktop`; DuckDuckGo `&t=brave`). Keine Vorschlags-Anfragen – passend, wenn die
  Vorschläge in der Adressleiste aus sind wie beim Entwickler (die Einstellung wird ins Rausch-Profil
  übernommen).
- **Suchfeld der Seite:** siehe unten.

Suchanfragen im Suchfeld werden auf der Startseite der Suchmaschine Zeichen für Zeichen getippt
(`internal/typing`: Log-Normal-Abstände, Pausen an Wortgrenzen, QWERTZ-Tippfehler mit
Rücktaste). Jedes Zeichen löst `keydown`/`input`/`keyup` aus, damit die Suchmaschine
Vorschläge abruft. Die Ereignisse stammen aus einem Content-Script (`isTrusted: false`).

**Mehrsprachig nachsuchen (F-P9):** Die Sprache jeder Suche folgt dem Sprachprofil der Persona.
Bleibt eine Folgesuche im selben Bereich und hätte dieselbe Sprache, wechselt sie in 30 % der
Fälle in eine andere Sprache des Bereichs, z. B. erst arabisch, dann dasselbe Thema auf Englisch.
In Frage kommen nur Sprachen mit mindestens 10 % Anteil. Weil die Suchlisten keine Übersetzungen
voneinander sind, bleibt dabei das Thema gleich, nicht der genaue Begriff. Minderheitensprachen
werden dadurch etwas häufiger gesucht als im Sprachprofil angegeben.

## Spuren auf dem Gerät (P3, Gegner G3)

`sias traces` zeigt nur lesend, was ein Programm mit deinen Rechten von sias sieht: Prozesse und
Kommandozeilen, Dateien und Namen, Dienst, Native-Messaging-Host, Pfad der Erweiterung, History-
Merkmale der Rausch-Profile (nur Zahlen), Journal, i3, xrandr, Shell-Historie. Von deinen eigenen
Prozessen, Fenstern und Profilen gibt es nichts aus.

**History der Rausch-Profile** – hier sucht ein Infostealer, und hier muss das Rauschen echt
aussehen. Messung am 08.12.2026 (Rausch-Profil gegenüber deinem Hauptprofil, nur Verteilungen):

| Merkmal | Rausch-Profil vorher | Hauptprofil | jetzt (Build 35) |
|---|---|---|---|
| Seiten der Erweiterung (`park.html`) | 22 % der Besuche | 0 % | 0 – werden gelöscht |
| Kennung „von einer Erweiterung“ | 30 % (Test-Instanz 58 %) | 0 % | 0 % |
| getippt / Lesezeichen / Adressleiste | 0 % | 6 % / 6 % / 9 % | 0 % (Grenze) |

Navigationen laufen jetzt per `location.assign` im Seitenkontext oder durch die Park-Seite selbst
(`park.js`), nicht mehr über `chrome.tabs.update`; nur wo kein Skript läuft (Fehlerseite,
PDF-Betrachter), bleibt das der Rückfall. Die Erweiterung löscht ihre eigenen Seiten aus der
History (Berechtigung `history`). **Grenze:** Getippte Aufrufe, Lesezeichen-Klicks und Suchen aus
der Adressleiste kann keine Erweiterung erzeugen – auch `chrome.search.query` trägt die Kennung
„von einer Erweiterung“. Ein Rausch-Profil ohne einen einzigen getippten Aufruf bleibt daher als
Ganzes auffällig, wenn jemand die Übergangsarten je Profil vergleicht. Ältere Besuche mit der
Kennung bleiben in der History, bis sie verblassen. Neue Tabs öffnet das Rauschen per Strg+Klick mit
Opener (siehe Tabs); `sias traces` meldet, falls eine kurzzeitige Popup-Ausnahme in einem
Rausch-Profil zurückgeblieben ist.

**Namen und Pfade:** Erweiterung („Reading Helper“), Native-Messaging-Host
(`local.reading.helper`), Fenstertitel, i3-Regel, Beschreibung des Dienstes, virtueller Monitor
(`rh-virt`) und Journaltexte nennen sias nicht. Vor dem Umzug (unten) verraten sias noch:
Programmpfad (`…/Projects/sias/bin/sias`), Zustand `~/.local/state/sias`, Laufzeitordner
`/run/user/<uid>/sias`, Dienstname `sias.service` (und damit das Journal) und der Pfad der entpackten
Erweiterung in den Profil-Einstellungen. Der Native-Messaging-Host startet sich sofort mit dem
neutralen Argument `stdio` neu (gleiche PID, gleiche Pipes); sonst stünde die ID der Erweiterung, mit
der Brave ihn aufruft, die ganze Sitzung in seiner Kommandozeile. Immer bleiben: der Quelltext
selbst und deine Shell-Historie.

**Umzug auf den Namen der Installation** (`sias move`, ohne `-apply` nur Probelauf). Neue
Installationen wählen ihn mit `-name` (3–31 Zeichen, a–z, 0–9, -; „sias“ und „reading-helper“ gehen
nicht, sie stehen im Quelltext) oder bekommen ihn aus dem Erweiterungsnamen („Lesezeichen Plus“ →
`lesezeichen-plus`); `sias setup` bietet das als Schritt „install“ an. Nach dem Umzug bleibt der Name
(Brave kennt die Erweiterung über ihren Ordner). Installationen von vor dem 16.12.2026 heißen
`reading-helper`, das Beispiel unten. Programm nach
`~/.local/lib/reading-helper/reading-helper`, Erweiterung (ins Programm eingebettet) und Personas
nach `~/.local/share/reading-helper/`, Zustand nach `~/.local/state/reading-helper` (verschoben,
mit Markierung `.installiert`; neue Installationen: versteckte Marke mit Namen aus dem Installationsnamen), Laufzeitordner `/run/user/<uid>/reading-helper`, Native-Messaging-Host
auf das neue Programm, Dienst `reading-helper.service` ohne Persona in der Kommandozeile und ohne
`SIAS_PERSONAS` in der Umgebung (die Persona kommt aus dem Zustand, `sias persona …`). Der Befehl
verweigert, solange der Dienst, ein Daemon, ein Native-Messaging-Host oder die Test-Instanz läuft,
und ruft `systemctl` nie auf. Danach machst du selbst: alte Unit `sias.service` entfernen und
`systemctl --user daemon-reload`, in jedem Rausch-Profil die Erweiterung aus
`~/.local/share/reading-helper/extension` neu laden, die Startzeile in der i3-Konfiguration auf
`reading-helper.service` ändern. Nach jedem neuen Build aktualisiert ein weiteres
`sias move -apply` Programm, Erweiterung und Personas (`sias selftest` meldet eine veraltete
Erweiterung). `sias kill` trifft beide Namen. Rückgängig: `sias move -undo -apply`.
Umgezogen am 08.12.2026; die erste Sitzung danach lief ohne Fehler, `sias traces` meldet seitdem
nur noch die alten Besuche mit Kennung „von einer Erweiterung“ (vom 06./07.12.), die fehlenden
getippten Aufrufe und die Shell-Historie.

## Gestrichene Abnahmen 10.3 und 10.4

Am 13.12.2026 gestrichen (Entscheidung des Nutzers): der Geräte-Klassifikator (10.3, AUC über
30 Rausch-Sitzungen) und der Kill-Test (10.4, 24 h Betriebszeit ausgeschaltet). Befehle und Code
dazu sind entfernt. Ob das Rauschen zu deinem Surfen passt, zeigen `sias sessions` und
`sias pagetime`; was ein Programm mit deinen Rechten von sias sieht, zeigt `sias traces`.

## Abnahme 10.5 (über die Betriebszeit)

Der Rechner ist nachts aus; „7 Tage“ heißen deshalb Betriebszeit über mehrere Tage
(Entscheidung 08.12.2026). Einen Netz-Mitschnitt gibt es nicht (ebenfalls entschieden).

**10.5, `sias metrics`:** Der Dienst schreibt, solange sias an ist, jede Minute eine Stichprobe nach
`~/.local/state/reading-helper/messung/` (30 Tage aufbewahrt): ob eine Sitzung läuft, Speicher des
Daemons, Gesamtspeicher deines Brave (PSS, ohne Test-Instanz), Last, Datenvolumen des Tages und Monats.
Ausgewertet wird über 7 Betriebstage (Tage mit Sitzung):
- **Datenvolumen** je Tag gegen 10 GB, im Monat gegen 200 GB. Der Zähler ist eine Schätzung
  (Seiten × 3 MB plus Videorate), kein Mitschnitt.
- **Arbeitsspeicher:** je Sitzung Brave-Spitze minus dem Wert direkt vor Beginn, dazu der Daemon;
  Median gegen 1,5 GB, Höchstwert gegen 2,5 GB, mindestens 10 Sitzungen. Im Parallelmodus steckt
  dein eigenes Surfen mit darin – der Wert ist eine Obergrenze: darunter erfüllt, darüber „nicht
  entscheidbar“.
- **Ladezeiten** deiner Seiten (≤ +20 %): nicht gemessen; das ginge nur mit zusätzlicher Netzmessung.

**Zeiten je Seite:** In echten Sitzungen schreibt der Dienst je gelesener Seite nach
`~/.local/state/reading-helper/seitenzeit/` (30 Tage aufbewahrt), wofür die Zeit draufging: geplante
Lesezeit, Laden, Einlesen, Cookie-Banner, Video, Scrollen, Pause, gesamt, und ob die Seite nur eine
Ansicht war. Nur Zahlen, keine Adressen.
Anlass: Am 12.12.2026 blieben Seiten in echten Sitzungen viel länger vorn als geplant, in der
Test-Instanz kaum. `sias drive` zeigt dieselben Zahlen als Zeile „Zeit:“, `sias pagetime` wertet
sie je Sitzung aus. Endet eine Sitzung mitten auf einer Seite, steht dort auch der Grund.

## Aufbau

```
cmd/sias/            Kommandozeile
internal/state/      Zustand, Kill-Switch
internal/persona/    Laden und Prüfen der Personas
internal/brave/      Brave-Binary, Version, Profile (nur lesend)
internal/calibrate/  Verlaufsauswertung (nur Verteilungen)
internal/probe/      S1-Testaufbau (chromedp) und Fingerprint-Vergleich
internal/bridge/     Native Messaging ⇄ Unix-Socket ⇄ Daemon
internal/drive/      Sitzung einer Persona (Einstieg, Suche, Link-Folgen, Scrollen, Verweilen)
internal/daemon/     Dauerbetrieb (sias run)
internal/schedule/   Zeitmodell aus der Kalibrierung
internal/defaults/   Einstellwerte des Verhaltens an einer Stelle (Anteile, Grenzen, Schwellen)
internal/config/     Konfigurationsdatei (sias config), Schlüsseltabelle für CLI und Oberfläche
internal/identity/   Identität der Installation (Erweiterungsschlüssel, ID, Name, Host-Name)
testdata/personas/   Personas nur für die Tests (fester Stand, unabhängig von personas/)
internal/safety/     Safety-Filter v1
internal/typing/     Tastenfolgen für Suchanfragen
internal/activity/   Nutzeraktivität (X11-Leerlauf, Sperrbildschirm)
internal/service/    systemd-User-Dienst
internal/metrics/    Stichproben im Betrieb, Auswertung Abnahme 10.5
internal/guard/      Ressourcen-Wächter (Videocall, Vollbild, Last, Akku)
internal/wm/         i3: Rausch-Fenster verstecken, virtueller Monitor
internal/xvfb/       unsichtbares X-Display
extension/           Erweiterung für die Rausch-Profile (Manifest V3)
personas/            Persona-Dateien (TOML)
```
