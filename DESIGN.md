# Design

Wie sias aufgebaut ist und warum. Was sias schützt und was nicht: [THREAT-MODEL.md](THREAT-MODEL.md).
Bedienung: [README.md](README.md).

## 1. Grundsatz

sias erzeugt Rauschen mit dem echten Browser des Nutzers, nicht mit einer Nachahmung. Alle Aufrufe
macht Brave selbst, mit seinem Fingerabdruck, seinem DNS und seinen Hintergrundverbindungen. sias
steuert nur, **was** aufgerufen wird und **wann**, und das so, dass es zum Nutzer passt:

- **Wann:** aus dem eigenen Verlauf kalibriert (nur Verteilungen: Tageszeiten, Sitzungsdauern,
  Abstände, Tabs). Ein Daemon wacht nach zufälligen Pausen auf und beginnt mit einer Rate, die dem
  Wochenprofil des Nutzers folgt.
- **Was:** Personas mit eigenen Themen, Sprachen und Startseiten, je in einem eigenen Brave-Profil.
  Von den Startseiten aus entdecken sie neue Seiten (Links, Suchergebnisse) und behalten, was dauerhaft
  passt.
- **Wie:** wie ein Mensch – suchen, Ergebnisse überfliegen, lesen, scrollen, Links nach Interesse
  wählen, Tabs öffnen, abbrechen, Tippfehler. Lese- und Pausenzeiten aus Verteilungen.

## 2. Variation je Installation

Der Code ist öffentlich. Alles, was eine Installation erkennbar macht, entsteht deshalb erst bei
ihr und unterscheidet sich zwischen Installationen. **Was im Repo steht, ist Werkzeug.**

- **Identität** (`internal/identity`): Jede Installation erzeugt ein eigenes Schlüsselpaar. Daraus
  folgt die Erweiterungs-ID; der private Schlüssel wird verworfen. Dazu kommen Name und Beschreibung
  der Erweiterung (aus einer Liste gezogen oder selbst gewählt, `sias setup name`) und ein Name des
  Native-Messaging-Hosts mit Zufallsanteil. Alles steht in `identity.json` im Zustandsordner.
  `extension.Render` setzt die Werte in Manifest, `background.js` und `park.html` ein.
- **Namen und Pfade:** Programm, Dienst, Zustands-, Daten- und Laufzeitordner tragen den Namen der
  Installation (`sias move`), nicht „sias“. Das installierte Programm findet seinen Namen an seinem
  Pfad. Der Name des virtuellen Monitors und des Workspaces leitet sich davon ab, die Größe des
  Monitors wird gezogen (`display.virtual_size`).
- **Verhalten** (`internal/behavior`): Etwa 40 Werte – Tabs, Linkwahl, Themenwechsel, Blättern,
  Videos, Karten, Scrollen, Tippen – werden aus dem Schlüssel der Installation und dem Namen des
  Werts abgeleitet, je um ±12–40 % um den Startwert in `internal/defaults`, mit Grenzen. Stabil für
  eine Installation, verschieden zwischen Installationen, ohne weitere Datei.
- **Personas:** werden je Nutzer erzeugt, nicht ausgeliefert (Abschnitt 5). Die Beispiele in
  `testdata/personas/` sind Vorlage und Testdaten. Die Entdeckung gibt jeder Installation mit der Zeit
  ohnehin einen eigenen Seitenbestand.
- **Bestehende Installation umstellen:** `sias reidentify` zieht eine neue Identität und einen neuen
  Namen in einem Schritt, ersetzt Fensterregel und Startzeile der i3-Konfiguration und legt eine
  Sicherung an, aus der `-undo` jede Datei byte-gleich zurückholt.

### Was Variation nicht löst

- Der **Mechanismus** bleibt öffentlich: eine Erweiterung mit `nativeMessaging` und
  `declarativeNetRequest` in einem Nebenprofil, Fenster auf einem Monitor außerhalb des sichtbaren
  Bereichs, ein Daemon mit Unix-Socket. Eine Heuristik auf diese Kombination ist schwerer als ein
  Vergleich von Namen, aber machbar.
- **Netzseite:** Viele Installationen mit ähnlichen Startlisten erzeugen bei Zielseiten und Trackern
  ein gemeinsames Muster. Variation der Startlisten ist deshalb nicht nur Kosmetik.
- **Gesamtlast:** Das Rate-Limit gilt je Installation. Bei vielen Installationen addiert sich die Last
  auf kleinen Seiten. Der Generator bevorzugt deshalb große, belastbare Seiten.

## 3. Aufbau

```
Brave (Rausch-Profil) ── Erweiterung ── Native Messaging ── Host-Prozess ── Unix-Socket ── Daemon
```

- **Daemon** (`internal/daemon`, `sias run` als systemd-User-Dienst): Zeitplan, Wahl der Persona,
  Wächter, Sitzungen. Nur eine Sitzung gleichzeitig (Sperre im Laufzeitordner).
- **Sitzung** (`internal/drive`): entscheidet Schritt für Schritt, was die Persona als Nächstes tut,
  und schickt Befehle an die Erweiterung. Jeder Aufruf läuft durch den Safety-Filter.
