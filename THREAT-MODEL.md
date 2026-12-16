# Bedrohungsmodell

Dieses Dokument sagt, wovor sias schützen soll, wovor nicht, und welche Spuren es auf einem Rechner
hinterlässt. Es ist bewusst ehrlich: Ein Werkzeug für Privatsphäre, das mehr verspricht, als es hält,
gefährdet die Menschen, die sich darauf verlassen. Hintergrund und Herleitung: PFLICHTENHEFT.md,
Kapitel 1–3 und 6, sowie OPEN-SOURCE.md, Kapitel 1.

## 1. Idee in einem Satz

sias lässt im eigenen Brave in zusätzlichen Profilen erfundene Menschen („Personas“) surfen, damit dein
echtes Surfen in den Spuren, die andere auswerten, nicht mehr sauber von Rauschen zu trennen ist.
Es versteckt nichts und verschlüsselt nichts. Es überlagert.

## 2. Gegner

| # | Gegner | Sieht | Ziel von sias |
|---|--------|-------|---------------|
| G1 | Netzbeobachter (Internetanbieter, WLAN-Betreiber, staatliche Stellen) | Ziel-Adressen, DNS, TLS-SNI, Paketgrößen, Zeitpunkte | Rauschen statistisch nicht von dir zu trennen |
| G2 | Betreiber des DNS-Resolvers | Domains und Zeitpunkte | Domain-Mix und Zeitmuster plausibel |
| G3 | Schadsoftware mit deinen Nutzerrechten (Infostealer, Spyware) | Prozessliste, Brave-Profilordner (Verlauf, Cookies), offene Verbindungen; unter X11 auch Tastatur, Maus und Bildschirm | Automatische Auswertung liefert keine saubere Trennung |
| G4 | Schadsoftware mit Root-Rechten, gezielter Analyst | Alles | Nur Aufwand erhöhen – **keine Garantie** |
| G5 | Besuchte Websites und Tracker | Fingerabdruck des Browsers, Verhalten auf der Seite, Cookies | Kein Bot-Verdacht (sonst Captchas und auffälliger Verkehr) |

## 3. Was sias dafür tut

- **Echter Browser statt Nachahmung.** Alle Aufrufe macht dein Brave selbst, im selben Prozess wie
  du, mit seinem Fingerabdruck, seinen Hintergrundverbindungen und seinem DNS. Kein eigener HTTP-Stack,
  kein Headless-Browser (gegen G1, G2, G5).
- **Eigene Profile, nie dein eigenes.** Die Personas surfen nur in eigenen Brave-Profilen. Dein Verlauf,
  deine Cookies und deine Empfehlungen bleiben unberührt; in den Rausch-Profilen wird nichts eingeloggt.
- **Menschen statt Klicks.** Personas haben Hauptinteressen, Alltag und Abschweifungen, suchen, lesen,
  blättern, schauen Videos an und tippen mit Tippfehlern. Uhrzeiten, Sitzungslängen und Lesezeiten
  kommen aus deinem eigenen Verlauf (Kalibrierung, nur Zahlen, keine Adressen).
- **Variation je Installation.** Erweiterungs-ID, Erweiterungsname, Name des Native-Messaging-Hosts,
  Personas (Generator aus Stichworten) und Verhaltenswerte werden je Installation erzeugt, damit nicht
  alle Installationen gleich aussehen (OPEN-SOURCE.md 1.2).
- **Rücksicht und Sicherheit.** Sperrlisten gegen Malware, Phishing und strafbare Inhalte, Prüfkette
  vor jeder neuen Domain, Rate-Limits je Seite, keine Werbeklicks, keine Formulare, Logins, Käufe oder
  Downloads ausführbarer Dateien (PFLICHTENHEFT.md 5.7).
- **Ein Befehl, und alles ist aus** (`sias kill`). Ohne deine Anwesenheit am Rechner startet keine
  neue Sitzung; Budgets begrenzen Datenvolumen, Akku und Last.

## 4. Was sias nicht kann

- **Keine Anonymität.** sias ersetzt weder Tor noch VPN. Wer deine IP-Adresse sieht, sieht sie weiter.
- **Keine Inhalte verbergen.** Was du aufrufst, wird weiterhin aufgerufen. sias fügt nur anderes hinzu.
- **Eingeloggte Konten.** Was ein Dienst über dein Konto weiß (Suchverlauf bei angemeldeter Suche,
  Käufe, Nachrichten), bleibt dort. Rauschen in anderen Profilen ändert daran nichts.
- **Gezielte Suche nach sias (G4).** Wer weiß, dass sias läuft, und gezielt sucht, findet es (Abschnitt 5).
- **Getrennte Verlaufsdateien (G3).** Jedes Brave-Profil hat eine eigene Verlaufsdatei. Schadsoftware kann
  die Profile also auseinanderhalten. Sie kann nicht ohne Weiteres sagen, welches Profil der echte Mensch
  ist – die Rausch-Profile sehen aus wie weitere Profile eines Haushalts. Auf Ebene von Prozessen,
  Verbindungen und DNS ist alles gemischt.
- **X11 verrät Eingaben.** Unter X11 kann jedes Programm mit deinen Rechten Tastatur und Maus mitlesen.
  Echte Aufrufe folgen auf deine Eingaben, Rauschen nicht. Diese Korrelation hebt sias unter X11 nicht
  auf. sias erzeugt bewusst **keine** künstlichen Eingaben auf X-Ebene (kein XTEST) und bewegt nie
  deinen Mauszeiger – das wäre ein Eingriff in deine Sitzung. Unter Wayland besteht die Lücke nicht.
