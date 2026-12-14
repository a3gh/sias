# Pflichtenheft: Browser-Traffic-Simulator (Arbeitstitel „sias“)

Stand: 2026-11-29 · Status: Entwurf v0.6 · Offene Fragen: Abschnitt 14

**Messwerte:** „Du“ ist der Nutzer, für den sias geschrieben wurde. Zahlen aus „deinem“ Verlauf
und Befunde zu „deinem“ Rechner (X11, Profile, Sitzungen) in den Stand-Einträgen sind Messungen
auf dem Rechner des Entwicklers mit Datum; sie gelten nicht allgemein.

**Änderungen gegenüber v0.5:** Seiten- und Suchlisten pro Persona (`personas/`) · selbstständiges
Browsing über die Listen hinaus (5.8) · Profilnamen bestätigt.

**Änderungen gegenüber v0.4:** Ein Brave-Profil pro Persona, immer nur eines aktiv · unauffällige
Profilnamen mit Zuordnungsschlüssel (3.4) · Grundsatz „nichts Strafbares“ verankert (5.7).

**Änderungen gegenüber v0.3:** Sprache **Go** · Persona-Katalog überarbeitet (Mira und Sabine
gestrichen; Frank als Maker/Hacker; Rana mit Arabisch- und Behördenfokus; neu: Elias, Ahmad, Nico) ·
Filterregeln pro Persona (5.7).

**Änderungen gegenüber v0.2:** Stufe **S2** festgelegt · X11/i3 bleibt (Wayland ausgeklammert) ·
Sprachen Deutsch/Englisch/Arabisch · Persona-Katalog (5.3.1) · Erwachseneninhalte
zugelassen, inkl. intensiver Persona, mit verschärften Schutzregeln (5.7).

**Änderungen gegenüber v0.1:** Ziel-Browser Brave festgelegt · Trojaner auf dem Gerät gleichwertiges Ziel ·
Kalibrierung am echten Verhalten · themenbasierte Personas mit Alltagsanteil · Kill-Switch ·
Bandbreiten-/RAM-Rahmen · Raspberry-Pi-Analyse (Abschnitt 11).

---

## 1. Zielsetzung

Die Software erzeugt unter Linux im Hintergrund Web-Traffic, der von echtem, menschlichem Browsen
**nicht zu unterscheiden** ist — weder für einen Beobachter an der Leitung noch für Schadsoftware auf
dem eigenen Gerät. Statt Überwachung auszuweichen, wird sie mit plausiblem Rauschen überlastet.

Leitprinzipien:

1. **Mit echtem Brave surfen, nicht Brave nachahmen.** Keine eigenen HTTP-Stacks, kein curl, kein Headless.
2. **Das Rauschen muss dort sichtbar sein, wo der Gegner hinschaut.** Rauschen, das ein Trojaner gar nicht sieht, schützt nicht vor ihm. Es muss in *denselben* Spuren landen (Prozess, Verlauf, Sockets, DNS) und dort ununterscheidbar sein.
3. **Simuliert werden Menschen, nicht Klicks.** Personas mit Hauptinteressen, Arbeit, Alltag und Abschweifungen.
4. **Zeitverhalten kommt von dir, Inhalte von den Personas.** Uhrzeiten und Sitzungslängen werden an deinem echten Verhalten kalibriert.
5. **Ein Befehl, und alles ist aus.**

### 1.1 Nicht-Ziele

- Keine Anonymisierung (kein Ersatz für Tor/VPN).
- Kein Schutz gegen Gegner mit Server-seitigen Daten eingeloggter Konten.
- Kein Schutz gegen einen *gezielten* Analysten, der weiß, dass sias läuft, und Root hat (siehe 2.1).
- Kein Klickbetrug, keine Lasttests, keine Formulare, Logins oder Käufe.

---

## 2. Bedrohungsmodell

| # | Gegner | Sieht | Ziel |
|---|--------|-------|------|
| G1 | Netzbeobachter (ISP, WLAN, staatlich) | Ziel-IPs, DNS, TLS-SNI, Paketgrößen, Timing | Flüsse statistisch ununterscheidbar |
| G2 | DNS-Resolver-Betreiber | Domains + Zeitpunkte | Domain-Mix und Zeitmuster plausibel |
| G3 | **Trojaner mit Nutzerrechten** (Infostealer, Spyware) | Prozessliste und Kommandozeilen, Brave-Profilordner (History, Cookies), offene Sockets, unter X11 auch **Tastatur, Maus, Bildschirm** | Rauschen im ausgewerteten Material nicht trennbar — Ziel gleichwertig zu G1 |
| G4 | Trojaner mit Root bzw. gezielter Analyst | Alles | Nur Aufwand erhöhen, keine Garantie |
| G5 | Besuchte Websites / Tracker | Fingerprint, Verhalten, Cookies | Kein Bot-Flag (sonst Captchas → abweichender Traffic) |

### 2.1 Was G3 realistisch heißt

Ziel ist, dass **automatisierte Auswertung** (Infostealer exfiltriert den Verlauf, Spyware protokolliert
besuchte Domains, Profilbildung aus Sockets/DNS) keine saubere Trennung mehr liefert. Ein Mensch, der
gezielt nach sias sucht, wird Spuren finden (Binary, Konfiguration, Steuerkanal). Diese Grenze wird
offen dokumentiert.

### 2.2 Wichtiger Befund zum aktuellen System: X11 + i3

Der Rechner des Entwicklers läuft unter **X11** (Stand 12/2026). Unter X11 kann *jedes* Programm mit Nutzerrechten ohne Root
**alle Tastatureingaben mitlesen und Screenshots machen** (z. B. per XInput/XRecord). Damit kann ein Trojaner:
- echte Navigationen an Tastatur-/Mauseingaben erkennen (Input-Korrelation),
- deine Passwörter mitschneiden (unabhängig von sias).

**Empfehlung:** Wechsel auf **Wayland mit Sway** (i3-kompatible Konfiguration, fast 1:1 übernehmbar).
Unter Wayland sind fremde Eingaben und Fensterinhalte für normale Programme nicht zugänglich. Das schließt
die größte Lücke gegen G3 — unabhängig von diesem Projekt. sias unterstützt beide Umgebungen; der volle
Anspruch gegen G3 gilt nur unter Wayland.

**Entscheidung (v0.3):** X11/i3 bleibt vorerst. Primäre Zielumgebung ist **X11 + i3**. Folge: Gegen G3
wirkt sias auf Ebene von Prozessen, Sockets, DNS und Dateien — **nicht** gegen Input-Korrelation
(Keylogging). Das ist eine bewusst akzeptierte, dokumentierte Grenze; Wayland-Unterstützung bleibt
als spätere Option im Design erhalten.

---

## 3. Zentrale Designentscheidung: Wie eng sitzt das Rauschen an deinem Brave?

Gegen G1/G2 reicht ein separater Brave. Gegen G3 entscheidet die **Nähe zum echten Browser**. Drei Stufen:

| Stufe | Umsetzung | Schutz G1/G2 | Schutz G3 | Nebenwirkungen |
|-------|-----------|--------------|-----------|----------------|
| **S1 – Eigene Instanz** | Eigener Brave-Prozess mit eigenem `--user-data-dir`, unsichtbarer Bildschirm (Xvfb/headless Sway) | ✅ | ❌ Zweiter Prozessbaum, eigener Profilordner, doppelte Brave-Hintergrundpings (Updates, Statistik) → trivial trennbar | Keine |
| **S2 – Eigene Profile im selben Brave** | Rausch-Profile (eines pro Persona) laufen *im selben Brave-Prozess* wie du; Steuerung über eine Erweiterung im Rausch-Profil; Fenster auf einem versteckten i3/Sway-Workspace | ✅ | ⚠️ Prozess und Sockets gemischt; Verlauf aber in getrennter Datei pro Profil | Gering; Rausch-Fenster existiert in deiner Sitzung |
| **S3 – Dein Profil** | Rauschen läuft in *deinem* Brave-Profil, in Hintergrund-Tabs/-Fenster | ✅ | ✅ Verlauf, Cookies, Cache, Prozesse vollständig gemischt | **Deutlich:** dein Verlauf, deine Autovervollständigung und Empfehlungen (YouTube, Twitch …) werden verschmutzt; Rauschen surft dort, wo du eingeloggt bist |

