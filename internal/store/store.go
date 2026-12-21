// Package store schreibt das Netz in PostgreSQL/PostGIS.
package store

import (
	"context"
	_ "embed" // erlaubt //go:embed: die Datei wird beim Kompilieren ins Programm eingebettet
	"encoding/json"
	"fmt"
	"strconv"
	"strings"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"trainsimulator/internal/geo"
	"trainsimulator/internal/topology"
)

//go:embed schema.sql
var schemaSQL string

const batchSize = 2000

// WriteNetwork ersetzt das Netz in der Datenbank durch net – alles in einer Transaktion.
// Schlägt etwas fehl, bleibt der vorherige Stand erhalten.
func WriteNetwork(ctx context.Context, pool *pgxpool.Pool, net *topology.Network) error {
	tx, err := pool.Begin(ctx)
	if err != nil {
		return err
	}
	defer tx.Rollback(ctx) // nach erfolgreichem Commit ist das ein No-op

	if _, err := tx.Exec(ctx, schemaSQL); err != nil {
		return fmt.Errorf("Schema anlegen: %w", err)
	}

	w := &batchWriter{ctx: ctx, tx: tx}

	for _, n := range net.Nodes {
		w.add(`INSERT INTO net.node (id, kind, degree, can_reverse, tagged, geom)
		       VALUES ($1, $2, $3, $4, $5, ST_GeomFromText($6, 4326))`,
			n.ID, string(n.Kind), n.Degree, n.CanReverse, n.Tagged, pointWKT(n.Point))
	}
	for _, p := range net.Paths {
		a := p.Attrs
		speeds, _ := json.Marshal(p.Speeds)
		w.add(`INSERT INTO net.path (id, from_node, to_node, railway, gauge, electrified, voltage, service,
		       usage, maxspeed, name, ref, length_m, osm_ways, node_ids, geom, speeds, construction, rail_contact, profile, protection)
		       VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12,$13,$14,$15, ST_GeomFromText($16, 4326), $17, $18, $19, $20, $21)`,
			p.ID, p.From, p.To, a.Railway, null(a.Gauge), null(a.Electrified), null(a.Voltage), null(a.Service),
			null(a.Usage), null(a.Maxspeed), null(a.Name), null(a.Ref), p.Length, p.WayIDs, p.NodeIDs, lineWKT(p.Points), speeds,
			a.Construction, null(a.RailContact), null(a.Profile), null(a.Protection))
	}
	// Erst Knoten und Pfade schreiben, dann alles, was per Fremdschlüssel darauf verweist.
	if err := w.flush(); err != nil {
		return err
	}
	for _, t := range net.Transitions {
		w.add(`INSERT INTO net.transition (node_id, path_a, end_a, path_b, end_b, angle) VALUES ($1,$2,$3,$4,$5,$6)`,
			t.Node, t.A.Path, t.A.End, t.B.Path, t.B.End, t.Angle)
	}
	for _, s := range net.Stations {
		w.add(`INSERT INTO net.station (id, osm_type, osm_id, name, mode, db_category, residents, jobs, leisure,
		       top_leisure, size_score, size_class, kind, freight_cat, freight_area_ha, handover, yard_km, ferry, geom)
		       VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12,$13,$14,$15,$16,$17,$18, ST_GeomFromText($19, 4326))`,
			s.ID, null(s.OSMType), nullID(s.OSMID), null(s.Name), s.Mode, nullID(int64(s.Category)),
			s.Residents, s.Jobs, s.Leisure, null(s.TopLeisure), s.SizeScore, nullID(int64(s.SizeClass)), stationKind(s.Kind), null(s.FreightCat), s.FreightAreaHa, null(s.Handover), nullFloat(s.YardKm),
			null(topology.JoinFerry(s.Ferry)), pointWKT(s.Point))
	}
	if err := w.flush(); err != nil {
		return err
	}
	for _, s := range net.Stations {
		for _, v := range s.Venues {
			w.add(`INSERT INTO net.station_venue (station_id, osm_type, osm_id, name, kind, visitors) VALUES ($1,$2,$3,$4,$5,$6)`,
				s.ID, null(v.OSMType), nullID(v.OSMID), null(v.Name), v.Kind, v.Visitors)
		}
	}
	for _, s := range net.Stops {
		w.add(`INSERT INTO net.stop_position (id, station_id, node_id, source, track_ref, name, osm_type, osm_id, geom)
		       VALUES ($1,$2,$3,$4,$5,$6,$7,$8, ST_GeomFromText($9, 4326))`,
			s.ID, s.Station, s.Node, s.Source, null(s.TrackRef), null(s.Name), null(s.OSMType), nullID(s.OSMID), pointWKT(s.Point))
	}
	for _, s := range net.Signals {
		w.add(`INSERT INTO net.signal (id, path_id, offset_m, direction, source, block, type, ref, osm_id, geom)
		       VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9, ST_GeomFromText($10, 4326))`,
			s.ID, s.Path, s.Offset, s.Direction, s.Source, s.Block, s.Type, null(s.Ref), nullID(s.OSMID), pointWKT(s.Point))
	}
	for _, z := range net.Zones {
		w.add(`INSERT INTO net.zone (id, name, switches, stops, ports, track_m) VALUES ($1,$2,$3,$4,$5,$6)`,
			z.ID, z.Name, z.Switches, z.Stops, len(z.Ports), z.TrackM)
	}
	if err := w.flush(); err != nil {
		return err
	}
	for _, z := range net.Zones {
		for _, n := range z.Nodes {
			w.add(`INSERT INTO net.zone_node (zone_id, node_id) VALUES ($1,$2)`, z.ID, n)
		}
		for _, p := range z.Paths {
			w.add(`INSERT INTO net.zone_path (zone_id, path_id) VALUES ($1,$2)`, z.ID, p)
		}
		for _, pe := range z.Ports {
			w.add(`INSERT INTO net.zone_port (zone_id, path_id, path_end) VALUES ($1,$2,$3)`, z.ID, pe.Path, pe.End)
		}
	}
	for _, is := range net.Issues {
		w.add(`INSERT INTO net.issue (kind, message, osm_type, osm_id, geom)
		       VALUES ($1,$2,$3,$4, ST_GeomFromText($5, 4326))`,
			is.Kind, is.Message, null(is.OSMType), nullID(is.OSMID), pointWKT(is.Point))
	}
	stats, _ := json.Marshal(net.Stats)
	w.add(`INSERT INTO net.import_meta (key, value) VALUES ('stats', $1), ('imported_at', to_jsonb(now())),
		('region', to_jsonb($2::text))`, stats, net.Region)
	if err := w.flush(); err != nil {
		return err
	}

	if _, err := tx.Exec(ctx, `
		CREATE INDEX ON net.path USING gist (geom);
		CREATE INDEX ON net.node USING gist (geom);
		CREATE INDEX ON net.stop_position USING gist (geom); -- Vektorkacheln
		CREATE INDEX ON net.station USING gist (geom);       -- Vektorkacheln des Netz-Inspektors
		CREATE INDEX ON net.signal USING gist (geom);
		CREATE INDEX ON net.issue USING gist (geom);
		CREATE INDEX ON net.transition (node_id);
		CREATE INDEX ON net.signal (path_id);
		CREATE INDEX ON net.stop_position (station_id);
		CREATE INDEX ON net.zone_path (zone_id);
		CREATE INDEX ON net.zone_node (node_id);
		CREATE INDEX ON net.zone_node (zone_id); -- /api/graph: Knoten je Bereich (sonst quadratisch, bei Deutschland 41 s)
		-- Umriss je Zone: alle Zonenpfade mit 25 m gepuffert.
		UPDATE net.zone z SET geom = (
		  SELECT ST_Buffer(ST_Collect(p.geom)::geography, 25)::geometry
		  FROM net.zone_path zp JOIN net.path p ON p.id = zp.path_id WHERE zp.zone_id = z.id);
		CREATE INDEX ON net.zone USING gist (geom);
		ANALYZE;`); err != nil {
		return fmt.Errorf("Indizes anlegen: %w", err)
	}
	return tx.Commit(ctx)
}

