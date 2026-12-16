# Sicherheit

sias ist ein Werkzeug für Privatsphäre. Eine Schwachstelle kann Nutzer enttarnen, ihnen schaden oder
ihren Rechner angreifbar machen. Bitte melde sie deshalb **vertraulich** und nicht in einem
öffentlichen Issue.

## Wie melden

Über GitHub: im Repository unter **Security → Report a vulnerability** („Private vulnerability
reporting“). Die Meldung ist nur für die Betreuer sichtbar.

Hilfreich sind:

- was betroffen ist (Befehl, Datei, Version bzw. Git-Stand aus `sias version`),
- wie es sich nachstellen lässt,
- was ein Angreifer damit erreichen kann (welcher Gegner aus [THREAT-MODEL.md](THREAT-MODEL.md)).

Bitte schicke **keine** echten Verlaufsdaten, Kalibrierungsdateien, `identity.json` oder Fenstertitel
mit – weder deine noch fremde. Zahlen und gekürzte Beispiele reichen.

## Was als Schwachstelle gilt

- Rauschen lässt sich mit wenig Aufwand automatisch von echtem Surfen trennen, und das steht nicht
  schon als bekannte Grenze in THREAT-MODEL.md (Abschnitt 4 und 5).
- sias gibt Daten preis, die es nicht preisgeben soll: Adressen oder Titel aus deinem Verlauf, deine
  Identität, Inhalte deines eigenen Brave-Profils.
- Der Safety-Filter lässt sich umgehen, sodass eine Persona gesperrte Inhalte aufruft (Malware,
  Phishing, strafbare Inhalte) oder Formulare, Logins, Käufe oder Downloads ausführt.
- Andere Programme oder Websites können sias über den Unix-Socket, den Native-Messaging-Host oder die
  Erweiterung steuern oder Befehle einschleusen.
- sias greift in deine Sitzung ein (Eingaben, Mauszeiger, Fenster deines Profils), wo es das nicht soll.

## Was keine Schwachstelle ist

Die Grenzen aus THREAT-MODEL.md, Abschnitt 4, sind bekannt und gewollt dokumentiert – etwa dass Root
alles sieht, dass X11 Eingaben verrät oder dass Websites Skript-Eingaben erkennen können. Verbesserungen
dazu sind trotzdem willkommen, gern als normales Issue.

## Reaktion

sias ist ein kleines Projekt ohne festes Team. Ziel ist eine erste Antwort innerhalb von zwei Wochen.
Eine Veröffentlichung von Details bitte erst nach einer Korrektur oder nach Absprache.

Unterstützt wird jeweils nur der neueste Stand des Hauptzweigs.
