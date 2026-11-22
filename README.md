# Trainsimulator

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

# 3. Datenbank starten und Netz importieren
docker compose up -d db
docker compose run --rm go go run ./cmd/importer

# 4. Server starten → http://localhost:8080  (Netz-Inspektor: /inspector/)
docker compose up server
```

Tests: `docker compose run --rm --no-deps go go test ./...`

## Aufbau

| Verzeichnis          | Inhalt |
|----------------------|--------|
| `cmd/importer`       | Kommandozeilenprogramm: PBF → Netz → PostGIS |
| `cmd/server`         | HTTP-Server: GeoJSON-API und Viewer |
| `internal/osmdata`   | PBF-Datei in den Speicher laden |
| `internal/topology`  | Knoten, Pfade, Übergänge, Stationen/Haltepositionen, Signale |
| `internal/store`     | Datenbankschema und Schreiben nach PostGIS |
| `web/`               | Frontend; `web/inspector/` = Netz-Inspektor zum Prüfen der Importdaten |
| `scripts/`           | Datenaufbereitung mit osmium |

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

Datenbank: Schema `net` wird bei jedem Import neu aufgebaut, Schema `custom` (eigene
Korrekturen) bleibt erhalten.

Kartendaten © OpenStreetMap-Mitwirkende, ODbL.
