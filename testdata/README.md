# Testdaten

`personas/` enthält Personas nur für die Tests. Die Tests der Pakete bauen auf ihnen auf und nicht
auf den ausgelieferten Personas in `../personas/`. So brechen die Tests nicht, wenn sich eine echte
Persona ändert, und sie laufen auch dort, wo andere Personas liegen.

| Datei | Zweck |
|---|---|
| `test.toml` | Standard-Persona der Tests (erfunden): Browsergames, Kochen, Studium, Alltag; Profil „Hobby“ |
| `arabisch.toml` | arabischsprachig (erfunden): Nachrichten, Fußball, Technik, Kochen; Profil „Zuhause“ |
| `erwachsen.toml` | wie `test`, Erwachsenen-Anteil 0,45; Profil „Abends“ |
| `ohne-themenfilter.toml` | wie `test`, Themenfilter aus (F-X1d); Profil „Bücher“ |
| `zweitprofil.toml` | wie `test`, Profil „Werkstatt“ (Erweiterung dort fehlt im Test) |

Die Personas sind erfunden und gehören zu niemandem. Sie sollen das Format und die Funktionen
abdecken (Spiele, Video, Unterseiten bei Reddit, Seitensuche, Arabisch), nicht eine echte Persona
abbilden. Sie eignen sich auch als Vorlage für eigene Personas.

Ändere diese Dateien nur, wenn ein Test es verlangt, und passe die Tests mit an.

Weiter auf `../personas/` bleiben die Tests, die gerade die ausgelieferten Personas prüfen:
Gültigkeit (`TestRepoPersonasValid`), Safety-Korpus für alle Personas (`TestCorpusAllPersonas`)
und Sperre der Erwachsenenseiten für alle Personas (`TestAdultHostsBlocked`). Fehlt `../personas/`
(im öffentlichen Repo), überspringen sie sich.
