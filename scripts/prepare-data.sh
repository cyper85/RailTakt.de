#!/bin/sh
# Bereitet die OSM-Daten für den Import vor.
#
# Aufruf (aus dem Projektverzeichnis):
#   docker compose run --rm osmium sh scripts/prepare-data.sh
#
# Erwartet: data/raw/germany-latest.osm.pbf  (https://download.geofabrik.de/europe/germany-latest.osm.pbf)
# Erzeugt:  data/rail-thueringen.osm.pbf
#
# 1. Aus ganz Deutschland nur bahnrelevante Objekte behalten (plus die Knoten, die deren Ways brauchen).
# 2. Davon eine Bounding-Box um Thüringen mit ca. 20 km Puffer ausschneiden, damit Strecken
#    nicht an der Landesgrenze abreißen. Ways, die über den Rand ragen, bleiben vollständig
#    erhalten (Strategie complete_ways).
set -eu

IN=data/raw/germany-latest.osm.pbf
FILTERED=data/rail-germany.osm.pbf
OUT=data/rail-thueringen.osm.pbf

# Thüringen: ca. 9.88–12.65 °O, 50.20–51.65 °N  →  +~20 km
BBOX=9.59,50.02,12.94,51.83

echo "==> Filtere Bahnobjekte aus $IN"
osmium tags-filter "$IN" \
  nwr/railway=rail,light_rail,tram,narrow_gauge,funicular \
  w/railway=disused,abandoned,construction,preserved \
  w/disused:railway w/abandoned:railway w/construction:railway \
  n/railway=switch,railway_crossing,buffer_stop,signal,stop,tram_stop,halt,station \
  nwr/railway=station,halt,platform \
  nwr/public_transport=stop_position,platform,station \
  r/public_transport=stop_area \
  --overwrite -o "$FILTERED"

echo "==> Schneide Thüringen + Puffer aus ($BBOX)"
osmium extract --bbox "$BBOX" --strategy complete_ways --set-bounds \
  "$FILTERED" --overwrite -o "$OUT"

osmium fileinfo -e "$OUT" | grep -E 'Number of (nodes|ways|relations)|Bounding'
echo "==> Fertig: $OUT"
