# RailTakt

Browserspiel auf dem echten Gleisnetz aus OpenStreetMap. Spieler planen Zugläufe auf einem
gemeinsamen, öffentlichen Netz (Eisenbahn und Straßenbahn). Testgebiet: Thüringen.

## Voraussetzungen

Nur **Docker**. Go, PostGIS und osmium laufen in Containern.

## Erste Schritte

```sh
# 1. OSM-Daten Deutschland laden (~4,9 GB, einmalig)
curl -L -o data/raw/germany-latest.osm.pbf https://download.geofabrik.de/europe/germany-latest.osm.pbf

# 2. Bahnobjekte filtern und Thüringen + 20 km Puffer ausschneiden
docker compose build osmium
docker compose run --rm osmium sh scripts/prepare-data.sh

# 2b. Umgebungsdaten für die Bahnhofsgröße (Gebäude, Flächennutzung, Orte, Freizeitziele)
docker compose run --rm osmium sh scripts/prepare-context.sh

# 2c. Flächen möglicher Güterkunden (Industrie, Werke, Steinbrüche, Silos …)
docker compose run --rm osmium sh scripts/prepare-freight.sh

# 2d. Bus-Zubringer: OSM-Buslinien und GTFS-Fahrplan des VMT (Thüringen)
#     – später aktualisieren ohne Netzimport: go run ./cmd/importer -bus-only, Server neu starten
docker compose run --rm osmium sh scripts/prepare-bus.sh osm
docker compose run --rm --no-deps go sh scripts/prepare-bus.sh gtfs

# 3. Datenbank starten und Netz importieren
docker compose up -d db
docker compose run --rm go go run ./cmd/importer

# 4. Server starten → http://localhost:8080  (Netz-Inspektor: /play/inspector/, nach dem Frontend-Build)
docker compose up server

# Andere Gebiete: dieselben Schritte mit -e REGION=germany bzw. REGION=benelux und
# `go run ./cmd/importer -region <gebiet>` (Benelux lädt seine Länderauszüge selbst;
# Spielwelten: docs/installation.md Abschnitt 13)

# 5. Zugplaner (Frontend) entwickeln → http://localhost:5173/play/ (Hot Reload)
docker compose up frontend
#    oder bauen und vom Go-Server ausliefern lassen → http://localhost:8080/play/
docker compose run --rm frontend npm run build
```

Betrieb auf einem eigenen Server (Docker, nginx, Absicherung): [docs/installation.md](docs/installation.md).

Tests: `docker compose run --rm --no-deps go go test ./...` ·
Typprüfung Frontend: `docker compose run --rm --no-deps frontend npm run typecheck` ·
Tests Frontend (Vitest, Graph und Planer): `docker compose run --rm --no-deps frontend npm test`

## Aufbau

| Verzeichnis          | Inhalt |
|----------------------|--------|
| `cmd/importer`       | Kommandozeilenprogramm: PBF → Netz → PostGIS |
| `cmd/server`         | HTTP-Server: GeoJSON-API, Zuglauf-API, statische Seiten |
| `cmd/unitsvg`        | erzeugt die Draufsichten der Gelenkfahrzeug-Teile (`frontend/public/units/m_*.svg`) |
| `internal/osmdata`   | PBF-Datei in den Speicher laden |
| `internal/topology`  | Import: Knoten, Pfade, Übergänge, Stationen/Haltepositionen, Signale |
| `internal/network`   | Netz zur Laufzeit: Fortsetzungen, Zuglauf prüfen, stabil verankern und nachbauen |
| `internal/freight`   | Güterverkehr: Kundenerkennung (Flächen an Anschlussgleisen), Waren, Gütermodell |
| `internal/busfeed`   | Bus-Zubringer je Station aus GTFS-Fahrplan bzw. OSM-Buslinien, Binnenfähren eingeschlossen (Nachfragebonus) |
| `internal/ferry`     | Fährhäfen: Inselbewohner und -gäste beim Bahnhof am Anleger der Inselfähre |
| `internal/store`     | Datenbankschemata (`net`, `custom`, `game`) und Zugriff |
| `frontend/`          | Spiel und Netz-Inspektor (TypeScript + Vite + MapLibre), Build nach `web/play/` (Inspektor: `web/play/inspector/`) |
| `web/`               | Startseite, Impressum, Datenschutz; `web/play/` = gebautes Frontend |
| `scripts/`           | Datenaufbereitung mit osmium; `world-db.sh` legt Datenbanken für weitere Welten an |

