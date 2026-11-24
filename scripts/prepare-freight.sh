#!/bin/sh
# Bereitet die Flächen möglicher Güterkunden vor (Industrie, Werke, Steinbrüche, Kraftwerke,
# Silos, Tanklager). Der Importer macht daraus Güterkunden, wo ein Anschlussgleis endet.
#
# Aufruf (aus dem Projektverzeichnis, nach scripts/prepare-context.sh):
#   docker compose run --rm osmium sh scripts/prepare-freight.sh
#
# Erwartet: data/area-thueringen.osm.pbf (von prepare-context.sh)
# Erzeugt:  data/freight-thueringen.geojsonseq – Flächen mit Tags und OSM-Typ/-ID (@type, @id)
set -eu

AREA=data/area-thueringen.osm.pbf
OUT=data/freight-thueringen.geojsonseq

osmium tags-filter "$AREA" \
  wr/landuse=industrial,quarry,farmyard \
  wr/man_made=works,silo,storage_tank \
  wr/power=plant \
  wr/industrial \
  --overwrite -o data/freight-raw.osm.pbf
osmium export data/freight-raw.osm.pbf -f geojsonseq --format-option print_record_separator=false \
  --geometry-types=polygon --attributes=type,id --overwrite -o "$OUT"
rm data/freight-raw.osm.pbf
ls -la "$OUT"
echo "==> Fertig"
