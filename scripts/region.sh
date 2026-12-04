# Importgebiet für die prepare-*.sh-Skripte (wird per "." eingebunden).
#   REGION=thueringen (Standard, für die Entwicklung) oder REGION=germany
# Setzt: RAW, REGION, BBOX, AREA (Ausschnitt aus dem Deutschland-Auszug), GTFS_URL
RAW=data/raw/germany-latest.osm.pbf
REGION=${REGION:-thueringen}
case "$REGION" in
thueringen)
  # Thüringen: ca. 9.88–12.65 °O, 50.20–51.65 °N  →  +~20 km, damit Strecken nicht an der Grenze abreißen
  BBOX=9.59,50.02,12.94,51.83
  AREA=data/area-thueringen.osm.pbf
  # VMT, ganz Thüringen ohne DB – https://www.vmt-thueringen.de/service/open-data/
  GTFS_URL=https://www.vmt-thueringen.de/fileadmin/VMT_Redaktion/OPEN_DATA/VMT_GTFS.zip
  ;;
germany)
  # Ganz Deutschland: Der Geofabrik-Auszug IST das Gebiet – kein Ausschnitt nötig.
  BBOX=5.5,47.0,15.5,55.2
  AREA=$RAW
  # ÖPNV Deutschland (DELFI e.V., gtfs.de, CC BY 4.0) – https://gtfs.de/de/feeds/de_nv/
  GTFS_URL=https://download.gtfs.de/germany/nv_free/latest.zip
  ;;
*)
  echo "Unbekannte REGION=$REGION (thueringen oder germany)" >&2
  exit 1
  ;;
esac