// batchWriter sammelt INSERTs und schickt sie gebündelt an die Datenbank.
// Das ist um ein Vielfaches schneller als jede Zeile einzeln.
type batchWriter struct {
	ctx   context.Context
	tx    pgx.Tx
	batch pgx.Batch
	err   error
}

func (w *batchWriter) add(sql string, args ...any) {
	w.batch.Queue(sql, args...)
	if w.batch.Len() >= batchSize {
		if err := w.flush(); err != nil && w.err == nil {
			w.err = err
		}
	}
}

func (w *batchWriter) flush() error {
	if w.err != nil {
		return w.err
	}
	if w.batch.Len() == 0 {
		return nil
	}
	err := w.tx.SendBatch(w.ctx, &w.batch).Close()
	w.batch = pgx.Batch{}
	return err
}

// null wandelt "" in SQL NULL um.
func null(s string) any {
	if s == "" {
		return nil
	}
	return s
}

func nullID(id int64) any {
	if id == 0 {
		return nil
	}
	return id
}

// nullFloat wandelt 0 in SQL NULL um.
func nullFloat(v float64) any {
	if v == 0 {
		return nil
	}
	return v
}

func pointWKT(p geo.Point) string {
	return "POINT(" + coord(p) + ")"
}

func lineWKT(pts []geo.Point) string {
	var sb strings.Builder
	sb.WriteString("LINESTRING(")
	for i, p := range pts {
		if i > 0 {
			sb.WriteByte(',')
		}
		sb.WriteString(coord(p))
	}
	sb.WriteByte(')')
	return sb.String()
}

func coord(p geo.Point) string {
	return strconv.FormatFloat(p.Lon, 'f', 7, 64) + " " + strconv.FormatFloat(p.Lat, 'f', 7, 64)
}

func stationKind(k string) string {
	if k == "" {
		return "passenger"
	}
	return k
}