**Entscheidung (v0.3): S2.** S1 dient nur noch als Testaufbau in P0 (Fingerprint-Nachweis). S3 entfällt —
dein Verlauf und deine Empfehlungen bleiben unberührt.

### 3.1 Was S2 konkret bedeutet

- Im Brave-Profilmenü gibt es **ein zusätzliches Profil pro Persona** mit unauffälligem Alltagsnamen (3.4). Dort und **nur dort** surfen die Personas. **Immer nur ein Rausch-Profil ist gleichzeitig aktiv**; beim Persona-Wechsel wird das Fenster des alten Profils geschlossen und das neue geöffnet.
- **Du kannst es jederzeit ansehen:** Profil öffnen → Verlauf (`Strg+H`), Cookies, Downloads usw. zeigen alles, was passiert ist. Dafür gibt es `sias inspect`: pausiert das Rauschen und öffnet das Profil, damit sich deine Klicks dort nicht mit dem Rauschen vermischen. `sias resume` setzt fort.
- In den Rausch-Profilen wird **nichts eingeloggt** und **Brave Sync bleibt aus**. Cookies, Verlauf und Logins deines Hauptprofils sind von Brave strikt getrennt — eingeloggte Seiten in deinem Profil sind nicht betroffen (die frühere Frage zu eingeloggten Diensten entfällt).
- Rausch-Tabs sind **stummgeschaltet** (Videos) — am Netzwerkverkehr ändert das nichts. Benachrichtigungs-, Standort- und Kamera-Anfragen werden immer abgelehnt.
- Das Rausch-Fenster liegt unter i3 im **Scratchpad** bzw. auf einem nicht genutzten Workspace; du siehst es nicht.

### 3.2 Grenze von S2 gegenüber G3 (ehrlich)

Was du in den Rausch-Profilen sehen kannst, kann ein Trojaner auch sehen: Der Verlauf liegt in einer eigenen
Datei (`Profile N/History`). Ein Trojaner *kann* also die Profile auseinanderhalten. Er kann aber
nicht ohne Weiteres sagen, **welches** Profil der „echte“ Mensch ist: Die Rausch-Profile sehen aus wie
weitere, real genutzte Profile eines Haushalts (eigene Interessen, kalibriert an deinen Uhrzeiten). Auf Prozess-,
Socket- und DNS-Ebene ist alles im selben Brave-Prozess vermischt. Unter X11 bleibt zusätzlich die
Input-Korrelation (2.2).

### 3.4 Profilnamen und Zuordnungsschlüssel

Die Personas sind fiktiv, ihre Namen tauchen deshalb **nirgends in Brave** auf. Jedes Rausch-Profil
bekommt einen unauffälligen Alltagsnamen, wie ihn echte Nutzer vergeben, dazu einen Brave-Standard-Avatar.
Der Name lehnt sich lose an den Schwerpunkt der Persona an, damit du ohne Hilfsmittel zuordnen kannst:

| Brave-Profilname | Avatar (Vorschlag) | Persona |
|------------------|--------------------|---------|
| Freizeit | Gamepad / Blau | Jonas |
| Projekte | Werkzeug / Orange | Frank |
| Dokumente | Ordner / Grün | Rana |
| Privat | Mond / Dunkelblau | Karim |
| Arbeit | Laptop / Grau | Elias |
| Lesen | Buch / Braun | Ahmad |
| Finanzen | Diagramm / Gelb | Daniel |
| Familie | Haus / Rot | Lea & Tim |
| Persönlich | Stern / Violett | Nico |

- Intern verknüpft sias Personas mit Braves Ordnernamen (`Profile 4` usw.), nicht mit Anzeigenamen.
- `sias profiles` zeigt die Zuordnung jederzeit an. Namen und Avatare sind in der Konfiguration änderbar.
- Dein eigenes Profil bleibt unverändert.

### 3.3 Technische Knackpunkte (in Phase P0 zu klären)

- **Zuletzt genutztes Profil:** Brave merkt sich das zuletzt aktive Profil (`Local State`) und öffnet es beim nächsten Start. sias muss sicherstellen, dass beim Start immer **dein** Profil erscheint und die Profilauswahl beim Start ausgeschaltet bleibt.
- **Brave läuft nicht:** Wenn du Brave beendest, endet auch das Rauschen. Im autonomen Modus muss sias Brave selbst starten, ohne auffällige Kommandozeile, und so, dass dein späterer Start ganz normal dein Profil öffnet.
- **Beendest du Brave** (`Strg+Shift+Q`), wird das als normales Ereignis behandelt, ohne Fehlermeldung und ohne sofortigen Neustart.

- **Verdeckte Fenster:** Chromium drosselt Fenster, die minimiert/verdeckt sind (Timer, Rendering, ggf. Lazy-Loading) — das würde das Lademuster verändern. Der Brave-Schalter gegen Drosselung wäre in der Kommandozeile sichtbar und scheidet aus.
  **Ergebnis P0 (06.12.2026):** Im i3-Scratchpad meldet die Seite `visibilityState: hidden` → gedrosselt. Auf einem virtuellen Monitor rechts neben dem echten (`xrandr --fb` + `xrandr --setmonitor sias-virt 1366/1x768/1+1920+0 none`, i3-Workspace „sias“) meldet sie `visible`. Die Maus bleibt auf dem echten Bildschirm (Zeiger ist auf CRTC-Flächen begrenzt). → `sias drive -virt`. Der Daemon legt Monitor und Workspace beim Start an und entfernt sie beim Beenden; die i3-Bar wird auf die echten Ausgänge beschränkt, sonst wandert das Tray auf den virtuellen Monitor.
- **Fenster schließen:** Brave ignoriert `WM_DELETE_WINDOW` von i3 für diese Fenster. Aufräumen geht nur über die Erweiterung (`chrome.windows.remove`). Ohne `--new-window` landet die Park-Seite als Tab in einem offenen Fenster des Profils und holt es nach vorn (Fokusverlust).
- **Steuerung S2:** Fernsteuerung über `--remote-debugging-port` am echten Browser ist verboten — der Port wäre für jeden Trojaner ein Generalschlüssel zu deinen Sitzungen. Stattdessen: eigene Erweiterung + Native Messaging zum Daemon. Klärung, ob die `chrome.debugger`-API (echte Eingabeereignisse) ohne sichtbaren Warnbalken nutzbar ist.
  **Ergebnis P0 (06.12.2026): nein.** Eingaben über `Input.dispatchMouseEvent` sind zwar `isTrusted: true`, aber Brave zeigt den Balken „… started debugging this browser“ in **allen** Fenstern, auch in denen deines Profils, und er bleibt nach dem Abhängen noch eine Weile stehen. Im Rausch-Fenster kostet er 56 px Seitenhöhe. → `chrome.debugger` scheidet aus. Eingaben laufen über Content-Scripts (`isTrusted: false`, für Seiten erkennbar). Echte Eingaben wären nur über X (XTest mit eigenem Zeiger, MPX) möglich – Prüfung in P1.
