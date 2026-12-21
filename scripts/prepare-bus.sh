#!/bin/sh
# Bereitet die Daten für die Bus-Zubringer vor (internal/busfeed):
#  - osm:  OSM-Buslinien (route=bus/trolleybus mit Haltestellen) und Busbahnhöfe – überall, aber lückenhaft;
#          dazu Fährlinien, Inseln und Orte für Fährhäfen und Binnenfähren (internal/ferry)
#  - gtfs: GTFS-Fahrplan – genauer, wo vorhanden (Quelle je REGION in scripts/region.sh):
#          Thüringen: VMT (ohne DB), https://www.vmt-thueringen.de/service/open-data/ (Namensnennung VMT GmbH)
#          Deutschland: „ÖPNV Deutschland“ von gtfs.de (DELFI e.V., CC BY 4.0), ca. 320 MB
#          Benelux: OVapi (NL), data.gtfs.be (BE, alle Betriebe), data.public.lu (LU, CC BY) – je eine Datei
#
# Aufruf (aus dem Projektverzeichnis, nach scripts/prepare-context.sh):
#   docker compose run --rm [-e REGION=germany] osmium sh scripts/prepare-bus.sh osm
#   docker compose run --rm --no-deps [-e REGION=germany] go sh scripts/prepare-bus.sh gtfs
# danach (ohne neuen Netzimport) und Server neu starten:
#   docker compose run --rm go go run ./cmd/importer -bus-only
#
# Erwartet: Thüringen: data/area-thueringen.osm.pbf (von prepare-context.sh); Deutschland: der Rohauszug
# Erzeugt:  data/bus-<REGION>.osm.pbf und data/ferry-<REGION>.geojsonseq (Fähren, Inseln, Orte)
#           bzw. data/gtfs-<REGION>.zip
set -eu
. scripts/region.sh

case "${1:-}" in
osm)
  osmium tags-filter "$AREA" r/route=bus,trolleybus nwr/amenity=bus_station \
    --overwrite -o "data/bus-$REGION.osm.pbf"
  # Fähren (internal/ferry): Fährlinien, Inseln als Fläche und die Orte darauf
  osmium tags-filter "$AREA" w/route=ferry wr/place=island n/place=city,town,village,hamlet \
    --overwrite -o data/ferry-raw.osm.pbf
  osmium export data/ferry-raw.osm.pbf -f geojsonseq --format-option print_record_separator=false \
    --geometry-types=point,linestring,polygon --attributes=type,id --overwrite -o "data/ferry-$REGION.geojsonseq"
  rm data/ferry-raw.osm.pbf
  ls -la "data/bus-$REGION.osm.pbf" "data/ferry-$REGION.geojsonseq"
  ;;
gtfs)
  # Eine Quelle: data/gtfs-<region>.zip; mehrere: data/gtfs-<region>-1.zip, -2.zip … (der Importer nimmt
  # dann alle). Eine Adresse …/api/1/datasets/<name>/ (data.public.lu) steht für die neueste ZIP-Datei
  # des Datensatzes. GTFS_USER_AGENT: Kennung für Anbieter, die darum bitten (OVapi).
  ua=${GTFS_USER_AGENT:-gtfs-download}
  rm -f "data/gtfs-$REGION.zip" "data/gtfs-$REGION"-*.zip
  set -- $GTFS_URL
  n=0
  for url in "$@"; do
    case "$url" in
    */api/1/datasets/*)
      url=$(curl -fsSL -A "$ua" "$url" | grep -o '"url": *"[^"]*\.zip"' | head -n 1 | sed 's/.*"\(http[^"]*\)"/\1/')
      [ -n "$url" ] || { echo "keine ZIP-Datei im Datensatz" >&2; exit 1; }
      ;;
    esac
    if [ $# -eq 1 ]; then
      out="data/gtfs-$REGION.zip"
    else
      n=$((n + 1))
      out="data/gtfs-$REGION-$n.zip"
    fi
    echo "==> $url → $out"
    curl -fsSL --compressed -A "$ua" -o "$out" "$url"
  done
  ls -la data/gtfs-"$REGION"*.zip
  ;;
*)
  echo "Aufruf: sh scripts/prepare-bus.sh osm|gtfs (osm im osmium-Container, gtfs im go-Container)" >&2
  exit 1
  ;;
esac
echo "==> Fertig"
