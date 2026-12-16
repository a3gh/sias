# sias als Open-Source-Projekt – was dafür nötig wäre

Stand: 2026-12-06 · Status: Recherche/Entwurf · Umsetzung frühestens nach der Testphase (einige Wochen Dauerbetrieb)

Heute ist sias auf **einen** Menschen, **einen** Rechner und **ein** Bedrohungsmodell zugeschnitten:
Brave unter X11 mit i3, deutsches Tastaturlayout, das Profil `Default` als echtes Profil, ein fester
Persona-Katalog, deutsche Bedienung, Doku in der Du-Form. Dieses Dokument sammelt, was sich ändern
müsste, damit viele Leute sias für **ihre** Fälle nutzen können. Außerdem steht hier, wo Open Source dem
eigentlichen Ziel schadet.

Reihenfolge nach Gewicht: Die Kapitel 1 und 2 entscheiden, **ob** und **in welcher Form** eine
Veröffentlichung sinnvoll ist. Die Kapitel 3 bis 9 beschreiben, **wie** sie ginge.

---

## 1. Der Zielkonflikt: Offener Code wird zur Signatur

sias soll gegen einen Trojaner auf dem eigenen Gerät (G3, Pflichtenheft 2) und gegen Netzbeobachter
(G1/G2) ununterscheidbares Rauschen erzeugen. Alles, was im öffentlichen Repo fest steht, kann ein
Angreifer als Erkennungsmerkmal verwenden, und Malware-Autoren lesen GitHub mit. Ein Infostealer
braucht dann nur eine Regel wie „Profil mit Erweiterung X → Rauschen, Verlauf verwerfen“.

### 1.1 Feste Merkmale im heutigen Code

| Merkmal | Fundstelle | Was ein Angreifer daraus macht |
|---------|------------|--------------------------------|
| Erweiterungs-ID `encejepfeoefekmmfcnpcaejjlhemdnb` (folgt aus dem festen `key` im Manifest) | `internal/bridge/bridge.go:36`, `extension/manifest.json:6` | Profile mit dieser Erweiterung im Ordner `Extensions/` sind Rauschen |
| Name „Reading Helper“ und Native-Messaging-Host `local.reading.helper` | `extension/manifest.json:3`, `internal/bridge/bridge.go:25`, `extension/background.js:7` | Datei `NativeMessagingHosts/local.reading.helper.json` verrät die Installation |
| Binary-, Dienst- und Verzeichnisname `sias` | `internal/state/state.go:28`, `internal/service/service.go:31`, `~/.local/state/sias/` | Prozessliste, `systemctl --user`, Dateisystem |
| Virtueller Monitor `sias-virt`, i3-Workspace `sias` | `internal/wm/i3.go:168` | `xrandr --listmonitors` zeigt ihn |
| Profilnamen „Freizeit“, „Projekte“, „Dokumente“ … samt Avataren | Pflichtenheft 3.4, `personas/*.toml` | Bekannte Liste, man vergleicht die Profilnamen mit `Local State` |
| Persona-Katalog mit festen Startseiten und Suchbegriffen | `personas/*.toml` | Domain- und Suchbegriff-Mix aller Installationen ist gleich und bekannt (siehe 1.2) |
| Verhaltenskonstanten (Log-Normal-Median 25 s, 35 % Blättern, 8 % Ergebnisseite 2, Video 80 % …) | `internal/drive/*` | Statistischer Fingerabdruck über viele Sitzungen |
| Content-Script-Eingaben mit `isTrusted: false` | Pflichtenheft 3.3 | Für Websites (G5) erkennbar, im Code für jeden nachlesbar |

Ein Teil davon ist auch bei geschlossenem Code auffindbar (Binary-Analyse). Offener Code senkt die
Hürde aber von „gezielter Analyst“ (G4, ausdrücklich nicht abgedeckt) auf „jeder Malware-Autor mit
einer Regex“, und das trifft genau G3.

### 1.2 Gegenmaßnahme: Variation je Installation

Grundsatz: **Was im Repo steht, ist Werkzeug. Was eine Installation auszeichnet, entsteht erst bei
ihr.** Das Pflichtenheft nennt das Problem schon (5.8: „alle sias-Installationen sähen gleich aus“;
12: „Nutzerindividuelle, wachsende Korpora statt fester Listen“).