- **Brave-Spezifika:** Shields-Einstellungen, Filterlisten, Fingerprint-Randomisierung („Farbling“), Brave-eigene Hintergrunddienste müssen im Rausch-Profil identisch zu deinem sein, sonst unterscheidet sich das Ladeverhalten.

---

## 4. Systemübersicht

```
┌────────────────────────────── sias (eine Go-Binary, systemd --user) ────────────────────────────────┐
│                                                                                                      │
│  Kalibrierung ──▶ Zeitmodell/Scheduler ──▶ Persona-Engine ──▶ Navigations-Agent ──▶ Safety-Filter   │
│  (dein Verlauf,      (wann, wie lange,       (wer surft gerade,   (Links, Scrollen,     (Blocklisten, │
│   nur Statistik)      wie viel)               worüber)             Tippen, Tabs, Video)  Rate-Limits) │
│                            ▲                                                   │                     │
│  Ressourcen-Wächter ───────┘  (Bandbreite, Latenz, RAM, CPU, Nutzeraktivität)  ▼                     │
│                                                                       Browser-Adapter               │
│  Kill-Switch / CLI                                                    (S2: Erweiterung im Rausch-Profil│
│                                                                        + Native Messaging; S1 nur Test)│
└──────────────────────────────────────────────────────────────────────────────┼───────────────────────┘
                                                                               ▼
                                                       Brave 1.x (dieselbe installierte Binary wie du)
```

---

## 5. Funktionale Anforderungen

### 5.1 Browser

| ID | Anforderung | Prio |
|----|-------------|------|
| F-B1 | Steuerung der **installierten Brave-Binary** (`/usr/bin/brave-browser`), automatisch gleiche Version wie bei dir. | Muss |
| F-B2 | Verifiziert identische Fingerprints: JA4, HTTP/2 (Akamai-Format), HTTP/3/QUIC, Header-Reihenfolge, `sec-ch-ua` inkl. Brave-Kennung. | Muss |
| F-B3 | Kein Headless-Modus. S1: unsichtbares Display; S2: versteckter Workspace. | Muss |
| F-B4 | Keine Automatisierungsartefakte (`navigator.webdriver`, Automation-Flags, Debugging-Port). | Muss |
| F-B5 | Rausch-Profile mit identischen Shields-/Datenschutz-Einstellungen und Erweiterungen wie dein Profil. | Muss |
| F-B6 | Persistentes Profil (Cookies, Cache) → wiederkehrender Besucher, Cache-Treffer, 304-Antworten. | Muss |
| F-B7 | Gleiche DNS-Konfiguration wie dein Brave (System-Resolver bzw. dieselbe DoH-Einstellung). | Muss |

### 5.2 Verhalten / Navigation

| ID | Anforderung | Prio |
|----|-------------|------|
| F-N1 | Sitzungen statt Einzelaufrufe: Einstieg (getippte Domain, Lesezeichen, Suche, Link aus Feed/Discord-artig) → Folge über **tatsächlich vorhandene Links**. | Muss |
| F-N2 | Verweildauer aus Langschwanz-Verteilungen, abhängig vom Seitentyp; kalibriert an deinen Werten (5.4). | Muss |
| F-N3 | Realistisches Scrollen (löst Lazy-Loading, Infinite Scroll, Analytics aus). | Muss |
| F-N4 | Tabs, Zurück, Neuladen, Abbruch während des Ladens, Hintergrund-Tabs. | Soll |
| F-N5 | Suchanfragen werden **getippt** (inkl. Tippfehler, Pausen) → echte Suggest-Requests. | Muss |
| F-N6 | Video: YouTube-Tutorials, Nachrichtenvideos, Erwachsenenplattformen u. a. mit plausibler Laufzeit; Qualität über Budget gesteuert. | Muss |
| F-N7 | Browser-Games: Seiten laden, Spiel starten, eine Weile „idlen“/interagieren (WebSocket-Verkehr entsteht real). | Soll |
| F-N8 | Foren: Threads lesen, Seitenblättern, Suche innerhalb des Forums. | Muss |
| F-N9 | Read-only-Garantie: nie absenden, nie einloggen, nie Buttons außer Navigation/Medien-Play/Cookie-Banner. | Muss |

### 5.3 Personas

Eine Persona repräsentiert **einen ganzen Menschen**, nicht nur ein Hobby.

| Baustein | Anteil (Richtwert) | Beispiel „Gamer“ |
|----------|--------------------|------------------|
| Hauptfokus / Hobby | 40–60 % | Browser-Game-Portale, Game-Wikis, Reddit-Subs, Patchnotes, Let's-Play-Videos |
| Arbeit / Ausbildung | 10–25 % | z. B. Azubi Einzelhandel: Schichtplan-Tool-Startseite, Fachartikel |
| Alltag | 15–25 % | Wetter, Nachrichten, Online-Banking (öffentliche Seiten + Login-Seite, **nie** Login), Shopping, Maps, ÖPNV, Behörden, Gesundheit, Rezepte |
| Abschweifungen | 5–15 % | Wikipedia-Kaninchenbau, spontane Recherche zu fremden Themen, aktuelle Nachrichtenlage |

| ID | Anforderung | Prio |
|----|-------------|------|
| F-P1 | Personas als Dateien anlegbar (TOML), Beispiel unten. Mitgeliefert: Katalog aus 5.3.1. | Muss |
| F-P7 | Sprachen **Deutsch, Englisch, Arabisch**; jede Persona hat ein eigenes Sprachprofil (z. B. 70 % de / 30 % en oder 50 % ar / 40 % de / 10 % en). Die `Accept-Language`-Einstellung ist pro Profil passend zur Persona fest eingestellt (z. B. Rana `ar, de, en`, Frank `de, en`). | Muss |
| F-P8 | Erwachseneninhalte als normaler Bestandteil menschlichen Verhaltens: kleiner Anteil bei einigen Personas, hoher Anteil bei drei dedizierten Personas (Karim, Elias, Nico); Regeln siehe F-X1a–X1c. | Muss |
| F-P9 | **Mehrsprachige Suchbegriffe:** Personas kombinieren Suchen in de/en/ar innerhalb einer Sitzung (z. B. erst arabisch, dann dieselbe Sache auf Englisch nachgesucht), wie mehrsprachige Menschen es tun. | Muss |
| F-P10 | Persona-spezifische Filterprofile (5.7): Jede Persona hat ein eigenes Regelwerk für Quellen und Link-Folgen; die absoluten Sperren (F-X1) gelten immer. | Muss |
| F-P2 | Mehrere Personas aktiv mit Gewichten; Wechsel **pro Sitzung**, nicht pro Klick. Jede Persona surft ausschließlich in ihrem eigenen Brave-Profil; gleichzeitig ist immer nur eines geöffnet. | Muss |
| F-P3 | Stabilität über Wochen mit langsamer Drift (neue Spiele, neues Auto-Projekt). | Soll |
| F-P4 | Aktualität: News, Trends, neue Threads fließen ein. | Soll |
| F-P5 | **Themen-Überlappung mit dir:** Eine automatisch erzeugte „Basis-Persona“ deckt grob deine eigenen Interessensgebiete ab (nur Kategorien, keine URLs). Sonst wäre „alles Gaming ist Rauschen, der Rest ist echt“ eine einfache Trennregel. | Muss |
| F-P6 | Persona-Editor/Generator später: aus Stichworten („Autoteile, BMW E46, Foren“) Seed-Listen aufbauen. | Kann |

Format und konkrete Seiten- und Suchlisten: Verzeichnis [`personas/`](personas/README.md), eine TOML-Datei pro Persona.

### 5.3.1 Persona-Katalog (Vorschlag)