## Netzmodell

- **Knoten** begrenzen Pfade: Weichen (getaggt oder implizit ab 3 Gleisstücken), Kreuzungen,
  Kreuzungsweichen, Gleisenden, Gebietsrand, Haltepositionen und Wechsel der Gleiseigenschaften.
- **Pfade** sind Gleisstücke zwischen zwei Knoten ohne Verzweigung.
- **Übergänge** legen fest, zwischen welchen Pfad-Enden ein Zug durchfahren darf
  (Mindestwinkel 110°, an Kreuzungen nur geradeaus, Spurweiten müssen passen).
- **Haltepositionen** entstehen über eine Fallback-Kette: OSM-`stop_position` → Bahnsteig auf
  angrenzende Gleise projiziert → Bahnhofspunkt auf nahe Streckengleise projiziert (keine Nebengleise).
- **Signale**: echte OSM-Signale plus virtuelle Blocksignale vor Weichen und hinter
  Haltepositionen (nicht bei Straßenbahnen – die fahren auf Sicht).

Datenbank: Schema `net` wird bei jedem Import neu aufgebaut, die Schemata `custom` (eigene
Korrekturen) und `game` (Spielstand) bleiben erhalten.

## Spielablauf

- **Anmelden** über OAuth-Anbieter (OpenStreetMap, Google, GitHub, Discord), Sitzung per Cookie.
  Zugangsdaten in `.env` (Vorlage `.env.example`); ohne sie ist keine Anmeldung möglich.
- **Basen:** Bahnhof einer Verkehrsart (Eisenbahn, Straßenbahn, Schmalspur – ergibt sich aus dem
  Gleis der gewählten Halteposition). Nur dort kauft, verkauft und baut man Fahrzeuge um. Jeder Zug
  belegt einen Stellplatz seiner Heimatbasis (anfangs 2, ausbaubar).
- **Geld** (`internal/game/economy.go`): Startkapital 20.000 €; die erste Basis ist an einer kleinen
  Station (Klasse 6–7) kostenlos. Ausgaben: Basen (nach Größenklasse), Stellplätze, Fahrzeuge,
  Trassengebühr vor jeder Fahrt (Strecke × Streckensatz × Zugfaktor + Stationsentgelte).
  Einnahmen: Fahrgeld beim Aussteigen. Mit `DEV_MODE=1` gibt es Geld per Knopfdruck.
- **Fahrgäste** (`internal/traffic`): Gravitationsmodell zwischen Stationen, die ein gespeicherter
  Zuglauf verbindet; Tagesgang, Versorgung, Verfall, Umsteigen auch zwischen Bahn und Straßenbahn.
  Ein Takt im Server rechnet alle fälligen Halte ab; der Zustand liegt in `game.traffic_state`.
  Zum Abstimmen: `docker compose run --rm go go run ./cmd/econsim -route <id> [-back <id>] -train <einheiten> -every <min>`.
- **Fahrzeuge** stehen im Inventar des Bahnhofs, an dem sie zuletzt angekommen sind – nie im
  Gleisfeld. Losschicken geht von jedem Gleis desselben Bahnhofs bzw. Bahnhofsbereichs, auf einem
  gespeicherten Zuglauf, der dort beginnt und zum Fahrzeug passt (Gleisart, Spurweite).
- **Züge** werden aus Einheiten zusammengestellt (`internal/game/units.go`): Loks, Triebzüge,
  Wagen, Steuerwagen. Umbauen (an-/abhängen, umsortieren) nur an
  Basen. Regeln: mindestens ein Antrieb; elektrische Züge nur unter Fahrdraht (OSM `electrified=no`
  sperrt, fehlende Angabe nicht); Wenden direkt mit Führerstand an beiden Enden, sonst muss die
  Lok umsetzen – das geht nur in Bahnhofsbereichen.