- **Erweiterung:** Jede Installation erzeugt ein eigenes Schlüsselpaar. Daraus folgt eine eigene
  Erweiterungs-ID. Name, Beschreibung und Icon wählt sie aus einem großen Pool realistischer
  Erweiterungsnamen oder lässt sie den Nutzer selbst setzen. Dasselbe gilt für den Namen des
  Native-Messaging-Hosts. Technisch: `sias setup` schreibt `manifest.json` mit eigenem `key` und
  passt `HostName`/`ExtensionID` zur Laufzeit an (heute Konstanten).
  **Erledigt 14.12.2026:** `internal/identity` (`identity.json` im Zustandsordner: Schlüssel, ID,
  Name = Fenstertitel, Beschreibung, Host-Name; ID aus dem Schlüssel wie Chromium, privater Schlüssel
  wird verworfen), `extension.Render` setzt sie in Manifest, `background.js` und `park.html` ein,
  `bridge.HostName()/ExtensionID()/ParkTitle()` lesen sie. Ohne Datei gilt die bisherige Identität,
  Render ist dann byte-identisch zum Repo (weiter Build 40). Neue Installationen müssen zuerst
  `sias setup run identity` ausführen; `bridge install`, `move -apply` und die anderen `setup`-Schritte
  verweigern vorher, damit die öffentliche Standardidentität nicht hängen bleibt (bestehend = Umzugsmarke).
  Host-Name mit Zufallsanteil (`com.pagesaver<4 Zeichen>.connector`). **Vorbehalte:**
  - Der Erweiterungsname kommt aus einem Pool von 20 Namen im öffentlichen Repo. Das ist selbst eine
    (längere) Signatur. **Seit 14.12.2026 selbst wählbar:** `sias setup name <name> [beschreibung]`
    (geprüft, vor dem Laden in Brave; die Standard-Beschreibung bleibt sonst englisch aus dem Pool).
    `sias setup` bietet die Wahl als eigenen, überspringbaren Schritt an (`optional` im JSON); der Pool ist nur noch Rückfall.
  - Die i3-Regel prüft nur den Titelanfang (`title="^…"`). Bei allgemeinen Namen („Read Later“, „Tab
    Notes“) würde auch eine eigene Seite mit so beginnendem Titel ins Scratchpad wandern. Vor dem
    ersten echten Einsatz einer neuen Identität: Regel am Ende verankern oder den Fenstertitel vom
    Erweiterungsnamen trennen (`wm.RuleInstalled` muss dann beide Formen kennen), in der Test-Instanz
    prüfen, wie der Titel der Park-Seite genau aussieht und ob i3 bei Titeländerungen neu auswertet. **Offen:** die bestehende Installation des
  Entwicklers auf eine eigene Identität umstellen (neue Erweiterung für Brave: `chrome.storage` weg,
  i3-Regel mit neuem Titel, Rausch-Profile werden über die ID erkannt). Vor einer Veröffentlichung
  nötig, weil die bisherige Identität im Quelltext steht; erst in der Test-Instanz erproben (die
  braucht dafür eine i3-Regel mit dem neuen Titel), dann nur mit ausdrücklicher Zustimmung.
- **Namen und Pfade:** Binary, systemd-Unit, Zustandsverzeichnis, virtueller Monitor und Workspace
  frei wählbar. Der Projektname darf im laufenden System nirgends vorkommen. Anleitung: Binary unter
  beliebigem Namen bauen (`go build -o ~/.local/bin/<name>`), alles andere aus der Konfiguration.
  **Erledigt 16.12.2026 für Programm, Dienst, Zustand, Daten und Laufzeitordner:**
  `sias move -name <name>` (Standard: aus dem Erweiterungsnamen, Setup-Schritt „install“). Den Namen
  findet das installierte Programm an seinem Pfad (`~/.local/lib/<n>/<n>`), andere Aufrufe an der
  einen Zustands-Marke; zwei Marken sind ein Fehler, dann legt sias keine Ordner an. „sias“ und
  „reading-helper“ sind für neue Installationen gesperrt; umbenennen nach dem Umzug geht nicht.
  `sias kill` erkennt Daemons jeder Installation am Pfadmuster. Die Beschreibung der Unit folgt dem
  Erweiterungsnamen. `TestMoveOwnName` zieht eine frische Installation um und sucht danach alle
  geschriebenen Dateien nach „sias“ und „reading-helper“ ab. **Noch fest:** Zustandsordner `sias` vor
  dem Umzug und „sias“ in
  Kommentaren, einer Fehlermeldung und einem Variablennamen von `extension/background.js` (Änderung =
  neuer Build, abzustimmen). **Virtueller Monitor und Workspace** folgen seit 16.12.2026 dem
  Installationsnamen (Anfangsbuchstaben, Monitor mit Ziffer aus dem Namen: `lp-4`/`lp`); ältere
  Installationen behalten `rh-virt`/`rh`. **Die Umzugsmarke** heißt seit 16.12.2026 je Installation
  anders (versteckte Datei, Name aus dem Installationsnamen abgeleitet, z. B. `.3f9a0c21d4`);
  `reading-helper` behält `.installiert`. **Kein `sias`-Ordner mehr** (16.12.2026): Der Setup-Schritt
  „Identität“ merkt den Namen gleich vor (eigene, abgeleitete Vormerk-Marke) und benennt den von
  lesenden Befehlen angelegten `sias`-Ordner um; `sias setup name` benennt den vorgemerkten Ordner
  mit, solange darunter noch keine Daten liegen; der Umzug schreibt dann nur noch die Marke,
  `-undo` kehrt zur Vormerkung zurück. Eine Umzugsmarke geht jeder Vormerkung vor.
  `TestMoveOwnName` läuft die Setup-Schritte einzeln ab und prüft nach jedem, dass kein
  `sias`-Ordner existiert. Nebenbei behoben: Lagen Identitätserzeugung und Umzug im selben Prozess
  (etwa in einer Oberfläche), registrierte der Umzug den Host der Standardidentität;
  `identity.Save`/`Rename` lesen die Identität jetzt neu ein.
- **Profilnamen:** Nicht aus dem Katalog übernehmen. Der Generator schlägt alltägliche Namen vor, der
  Nutzer bestätigt sie.
- **Personas:** Werden **je Nutzer erzeugt**, nicht ausgeliefert. F-P6 (Generator aus Stichworten)
  wird damit von „Kann“ zur Voraussetzung. Mitgelieferte Personas dienen nur als Vorlage und Testdaten.
  Zusätzlich hilft die vorhandene Entdeckung (F-D1–F-D5): Nach einigen Wochen hat jede Installation
  ohnehin einen eigenen Seitenbestand.