- **Erweiterung** (`extension/`, Manifest V3): öffnet und navigiert Tabs im Seitenkontext, liest
  Links, scrollt, tippt. Ohne Verbindung zum Daemon tut sie nichts; bricht die Verbindung ab,
  schließt sie alle ihre Fenster. Sie löscht ihre eigenen Seiten aus dem Verlauf.
- **Native Messaging** (`internal/bridge`): Brave startet den Host-Prozess, der Nachrichten zwischen
  Erweiterung und Socket des Daemons durchreicht.

### Fenster und Anzeige

Rausch-Fenster müssen für Websites sichtbar sein (sonst drosselt Brave sie, und Seiten sehen
`hidden`), aber nicht für den Nutzer. Der Daemon legt dafür einen virtuellen Monitor rechts neben den
echten an, setzt eine Zeigerbarriere an deren Rand, holt fremde Fenster von dort zurück und rückt den
Monitor nach, wenn sich die echten Monitore ändern. Den Mauszeiger bewegt sias nie, und es erzeugt
keine Eingaben außerhalb von Brave.

Fenstermanager und Anzeige liegen hinter Schnittstellen (`internal/wm`): `Manager` (Fensterbaum,
Workspaces, Befehle – heute i3) und `Display` (virtueller Monitor – heute X11 über `xrandr`).
Leerlauf-Erkennung liegt hinter `activity.IdleSource` (heute X11). Ein Sway/Wayland-Adapter fehlt
noch; er braucht Prüfung auf echter Hardware.

### Wächter

Keine neue Sitzung, laufende wird beendet bei: Bildschirmsperre, Videocall (Mikrofon nimmt auf),
Vollbild, hoher Last, niedrigem Akku, ausgeschöpftem Datenvolumen. `sias kill` beendet alles sofort
und dauerhaft.

## 4. Safety

- **Positivliste je Persona:** Eine Persona ruft nur Hosts ihrer Bereiche, Suchmaschinen und
  geprüfte entdeckte Hosts auf.
- **Sperrlisten** gegen Malware und Phishing, wöchentlich aktualisiert, offline geprüft.
- **Themenfilter:** Kategorien (UT1) und Wortlisten gegen Illegales, Hass, Gewalt; Erwachseneninhalte
  standardmäßig gesperrt.
- **Keine Handlungen mit Folgen:** keine Formulare abschicken, keine Anmeldungen, keine Käufe, keine
  Downloads ausführbarer Dateien, keine Seiten zu Zahlung, Konto oder Nutzungsbedingungen.
- **Rate-Limit** je Host, damit keine Seite übermäßig belastet wird.
- **Entdeckung** neuer Domains durchläuft vor der Aufnahme dieselbe Prüfkette.

## 5. Persona-Generator

Gute Tarnung entsteht nur mit Personas, die zum eigenen Umfeld passen: Sprache, Land, Themen. Der
Generator (`internal/generator`) baut aus Stichworten, Sprachen und Land einen Entwurf, den der
Nutzer bestätigt.

- **Bereiche:** je Stichwortgruppe ein Bereich `fokus` oder `arbeit`, dazu Alltag (Nachrichten,
  Wetter, Einkaufen der Region) und eine Abschweifung. Die Gewichte folgen festen Anteilen mit
  kleiner Streuung je Installation.
- **Seiten:** aus einem mitgelieferten Katalog und aus Suchergebnissen; große, belastbare Seiten
  bevorzugt.
- **Kopf:** `accept_language` aus den Sprachen, Suchmaschinen nach Land, Orte für Kartenausflüge,
  `adult = 0`.
- **Prüfung vor dem ersten Aufruf:** Sperrlisten, Kategorien, Hostnamen; Startseiten-Test in einer
  eigenen Test-Instanz von Brave (erreichbar, keine fremde Weiterleitung, keine Sperrseite).
- **Sensible Stichworte** (Religion, Politik, Gesundheit, Sexualität, Waffen …) werden erkannt, nicht
  blockiert. Der Nutzer sieht einen deutlichen Hinweis – in manchen Ländern kann eine solche Persona
  gefährden statt tarnen – und muss ausdrücklich bestätigen. Die Wortlisten stehen in
  `internal/generator/sensitive.toml`.

## 6. Bedienung durch Programme

Jede Funktion ist über die Kommandozeile erreichbar, die meisten Befehle antworten mit `-json`
maschinenlesbar (stabile englische Schlüssel, Zeiten in RFC 3339). Einstellungen gehen über
`sias config set` ohne Editor, die Einrichtung über `sias setup` in Schritten. Darauf soll eine
grafische Oberfläche für Menschen ohne Kommandozeile aufbauen.

## 7. Prüfungen

- `go test ./...` braucht weder Brave noch einen X-Server und liest keine Dateien des Rechners.
- Fenstermanager-Aufrufe unter i3 werden mit einem Referenzprotokoll verglichen (`TestI3Golden`).
- `internal/publiccheck` sucht den Baum nach Spuren eines bestimmten Rechners oder Nutzers ab
  (Heimatpfade, E-Mail-Adressen, Monitor-Ausgänge); konkrete Werte kommen nur aus einer privaten
  Liste (`SIAS_TRACES_DENY`).
- Daten einer Installation (Kalibrierung, Zustand, Sperrlisten, Gedächtnis der Personas) gehören nie
  ins Repo.