Kriterien: nachvollziehbare Lebensläufe, verschiedene Altersgruppen und Lebenslagen, jede mit Arbeit
und Alltag, verschiedene Sprachmischungen, deutliche Unterschiede im Seitenmix (Mainstream vs. Nische,
Text vs. Video). Jede Persona hat ihr eigenes Brave-Profil — nach außen wirkt das wie ein Haushalt
mit mehreren Menschen, die sich einen Rechner teilen.

| # | Persona | Hauptfokus | Arbeit | Alltag / Abschweifung | Sprachen | Traffic-Charakter |
|---|---------|------------|--------|------------------------|----------|-------------------|
| 1 | **Jonas, 26, Fachinformatiker** | Browser-Games, Game-Wikis, Steam-Shop, Reddit-Gaming-Subs, Patchnotes | Stack Overflow, GitHub, Doku, heise/golem | Pizza-Lieferdienst, Bundesliga, Erwachseneninhalte (gering) | de 60 / en 40 | Viele kurze Seiten, abends lang |
| 2 | **Frank, 47, KFZ-Mechatroniker & Maker** | Alles, was man selbst bauen kann: FPV-Drohnen (Betaflight, ArduPilot), PC-Hardware, Elektronik-DIY (Arduino, ESP32, Löten), bootfähige USB-Sticks und eigene Linux-Systeme, Low-Level-Programmierung (Assembler, C, OSDev-Wiki, Bootloader), 3D-Druck (Printables, Slicer-Doku), eigene Platinen (KiCad, PCB-Fertiger), SDR/Funk, Retro-Computing, Hackaday-artige Projektseiten | Auto-Foren, Teilekataloge, Reparaturvideos, Werkstatt-Ausrüster | Bauteil-Shops, Datenblätter, Kleinanzeigen, Wetter, Online-Banking (Login-Seite) | de 50 / en 50 | Lange Recherche-Ketten, Datenblätter (PDF), Foren-Threads, YouTube-Tutorials, viele Nischen-Seiten |
| 3 | **Rana, 34, Pflegefachkraft, deutsch-syrisch** | Arabische Nachrichten (BBC Arabic, Al Jazeera, Sky News Arabia, Asharq Al-Awsat u. a.), **Regierungs- und Behördenseiten umfassend:** BAMF, Ausländerbehörden verschiedener Städte, Bundesagentur für Arbeit, Familienkasse, Make-it-in-Germany, Handbook Germany (arabisch), Botschaften/Konsulate, Regierungsportale arabischer Staaten | Pflege-Fachportale, Anerkennung ausländischer Abschlüsse, Weiterbildungen | Gebetszeiten, arabische Koch- und Familienkanäle, Flugpreise, Geldtransfer-Infos, deutsche Nachrichten | ar 65 / de 30 / en 5 | Textlastig, viele PDF-Formulare und Merkblätter, lange Lesezeiten |
| 4 | **Karim, 29, Schichtarbeiter Logistik, Single** | **Erwachseneninhalte intensiv** (lange Videositzungen, mehrere legale Plattformen), Suchbegriffe gemischt **ar/en/de** | Schichtplan, Jobbörsen | Fußball, Sportwetten-Quoten (lesen, nie wetten), Gaming-Videos, Nachrichten auf Arabisch und Deutsch | de 45 / ar 35 / en 20 | Videolastig, späte Uhrzeiten |
| 5 | **Elias, 31, Backend-Entwickler, Single** *(neu, Karim-ähnlich)* | **Erwachseneninhalte intensiv**, Suchbegriffe gemischt ar/en/de | Programmierung: Go/Rust/Python-Doku, GitHub, Stack Overflow, Hacker News, Tech-Blogs, Konferenzvideos | Mechanische Tastaturen, Kaffee, Serien, Nachrichten (ar/de) | en 45 / de 30 / ar 25 | Tagsüber Doku-Ketten, abends videolastig |
| 6 | **Ahmad, 41, Lehrer & Islamwissenschaft-Interessierter** *(neu)* | **Islamische Inhalte und Textquellen-Recherche:** Online-Bibliotheken klassischer arabischer Werke (z. B. al-Maktaba al-Shamela, Waqfeya, Archive.org-Sammlungen), Hadith- und Koran-Portale (Dorar, Sunnah.com, Quran.com), Tafsir, Fiqh, Geschichte, Biografien — **themenoffen**, quer durch alle Kapitel und Fragestellungen, Volltextsuche in den Bibliotheken | Schulportale, Unterrichtsmaterial | Englisch-/deutschsprachige Islamwissenschaft (Unis, Fachzeitschriften, Wikipedia), Moscheegemeinden, Nachrichten | ar 70 / en 20 / de 10 | Sehr textlastig, lange Lesezeiten, Seiten-für-Seiten-Blättern in Büchern, PDF-Downloads |
| 7 | **Daniel, 33, Vertrieb, Finanz-Hobby** | Börsen- und Krypto-Kurse, Finanzforen, Wirtschaftsnachrichten (en-lastig) | CRM-Startseiten, LinkedIn (öffentlich), Branchen-News | Fitness, Autokauf, Urlaubsbuchung, Erwachseneninhalte (gering) | de 50 / en 50 | Häufige kurze Kursabfragen, über den Tag verteilt |
| 8 | **Lea & Tim, 38, Eltern (geteilter Familienrechner)** | **Familie umfassend:** Elterngeld, Kindergeld, Mutterschutz/Elternzeit (familienportal.de, Familienkasse), Kita-Suche und -Platzvergabe, Schulsystem und Schulwechsel, Kinderarzt, Impfkalender, Entwicklung und Erziehung, Elternforen, Familienrecht, Unterhalt, Ausflüge, Kinderkleidung | Teilzeit Büro / Handwerk | Arzttermine (Buchungsportale, öffentlich), Rezepte, Urlaub mit Kindern, Streaming-Serienseiten | de 85 / en 15 | Kurze Sitzungen, viele Behörden-/Ratgeberseiten, Wochenende stärker |
| 9 | **Nico, 35, Grafikdesigner** *(neu, Fetisch-Profil)* | **Erwachseneninhalte mit Fetisch-Schwerpunkt**, mehrere Kerne (z. B. BDSM, Latex/Leder, Rollenspiel, Fuß-Fetisch u. a. legale Nischen), Fetisch-Communities und -Foren, Erklärseiten, Shops; Suchbegriffe gemischt de/en/ar | Design-Portfolios, Stock-Fotos, Schriften, Adobe-Tutorials | Nachtleben/Events, Mode, Musik, Nachrichten | en 50 / de 35 / ar 15 | Bild- und videolastig, Nischen-Domains, Abend/Nacht |

Hinweise:
- Arabischsprachiger Traffic kommt aus den Personas 3, 4, 5, 6 und 9 — bewusst als normale Menschen mit Arbeit, Familie und Alltag gestaltet, ohne Klischees.
- Personas lassen sich ein-/ausschalten und gewichten; eigene Personas legst du als TOML-Datei an.
- Erwachseneninhalte: Personas 4, 5 und 9 intensiv, Personas 1 und 7 gering, die übrigen nicht.
- Kein Live-Streaming-Schwerpunkt mehr (Twitch-IRL gestrichen); Video kommt aus Tutorials, Nachrichten und Erwachsenenplattformen.

### 5.4 Kalibrierung an deinem Verhalten

| ID | Anforderung | Prio |
|----|-------------|------|
| F-K1 | Lokale Auswertung deines Brave-Verlaufs (`History`-SQLite, Kopie bei laufendem Brave): Tages-/Wochenprofil, Sitzungslängen, Seiten pro Sitzung, Verweildauer (`visit_duration`), Anteil getippt/Link/Lesezeichen, Verhältnis Mainstream/Nische (Rang der Domains), Themenkategorien. | Muss |
| F-K2 | **Gespeichert werden nur Verteilungen**, nie URLs oder Domains. | Muss |
| F-K3 | Periodische Neukalibrierung (z. B. wöchentlich), gleitendes Fenster. | Soll |
| F-K5 | Aktivitätserkennung: Leerlaufzeit (X11: XScreenSaver-Erweiterung; Wayland: `ext-idle-notify`), Bildschirmsperre, Deckel. | Muss |