- **Verhaltensparameter:** Konstanten wie die Blätter- oder Video-Wahrscheinlichkeit werden je
  Installation einmalig in plausiblen Bereichen gezogen und gespeichert (stabil für diese Installation,
  verschieden zwischen Installationen). Das Zeitverhalten ist schon heute individuell (Kalibrierung).
  **Gebaut 16.12.2026** (`internal/behavior`, `sias behavior [-json]`): 38 Werte (Tabs, Linkwahl,
  Themenwechsel, Suchvarianten, Blättern, Videos, Maps, Scrollen, Reaktion, Tippen) werden je Wert aus
  dem Schlüssel in `identity.json` und dem Namen des Werts abgeleitet, je ±12–40 % um den Standard,
  mit Grenzen und Abhängigkeiten (Wahrscheinlichkeiten unter 1, Scroll-Minimum unter Maximum).
  „Gespeichert“ ist damit der Schlüssel selbst: keine weitere Datei, nichts zu sichern oder umzuziehen;
  ein später neuer Wert lässt die alten unverändert. Ohne eigene `identity.json` (ältere Installationen
  wie die des Entwicklers, Tests) gelten exakt die Standardwerte. Fest bleiben Sicherheits- und
  Rechnergrenzen, Plausibilitätsbereiche der Kalibrierung, Werte, die die Kalibrierung ersetzt, und
  Wartezeiten auf Programme.

### 1.3 Was Variation nicht löst

- Der **Mechanismus** bleibt öffentlich: Erweiterung mit `nativeMessaging` + `declarativeNetRequest`
  in einem Nebenprofil, Fenster auf einem Monitor außerhalb des sichtbaren Bereichs, ein Daemon mit
  Unix-Socket. Eine Heuristik auf diese Kombination ist schwerer als ein String-Vergleich, aber machbar.
  Das muss offen dokumentiert werden (Ehrlichkeit wie in 2.1/3.2 des Pflichtenhefts).
- **Netzseite:** Viele Installationen mit ähnlichen Startlisten erzeugen bei Zielseiten und Trackern
  ein gemeinsames Muster („Clients, die genau diese 40 Nischenseiten besuchen“). Variation der
  Startlisten ist deshalb nicht nur Kosmetik.
- **Gesamtlast:** Das Rate-Limit (F-X4) gilt je Installation. Bei vielen Installationen addiert sich
  die Last auf kleinen Nischen-Seiten. Gegenmittel: im Generator große, belastbare Seiten bevorzugen,
  kleine Seiten nur selten und mit strengeren Limits, keine gemeinsamen „Geheimtipp“-Listen.

### 1.4 Entscheidungsfrage

Bevor umgebaut wird, zu entscheiden:

1. **Vollständig offen** mit Variation je Installation (oben). Mehr Nutzer, mehr Prüfung des Codes,
   aber das Schutzniveau gegen G3 sinkt für alle etwas.
2. **Offener Kern, private Ausprägung:** Engine, Safety-Filter und Adapter offen. Personas, Namenspools
   und Verhaltensparameter entstehen lokal und werden nie geteilt. (Empfehlung.)
3. **Nicht veröffentlichen**, nur einzelne Bausteine (z. B. Safety-Filter, Kalibrierung) als
   eigenständige Bibliotheken.

**Entschieden 14.12.2026: 2 (offener Kern, private Ausprägung).** Lizenz siehe Kapitel 6.

---

## 2. Persona-Katalog und Inhalte: Was ins öffentliche Repo gehört

Der heutige Katalog passt zu **diesem** Haushalt und **diesem** Bedrohungsmodell. Öffentlich und als
Standard ausgeliefert, bringt er Probleme mit:

- **Erwachsenen- und Fetisch-Personas** (Karim, Elias, Nico; geringer Anteil bei Jonas, Daniel). Als
  Standard in einem öffentlichen Repo ein Reputations- und Plattformrisiko (GitHub-Richtlinien,
  Paketquellen). Für Nutzer in anderen Rechtsordnungen ein echtes Risiko.
- **Ahmad ohne Themenfilter (F-X1d):** In Deutschland bewusst so entschieden. Für fremde Nutzer in anderen
  Ländern kann dieselbe Lektüre heikel sein. Für Ahmad und Rana gilt zusätzlich: In anderen Ländern
  können religiöse oder behördliche Inhalte die Nutzer gefährden, statt sie zu tarnen.
- **Herkunfts- und Religionsbezug** (Rana, Ahmad, Karim): Für den eigenen Haushalt sinnvoll gewählt.
  Als öffentliche Vorlage leicht als Klischee missverstanden, auch wenn es nicht so gemeint ist.
- **Passung:** Ein Nutzer in Frankreich, ein Journalist, eine Familie in den USA brauchen eine
  andere Mischung. Die beste Tarnung ist eine Persona, die zum **eigenen** Umfeld passt (F-P5).

**Vorschlag:**

- Im Hauptrepo nur **neutrale Beispiel-Personas** ohne Erwachsenenanteil, in mehreren Sprachen, als
  Vorlage und für Tests.
- Erwachseneninhalte, Positivlisten (F-X1a) und sensible Themenprofile als **opt-in**: getrennt
  geladen (eigenes Verzeichnis oder eigenes Repo), mit klarer Warnung, nie Standard.
- **Persona-Generator** (F-P6) als Hauptweg: Stichworte, Sprachen und Land eingeben, Startseiten aus
  Suchergebnissen erzeugen, Prüfkette F-D7 durchlaufen, Ergebnis vom Nutzer bestätigen lassen.

**Entschieden 14.12.2026** (Einzelheiten: PERSONA-GENERATOR.md, Abschnitt 7): Die eigenen Personas
des Entwicklers bleiben lokal; im Repo stehen nur neutrale, erzeugte Beispiele. Der Katalog für den
Generator liegt **vollständig** im Repo, auch sensible Kategorien. Das weicht vom Opt-in-Vorschlag
oben ab, die Warnung bei sensiblen Stichworten bleibt, Erwachseneninhalte bleiben gesperrt. Die
Suchernte ist Standard.
- Tests nicht mehr am echten Katalog aufhängen (`internal/persona/persona_test.go:11`,
  `internal/daemon/mix_test.go:35` lesen `../../personas`), sondern an eigenen Testdaten
  (`testdata/`).