- **Websites (G5) können Skript-Eingaben erkennen.** Klicks und Tastendrücke der Personas kommen aus
  einem Content-Script der Erweiterung (`isTrusted: false`). Eine Seite, die gezielt darauf prüft, sieht
  das. Das Verhalten ist zudem im öffentlichen Code nachlesbar.
- **Gemeinsames Muster vieler Installationen.** Ähnliche Startseiten bei vielen Nutzern bilden auf
  Netzseite selbst ein Muster. Gegenmittel: Generator, Suchernte und Entdeckung geben jeder Installation
  mit der Zeit einen eigenen Bestand (OPEN-SOURCE.md 1.3).
- **Sensible Themen.** Eine Persona, die Seiten zu Religion, Politik, Gesundheit, Sexualität, Waffen oder
  Drogen besucht, kann dich in manchen Ländern gefährden statt dich zu tarnen. Der Generator warnt und
  verlangt eine ausdrückliche Bestätigung. Was in deinem Land erlaubt ist, musst du selbst prüfen.

## 5. Spuren auf dem Rechner

Wer mit deinen Rechten oder als Root auf dem Rechner sucht, findet unter anderem:

| Spur | Wo | Variiert je Installation |
|------|----|--------------------------|
| Programm und laufender Prozess | `~/.local/lib/<name>/<name>`, Prozessliste | ja (`sias move -name`; vor dem Umzug „sias“) |
| systemd-User-Dienst | `~/.config/systemd/user/<name>.service`, `systemctl --user` | ja, Beschreibung = Erweiterungsname |
| Zustand, Daten, Personas | `~/.local/state/<name>/` (mit einer versteckten Marke, deren Name aus dem Installationsnamen folgt), `~/.local/share/<name>/` | ja |
| Unix-Socket zwischen Dienst und Erweiterung | Laufzeitordner, `bridge.sock` | Ordnername wie oben |
| Native-Messaging-Host | `NativeMessagingHosts/<host>.json` im Brave-Konfigurationsordner | ja (`identity.json`) |
| Erweiterung in den Rausch-Profilen | `Extensions/<id>/` im Profilordner, Erweiterungsseite | ID, Name und Host ja; der Code nennt „sias“ nicht mehr (Build 41), ist aber für alle Installationen gleich |
| Rausch-Profile | `Local State` von Brave, Profilordner | Namen wählt der Nutzer |
| Fenster der Rausch-Profile | eigener i3-Workspace bzw. Scratchpad, virtueller Monitor außerhalb des sichtbaren Bereichs (`xrandr --listmonitors`) | Namen ja (aus dem Installationsnamen) |
| Test-Instanz (nur bei Tests) | eigener Brave-Prozess mit eigenem Profilordner im Zustandsordner | – |

Die **Standardidentität** (Erweiterungs-ID, Name und Host-Name ohne eigene `identity.json`) steht im
öffentlichen Code und ist damit eine bekannte Signatur. Neue Installationen erzeugen deshalb zuerst eine
eigene Identität (`sias setup run identity`). Ältere Installationen ohne `identity.json` behalten
die Standardidentität, bis sie umgestellt werden (OPEN-SOURCE.md 1.2, offen).

Der **Mechanismus** selbst bleibt öffentlich: Erweiterung mit `nativeMessaging` und
`declarativeNetRequest` in einem Nebenprofil, Fenster außerhalb des sichtbaren Bereichs, ein Dienst mit
Unix-Socket. Eine Heuristik auf diese Kombination ist schwerer als ein Namensvergleich, aber machbar.

## 6. Annahmen

- Der Rechner ist zum Zeitpunkt der Installation nicht kompromittiert. Gegen bereits vorhandene
  Root-Schadsoftware hilft sias nicht.
- Brave wird aktuell gehalten. Updates können die Steuerung brechen. `sias selftest` prüft
  Erweiterung, Host und Profile; scheitern Sitzungen trotzdem mehrmals hintereinander, pausiert der
  Dienst, statt es endlos weiter zu versuchen.
- Du nutzt die Rausch-Profile nicht selbst. Jede eigene Anmeldung dort verknüpft sie mit dir.
- Die Personas passen zu deinem Haushalt. Eine Persona, die offensichtlich nicht zu dir passt, ist
  leichter als Rauschen zu erkennen (PERSONA-GENERATOR.md, Überlappung mit dir).

## 7. Datenschutz in sias selbst

- sias liest deinen Verlauf nur, um Zeiten und Anteile je Themenbereich zu berechnen. Gespeichert werden
  Zahlen, keine Adressen und keine Seitentitel.
- sias schneidet keinen Netzverkehr mit und sendet nichts an den Entwickler. Ins Netz gehen:
  - die Aufrufe der Personas, immer über Brave (auch die Suchernte des Generators, dort über die
    Test-Instanz und die HTML-Seite von DuckDuckGo);
  - das Laden der Sperrlisten (hagezi über `raw.githubusercontent.com`, UT1 über
    `dsi.ut-capitole.fr`). Das macht sias **selbst**, nicht über Brave, mit dem HTTP-Client von Go.
    Für einen Netzbeobachter (G1) ist das eine eigene, erkennbare Verbindung – selten, aber
    vorhanden;
  - Pings an das eigene Gateway (Router) während einer Sitzung, um eine langsame Leitung zu
    erkennen. Sie verlassen das lokale Netz nicht;
  - nur im Entwicklerwerkzeug `sias probe` (nicht im Betrieb): ein Aufruf eines Fingerprint-Dienstes
    (`tls.peet.ws`) aus einer eigenen Brave-Instanz.
- Persona-Gedächtnis und gelernte Seiten liegen nur lokal und sind nur für dich lesbar.

## 8. Schwachstellen melden

Siehe [SECURITY.md](SECURITY.md).
