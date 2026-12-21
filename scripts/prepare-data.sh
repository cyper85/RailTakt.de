#!/bin/sh
# Bereitet die OSM-Daten für den Import vor.
#
# Aufruf (aus dem Projektverzeichnis):
#   docker compose run --rm osmium sh scripts/prepare-data.sh                         # Thüringen
#   docker compose run --rm -e REGION=germany osmium sh scripts/prepare-data.sh       # Spielwelt Deutschland
#   docker compose run --rm -e REGION=benelux osmium sh scripts/prepare-data.sh       # Spielwelt Benelux
#
# Erwartet: data/raw/germany-latest.osm.pbf  (https://download.geofabrik.de/europe/germany-latest.osm.pbf);
#           Benelux lädt seine Länderauszüge selbst (RAW_PARTS, scripts/region.sh)
# Erzeugt:  data/rail-<REGION>.osm.pbf, bei einer Spielwelt zusätzlich data/core-<REGION>.geojson und
#           data/places-<REGION>.osm.pbf (Orte der Nachbarn: Einzugsgebiet der Übergabebahnhöfe);
#           mit CATEGORIES_URL data/categories-<REGION>.csv (Stationskategorien)
#
# 1. Aus ganz Deutschland nur bahnrelevante Objekte behalten (plus die Knoten, die deren Ways brauchen).
# 2. Thüringen: davon eine Bounding-Box mit ca. 20 km Puffer ausschneiden, damit Strecken
#    nicht an der Landesgrenze abreißen. Ways, die über den Rand ragen, bleiben vollständig
#    erhalten (Strategie complete_ways).
# 3. Spielwelt (Deutschland, Benelux; docs/spielkonzept.md 11a-2): Kerngebiet = Grenze(n) aus OSM
#    (Relationen $CORE_RELATION; eine im Auszug unvollständige Grenze lädt das Skript einmalig von der
#    OSM-API nach data/raw/boundary-r<id>.osm); dazu die Bahnobjekte der Nachbarregionen ($NEIGHBORS, von Geofabrik geladen und
#    in data/raw/neighbors/ zwischengespeichert), damit Strecken über die Grenze ganz bleiben. Den 15-km-Rand
#    und die Übergabebahnhöfe bestimmt der Importer.
set -eu
. scripts/region.sh

ensure_raw
IN=$RAW
FILTERED=data/rail-$RAW_KEY.osm.pbf
OUT=data/rail-$REGION.osm.pbf

# FILTER_SPEC: bei jeder Änderung des Filters erhöhen – dann werden vorhandene Auszüge neu gefiltert.
FILTER_SPEC=3 # 2: U-Bahn (railway=subway), 3: Schwebebahn (railway=monorail)

filter() { # $1 → $2: nur Bahnobjekte
  osmium tags-filter "$1" \
    nwr/railway=rail,light_rail,tram,narrow_gauge,funicular,subway,monorail \
    w/railway=disused,abandoned,construction,preserved \
    w/disused:railway w/abandoned:railway w/construction:railway \
    n/railway=switch,railway_crossing,buffer_stop,signal,stop,tram_stop,halt,station \
    nwr/railway=station,halt,platform \
    nwr/public_transport=stop_position,platform,station \
    r/public_transport=stop_area \
    --overwrite -o "$2"
  echo "$FILTER_SPEC" > "$2.spec"
}

stale() { # $1 Quelle, $2 Auszug: fehlt, älter als die Quelle oder mit altem Filter erzeugt?
  [ ! -f "$2" ] || [ "$1" -nt "$2" ] || [ "$(cat "$2.spec" 2>/dev/null)" != "$FILTER_SPEC" ]
}

if stale "$IN" "$FILTERED"; then
  echo "==> Filtere Bahnobjekte aus $IN"
  filter "$IN" "$FILTERED"
fi