---

## 3. Fest eingebaute Annahmen → Adapter

Was heute fest auf diesen Rechner passt, muss hinter Schnittstellen. Schnitt nach Achsen:

| Achse | Heute | Fundstellen | Nötig für andere Nutzer |
|-------|-------|-------------|-------------------------|
| **Fenstermanager** | nur i3 (`i3-msg`) | `internal/wm/i3.go`, Vollbild-Prüfung `internal/guard/guard.go:131` | Schnittstelle `WindowManager` (verstecken, Workspace, Vollbild erkennen). Kandidaten: Sway (gleiche IPC wie i3, wenig Aufwand), KDE/KWin, GNOME/Mutter (schwierig, kaum Fenstersteuerung von außen). |
| **Anzeige** | X11: virtueller Monitor per `xrandr --setmonitor`, Leerlauf per `xgb` | `internal/wm/i3.go:165–219`, `internal/activity/activity.go:13` | Wayland: Sway kann headless outputs anlegen (`swaymsg create_output`), Leerlauf über `ext-idle-notify`. Ob Chromium dort `visibilityState: visible` meldet, **ist zu prüfen** (P0-Test aus 3.3 wiederholen). |
| **Xvfb** | 1920×1080 fest | `internal/xvfb/xvfb.go:32` | Auflösung aus dem echten Bildschirm übernehmen (sonst Fingerprint-Abweichung). |
| **Browser** | nur Brave; Programmnamen (Datenverzeichnis seit 13.12.2026 nur noch in `standardDataDir`, `internal/brave/brave.go`) | `internal/brave/brave.go:17`, Profilordner `internal/brave/brave.go:50,114` | Andere Chromium-Browser (Chrome, Chromium, Edge, Vivaldi) wären mit demselben Ansatz möglich: Profilpfade, `Local State`-Schlüssel und Shields-Abgleich (`brave.SyncKeys`) sind Brave-spezifisch. Firefox bräuchte eine eigene Erweiterung (WebExtensions, `nativeMessaging` geht). Flatpak/Snap-Installationen haben andere Pfade und Sandbox-Grenzen für Native Messaging. Programm und Datenordner sind seit 14.12.2026 einstellbar (`browser.binary`, `browser.data_dir`). |
| **Echtes Profil** | ~~immer `Default`~~ **erledigt 13.12.2026:** einstellbar mit `sias profiles real` (`state.RealProfileDir`, `brave.RealProfile`, `daemon.RealProfileDir`) | – | **Erledigt 14.12.2026:** steht in der Konfigurationsdatei (`browser.real_profile`, Kapitel 5) |
| **Tastatur** | QWERTZ-Nachbartasten für Tippfehler | `internal/typing/typing.go:92` | Layout aus dem System lesen (`setxkbmap -query`/XKB) oder konfigurieren; QWERTY, AZERTY, arabisches Layout. |
| **Wächter** | `/proc/asound`, `/sys/class/power_supply` | `internal/guard/guard.go:74,99` | Für Linux allgemein brauchbar. PipeWire-Erkennung von Mikrofonnutzung wäre robuster. |
| **Netz** | Ping zum Standard-Gateway | `internal/netwatch/netwatch.go:22,105` | Manche Router antworten nicht auf Ping → Rückfall auf ein anderes Ziel oder Wächter abschaltbar. |
| **Dienst** | systemd-User-Dienst | `internal/service/service.go` | Ohne systemd (Alpine, Void …) eine Alternative oder klare Anforderung. |
| **Betriebssystem** | nur Linux | überall | macOS/Windows sind ein eigenes Projekt (anderes Fenster- und Prozessmodell). Erst einmal ausdrücklich „nur Linux“. |

Leitlinie: Pro Achse eine kleine Go-Schnittstelle, eine Implementierung je Umgebung, Auswahl über
Erkennung plus Konfiguration. Was nicht unterstützt wird, meldet `sias doctor` deutlich, statt
stillschweigend schlechter zu tarnen.

---

## 4. Einrichtung: von Handarbeit zu einem geführten Ablauf

Heute braucht die Einrichtung viele Handgriffe aus der README: `bridge install`, Erweiterung in jedem
Rausch-Profil entpackt laden (Entwicklermodus), i3-Regel, i3-Bar auf echte Ausgänge beschränken,
Startzeile in der i3-Konfiguration, Kalibrierung, `profile create` bei geschlossenem Brave.

Nötig:

- **Stand 14.12.2026:** `sias setup [-json] [run <schritt>]` listet die Schritte (Identität, Brave,
  Native Messaging, Erweiterung bereitlegen, Rausch-Profil mit Erweiterung je Persona, i3-Regel,
  Kalibrierung, Sperrlisten, Dienst) mit Stand, Erklärung und Anleitung; automatische Schritte
  einzeln per `run`, ohne `run` ändert es nichts. `sias doctor` = `sias selftest`, jetzt mit `-json`.
  Noch nicht: Namen und Profile erzeugen, Kalibrierung mit Rückfrage, i3-Regel mit Zustimmung
  eintragen, interaktiver Durchlauf.
- **`sias setup`** (interaktiv): Umgebung erkennen, Namen und Schlüssel erzeugen (Kapitel 1.2),
  Kalibrierung starten, Profile anlegen, Native-Messaging-Host registrieren, Konfigurationsschnipsel
  für den Fenstermanager ausgeben oder (mit Zustimmung) eintragen.