- **Fahrzeitrechnung** (`internal/game/timing.go`): Anfahren mit min(Haftreibung,
  Leistung/(Masse·v)), konstante Bremsung, Höchstgeschwindigkeit = min(OSM-`maxspeed` bzw.
  Standardwert, langsamstes Fahrzeug), Haltezeiten, Zeit fürs Wenden/Umsetzen. Gerechnet wird
  für die Zugmitte – sie hält genau an der Halteposition, der Zug steht also mittig am Bahnsteig.
- **Trassenbuchung** (`internal/game/booking.go`): Beim Losschicken werden Blöcke (Gleis zwischen
  Weichen) und Weichen gegen alle laufenden Fahrten gebucht. Eisenbahn: ein Zug je Block;
  Straßenbahn auf Sicht hintereinander, aber nie gegeneinander. Bei Konflikten wartet der Zug vor
  dem belegten Abschnitt oder fährt später ab – wer zuerst bucht, hat Vorrang.
- **Störungen und Verschleiß** (`internal/game/failure.go`, `cmd/server/operations.go`): Zustand je Zug
  sinkt mit den Kilometern; beim Losschicken wird verdeckt ausgewürfelt, ob und wo er liegen bleibt.
  Entstören (5 % des Neupreises) oder nach 10 Minuten abschleppen; Werkstatt an der Basis.
  Andere Fahrten werden dann ab ihrer aktuellen Position neu geplant.
- **Draufsichten:** je Fahrzeugtyp eine SVG unter `frontend/public/units/<id>.svg`
  (Front rechts, 1 SVG-Einheit = 10 cm, also echte Länge × Breite). Ab Zoomstufe 15 zeigt die
  Karte jeden Wagen maßstäblich entlang des Gleises. Eigene Grafiken einfach mit gleichem
  Dateinamen ersetzen. Fahrende Züge zeichnet eine eigene Zeichenfläche über der Karte in jedem
  Bild (`frontend/src/overlay.ts`) – über Kartenebenen würden sie ruckeln.
- **Spielzeit** läuft für alle 4× so schnell wie echte Zeit (mit Wochentagen; Tag 0 ist ein Montag).
  Ankünfte werden bei jeder Abfrage abgeschlossen; die Karte interpoliert die Zugpositionen im Browser.
- Fahrpläne/Takt sind bewusst noch nicht drin – sie sollen später freigespielt werden.

## Zugläufe

Ein Zuglauf ist eine Folge von Pfaden mit Fahrtrichtung plus die Positionen, an denen der Zug
hält. Geplant wird auf zwei Ebenen:

- **Freie Strecke:** Der Spieler entscheidet an jeder Weiche selbst.
- **Bahnhofsbereiche (Vorfeld-Zonen):** Der Importer erkennt sie aus der Weichendichte (Weichen
  < 300 m auseinander, Bahnsteiggleise bis 1 500 m; Rangier-/Anschlussgleise trennen). Darin
  wählt der Spieler nur Halt (festes Gleis, „beliebiges Gleis“ oder Durchfahrt) und Ausfahrt.
  Den Weg durch die Weichen sucht ein Dijkstra innerhalb der Zone – später soll das der Betrieb
  dynamisch entscheiden.

Weil Pfad-IDs bei jedem Import neu vergeben werden, speichern wir zusätzlich einen **Plan**: nur
die Absichten des Spielers (Weiche X Richtung Gleispunkt Y, Wenden an Z, Zone: Halt + Ausfahrt),
verankert an OSM-Node-IDs und Koordinaten. Nach einem Neuimport baut der Server den Zuglauf
daraus nach. Gelingt das nicht (z. B. Weiche abgebaut), wird er mit Begründung als „prüfen“
markiert statt stillschweigend verändert. Pläne im alten Format (vor den Zonen) werden beim
Laden automatisch umgestellt.

Spielkonzept, Entscheidungen und offene Ideen: [docs/spielkonzept.md](docs/spielkonzept.md).
Aufbau des Programms, Datenfluss und alle Hilfsprogramme: [docs/architektur.md](docs/architektur.md).

Kartendaten © OpenStreetMap-Mitwirkende, ODbL.
Bus-Fahrplandaten (Bus-Zubringer): VMT GmbH, Open Data, CC BY – Verwendung vom VMT bestätigt (siehe docs/spielkonzept.md).
