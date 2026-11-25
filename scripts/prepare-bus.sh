#!/bin/sh
# Bereitet die Daten für die Bus-Zubringer vor (internal/busfeed):
#  - osm:  OSM-Buslinien (route=bus/trolleybus mit Haltestellen) und Busbahnhöfe – überall, aber lückenhaft
#  - gtfs: GTFS-Fahrplan des VMT für ganz Thüringen (ohne DB) – genauer, wo vorhanden
#          Quelle: https://www.vmt-thueringen.de/service/open-data/ (Lizenz siehe dort, Namensnennung VMT GmbH)
#
# Aufruf (aus dem Projektverzeichnis, nach scripts/prepare-context.sh):
#   docker compose run --rm osmium sh scripts/prepare-bus.sh osm
#   docker compose run --rm --no-deps go sh scripts/prepare-bus.sh gtfs
# danach (ohne neuen Netzimport) und Server neu starten:
#   docker compose run --rm go go run ./cmd/importer -bus-only
#
# Erwartet: data/area-thueringen.osm.pbf (von prepare-context.sh)
# Erzeugt:  data/bus-thueringen.osm.pbf bzw. data/gtfs-thueringen.zip
set -eu

case "${1:-}" in
osm)
  osmium tags-filter data/area-thueringen.osm.pbf r/route=bus,trolleybus nwr/amenity=bus_station \
    --overwrite -o data/bus-thueringen.osm.pbf
  ls -la data/bus-thueringen.osm.pbf
  ;;
gtfs)
  curl -fsSL -o data/gtfs-thueringen.zip https://www.vmt-thueringen.de/fileadmin/VMT_Redaktion/OPEN_DATA/VMT_GTFS.zip
  ls -la data/gtfs-thueringen.zip
  ;;
*)
  echo "Aufruf: sh scripts/prepare-bus.sh osm|gtfs (osm im osmium-Container, gtfs im go-Container)" >&2
  exit 1
  ;;
esac
echo "==> Fertig"
