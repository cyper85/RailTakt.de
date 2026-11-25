#!/bin/sh
# Bereitet die Umgebungsdaten für die Bahnhofsgröße vor.
#
# Aufruf (aus dem Projektverzeichnis):
#   docker compose run --rm osmium sh scripts/prepare-context.sh
#
# Erwartet: data/raw/germany-latest.osm.pbf
# Erzeugt:  data/buildings-thueringen.osm.pbf     Gebäude als Ways MIT Koordinaten (add-locations-to-ways),
#                                                 damit der Importer sie ohne Knotentabelle streamen kann
#           data/context-thueringen.geojsonseq    Flächennutzung, Orte, Freizeitziele – Flächen fertig
#                                                 zusammengesetzt (auch Multipolygone), eine Zeile je Objekt
set -eu

IN=data/raw/germany-latest.osm.pbf
AREA=data/area-thueringen.osm.pbf
BBOX=9.59,50.02,12.94,51.83   # wie in prepare-data.sh

echo "==> Schneide Importgebiet aus ($BBOX) – dauert einige Minuten"
# Strategie "simple" braucht wenig Speicher; Objekte am Gebietsrand werden abgeschnitten
# (liegt im Pufferbereich und spielt keine Rolle).
if [ -f "$AREA" ] && [ "$AREA" -nt "$IN" ]; then
  echo "    (vorhandener Ausschnitt $AREA wird verwendet)"
else
  osmium extract --bbox "$BBOX" --strategy simple "$IN" --overwrite -o "$AREA"
fi

echo "==> Gebäude"
osmium tags-filter "$AREA" w/building --overwrite -o data/buildings-raw.osm.pbf
# Gebäude am Gebietsrand haben fehlende Knoten (Strategie "simple") – die überspringt der Importer.
osmium add-locations-to-ways --ignore-missing-nodes data/buildings-raw.osm.pbf --overwrite -o data/buildings-thueringen.osm.pbf
rm data/buildings-raw.osm.pbf

echo "==> Flächennutzung, Orte, Freizeitziele"
osmium tags-filter "$AREA" \
  n/place=city,town,village,hamlet,suburb \
  wr/landuse=residential,commercial,retail,industrial \
  nwr/tourism=zoo,theme_park,attraction,museum \
  n/natural=peak \
  nwr/leisure=stadium,water_park,park \
  nwr/amenity=university,college,hospital,exhibition_centre,events_venue,concert_hall,theatre \
  --overwrite -o data/context-raw.osm.pbf
osmium export data/context-raw.osm.pbf -f geojsonseq --format-option print_record_separator=false \
  --geometry-types=point,polygon --attributes=type,id --overwrite -o data/context-thueringen.geojsonseq
rm data/context-raw.osm.pbf

ls -la data/buildings-thueringen.osm.pbf data/context-thueringen.geojsonseq
echo "==> Fertig"