if [ -n "${CORE_RELATION:-}" ]; then
  if [ ! -s "$CORE" ] || [ "$IN" -nt "$CORE" ]; then
    echo "==> Kerngebiet: Grenze (Relation $CORE_RELATION) → $CORE"
    ids=""
    want=""
    for r in $CORE_RELATION; do
      ids="$ids r$r"
      want="$want|$r"
    done
    want="\"@type\":\"relation\",\"@id\":(${want#|})[,}]"
    seq=data/boundary-$REGION.geojsonseq
    # Endet mit 1, wenn Mitglieder im Auszug fehlen – das prüft die Schleife unten je Relation.
    # shellcheck disable=SC2086
    osmium getid -r --overwrite "$IN" $ids -o "data/boundary-$REGION.osm.pbf" || [ -s "data/boundary-$REGION.osm.pbf" ]
    # -r holt auch die Unterflächen (Länder, Gemeinden) – behalten werden nur die genannten Relationen
    osmium export --overwrite --geometry-types=polygon --attributes=type,id -f geojsonseq \
      --format-option print_record_separator=false "data/boundary-$REGION.osm.pbf" -o "$seq"
    for r in $CORE_RELATION; do
      grep -qE "\"@type\":\"relation\",\"@id\":$r[,}]" "$seq" && continue
      # Geofabrik-Auszüge enthalten nicht alle Wege einer Grenze, die über den Auszug hinausreicht
      # (Niederlande: Seegrenze) – dann die vollständige Relation einmalig von der OSM-API laden
      full=data/raw/boundary-r$r.osm
      if [ ! -s "$full" ]; then
        echo "==> Grenze $r im Auszug unvollständig, lade sie von der OSM-API"
        wget -q -U "${OSM_USER_AGENT:-osm-boundary-download}" -O "$full.part" \
          "https://api.openstreetmap.org/api/0.6/relation/$r/full"
        mv "$full.part" "$full"
      fi
      osmium export --overwrite --geometry-types=polygon --attributes=type,id -f geojsonseq \
        --format-option print_record_separator=false "$full" -o "$seq.r"
      cat "$seq.r" >>"$seq"
      rm -f "$seq.r"
    done
    grep -E "$want" "$seq" >"$CORE"
    for r in $CORE_RELATION; do
      grep -qE "\"@type\":\"relation\",\"@id\":$r[,}]" "$CORE" || { echo "Grenze $r ohne Fläche" >&2; exit 1; }
    done
    rm -f "$seq"
  fi

  mkdir -p data/raw/neighbors
  parts="$FILTERED"
  places=""
  for r in $NEIGHBORS; do
    name=$(echo "$r" | tr / -)
    raw=data/raw/neighbors/$name-latest.osm.pbf
    if [ ! -f "$raw" ]; then
      echo "==> Lade $r"
      wget -q --show-progress -O "$raw.part" "https://download.geofabrik.de/$r-latest.osm.pbf"
      mv "$raw.part" "$raw"
    fi
    nb=data/rail-nb-$name.osm.pbf
    if stale "$raw" "$nb"; then
      echo "==> Filtere $r"
      filter "$raw" "$nb"
    fi
    parts="$parts $nb"
    pl=data/places-nb-$name.osm.pbf
    if [ ! -f "$pl" ] || [ "$raw" -nt "$pl" ]; then
      echo "==> Orte $r"
      osmium tags-filter "$raw" n/place=city,town,village --overwrite -o "$pl"
    fi
    places="$places $pl"
  done
  echo "==> Orte der Nachbarn → data/places-$REGION.osm.pbf"
  # shellcheck disable=SC2086
  osmium merge $places --overwrite -o data/places-merged-$REGION.osh.pbf
  osmium time-filter data/places-merged-$REGION.osh.pbf --overwrite -o "data/places-$REGION.osm.pbf"
  rm -f data/places-merged-$REGION.osh.pbf
  echo "==> Füge Kerngebiet und Nachbarn zusammen, schneide $BBOX aus"
  # Gleiche Objekte aus mehreren Auszügen in verschiedenen Versionen: merge behält jede Version –
  # das Ergebnis ist wie eine Historie; time-filter (ohne Zeit = jetzt) behält je Objekt die neueste.
  # shellcheck disable=SC2086
  osmium merge $parts --overwrite -o data/rail-merged-$REGION.osh.pbf
  osmium time-filter data/rail-merged-$REGION.osh.pbf --overwrite -o data/rail-merged-$REGION.osm.pbf
  rm -f data/rail-merged-$REGION.osh.pbf
  osmium extract --bbox "$BBOX" --strategy complete_ways --set-bounds \
    data/rail-merged-$REGION.osm.pbf --overwrite -o "$OUT"
  rm -f data/rail-merged-$REGION.osm.pbf
elif [ "$OUT" != "$FILTERED" ]; then
  echo "==> Schneide $REGION + Puffer aus ($BBOX)"
  osmium extract --bbox "$BBOX" --strategy complete_ways --set-bounds \
    "$FILTERED" --overwrite -o "$OUT"
fi

if [ -n "${CATEGORIES_URL:-}" ]; then
  echo "==> Stationskategorien → data/categories-$REGION.csv"
  wget -q -O "data/categories-$REGION.csv.part" "$CATEGORIES_URL"
  mv "data/categories-$REGION.csv.part" "data/categories-$REGION.csv"
fi

osmium fileinfo -e "$OUT" | grep -E 'Number of (nodes|ways|relations)|Bounding'
echo "==> Fertig: $OUT"