- **`sias doctor`**: prüft alles und sagt, was fehlt (Erweiterung geladen? Monitor sichtbar? Bar
  richtig? Sperrlisten aktuell? Fingerprint gleich?). Teile davon gibt es schon (`sias persona`
  zeigt die Bereitschaft, `sias profiles` fehlende Erweiterungen).
- **Erweiterung verteilen:** Der Entwicklermodus ist für Laien eine Hürde. Ob Brave unter Linux
  wegen entpackter Erweiterungen Warnhinweise zeigt, ist zu prüfen. Optionen:
  - Chrome Web Store: bequem, aber **ein Store-Eintrag macht die Erweiterung für alle auffindbar** und
    widerspricht Kapitel 1. Außerdem prüft der Store, ob die Erweiterung zu seinen Regeln passt.
  - Installation per Richtlinie (`ExtensionInstallForcelist` in `/etc/…/policies/managed`): braucht
    Root und zeigt nach bisherigem Kenntnisstand „Von deiner Organisation verwaltet“. Das fällt auf.
    Zu prüfen.
  - Externe Erweiterung über eine JSON-Datei in `/usr/share/…`: braucht Root und unter Linux meist
    eine Update-URL, in der Regel also doch den Store. Ob ein Hinweis erscheint, ist zu prüfen.
  - Entpackt laden wie heute, aber mit Anleitung und Prüfung durch `doctor`. **Realistisch der
    Standardweg**, zu prüfen ist, wie sich Brave mit entpackten Erweiterungen über Updates verhält.
- **Bedienung ohne Terminal (Ziel, 14.12.2026):** sias soll auch für Menschen ohne
  Technikkenntnisse nutzbar sein, über eine normale grafische Oberfläche (Sprache offen, z. B. Rust).
  Das CLI bleibt die Grundlage, die Oberfläche ruft es auf. Daraus folgt für jede Funktion:
  - erreichbar ohne Dateien von Hand zu bearbeiten (Muster: `sias config set`),
  - maschinenlesbare Ausgabe (`-json`) mit stabilen Schlüsseln, Exit-Code ≠ 0 bei Fehlern,
  - Prüfung und Erklärtexte im Kern (Schlüsseltabelle in `internal/config` mit Beschreibung, Typ,
    Standard, Herkunft), nicht erst in der Oberfläche.
  Heute so gebaut: `sias config` (auch der Ausweg aus einer kaputten Datei: `sias config reset`), `sias setup -json`, `sias selftest -json`, seit 14.12.2026 auch `status`, `enable`, `kill`, `pause`, `resume`, `mode`,
  `persona`, `personas`, `profiles`, `discovery`, `sessions`, `pagetime`, `captchas`, `metrics`,
  `traces`, `plan`, `blocklists`, `service`, `basis`, `calibrate`, `profile create`, `move` mit
  `-json`. Ohne `-json` sind noch `disable`, `version`, `virt`, `testinstance` und die
  Entwicklerwerkzeuge (`probe`, `bridge`, `inspect`, `corpus`, `drive`, `run`).
- **Deinstallation:** `sias uninstall` entfernt Dienst, Native-Messaging-Host, virtuellen Monitor und
  wahlweise die Rausch-Profile.

---

## 5. Konfiguration und Sprache

- **Eine dokumentierte Konfigurationsdatei** (TOML, `$XDG_CONFIG_HOME/<name>/config.toml`) statt
  verteilter Einstellungen: Modus, Budgets (heute `budget_day_mb` in `state.json`), Wächter-Schwellen,
  echtes Profil, Fenstermanager, Namen. `state.json` bleibt reiner Laufzeitzustand.
  **Erledigt 14.12.2026 (Fahrplan Schritt 1):** `internal/config` mit einer Schlüsseltabelle
  (`browser.binary`, `browser.data_dir`, `browser.real_profile`, `budget.day_mb`, `budget.month_mb`,
  `guard.min_battery`, `guard.battery_factor`, `guard.load_per_cpu`); Vorrang Umgebungsvariable >
  Datei > alter Wert in `state.json` (nur gelesen) > Standard aus `internal/defaults`. `sias config`
  zeigt, setzt (nur die eine Zeile, Kommentare bleiben), setzt zurück und prüft, auch als `-json`.
  Fehlerhafte Datei: keine Sitzungen, Meldung in `status` und `selftest`. Der Dienst liest sie vor jeder
  Sitzung neu. Abweichungen vom ursprünglichen Plan:
  - **Modus bleibt in `state.json`.** Er ist ein Laufzeitschalter wie Ein/Aus und Pause (`sias mode`,
    auch befristet), keine Einrichtungsentscheidung.
  - **Namen bewusst noch nicht.** Der Ort der Datei hängt am Installationsnamen (`state.Name()`), die
    Datei kann ihn also nicht selbst festlegen. Namen und Host-Name je Installation gehören zu
    Schritt 2 (`sias setup` erzeugt sie, `bridge.HostName` muss zum Erweiterungs-Build passen).
  - **Fenstermanager, virtueller Monitor (`rh-virt`/`rh`), Xvfb-Auflösung, Tastaturlayout:** Schritt 3,
    dort als Adapter mit eigenen Schlüsseln.