### 5.5 Betriebsmodi & Zeitmodell

| ID | Anforderung | Prio |
|----|-------------|------|
| F-S1 | Modi: **parallel** (nur wenn du aktiv bist), **autonom** (auch ohne dich, nach deinem Tagesprofil), **gemischt** (Standard). Umschaltbar per CLI, auch zeitgesteuert. | Muss |
| F-S2 | Kein periodisches Muster (keine Cron-Takte, keine vollen Minuten). | Muss |
| F-S3 | Im autonomen Modus folgt die Aktivität deinem kalibrierten Tagesprofil (nicht 24/7 Dauerbetrieb). | Muss |
| F-S4 | Pause bei Videocalls/Vollbild/hoher Last (konfigurierbar). | Soll |

### 5.6 Kill-Switch & Steuerung

| ID | Anforderung | Prio |
|----|-------------|------|
| F-U1 | `sias kill`: beendet sofort Daemon, alle Rausch-Tabs/-Fenster bzw. die Rausch-Instanz, alle Timer. Danach erzeugt sias **keinen einzigen Request** mehr. | Muss |
| F-U2 | Nach `kill` kein Neustart (kein Watchdog, keine Autostart-Wiederbelebung), bis `sias enable`. | Muss |
| F-U3 | `sias status` zeigt eindeutig: an / pausiert / aus. | Muss |
| F-U4 | `sias pause 2h`, `sias mode parallel|autonom|gemischt`, `sias persona …`. | Muss |
| F-U5 | Optional i3/Sway-Tastenkürzel für Kill/Pause (Vorlage in der Doku). | Soll |
| F-U6 | Kein Tray-Icon, keine Benachrichtigungen im Normalbetrieb (läuft unauffällig im Hintergrund). | Muss |
| F-U7 | Technisch: systemd-User-Service in eigener cgroup → `kill` beendet garantiert alle Kindprozesse; bei S2 schließt die Erweiterung alle Rausch-Tabs und geht in Ruhe. | Muss |

### 5.7 Safety-Filter (Pflicht)

| ID | Anforderung | Prio |
|----|-------------|------|
| F-X0 | **Grundsatz:** sias darf nichts tun, was dich strafrechtlicher Verfolgung aussetzen könnte. Im Zweifel wird ein Aufruf unterlassen. | Muss |
| F-X1 | Absolute Sperren (nicht abschaltbar, gelten für **alle** Personas): strafbare Inhalte (u. a. Darstellungen Minderjähriger, Tier- und Gewaltpornografie), Propaganda- und Verbreitungsseiten terroristischer Organisationen sowie Anleitungen zu Anschlägen (Domain-Sperrlisten), Malware/Phishing, Drogen-/Waffenhandel. | Muss |
| F-X1a | Erwachseneninhalte **erlaubt** (inkl. legaler Fetisch-Nischen), aber nur auf einer kuratierten **Positivliste** von Plattformen, Communities und Shops. Kein Link-Folgen zu fremden, ungeprüften Domains. | Muss |
| F-X1b | Innerhalb der Plattformen: Titel-/Tag-Filter gegen alles, was auf Minderjährige, fehlende Einwilligung, Tiere oder sonst strafbare Inhalte hindeutet → Seite wird nicht aufgerufen. Im Zweifel nicht aufrufen. Gilt in allen drei Sprachen. | Muss |
| F-X1c | Altersverifikations-Sperren, Bezahlschranken und Konto-Pflicht werden nicht umgangen; die Persona verlässt die Seite wie ein Mensch. | Muss |
| F-X1d | **Persona Ahmad:** **kein Themen- oder Stichwortfilter** innerhalb der Bibliotheken und Portale klassischer islamischer Literatur und der Islamwissenschaft — jedes Kapitel, jedes Thema, jede Suche ist erlaubt. Das Lesen klassischer Quellen ist legitime Lektüre und Recherche. Es gelten nur F-X0/F-X1 (Domain-Ebene). | Muss |
| F-X1e | Neu entdeckte Domains (alle Sprachen) durchlaufen vor dem ersten Aufruf die Prüfkette aus 5.8 (F-D7). | Muss |
| F-X2 | Keine Werbeklicks. | Muss |
| F-X3 | Keine Formulare, Logins, Uploads, Käufe, Downloads ausführbarer Dateien. | Muss |
| F-X4 | Rate-Limits pro Host; keine Last auf kleine Nischen-Seiten. | Muss |
| F-X5 | Prüfung jedes Ziels (inkl. Redirects) vor dem Aufruf. | Muss |

### 5.8 Selbstständiges Browsing (Entdeckung)

Die Seitenlisten in `personas/` sind **Startpunkte, keine Grenzen**. Ein echter Mensch landet ständig
auf Seiten, die er vorher nicht kannte; ohne Entdeckung wäre das Rauschen an seinem festen
Domain-Vorrat erkennbar, und alle sias-Installationen sähen gleich aus.

