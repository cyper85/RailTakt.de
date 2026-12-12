package main

// Vektorkacheln (Mapbox Vector Tiles) für das Kartennetz: Gleise (Ebene „paths“) und Haltepositionen
// (Ebene „stops“) direkt aus PostGIS. Die Karte lädt nur, was sichtbar ist – vorher lud das Frontend
// das ganze Netz als GeoJSON, und MapLibre hielt davon einen Kachelindex für alle Zoomstufen im
// Speicher (Thüringen: Tab-Prozess knapp 470 MB, Deutschland 140 MB Geometrie).
//
// Die URL enthält den Importstand: Kacheln ändern sich nur mit einem Import, Browser und Server
// dürfen sie also unbegrenzt zwischenspeichern.

import (
	"context"
	"net/http"
	"strconv"
	"sync"

	"github.com/jackc/pgx/v5/pgxpool"

	"trainsimulator/internal/network"
)

const (
	tileStopsMinZoom   = 10 // Haltepositionen erst ab hier (wie die Kartenebenen)
	tileServiceMinZoom = 10 // Nebengleise (Abstell-, Anschluss-, Rangiergleise) erst ab hier
	tileCacheMax       = 4000
)

const tileSQL = `
WITH env AS (
  SELECT ST_TileEnvelope($1, $2, $3) AS e,
         ST_Transform(ST_TileEnvelope($1, $2, $3, margin => 0.0625), 4326) AS q),
p AS (
  SELECT ST_AsMVTGeom(ST_Transform(t.geom, 3857), env.e, 4096, 64, true) AS geom,
         ` + network.RailwaySQL + ` AS railway, coalesce(t.service, '') AS service, t.construction AS construction,
         ` + powerSQL + ` AS power
  FROM net.path t, env
  WHERE t.geom && env.q AND ($1 >= $4 OR coalesce(t.service, '') = '')),
s AS (
  SELECT ST_AsMVTGeom(ST_Transform(t.geom, 3857), env.e, 4096, 16, true) AS geom,
         t.node_id AS node, t.station_id AS station, coalesce(t.track_ref, '') AS track,
         t.source = 'freight' AS freight,
         coalesce((SELECT st.kind = 'handover' FROM net.station st WHERE st.id = t.station_id), false) AS handover
  FROM net.stop_position t, env
  WHERE $1 >= $5 AND t.geom && env.q)
SELECT coalesce((SELECT ST_AsMVT(p, 'paths', 4096, 'geom') FROM p WHERE p.geom IS NOT NULL), ''::bytea)
    || coalesce((SELECT ST_AsMVT(s, 'stops', 4096, 'geom') FROM s WHERE s.geom IS NOT NULL), ''::bytea)`

func registerTileAPI(mux *http.ServeMux, pool *pgxpool.Pool, cache *graphCache) {
	tiles := &mvtCache{}
	mux.HandleFunc("GET /api/tiles/{version}/{z}/{x}/{y}", func(w http.ResponseWriter, r *http.Request) {
		serveMVT(w, r, cache, tiles, func(ctx context.Context, z, x, y int) ([]byte, error) {
			var tile []byte
			err := pool.QueryRow(ctx, tileSQL, z, x, y, tileServiceMinZoom, tileStopsMinZoom).Scan(&tile)
			return tile, err
		})
	})
}

// mvtCache: fertige Kacheln eines Netzstands im Speicher.
type mvtCache struct {
	sync.Mutex
	version string
	m       map[string][]byte
}

// serveMVT liefert die Kachel {z}/{x}/{y} der Anfrage aus dem Zwischenspeicher oder baut sie mit build.
func serveMVT(w http.ResponseWriter, r *http.Request, cache *graphCache, tiles *mvtCache,
	build func(ctx context.Context, z, x, y int) ([]byte, error)) {
	z, err1 := strconv.Atoi(r.PathValue("z"))
	x, err2 := strconv.Atoi(r.PathValue("x"))
	y, err3 := strconv.Atoi(r.PathValue("y"))
	if err1 != nil || err2 != nil || err3 != nil || z < 0 || z > 22 || x < 0 || y < 0 || x >= 1<<z || y >= 1<<z {
		http.NotFound(w, r)
		return
	}
	g, err := cache.get(r.Context())
	if err != nil {
		serverError(w, err)
		return
	}
	key := r.PathValue("z") + "/" + r.PathValue("x") + "/" + r.PathValue("y")
	tiles.Lock()
	if tiles.m == nil || tiles.version != g.Version { // neuer Import: alte Kacheln verwerfen
		tiles.version, tiles.m = g.Version, map[string][]byte{}
	}
	tile, ok := tiles.m[key]
	tiles.Unlock()
	if !ok {
		if tile, err = build(r.Context(), z, x, y); err != nil {
			serverError(w, err)
			return
		}
		tiles.Lock()
		if len(tiles.m) >= tileCacheMax {
			tiles.m = map[string][]byte{} // einfach leeren – Kacheln sind schnell neu gerechnet
		}
		tiles.m[key] = tile
		tiles.Unlock()
	}
	w.Header().Set("Content-Type", "application/vnd.mapbox-vector-tile")
	if r.PathValue("version") == g.Version {
		w.Header().Set("Cache-Control", "public, max-age=31536000, immutable")
	} else {
		w.Header().Set("Cache-Control", "no-cache") // veralteter Stand in der URL: nicht festhalten
	}
	_, _ = w.Write(tile)
}
