# Hinweise für KI-Agenten

RailTakt: Browserspiel auf dem echten Gleisnetz aus OpenStreetMap. Go-Server und -Importer, TypeScript-
Frontend, PostgreSQL/PostGIS. Aufbau und Datenfluss: [docs/architektur.md](docs/architektur.md).

## Dokumentation immer nachziehen

Jede Änderung ist erst fertig, wenn die Dokumentation dazu passt. Im selben Arbeitsschritt prüfen und
aktualisieren:

| Was sich ändert | Wo es nachgezogen wird |
|---|---|
| Spielregeln, Zahlen, Bedienung – alles, was Spieler merken | `web/hilfe.html` (Hilfe im Spiel) und `web/en/help.html` |
| Spieler-sichtbare Änderung | `internal/release/notes.go`: Eintrag in Spielersprache, Version JJJJ.MM.N (N-te Auslieferung im Monat; noch nicht ausgelieferte Version ergänzen statt neu anlegen) |
| Konzept, Entscheidungen, Parameter und ihre Begründung, umgesetzte Stufen | `docs/spielkonzept.md` |
| Aufbau: neue oder verschobene Pakete, Dateien mit neuer Aufgabe, Datenfluss, Takt-Schleife, API-Gruppen, Datenbanktabellen, Importschritte | `docs/architektur.md` |
| Hilfsprogramme: neue/geänderte Skripte in `scripts/`, Werkzeuge in `cmd/`, Schalter, erzeugte Dateien, Docker-Dienste | `docs/architektur.md` Abschnitt 8, bei Bedarf `README.md` |
| Betrieb auf dem Server (Installation, Datenaufbereitung, Import) | `docs/installation.md` |
| Diagramme: Kontext, Bausteine, Abläufe, Verteilung | `docs/architektur.md` Abschnitt 10 (arc42-Sichten in Mermaid) |
| Sicherheit: neue Dienste oder Datenflüsse, Anmeldung, Sitzungen, Geheimnisse, gespeicherte personenbezogene Daten, Container und Netz | `docs/threagile.yaml` (Bedrohungsmodell), danach Threagile laufen lassen (`docs/architektur.md` Abschnitt 11) |
| Texte, die Spieler sehen (Oberfläche, Server-Meldungen, Hilfe, Release-Notes, Startseite, Datenschutz-Zusammenfassung) | alle Sprachen gleichzeitig, siehe unten |

Reine Umbauten ohne sichtbare Wirkung brauchen keinen Release-Eintrag, wohl aber eine aktuelle
Architektur-Doku. Wenn nichts nachzuziehen ist, das kurz begründen.

## Mehrsprachigkeit

Das Spiel gibt es auf Deutsch (Quellsprache) und Englisch (UK); Konzept und Glossar:
[docs/spielkonzept.md](docs/spielkonzept.md) Abschnitt 11f.

- **Jede Textänderung in allen Sprachen:** Wer einen spielersichtbaren Text neu schreibt oder ändert,
  übersetzt ihn im selben Arbeitsschritt – Oberfläche, Server-Meldungen, Hilfe, Release-Notes,
  Startseite, Datenschutz-Zusammenfassung. Keine Sprache bleibt zurück, auch nicht „vorläufig“.
- **Deutsch zuerst:** Text auf Deutsch formulieren, dann übersetzen. Bei der Hilfe den Stand der
  deutschen Quelle im übersetzten Abschnitt nachführen: `TestHelpTranslationsInSync` schlägt fehl, bis
  die Übersetzung nachgezogen und der Vermerk mit `HELP_SYNC=1 go test ./cmd/server -run
  HelpTranslations` erneuert ist. Neue Fahrzeuge und Vorlagen brauchen einen englischen Namen in
  `internal/game/names_en.go`, neue Güter und Ladestellen `good.<id>` bzw. `fcat.<id>` im Wörterbuch.
- **Glossar einhalten:** Fachbegriffe nach der Tabelle in 11f; neue Begriffe dort ergänzen, bevor sie
  übersetzt werden.
- **Nicht übersetzen:** Eigennamen (Bahnhofsnamen immer aus OSM `name`, Spielernamen, Fahrzeugtypen,
  Marken, „Hbf“) sowie Impressum und deutsche Datenschutzerklärung (rechtsverbindlich).
- **Keine zusammengesetzten Sätze:** Texte mit Namen oder Zahlen sind Vorlagen mit Platzhaltern; der
  Server sendet Codes mit Parametern statt fertiger Sätze, Zahlen und Datum formatiert das Frontend
  über `Intl`.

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
- **Neue Fahrzeuge:** Gelenkfahrzeuge (Teile auf Gelenk oder Jakobs-Drehgestell, nicht trennbar –
  Gelenkstraßenbahn, Gelenktriebwagen, Triebzug) immer als Familie im Baukasten
  (`internal/game/modules.go`, Grafiken mit `go run ./cmd/unitsvg`); gekuppelte Einzelwagen je als
  eigenes Fahrzeug mit Vorlage für den Verband. Nie mehrere Wagen als ein Fahrzeug mit einem Bild
  ([docs/spielkonzept.md](docs/spielkonzept.md), Gelenkfahrzeuge aus Teilen).
- **Neues Spielgebiet** (Import über Thüringen und Deutschland hinaus):
  - Kuratierte Listen um seine Orte ergänzen – Kreuzfahrtterminals und Fernfähren ins Ausland in
    `internal/network/ships.go` (OSM erfasst die Terminals kaum).
  - Eine GTFS-Quelle für das Gebiet finden und in `scripts/region.sh` eintragen (`GTFS_URL`). Der
    deutsche Feed (DELFI) deckt nur Deutschland ab; ohne Fahrplan fallen Bus- und Fähr-Zubringer auf
    die lückenhaften OSM-Linien zurück und werden ungenauer.
- **Commits** nur auf Anweisung des Nutzers; `.idea/claudeCodeEditorTabs.xml` nicht mitcommitten.
- Sprache in Code-Kommentaren, Doku und Oberfläche: Deutsch.
