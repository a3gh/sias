# Testdaten

`personas/` enthält Personas nur für die Tests. Die Tests der Pakete bauen auf ihnen auf und nicht
auf den ausgelieferten Personas in `../personas/`. So brechen die Tests nicht, wenn sich eine echte
Persona ändert, und sie laufen auch dort, wo andere Personas liegen.

| Datei | Zweck |
|---|---|
| `test.toml` | Standard-Persona der Tests: fester Stand von `personas/jonas.toml` (13.12.2026) mit eigener id |
| `arabisch.toml` | arabischsprachig, fester Stand von `personas/rana.toml` (13.12.2026); Profil „Dokumente“ |
| `erwachsen.toml` | wie `test`, Erwachsenen-Anteil 0,45; Profil „Privat“ |
| `ohne-themenfilter.toml` | wie `test`, Themenfilter aus (F-X1d); Profil „Bücher“ |
| `zweitprofil.toml` | wie `test`, Profil „Projekte“ (Erweiterung dort fehlt im Test) |

Ändere diese Dateien nur, wenn ein Test es verlangt, und passe die Tests mit an.

Weiter auf `../personas/` bleiben die Tests, die gerade die ausgelieferten Personas prüfen:
Gültigkeit (`TestRepoPersonasValid`), Safety-Korpus für alle Personas (`TestKorpusAllePersonas`)
und Sperre der Erwachsenenseiten für alle Personas (`TestAdultHostsBlocked`).
