# Importgebiet für die prepare-*.sh-Skripte (wird per "." eingebunden).
#   REGION=thueringen (Standard, für die Entwicklung) oder REGION=germany (Spielwelt Deutschland)
# Setzt: RAW, REGION, BBOX, AREA (Ausschnitt aus dem Deutschland-Auszug), GTFS_URL;
# bei einer Spielwelt zusätzlich CORE_RELATION, CORE und NEIGHBORS (scripts/prepare-data.sh).
RAW=data/raw/germany-latest.osm.pbf
REGION=${REGION:-thueringen}
CORE_RELATION=
NEIGHBORS=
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
*)
  echo "Unbekannte REGION=$REGION (thueringen oder germany)" >&2
  exit 1
  ;;
esac
