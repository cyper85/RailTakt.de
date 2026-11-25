package main

import (
	"context"

	"github.com/jackc/pgx/v5/pgxpool"

	"trainsimulator/internal/demand"
)

// loadLeisureOverrides liest die eigenen Korrekturen der Freizeitziele (custom.leisure_override).
func loadLeisureOverrides(ctx context.Context, pool *pgxpool.Pool) (map[string]*demand.Override, error) {
	out := map[string]*demand.Override{}
	if pool == nil {
		return out, nil
	}
	rows, err := pool.Query(ctx, `SELECT osm_type, osm_id, visitors, event_kind, event_visitors, coalesce(name, '')
		FROM custom.leisure_override`)
	if err != nil {
		return out, err
	}
	defer rows.Close()
	for rows.Next() {
		o := &demand.Override{}
		if err := rows.Scan(&o.OSMType, &o.OSMID, &o.Visitors, &o.EventKind, &o.EventVisitors, &o.Name); err != nil {
			return out, err
		}
		out[demand.OverrideKey(o.OSMType, o.OSMID)] = o
	}
	return out, rows.Err()
}