| ID | Anforderung | Prio |
|----|-------------|------|
| F-D1 | **Entdeckungsquellen:** (a) Links auf besuchten Seiten, intern und extern; (b) Suchergebnisse der Persona-Suchmaschinen, auch Seite 2 oder spätere Treffer; (c) Empfehlungen der Seiten selbst (verwandte Videos, „Ähnliche Themen“, Sidebar, Forenverweise); (d) Nachrichten- und RSS-Feeds; (e) Wikipedia-Verweise und Einzelnachweise. | Muss |
| F-D2 | **Suchbegriffe wachsen:** Startbegriffe werden variiert (Synonyme, Tippfehler, Anschlussfragen) und aus gelesenen Seiten erweitert (Überschriften, Fachbegriffe, „Andere suchten auch“, Vorschläge der Suchmaschine). Sprachwechsel innerhalb der Sitzung gemäß F-P9. | Muss |
| F-D3 | **Relevanzbewertung:** Jeder Kandidat (Link, Treffer) wird anhand von Linktext, URL, Seitentitel und Seitentext gegen die `themen` der Persona bewertet (mehrsprachige Schlüsselwörter, gewichtet). In P4 optional ein kleines lokales Sprachmodell für Einbettungen statt reiner Schlüsselwörter. | Muss |
| F-D4 | **Erkunden vs. Wiederkehren:** Pro Persona steuern `stammseiten / neu_im_thema / abdriften` das Verhältnis. Die Wahl der Stammseiten folgt einer Zipf-Verteilung (wenige Seiten sehr oft, viele selten), wie bei echten Menschen. | Muss |
| F-D5 | **Persona-Gedächtnis:** Entdeckte Seiten mit hoher Relevanz und wiederholtem Besuch werden zu neuen Stammseiten; ungenutzte verblassen. Dadurch entwickelt jede Persona über Wochen einen eigenen, individuellen Seitenbestand (Drift, F-P3). Das Gedächtnis liegt lokal, nur für dich lesbar (0600). ~~Verschlüsselt, Schlüssel im Kernel-Schlüsselbund (`keyctl`) bzw. aus der Konfiguration~~ – **entfallen (Entscheidung 07.12.2026):** Ein Trojaner mit deinen Rechten (G3) liest den Schlüssel aus dem Schlüsselbund oder der Konfiguration genauso wie die Datei; die Persona-Dateien mit allen Startseiten liegen ohnehin lesbar vor. Verschlüsselung brächte keinen Schutz, nur Aufwand. | Muss |
| F-D6 | **Abdriften:** Ein gewisser Anteil folgt bewusst Links ohne Themenbezug (Nachrichten, Kurioses, Nachbarthemen) und kehrt danach meist zum Hauptthema zurück. | Muss |
| F-D7 | **Prüfkette für neue Domains:** (1) Sperrlisten für Malware/Phishing (z. B. hagezi, URLhaus), (2) Kategorie-Listen (z. B. UT1 Toulouse) gegen F-X1, (3) Abgleich mit Listen terroristischer Organisationen (EU-/UN-Listen) auf Domain- und Seitenebene, (4) Inhaltsprüfung der ersten Seite (Titel, Text, Tags) vor tieferem Navigieren. Bei Treffer: Seite sofort verlassen, Domain dauerhaft sperren. | Muss |
| F-D8 | **Erwachseneninhalte bei der Entdeckung:** Innerhalb der Plattformen der Positivliste freie Navigation (Kategorien, verwandte Videos, Suche der Plattform). Neue Erwachsenen-Domains werden **nicht** automatisch aufgenommen, sondern landen in einer Vorschlagsliste, die du mit `sias review` freigeben kannst. Personas ohne Erwachsenenanteil verlassen Seiten, die als Erwachseneninhalt erkannt werden. | Muss |
| F-D9 | **Ahmad:** Entdeckung innerhalb und zwischen Bibliotheken und wissenschaftlichen Portalen ohne Themenfilter (F-X1d); neue Domains durchlaufen trotzdem F-D7. | Muss |
| F-D10 | **Fallen meiden:** Endlos-Kalender, Session-IDs in URLs, Filter-Kombinationen in Shops, Weiterleitungsketten und Logout-/Aktionslinks werden erkannt und nicht verfolgt. `max_tiefe` begrenzt die Klicks pro Sitzung. | Muss |
| F-D11 | **Rücksicht:** Entdeckte kleine Seiten bekommen strenge Rate-Limits (F-X4). ~~`robots.txt` wird als Hinweis berücksichtigt~~ – **entfallen (Entscheidung 07.12.2026):** Ein Browser ruft `robots.txt` nie auf; täte sias es, wäre genau das ein Merkmal, an dem sich das Rauschen erkennen ließe (gegen G1/G2). | Soll |
| F-D12 | **Einsicht:** `sias discoveries <persona>` zeigt, welche neuen Seiten eine Persona in letzter Zeit aufgenommen hat (aus dem verschlüsselten Gedächtnis, nur auf Abruf). | Soll |

---

## 6. Ununterscheidbarkeit im Detail

| Ebene | Maßnahme |
|-------|----------|
| Netzwerk (G1) | Echte Brave-Binary, gleiche IP/Schnittstelle, Verbindungswiederverwendung, Preconnect — alles vom Browser selbst |
| DNS (G2) | Gleicher Resolver, gleiche Cache-Effekte |
| Zeit | Inter-Seiten-Zeiten aus deinem kalibrierten Profil; Überlappung mit deinen echten Sitzungen |
| Inhalt | Themen-Cluster pro Sitzung, Basis-Persona überlappt deine Themen (F-P5) |
| Gerät (G3) | Stufe S2; unauffälliger Binary-/Service-Name; keine Debug-Ports; **keine Logs darüber, was Rauschen war** (Debug-Logs nur opt-in, im RAM) |
| Eingaben (G3 unter X11) | Nicht lösbar ohne Wayland (2.2). Unter Wayland entfällt der Angriffspunkt für Nutzer-Trojaner. |

---

## 7. Nicht-funktionale Anforderungen

### 7.1 Bandbreite — „du merkst nichts davon“

- **Adaptive Drosselung statt fester Paketbremse:** Der Ressourcen-Wächter misst laufend die Latenz zum Router und die Gesamtauslastung. Steigt die Latenz oder bist du selbst aktiv am Laden, fährt sias **auf Verhaltensebene** zurück (weniger Seiten, kürzere Streams, niedrigere Videoqualität, Pausen). Paket-Drosselung des Browsers wäre selbst ein erkennbares Muster.
- **Obergrenzen (konfigurierbar, Vorschlag):** 10 GB/Tag, 200 GB/Monat. Zum Vergleich: Video in 480p ≈ 0,7–1 GB/h, 1080p ≈ 3–6 GB/h → Videos standardmäßig niedrige bis mittlere Qualität.
- **Abnahme:** Deine Seitenladezeiten verschlechtern sich messbar um höchstens ~10–20 %, nie um ein Vielfaches.

### 7.2 Arbeitsspeicher / CPU

- Ziel: **≤ 1,5 GB zusätzlicher RAM** im Normalbetrieb, harte Grenze 2,5 GB (systemd `MemoryMax` bei S1; bei S2 Tab-Anzahl begrenzen: max. 2–3 Rausch-Tabs). Dein Laptop hat 26 GB — passt komfortabel.
- CPU: niedrige Priorität, Streams in niedriger Auflösung, Spiele/Videos pausieren bei Last.
- Laptop am Netzteil: Akkuschonung nicht kritisch, aber bei Akkubetrieb automatisch drosseln/pausieren.

### 7.3 Datenschutz

- Keine Telemetrie, keine Cloud. Kalibrierung nur als Statistik lokal (F-K2).

### 7.4 Robustheit

- Captchas, Cookie-Banner (Persona-abhängig akzeptieren/ablehnen), hängende Seiten, Brave-Updates werden erkannt; Fehler führen zu Pause, nie zu Dauerschleifen.

### 7.5 Rechtliches (DE/EU, zu prüfen)

- Kein Klickbetrug (F-X2), Nutzungsbedingungen einzelner Seiten, Abruf illegaler Inhalte → Safety-Filter ist Kernanforderung.

---

## 8. Technologie: Go

**Entscheidung (v0.4): Go.** Speicher und Geschwindigkeit entscheiden nicht (Brave verbraucht > 95 %
des RAM, sias wartet fast nur auf den Browser). Für Go sprechen Entwicklungstempo, einfache
Nebenläufigkeit (Scheduler, Wächter, Tabs), die ausgereifte CDP-Bibliothek chromedp und der triviale
ARM64-Build für einen späteren Pi (`GOARCH=arm64 go build`).

Rollenverteilung der Steuerung:
- **S1-Testaufbau (P0) und Validierung:** chromedp über `--remote-debugging-pipe` an einer separaten Brave-Instanz.
- **S2-Betrieb:** Erweiterung im Rausch-Profil + Native Messaging zum Go-Daemon. Ein Debugging-Port am echten Brave bleibt ausgeschlossen (3.3). `chrome.debugger` scheidet aus (sichtbarer Balken in allen Fenstern, siehe 3.3).

Geplante Bausteine: `chromedp`/`cdproto`, `modernc.org/sqlite` (Brave-History lesen, ohne CGO),
`BurntSushi/toml` (Konfiguration, Personas), `jezek/xgb` (X11-Leerlauf, Fenster), `cobra` oder
Standardbibliothek `flag` (CLI).

### 8.1 Ursprüngliche Abwägung (v0.2)

Python war im ersten Entwurf nur als Prototyping-Sprache gedacht. Mit dem Trojaner-Ziel spricht vieles dagegen:

