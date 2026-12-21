#!/bin/sh
# Datenbanken für mehrere Welten anlegen (docs/installation.md Abschnitt 13). Läuft auf dem Host, nicht im
# Container: Alle Befehle gehen per `docker compose exec` an den Datenbank-Dienst db, die Daten fließen
# nur innerhalb des Containers.
#
#   scripts/world-db.sh accounts          Kontenverzeichnis railtakt_accounts anlegen
#   scripts/world-db.sh create <welt>     Datenbank railtakt_<welt> mit PostGIS anlegen und Netz samt
#                                         Korrekturen (Schemata net, custom) aus der Quelle kopieren
#   scripts/world-db.sh empty <welt>      nur anlegen (anderes Gebiet: danach importieren, Abschnitt 4)
#
# Den Spielstand (Schema game) und das Schema accounts legt der Server beim Start selbst an.
# Umgebung: COMPOSE (Standard: docker compose -f docker-compose.prod.yaml), DB_USER (railtakt),
# SRC_DB (Quelle des Netzes, railtakt), DB_PREFIX (railtakt_). Lokal z. B.:
#   COMPOSE="docker compose" DB_USER=train SRC_DB=train scripts/world-db.sh create test
set -eu

COMPOSE=${COMPOSE:-docker compose -f docker-compose.prod.yaml}
DB_USER=${DB_USER:-railtakt}
SRC_DB=${SRC_DB:-railtakt}
DB_PREFIX=${DB_PREFIX:-railtakt_}

usage() {
  sed -n '6,9p' "$0" | sed 's/^# //'
  exit 2
}

# sql <datenbank> <befehl>: eine Abfrage, Ergebnis ohne Kopf
sql() {
  $COMPOSE exec -T -e PGOPTIONS='-c client_min_messages=warning' db psql -v ON_ERROR_STOP=1 -U "$DB_USER" -d "$1" -tAc "$2"
}

# create_db <name>: anlegen, falls es sie noch nicht gibt. template0, weil template1 eine veraltete
# Collation-Version tragen kann ("collation version mismatch").
create_db() {
  if [ "$(sql postgres "SELECT 1 FROM pg_database WHERE datname = '$1'")" = 1 ]; then
    echo "Datenbank $1 gibt es schon."
  else
    $COMPOSE exec -T db createdb -U "$DB_USER" -T template0 "$1"
    echo "Datenbank $1 angelegt."
  fi
}

world_db() {
  case "$1" in
    *[!a-z0-9]* | '') echo "Welt-ID nur aus a-z und 0-9: $1" >&2; exit 2 ;;
  esac
  echo "$DB_PREFIX$1"
}

[ $# -ge 1 ] || usage
case "$1" in
  accounts)
    create_db "${DB_PREFIX}accounts"
    ;;
  create | empty)
    [ $# -eq 2 ] || usage
    db=$(world_db "$2")
    [ "$db" != "$SRC_DB" ] || { echo "Quelle und Ziel sind gleich: $db" >&2; exit 2; }
    create_db "$db"
    # Das PostGIS-Image richtet die Erweiterung nur in der ersten Datenbank ein
    sql "$db" "CREATE EXTENSION IF NOT EXISTS postgis" >/dev/null
    if [ "$1" = create ]; then
      if [ "$(sql "$db" "SELECT 1 FROM pg_namespace WHERE nspname = 'net'")" = 1 ]; then
        echo "$db hat schon ein Netz – nichts kopiert. Netz ersetzen: Abschnitt 4.1." >&2
        exit 1
      fi
      echo "Kopiere net und custom aus $SRC_DB nach $db …"
      $COMPOSE exec -T db sh -c "pg_dump -U '$DB_USER' -d '$SRC_DB' -n net -n custom -Fc \
        | pg_restore -U '$DB_USER' -d '$db' --no-owner --exit-on-error"
      echo "Fertig: $(sql "$db" "SELECT count(*) FROM net.station") Bahnhöfe in $db."
    fi
    ;;
  *)
    usage
    ;;
esac