- **Sprache der Bedienung:** CLI-Ausgaben, Fehlermeldungen und Doku sind deutsch.
  Für ein internationales Publikum:
  - Persona-Format mit englischen Schlüsseln, deutsche als Alias weiter lesbar. **Erledigt
    14.12.2026:** `profile`, `languages`, `[[area]]`, `pages`, `searches`, `topics`, `kind` … in allen
    Personas, Test-Personas und im Katalog; die alten Namen liest `internal/compat` (Tag `alias`) weiter,
    beide zugleich in einer Datei sind ein Fehler. Ein eigenes `sias personas migrate` braucht es
    nicht.
  - Zustandsdateien (`calibration.json`, `state.json`, `messung/*.jsonl`, `seitenzeit/*.jsonl`,
    Entdeckung, Umzugsmarke) mit englischen Schlüsseln. **Erledigt 14.12.2026:** geschrieben wird nur
    noch Englisch, alte Dateien und Zeilen bleiben lesbar.
  - Befehle und Flags englisch (`selftest`, `move -apply`, `sessions -since`, `discovery show`, `-days`
    …). **Erledigt 14.12.2026:** die deutschen Namen funktionieren als Aliasse weiter.
  - Code: Kommentare und alle Bezeichner, Paket- und Dateinamen englisch. **Erledigt 14.12.2026.**
  - Ausgaben über einen kleinen Übersetzungskatalog (Englisch als Standard, Deutsch weiter verfügbar).
    Offen.
  - Bewusst noch deutsch, weil gespeichert oder in die Erweiterung gereicht: die Ordnernamen im
    Zustand (`messung/`, `seitenzeit/`, `entdeckung/`, `gemieden.json`, Marke `.installiert`; ein
    Umbenennen braucht eine Migration bei der Installation), die Werte `cookies = "ablehnen" |
    "akzeptieren"` und `mode = "autonom" | "gemischt"` intern (Eingabe geht englisch: `reject`/`accept`,
    `autonomous`/`mixed`), Bereichsarten (`kind = "fokus" | "arbeit" | "alltag" | "abschweifung"`),
    Übergangsnamen der Kalibrierung und alle Inhalte (Themen, Suchbegriffe, Bereichsnamen).
- **Sprachen der Personas:** Heute de/en/ar mit festen Sperrwortlisten in diesen drei Sprachen
  (`internal/safety`). Für weitere Sprachen müssen Sperrwörter, Cookie-Banner-Beschriftungen
  („Alle ablehnen“ …), Blätter-Linktexte („Weiter“, „Next“, „التالي“) und Tastaturlayouts erweiterbar
  sein, am besten als Datendateien je Sprache statt im Code.

---

## 6. Recht, Safety und Missbrauch

Alles in diesem Kapitel ist **juristisch zu prüfen**. Hier stehen nur die Fragen, keine Antworten.

- **Lizenz: entschieden 14.12.2026, eigene Fassung nach Vorbild der Unlicense** (Datei `LICENSE`):
  Freigabe für jeden Zweck und Haftungsausschluss. Bewusst ohne den Verzichtsabsatz („In jurisdictions
  that recognize copyright laws …“) und ohne den Verweis auf unlicense.org. Weil der Text abweicht,
  heißt er nicht „Unlicense“. Die Abwägung von damals bleibt zur Nachvollziehbarkeit stehen:
  - *GPL-3.0/AGPL-3.0*: Abwandlungen müssen offen bleiben. Bei einem Werkzeug, das jemand zu einem
    Ad-Fraud- oder Traffic-Bot umbauen könnte, verhindert das den Missbrauch nicht, erschwert aber
    geschlossene kommerzielle Ableger.
  - *MIT/Apache-2.0*: maximale Verbreitung, keine Pflicht zur Offenlegung von Änderungen.
  - Tendenz: GPL-3.0, weil Privatsphäre-Werkzeuge vom Prüfen durch andere leben. Abhängigkeiten
    prüfen: chromedp (MIT), BurntSushi/toml (MIT), modernc.org/sqlite (BSD-3) sind mit allen Optionen
    verträglich. Die hagezi-Liste wird zur Laufzeit geladen, nicht mitgeliefert (Lizenz der Liste
    trotzdem prüfen).
- **F-X0 ist auf deutsches Recht zugeschnitten.** „Nichts Strafbares“ heißt in jedem Land etwas
  anderes (Erwachseneninhalte, religiöse und politische Inhalte, VPN-/Tarnwerkzeuge an sich). Mindestens:
  deutlicher Hinweis in der README, dass jeder Nutzer selbst prüfen muss. Besser: konservative
  Standards, Erweiterungen nur ausdrücklich.
- **Nicht abschaltbare Sperren:** Welche Teile des Safety-Filters bleiben im Code fest (F-X1:
  Darstellungen Minderjähriger, Terrorpropaganda, Malware/Phishing) und welche sind konfigurierbar?
  Bei offenem Code kann jeder alles entfernen. Fest im Code heißt dann nur „nicht per Konfiguration“.
  Trotzdem sinnvoll, weil es den Standard und die Verantwortung klar macht.
- **Missbrauch:** Wer Safety-Filter und Rate-Limits ausbaut, hat einen realistisch wirkenden
  Browser-Bot (Ad-Fraud, Fake-Traffic, SEO-Manipulation, Scraping). Gegenmittel im Rahmen des
  Möglichen: keine Werbeklicks als Architekturgrundsatz (F-X2), kein Fernsteuerungs- oder
  Mehrfachinstanzbetrieb, kein „Ziel-URL“-Modus, Rate-Limits fest im Kern. In der README klar sagen,
  wofür das Projekt da ist und wofür nicht.
- **Nutzungsbedingungen** einzelner Seiten (automatisierter Zugriff) und Verhältnis zur Rücksicht
  (F-D11, `robots.txt`): zu prüfen, ob „Hinweis berücksichtigen“ öffentlich ausreicht.
- **Haftungsausschluss** und klare Grenzen (Nicht-Ziele aus Pflichtenheft 1.1) prominent in der README.

---

## 7. Dokumentation verallgemeinern

