package main

// Vektorkacheln für den Netz-Inspektor: alle Ebenen (Gleise, Knoten, Stationen, Haltepositionen,
// Signale, Auffälligkeiten, Vorfeld-Zonen) in einer Kachel, mit denselben Eigenschaften wie
// /api/layer/{name}. Vorher lud der Inspektor jede Ebene als GeoJSON am Stück – bei ganz Deutschland
// rund 390 MB, daran scheiterte der Browser.
//
// Jede Ebene kommt erst ab der Zoomstufe, ab der der Inspektor sie zeigt. Wie bei tiles.go steht der
// Importstand in der URL; Kacheln dürfen also unbegrenzt zwischengespeichert werden.
//
//	GET /api/inspector/tiles/{version}/{z}/{x}/{y}

import (
	"context"
	"log"
	"net/http"
	"strconv"
	"strings"

	"github.com/jackc/pgx/v5/pgxpool"
)

type inspectorLayer struct {
	name    string
	cols    string // Eigenschaften (Spalten der Abfrage in layers, ohne geom)
	minZoom int
	buffer  int    // Rand in Kachel-Einheiten (Linien und Flächen brauchen mehr als Punkte)
	filter  string // zusätzliche Bedingung (z: Zoomstufe als $1)
	brief   string // nur diese Eigenschaften unterhalb von inspectorDetailZoom (leer: immer alle)
}

// inspectorDetailZoom: Ab hier haben Gleise alle Eigenschaften. Darunter nur, was die Darstellung braucht –
// das macht die Übersichtskacheln gut dreimal kleiner (Deutschland: rund 260 000 Gleisstücke).
const inspectorDetailZoom = 10

var inspectorLayers = []inspectorLayer{
	{"paths", "id, from_node, to_node, railway, gauge, electrified, voltage, rail_contact, profile, service, usage, maxspeed, name, ref, length_m, osm_ways, construction",
		0, 64, "($1 >= 10 OR coalesce(q.service, '') = '')", "id, railway, service, construction"}, // Nebengleise erst ab Zoom 10
	{"zones", "id, name, switches, stops, ports, track_m", 10, 64, "", ""},
	{"nodes", "id, kind, degree, can_reverse, tagged", 12, 16, "", ""},
	{"stations", "id, osm_type, osm_id, name, mode, stops, size_class, residents, jobs, leisure, top_leisure, size_score, db_category", 8, 32, "", ""},
	{"stops", "id, station_id, station, node_id, source, track_ref, osm_type, osm_id", 10, 16, "", ""},
	{"signals", "id, path_id, offset_m, direction, source, block, type, ref, osm_id, bearing", 13, 16, "", ""},
	{"issues", "id, kind, message, osm_type, osm_id", 0, 16, "", ""},
}

// inspectorTileSQL: eine Abfrage für alle Ebenen ($1–$3: z, x, y).
func inspectorTileSQL() string {
	var parts []string
	for _, l := range inspectorLayers {
		brief := map[string]bool{}
		for _, c := range strings.Split(l.brief, ", ") {
			brief[c] = true
		}
		cols := strings.Split(l.cols, ", ")
		for i, c := range cols {
			if l.brief == "" || brief[c] {
				cols[i] = "q." + c
			} else { // NULL fehlt in der Kachel
				cols[i] = "CASE WHEN $1 >= " + strconv.Itoa(inspectorDetailZoom) + " THEN q." + c + " END AS " + c
			}
		}
		cond := "q.geom && env.q AND $1 >= " + strconv.Itoa(l.minZoom)
		if l.filter != "" {
			cond += " AND " + l.filter
		}
		parts = append(parts, `coalesce((SELECT ST_AsMVT(m, '`+l.name+`', 4096, 'geom') FROM (
		  SELECT ST_AsMVTGeom(ST_Transform(q.geom, 3857), env.e, 4096, `+strconv.Itoa(l.buffer)+`, true) AS geom, `+strings.Join(cols, ", ")+`
		  FROM (`+layers[l.name]+`) q, env WHERE `+cond+`) m WHERE m.geom IS NOT NULL), ''::bytea)`)
	}
	return `WITH env AS (
	  SELECT ST_TileEnvelope($1, $2, $3) AS e,
	         ST_Transform(ST_TileEnvelope($1, $2, $3, margin => 0.0625), 4326) AS q)
	SELECT ` + strings.Join(parts, "\n    || ") + ` FROM env`
}

// ensureInspectorIndexes: räumliche Indizes für die Kachelabfragen. Der Importer legt sie an; für
// Netzstände von älteren Importen ergänzt sie der Server beim Start.
func ensureInspectorIndexes(ctx context.Context, pool *pgxpool.Pool) {
	for _, t := range []string{"station", "signal", "zone", "issue"} {
		if _, err := pool.Exec(ctx, `CREATE INDEX IF NOT EXISTS `+t+`_geom_idx ON net.`+t+` USING gist (geom)`); err != nil {
			log.Printf("Index net.%s(geom): %v", t, err)
		}
	}
}

func registerInspectorAPI(mux *http.ServeMux, pool *pgxpool.Pool, cache *graphCache) {
	go ensureInspectorIndexes(context.Background(), pool)
	tiles := &mvtCache{}
	query := inspectorTileSQL()
	mux.HandleFunc("GET /api/inspector/tiles/{version}/{z}/{x}/{y}", func(w http.ResponseWriter, r *http.Request) {
		serveMVT(w, r, cache, tiles, func(ctx context.Context, z, x, y int) ([]byte, error) {
			var tile []byte
			err := pool.QueryRow(ctx, query, z, x, y).Scan(&tile)
			return tile, err
		})
	})
}
