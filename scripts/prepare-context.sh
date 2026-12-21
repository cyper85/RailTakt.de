#!/bin/sh
# Bereitet die Umgebungsdaten für die Bahnhofsgröße vor.
#
# Aufruf (aus dem Projektverzeichnis):
#   docker compose run --rm osmium sh scripts/prepare-context.sh                      # Thüringen
#   docker compose run --rm -e REGION=germany osmium sh scripts/prepare-context.sh    # ganz Deutschland
#
# Erwartet: data/raw/germany-latest.osm.pbf
# Erzeugt:  data/buildings-<REGION>.osm.pbf     Gebäude als Ways MIT Koordinaten (add-locations-to-ways),
#                                                 damit der Importer sie ohne Knotentabelle streamen kann
#           data/context-<REGION>.geojsonseq    Flächennutzung, Orte, Freizeitziele – Flächen fertig
#                                                 zusammengesetzt (auch Multipolygone), eine Zeile je Objekt
set -eu
. scripts/region.sh
ensure_raw
IN=$RAW

echo "==> Schneide Importgebiet aus ($BBOX) – dauert einige Minuten"
# Strategie "simple" braucht wenig Speicher; Objekte am Gebietsrand werden abgeschnitten
# (liegt im Pufferbereich und spielt keine Rolle).
if [ "$AREA" = "$IN" ]; then
  echo "    (ganzes Land – kein Ausschnitt nötig)"
elif [ -f "$AREA" ] && [ "$AREA" -nt "$IN" ]; then
  echo "    (vorhandener Ausschnitt $AREA wird verwendet)"
else
  osmium extract --bbox "$BBOX" --strategy simple "$IN" --overwrite -o "$AREA"
fi

echo "==> Gebäude"
osmium tags-filter "$AREA" w/building --overwrite -o data/buildings-raw.osm.pbf
# Gebäude am Gebietsrand haben fehlende Knoten (Strategie "simple") – die überspringt der Importer.
osmium add-locations-to-ways --ignore-missing-nodes data/buildings-raw.osm.pbf --overwrite -o data/buildings-$REGION.osm.pbf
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
  --geometry-types=point,polygon --attributes=type,id --overwrite -o data/context-$REGION.geojsonseq
rm data/context-raw.osm.pbf

ls -la data/buildings-$REGION.osm.pbf data/context-$REGION.geojsonseq
echo "==> Fertig"