README und Pflichtenheft sprechen einen Menschen an und enthalten Werte dieses Rechners:
„dein Laptop hat 26 GB“, „bei dir etwa 44 : 56“, „Dein Rechner läuft unter X11“, Ausgänge
`HDMI-A-0`/`eDP`, Brave-Profil „Freizeit“, Datumsangaben zu P0-Ergebnissen.

Nötig:

- **README** für Fremde: Was ist das, für wen, Bedrohungsmodell in Kurzform, Grenzen, Installation,
  erste Schritte, Deinstallation.
- **Pflichtenheft** teilen: allgemeines Design-Dokument (Bedrohungsmodell, Architektur, Abnahme)
  und ein privates Betriebsprotokoll dieses Rechners (P0-Ergebnisse mit Werten, eigene Entscheidungen).
- **Bedrohungsmodell als eigenes Dokument** mit ehrlichen Grenzen, auch Kapitel 1.3 von hier.
- **Persona-Anleitung:** wie man eine passende Persona baut, was F-P5 (Überlappung mit den eigenen
  Themen) bedeutet und warum man keine fremden Personas übernehmen sollte.

---

## 8. Projektpflege und Veröffentlichung

- **Git-Historie prüfen, bevor das Repo öffentlich wird.** Suchlauf über `git log -p` nach
  Heimatverzeichnis, Rechnername und E-Mail-Adressen (Stand 2026-12-06): nur Testpfade
  (`/home/a b/…` in `internal/service/service_test.go`). Alle Commits laufen unter einer
  GitHub-noreply-Adresse. Vor der Veröffentlichung erneut prüfen, auch auf Inhalte wie Messwerte
  dieses Rechners in der Doku. Erst bei echten Funden entscheiden: Historie bereinigen
  (`git filter-repo`) oder mit einem frischen Repo starten.
  Kalibrierungsdaten, `state.json`, Sperrlisten und Persona-Gedächtnis dürfen nie ins Repo
  (`.gitignore` ergänzt 16.12.2026).
- **Pflichtdateien:** `LICENSE`, `CONTRIBUTING.md`, `CODE_OF_CONDUCT.md`, **`SECURITY.md`** mit
  vertraulichem Meldeweg (bei einem Privatsphäre-Werkzeug wichtig: Eine Schwachstelle kann Nutzer
  enttarnen), Issue-Vorlagen.
- **CI:** `go vet`, `go test ./...`, `staticcheck`, Build für amd64/arm64; Tests dürfen weder Brave
  noch X brauchen (heute ist das größtenteils schon so). Optional ein nächtlicher Integrationstest
  mit Brave unter Xvfb gegen neue Brave-Versionen (Risiko „Brave-Updates brechen Steuerung“,
  Pflichtenheft 12).
- **Releases:** signierte Binaries (z. B. goreleaser + cosign/minisign), Pakete (.deb, AUR), aber
  Hinweis, dass der Paketname auf dem System sichtbar ist (Kapitel 1). Bauen aus dem Quelltext unter
  eigenem Namen bleibt der empfohlene Weg.
- **Versionierung des Persona-Formats** (`format = 1`), damit ältere Dateien weiter funktionieren.
- **Vergleichsprojekte** (Pflichtenheft 13: TrackMeNot, AdNauseam, Noiszy …) in der README nennen und
  Unterschiede erklären. Prüfen, ob es inzwischen ähnliche, aktive Projekte gibt, mit denen man
  zusammenarbeiten kann.

---

## 9. Fahrplan

### 9.1 Jetzt schon, während der Entwicklung (billig, kein Umbau)

- Keine neuen festen Namen, Pfade, Ausgänge oder Layouts mehr in den Code schreiben. Neue Werte gleich
  über Konfiguration oder Erkennung.
- Neue Tests auf `testdata/` statt auf `personas/` aufbauen. **Erledigt 13.12.2026:** Test-Personas in
  `testdata/personas/` (siehe `testdata/README.md`); auf `personas/` bleiben nur die Tests, die die
  ausgelieferten Personas selbst prüfen.
- Konstanten mit Verhaltenswirkung (Wahrscheinlichkeiten, Verteilungen) an einer Stelle sammeln, damit
  sie später je Installation gezogen werden können. **Erledigt 13.12.2026:** `internal/defaults` (bis 14.12.2026 `internal/vorgaben`)
  (Anwesenheit, Planung, Dienst, Volumen, Auswertung, Lese- und Pausenverteilungen, plausible
  Bereiche der Kalibrierung, Tabs, Linkgewichte, Suchen, Blättern, Videos, Karten, Spiele). Seit dem
  Nachtrag auch die zufälligen Wartezeiten (Scrollen, Tippen, Innehalten, Laden) und die Pausen nach
  Fehlern. Bewusst im Code bleiben feste Wartezeiten auf Programme; die Paketbeschreibung nennt, was
  nicht dazugehört.
- Persönliche Messwerte und Datumsangaben in der Doku als solche kennzeichnen. **Erledigt
  14.12.2026:** README nennt sie „beim Entwickler“ mit Datum, Hinweis am Anfang von README und
  Pflichtenheft. Die Stand-Einträge im Pflichtenheft bleiben als Verlauf unverändert.

### 9.2 Nach der Testphase (der eigentliche Umbau)