| Kriterium | Python | Go | Rust |
|-----------|--------|----|------|
| Prozessliste | `python3 sias.py` — sofort auffällig | Eine Binary, frei benennbar | Eine Binary, frei benennbar |
| Deployment | venv, Abhängigkeiten | Statische Binary, **Cross-Compile auf ARM64 (Pi) mit einem Befehl** | Statische Binary, Cross-Compile etwas aufwendiger |
| CDP-Bibliothek | Playwright (sehr gut) | **chromedp** — ausgereift, ohne Fremdabhängigkeiten | chromiumoxide / Fork chromey — gut, kleinere Gemeinschaft |
| RAM des Daemons | 50–150 MB | 15–40 MB | 5–20 MB |
| Entwicklungstempo | Hoch | Hoch | Mittel |
| Native-Messaging-Host (S2) | Möglich | Einfach | Einfach |

Die Erweiterung für S2 ist zwangsläufig JavaScript/TypeScript (Manifest V3).

---

## 9. Phasenplan

| Phase | Inhalt | Ergebnis |
|-------|--------|----------|
| **P0 – Machbarkeit** (1–2 Wo.) | Brave per CDP-Pipe auf unsichtbarem Display steuern (S1); Mitschnitt echte vs. gesteuerte Sitzung; JA4/HTTP2-Vergleich; Prototyp Erweiterung + Native Messaging (S2); Klärung `chrome.debugger` | Fingerprints identisch; S2 machbar ja/nein |
| **P1 – MVP** (3–4 Wo.) | Go-Daemon, Kill-Switch, Scheduler, Kalibrierung aus History, 1 Persona, Link-Folgen, Scrollen, Tippen, Safety-Filter v1, systemd | ~~Läuft 24 h stabil~~, Kill verifiziert. **Stand 06.12.2026:** umgesetzt (Persona Jonas, siehe README). **24-h-Test gestrichen (Entscheidung 08.12.2026):** Der Rechner ist nachts immer aus. |
| **P2 – Personas** (4–6 Wo.) | Persona-Format, Katalog aus 5.3.1, Alltag/Abschweifung, Basis-Persona, Video, Bibliotheks-Blättern (Ahmad), Foren, Browser-Games | **Stand 06.12.2026:** Themen-Cluster pro Sitzung, Blättern (Foren, Bücher, Ergebnisseite 2), Sprachen je Persona (F-P7), Sperrlisten-Abgleich der Seitenlisten (F-D7 Schritt 1), Persona-Mischung pro Sitzung (F-P2), Video (F-N6), Suche innerhalb von Seiten (F-N8), Basis-Persona aus Kategorie-Anteilen deines Verlaufs (F-P5), Entdeckung neuer Domains hinter Schalter (Standard aus): Kandidaten, Offline-Prüfkette F-D7 Schritte 1, 2, 4 mit UT1, Gedächtnis mit Verblassen (F-D5; Verschlüsselung bewusst entfallen), F-D12 als `sias entdeckung zeigen`; Schritt 3 offen (UN-Liste ohne Domains); wachsende Suchbegriffe (F-D2) aus ähnlichen Suchanfragen und Überschriften, mit Abwandlungen; mehrsprachiges Nachsuchen im selben Thema (F-P9); Modus befristet umschaltbar (F-S1); `sias selbsttest`; Captcha-Erkennung mit Pause bei Suchmaschinen-Captchas und Zählung (7.4, 10.7); Verweildauer nach Seitentyp (F-N2); Tabs (F-N4: Hintergrund-Tabs, Wechsel, Neuladen, Abbruch bei langem Laden); Test-Instanz für Testsitzungen; Browser-Games im Leerlauf (F-N7, ohne Spielstart wegen F-N9); langsame Drift der Bereiche und Lieblingsseiten (F-P3, F-D4); gelernte Suchbegriffe auch ohne Entdeckung (F-P4). **Stand 08.12.2026:** Startseiten-Prüfung aller zugelassenen Personas in der Test-Instanz, tote und umgeleitete Startseiten korrigiert; Erkennung von Captchas im iframe (DataDome u. a.), Bot-Prüfung über dem Inhalt (YouTube), Sperrseiten nur auf kargen Seiten; „Zustimmen oder Abo“ → Persona, die ablehnt, verlässt die Seite (Entscheidung 07.12.2026); Erwachsenen-Domains fest gesperrt und `sias drive` mit derselben Grenze wie der Daemon (F-X1a); Links in Shadow DOM; Spielfläche nur mit Spielbezug; Links in fremder Schrift untergewichtet; persönliche Seiten (Verlauf, Abos), Ansichtswechsel, Werbekunden- und arabische Richtlinienlinks gesperrt; Bangs in gelernten Suchbegriffen abgewiesen |
| **P3 – S2 + Gerät** | Erweiterungs-Steuerung im echten Brave, versteckter Workspace, Spurenminimierung | Schutz gegen G3. **Stand 08.12.2026:** Steuerung über die Erweiterung umgesetzt; `sias spuren` misst, was G3 sieht; History der Rausch-Profile ohne Erweiterungsseiten und ohne Kennung „von einer Erweiterung“ (vorher 30 %); Umzug auf neutrale Namen und Pfade (`reading-helper`, am 08.12.2026 ausgeführt, erste Sitzung danach fehlerfrei); Native-Messaging-Host ohne ID der Erweiterung in der Kommandozeile. **Entscheidungen 08.12.2026:** Getippte Aufrufe, Lesezeichen und Suchen aus der Adressleiste bleiben eine dokumentierte Grenze – keine echten Tastatureingaben (XTEST) ins Rausch-Fenster, weil es dafür den Fokus bräuchte; alte Besuche mit Kennung „von einer Erweiterung“ (06./07.12.) verblassen, statt gelöscht zu werden. Damit abgeschlossen bis auf diese Grenze. **Stand 11.12.2026:** Neue Tabs per Strg+Klick mit Opener wie bei dir, Anteile aus deinem Verlauf getrennt nach gleicher und anderer Seite (43 % / 64 %, am 12.12.2026 korrigiert), Einstiege 23 %; dafür kurzzeitige Popup-Ausnahme (`contentSettings`), von `sias spuren` geprüft. Links ohne Herkunft in der Test-Instanz 7 %, im Rausch-Profil vorher 44 % (bei dir 21 %) |
| **P4 – Validierung** (laufend) | Klassifikator-Tests (Abschnitt 10) | Messbare Ununterscheidbarkeit. **Stand 08.12.2026:** Geräte-Klassifikator für die History (10.3) als `sias klassifikator`; Ergebnis erst ab 30 Rausch-Sitzungen aussagekräftig. Safety-Korpus (10.6) als `sias korpus`: erfüllt, nachdem eine Lücke behoben war (Sperrwörter mit Bindestrich/Unterstrich). **Stand 11.12.2026:** Zählung des Klassifikators ab der Umstellung auf neue Tabs und Maps-Ausflüge (11.12.2026 21:34) neu begonnen – die Umstellung wirkte aber nicht: Brave behielt ohne neue Build-Nummer das alte Skript der Erweiterung, Zählbeginn deshalb neu: 12.12.2026 14:08; Messung 10.5 bei 3 von 7 Betriebstagen. **Stand 12.12.2026:** Zeitverhalten aus deinem Verlauf: Lesezeit je Seitentyp aus der Vordergrundzeit (Median 6,4 / 22,5 / 9 s statt pauschal 25 s) und Pausen über 2 min (vor 12 % der neuen Seiten); Maps-Ausflüge; Messfehler bei neuen Tabs behoben (Opener im selben Tab ist kein neuer Tab); Erweiterung Build 36, `sias selbsttest` zeigt das wirklich geladene Skript. Installiert am 12.12.2026 14:08. Danach Build 37: Abstände zwischen Seiten, Suchverhalten (Häufigkeit, Treffer, Folgesuchen) und Linkauswahl nach deinem Verlauf; installiert am 12.12.2026 15:04. Danach Build 38: Einstiege und Suchen im selben Tab ohne vorige Seite als Herkunft, je Website nur ein Spiel, Zeitmessung je Seite (nur Zahlen); installiert am 12.12.2026 23:41, Zählbeginn des Klassifikators seitdem. Offen: Lesezeit in echten Sitzungen länger als geplant. **Stand 13.12.2026:** Ursache zum großen Teil gefunden, auch in der Test-Instanz nachstellbar: Bei Web-Apps rechnet Brave die Zeit aller Ansichten dem ersten Besuch zu, sias las jede Ansicht eine volle Lesezeit lang (Seiten mit Ansichten 58 s, du 18 s). Build 39: Die Erweiterung meldet das Dokument (`performance.timeOrigin`), auf Ansichten verweilt die Persona so kurz wie du (Median 4 s, kalibriert); in der Test-Instanz geprüft (YouTube: Ansichten 2–5 s). Zusammen mit „kein Einstieg im neuen Tab nach einer Suche“ und „verschluckte Klicks nicht wiederholen“ installiert am 13.12.2026 19:47, Zählbeginn des Klassifikators seitdem. **13.12.2026:** Abnahmen 10.3 (Klassifikator) und 10.4 (Kill-Test) gestrichen. Häufigkeit und Dauer: sias hatte vom 8. bis 13.12. 11 Sitzungen (Median 15 min), du 24 (Median 32 min über 90 Tage). Korrektur: Startrate je Betriebsstunde aus Bootliste und deinen Sitzungen, im Modus parallel ausgeglichen; laufende Sitzungen enden erst nach 15 min ohne Eingabe (Sperre sofort). Simulation über die echte Laufzeit seit 08.12.: 18 statt 9 Sitzungen (du 26). Nicht installiert |
| **P5 – Optional Pi** | Siehe Abschnitt 11 | |

