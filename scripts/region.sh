# Importgebiet für die prepare-*.sh-Skripte (wird per "." eingebunden).
#   REGION=thueringen (Standard, für die Entwicklung), germany (Spielwelt Deutschland) oder benelux
# Setzt: RAW, RAW_KEY, REGION, BBOX, AREA (Ausschnitt aus dem Rohauszug), GTFS_URL (eine oder mehrere
# Adressen, durch Leerzeichen getrennt); bei einer Spielwelt zusätzlich CORE_RELATION (eine oder
# mehrere Grenzrelationen), CORE und NEIGHBORS (scripts/prepare-data.sh). RAW_PARTS: Geofabrik-Auszüge,
# aus denen ensure_raw den Rohauszug RAW zusammenführt (leer: RAW liegt schon da). CATEGORIES_URL:
# Stationsliste für die Stationskategorien (cmd/importer/categories.go).
RAW=data/raw/germany-latest.osm.pbf
RAW_KEY=de
RAW_PARTS=
REGION=${REGION:-thueringen}
CORE_RELATION=
NEIGHBORS=
CATEGORIES_URL=
case "$REGION" in
thueringen)
  # Thüringen: ca. 9.88–12.65 °O, 50.20–51.65 °N  →  +~20 km, damit Strecken nicht an der Grenze abreißen
  BBOX=9.59,50.02,12.94,51.83
  AREA=data/area-thueringen.osm.pbf
  # VMT, ganz Thüringen ohne DB – https://www.vmt-thueringen.de/service/open-data/
  GTFS_URL=https://www.vmt-thueringen.de/fileadmin/VMT_Redaktion/OPEN_DATA/VMT_GTFS.zip
  ;;
germany)
  # Spielwelt Deutschland: Kerngebiet = Staatsgrenze (OSM-Relation 51477), Gleise bis 15 km darüber hinaus.
  # Das Rechteck umfasst Deutschland samt Rand.
  BBOX=5.5,47.0,15.5,55.2
  AREA=$RAW
  CORE_RELATION=51477
  CORE=data/core-germany.geojson
  # Geofabrik-Auszüge der Nachbarn – nur Regionen im 15-km-Rand (zusammen ≈ 5 GB)
  NEIGHBORS="europe/austria europe/switzerland europe/czech-republic europe/denmark europe/luxembourg
    europe/belgium europe/netherlands/groningen europe/netherlands/drenthe europe/netherlands/overijssel
    europe/netherlands/gelderland europe/netherlands/limburg europe/netherlands/noord-brabant
    europe/france/alsace europe/france/lorraine
    europe/poland/zachodniopomorskie europe/poland/lubuskie europe/poland/dolnoslaskie"
  # ÖPNV Deutschland (DELFI e.V., gtfs.de, CC BY 4.0) – https://gtfs.de/de/feeds/de_nv/
  GTFS_URL=https://download.gtfs.de/germany/nv_free/latest.zip
  ;;
benelux)
  # Spielwelt Benelux: Kerngebiet = Grenzen der Niederlande (Relation 47796, europäischer Teil),
  # Belgiens (52411) und Luxemburgs (2171347); Gleise bis 15 km darüber hinaus.
  RAW=data/raw/benelux-latest.osm.pbf
  RAW_KEY=src-benelux
  RAW_PARTS="europe/netherlands europe/belgium europe/luxembourg"
  BBOX=2.3,49.25,7.45,53.75
  AREA=$RAW
  CORE_RELATION="47796 52411 2171347"
  CORE=data/core-benelux.geojson
  NEIGHBORS="europe/germany/nordrhein-westfalen europe/germany/niedersachsen europe/germany/rheinland-pfalz
    europe/germany/saarland europe/france/nord-pas-de-calais europe/france/picardie
    europe/france/champagne-ardenne europe/france/lorraine"
  # Busse und Fähren: Niederlande (OVapi, frei nutzbar), Belgien (alle Betriebe, data.gtfs.be –
  # Nutzung in Software erlaubt, kein Nachbau der Datenbank), Luxemburg (Administration des transports
  # publics, CC BY; die API liefert die neueste Datei, scripts/prepare-bus.sh)
  GTFS_URL="https://gtfs.ovapi.nl/nl/gtfs-nl.zip https://data.gtfs.be/belgium/gtfs/be-gtfs.zip
    https://data.public.lu/api/1/datasets/horaires-et-arrets-des-transport-publics-gtfs/"
  # NS-Stationstypen (Rijden de Treinen, CC0)
  CATEGORIES_URL=https://opendata.rijdendetreinen.nl/public/stations/stations-2023-09-nl.csv
  ;;
*)
  echo "Unbekannte REGION=$REGION (thueringen, germany oder benelux)" >&2
  exit 1
  ;;
esac

# ensure_raw: Rohauszug RAW aus den Geofabrik-Auszügen RAW_PARTS zusammenführen (nur im osmium-Container;
# geladene Auszüge bleiben in data/raw/neighbors/ liegen). Ohne RAW_PARTS passiert nichts.
ensure_raw() {
  [ -n "${RAW_PARTS:-}" ] || return 0
  mkdir -p data/raw/neighbors
  files=""
  stale=""
  [ -f "$RAW" ] || stale=1
  for r in $RAW_PARTS; do
    f=data/raw/neighbors/$(echo "$r" | tr / -)-latest.osm.pbf # gemeinsamer Zwischenspeicher mit den Nachbarn
    if [ ! -f "$f" ]; then
      echo "==> Lade $r"
      wget -q --show-progress -O "$f.part" "https://download.geofabrik.de/$r-latest.osm.pbf"
      mv "$f.part" "$f"
    fi
    [ -f "$RAW" ] && [ "$f" -nt "$RAW" ] && stale=1
    files="$files $f"
  done
  if [ -n "$stale" ]; then
    echo "==> Führe $RAW_PARTS zu $RAW zusammen"
    # Grenzobjekte stehen in mehreren Auszügen, teils in verschiedenen Versionen: merge behält jede
    # Version, time-filter je Objekt die neueste (wie bei den Nachbarn in prepare-data.sh).
    # shellcheck disable=SC2086
    osmium merge $files --overwrite -o "data/raw/merged-$REGION.osh.pbf"
    osmium time-filter "data/raw/merged-$REGION.osh.pbf" --overwrite -o "$RAW"
    rm -f "data/raw/merged-$REGION.osh.pbf"
  fi
}
