# Hinweise für KI-Agenten

RailTakt: Browserspiel auf dem echten Gleisnetz aus OpenStreetMap. Go-Server und -Importer, TypeScript-
Frontend, PostgreSQL/PostGIS. Aufbau und Datenfluss: [docs/architektur.md](docs/architektur.md).

## Dokumentation immer nachziehen

Jede Änderung ist erst fertig, wenn die Dokumentation dazu passt. Im selben Arbeitsschritt prüfen und
aktualisieren:

| Was sich ändert | Wo es nachgezogen wird |
|---|---|
| Spielregeln, Zahlen, Bedienung – alles, was Spieler merken | `web/hilfe.html` (Hilfe im Spiel) |
| Spieler-sichtbare Änderung | `internal/release/notes.go`: Eintrag in Spielersprache, Version JJJJ.MM.N (N-te Auslieferung im Monat; noch nicht ausgelieferte Version ergänzen statt neu anlegen) |
| Konzept, Entscheidungen, Parameter und ihre Begründung, umgesetzte Stufen | `docs/spielkonzept.md` |
| Aufbau: neue oder verschobene Pakete, Dateien mit neuer Aufgabe, Datenfluss, Takt-Schleife, API-Gruppen, Datenbanktabellen, Importschritte | `docs/architektur.md` |
| Hilfsprogramme: neue/geänderte Skripte in `scripts/`, Werkzeuge in `cmd/`, Schalter, erzeugte Dateien, Docker-Dienste | `docs/architektur.md` Abschnitt 8, bei Bedarf `README.md` |
| Betrieb auf dem Server (Installation, Datenaufbereitung, Import) | `docs/installation.md` |
| Diagramme: Kontext, Bausteine, Abläufe, Verteilung | `docs/architektur.md` Abschnitt 10 (arc42-Sichten in Mermaid) |
| Sicherheit: neue Dienste oder Datenflüsse, Anmeldung, Sitzungen, Geheimnisse, gespeicherte personenbezogene Daten, Container und Netz | `docs/threagile.yaml` (Bedrohungsmodell), danach Threagile laufen lassen (`docs/architektur.md` Abschnitt 11) |

Reine Umbauten ohne sichtbare Wirkung brauchen keinen Release-Eintrag, wohl aber eine aktuelle
Architektur-Doku. Wenn nichts nachzuziehen ist, das kurz begründen.

## Arbeitsweise

- **Erst besprechen, dann bauen:** Größere Änderungen am Spiel (Regeln, Modelle, Datenmodell) vorher
  mit dem Nutzer abstimmen.
- **Alles über Docker** – Go, Node und osmium sind lokal nicht installiert:
  - Go: `docker compose run --rm go sh -c "gofmt -l ./cmd ./internal; go vet ./... && go test ./..."`
  - Frontend: `docker compose run --rm --no-deps frontend sh -c "npm run typecheck && npx vitest run"`
  - Datenbank: `docker compose exec -T db psql -U train -d train`
- **Zeilenenden LF** (`.gitattributes`): Skripte laufen in Linux-Containern, CRLF bricht sie.
- **Lokale Datenbank** ist eine Kopie der Produktion mit echten Spielerdaten: nur lokal verwenden,
  nichts davon nach außen geben.
- **Commits** nur auf Anweisung des Nutzers; `.idea/claudeCodeEditorTabs.xml` nicht mitcommitten.
- Sprache in Code-Kommentaren, Doku und Oberfläche: Deutsch.