---

## 10. Abnahmekriterien

1. **Fingerprint:** JA4, HTTP/2-Fingerprint, Header-Reihenfolge identisch zu deinem Brave.
2. **Netz-Klassifikator** (**entfällt, Entscheidung 08.12.2026:** kein Mitschnitt des Netzverkehrs)**:** Mitschnitt echter + synthetischer Traffic, Klassifikator auf Fluss-Merkmalen → **ROC-AUC ≤ 0,6** auf Sitzungsebene (0,5 = Raten).
3. **Geräte-Klassifikator (G3, S2)** (**entfällt, Entscheidung 13.12.2026**, Befehl und Code entfernt)**:** Gleicher Test auf dem, was ein Nutzer-Trojaner sieht (History, Prozesse, Sockets).
4. **Kill-Switch** (**Abnahme entfällt, Entscheidung 13.12.2026**; `sias kill` selbst bleibt, `sias killtest` entfernt)**:** Nach `sias kill` 0 Requests ~~im Mitschnitt~~ über 24 h; kein Prozess übrig. **Entscheidung 08.12.2026:** 24 h Betriebszeit über mehrere Tage (Rechner nachts aus); kein Netz-Mitschnitt – stattdessen keine Besuche und keine Schreibzugriffe in den Rausch-Profilen, kein Lauf des Daemons (`sias killtest`).
5. **Bandbreite/RAM:** Grenzen aus 7.1/7.2 über 7 Tage eingehalten; Ladezeit-Verschlechterung ≤ 20 %. **Entscheidung 08.12.2026:** 7 Betriebstage; Datenvolumen aus dem Zähler des Daemons, Speicher aus Stichproben (`sias messung`); Ladezeit nicht gemessen (keine Netzmessung).
6. **Safety:** Testkorpus gesperrter Kategorien → 0 Aufrufe.
7. **Bot-Erkennung:** Captcha-Rate nicht höher als bei dir.

---

## 11. Recherche: Raspberry Pi statt Laptop?

**Machbarkeit:** Brave gibt es offiziell für ARM64-Linux (64-Bit-Raspberry-Pi-OS nötig) über das normale
apt-Repository. Auf einem Pi 5 läuft Chromium-basiertes Surfen brauchbar; Video ist der Engpass (der
Pi 5 dekodiert nur H.265 in Hardware, H.264/VP9/AV1 von Twitch/YouTube laufen über die CPU). Pi 4 und
älter sind für dauerhaftes Video eher zu schwach.

**Bewertung gegen die Ziele:**

| Kriterium | Laptop | Pi im Heimnetz |
|-----------|--------|----------------|
| Gegen ISP / Leitung hinter dem Router (G1) | ✅ | ✅ Gleiche öffentliche IP durch NAT; zusätzliches Gerät im Haushalt ist normal |
| Gegen WLAN-/Router-Beobachter | ✅ | ❌ Eigene MAC-Adresse/lokale IP → Rauschen trivial dem Pi zuzuordnen |
| **Gegen Trojaner auf dem Laptop (G3)** | ⚠️ S2, siehe 3.2 | ❌ **Der Trojaner sieht den Pi-Traffic überhaupt nicht** — kein Schutz |
| Kalibrierung an deinem Verhalten | ✅ direkt | ⚠️ Nur, wenn der Laptop Statistiken liefert |
| Fingerprint-Gleichheit | ✅ gleiche Binary | ⚠️ Andere Architektur (ARM64), evtl. andere Brave-Version, abweichende Client-Hints/Timing |
| Läuft, wenn Laptop zu ist | ❌ | ✅ |
| Belastung deines Arbeitsgeräts | etwas | keine |

**Fazit:** Für deine Ziele — insbesondere den Trojaner — ist der **Laptop der richtige Hauptort**. Ein
reiner Pi-Ansatz würde nur gegen den Internetanbieter helfen. Sinnvoll ist der Pi **später als
Zusatzknoten**: Er erzeugt Rauschen, wenn der Laptop aus oder zugeklappt ist, und verdichtet das
Haushaltsmuster nach außen. Deshalb wird der Kern plattformunabhängig gebaut (Go → ARM64), sodass der
Pi-Knoten kaum Mehraufwand ist.

---

## 12. Risiken

| Risiko | Gegenmaßnahme |
|--------|---------------|
| Brave-Updates brechen Steuerung | Adapter-Schicht, Tests gegen neue Versionen |
| S2 technisch nicht ohne sichtbare Spuren steuerbar | P0 klärt das früh; Rückfall auf S1 |
| Persona verdächtigt dich (falsche Inhalte) | Strenger Safety-Filter, kuratierte Seed-Listen |
| sias wird bekannt und an Seed-Listen erkannt | Nutzerindividuelle, wachsende Korpora statt fester Listen |
| X11-Keylogging-Lücke | Akzeptiert (2.2); Wayland als spätere Option |

---

## 13. Vergleichbare Projekte

TrackMeNot, AdNauseam, Noiszy, Internet Noise, ISP Data Pollution — alle deutlich einfacher und meist
leicht erkennbar. Differenzierung hier: echter Brave, Kalibrierung am Nutzer, Personas als ganze
Menschen, messbare Ununterscheidbarkeit auch auf dem Gerät.

---

## 14. Offene Fragen

Erledigt: Stufe (S2) · Wayland (ausgeklammert) · eingeloggte Dienste (entfällt mit S2) ·
Sprache (Go) · Sprachen (de/en/ar) · Erwachseneninhalte (zugelassen, inkl. Fetisch-Profil) · Persona-Katalog v2 ·
ein Profil pro Persona, immer nur eines aktiv · Profilnamen · Seitenlisten + Entdeckung.

1. **Seitenlisten (`personas/`):** Durchsehen und ergänzen, was dir fehlt. Ich prüfe die Domains in P2 automatisch.
2. **Nächster Schritt:** Soll ich mit P0 beginnen (Go-Projekt anlegen, Brave-Testaufbau, Fingerprint-Vergleich, Prototyp der Erweiterung)?