| Schritt | Inhalt | Abhängig von |
|---------|--------|--------------|
| 0 | Entscheidung aus 1.4 (**2, 14.12.2026**) und Lizenz (**`LICENSE`, 14.12.2026**) | Testphase abgeschlossen |
| 1 | Konfigurationsdatei, konfigurierbares echtes Profil, Namen und Pfade frei (**Datei, echtes Profil, Budgets, Wächter, Brave-Pfade erledigt 14.12.2026**; Namen → 2, Anzeige/Layout → 3) | – |
| 2 | Erweiterungsschlüssel und Host-Name je Installation, `sias setup`/`doctor` (**Identität, `setup` in Schritten, `doctor -json` erledigt 14.12.2026**; Erweiterungsname selbst wählbar; Installationsname frei **erledigt 16.12.2026**, 1.2; bestehende Installation umstellen: `sias reidentify` **gebaut 16.12.2026** – neue Identität und neuer Name in einem Schritt, i3-Regel und Startzeile werden ersetzt, alte Host-Manifeste entfernt, Sicherung samt `undo.json` im Zustand unter `backup/`; `TestReidentify` prüft, dass danach außerhalb der Sicherung keine alte Kennung bleibt und `-undo` jede Datei byte-gleich zurückbringt) | 1 |
| 3 | Adapter für Fenstermanager (i3 + Sway), Tastaturlayout, Auflösung (**Tastaturlayout erledigt 16.12.2026**: QWERTZ/QWERTY/AZERTY vom System oder `input.keyboard`, QWERTZ unverändert; **Auflösung erledigt 16.12.2026**: Größe des virtuellen Monitors – damit der Rausch-Fenster, für Websites sichtbar – je Installation aus 8 üblichen Größen oder `display.virtual_size`, ältere Installationen 1366x768; Xvfb von `probe`/`drive -display xvfb` bleibt 1920x1080, nur Testwerkzeug; **Schnittstelle erledigt 16.12.2026**: `internal/wm/wm.go` trennt `Manager` (Baum, Workspaces, Befehle – i3 über `i3-msg`) und `Display` (virtueller Monitor – X11 über `xrandr`; die Zeigerbarriere bleibt X11). Fenster-IDs gehören dem Adapter. Unter i3 byte-gleich: `TestI3Golden` vergleicht alle Aufrufe eines festen Ablaufs mit dem Protokoll des Stands davor. **Ebenfalls hinter der Schnittstelle (16.12.2026):** Vollbild-Wächter (`wm.Fullscreen`, über `guard.Fullscreen` angemeldet, weil `wm` `guard` schon einbindet; Fall-Tabelle `testdata/fullscreen.json` vorher gegen die alte Abfrage geprüft), Pfad der Konfiguration (`Manager.ConfigPath`), `sias traces` (`wm.Names`). **Noch fest:** Text der Regel (`RuleSnippet`/`RuleInstalled` in i3-Syntax, für Sway gleich) Die Leerlauf-Erkennung liegt hinter `activity.IdleSource` (X11: MIT-SCREEN-SAVER; unter Wayland bräuchte es `ext-idle-notify`), die Sperre kommt desktopunabhängig von logind. **Offen:** Sway-Adapter (`swaymsg`, gleiche Befehlssprache; `app_id` statt Klasse) und ein Wayland-Display (`create_output` nur mit headless-Backend, keine Zeigerbarriere) – erst mit jemandem, der es auf echter Hardware prüft; bewusst keine Erkennung über `I3SOCK`/`SWAYSOCK`, die in der Dienst-Umgebung oft fehlen) | 1 |
| 4 | Persona-Generator (F-P6), neutrale Beispiel-Personas, sensible Inhalte opt-in (**Entwurf zur Abstimmung: PERSONA-GENERATOR.md, 14.12.2026**) | 1 |
| 5 | Verhaltensparameter je Installation ziehen (**erledigt 16.12.2026**, 1.2) | 1 |
| 6 | Englische Schlüssel/Ausgaben mit deutschen Aliassen, Sprachdaten als Dateien (**Schlüssel, Befehle, Code erledigt 14.12.2026**; Ausgaben und Sprachdaten offen) | 4 |
| 7 | Doku für Fremde, Bedrohungsmodell-Dokument, SECURITY.md, CI (**THREAT-MODEL.md, SECURITY.md, `.github/workflows/ci.yml` erledigt 16.12.2026**; CONTRIBUTING.md und Issue-Vorlagen ebenso; **16.12.2026:** README für Fremde, DESIGN.md (öffentlicher Teil von Pflichtenheft und Kapitel 1), PERSONAS.md, erfundene Test-Personas, Spurentest `internal/publiccheck` mit privater Liste, privates Repo `~/Projects/sias-privat`; keine öffentliche Datei verweist mehr auf Pflichtenheft, OPEN-SOURCE.md oder PERSONA-GENERATOR.md; offen: Standard-Persona „jonas“ im Code, Sonderfälle der alten Identität, CODE_OF_CONDUCT, staticcheck-Befunde, privates Melden auf GitHub einschalten) | parallel |
| 7a | Maschinenlesbare Ausgabe (`-json`) für alle Befehle, die eine Oberfläche braucht (Kapitel 4) (**status, enable, kill, pause, resume, mode, persona, personas, profiles, discovery, selftest, setup, config, sessions, pagetime, captchas, metrics, traces, plan, blocklists, service, basis, calibrate, profile create, move erledigt 14./15.12.2026**) | 1 |
| 7b | Grafische Oberfläche für Laien über dem CLI (Sprache offen, z. B. Rust) | 2, 7a |
| 8 | Historie prüfen bzw. frisches Repo, erster öffentlicher Release (nur Linux, i3/Sway, Brave) | 1–7 |
| später | Wayland-Prüfung, weitere Chromium-Browser, KDE, Firefox | Rückmeldungen |

Kleinster sinnvoller erster Release: **Linux, i3 oder Sway, Brave, neutrale Beispiel-Personas mit
Generator, alles Erkennbare je Installation variiert.** Alles darüber hinaus erst, wenn es Nutzer gibt,
die es brauchen.
