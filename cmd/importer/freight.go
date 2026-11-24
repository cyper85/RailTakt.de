package main

import (
	"context"
	"log"

	"github.com/jackc/pgx/v5/pgxpool"

	"trainsimulator/internal/freight"
	"trainsimulator/internal/geo"
	"trainsimulator/internal/topology"
)

// loadFreightSites liest die Flächen möglicher Güterkunden samt den eigenen Korrekturen
// (custom.freight_override) und bereitet sie für den Netzbau auf.
func loadFreightSites(ctx context.Context, pool *pgxpool.Pool, path, contextPath string, opts topology.Options) ([]topology.FreightSite, error) {
	var overrides []freight.Override
	if pool != nil {
		rows, err := pool.Query(ctx, `SELECT osm_type, osm_id, coalesce(category, ''), coalesce(name, ''), exclude
			FROM custom.freight_override`)
		if err != nil {
			log.Printf("Güterkunden: keine Korrekturen (%v)", err) // beim allerersten Import gibt es die Tabelle noch nicht
		} else {
			for rows.Next() {
				var o freight.Override
				if err := rows.Scan(&o.OSMType, &o.OSMID, &o.Category, &o.Name, &o.Exclude); err != nil {
					rows.Close()
					return nil, err
				}
				overrides = append(overrides, o)
			}
			rows.Close()
			if err := rows.Err(); err != nil {
				return nil, err
			}
		}
	}
	proj := geo.NewProjection((opts.BBox[0]+opts.BBox[2])/2, (opts.BBox[1]+opts.BBox[3])/2)
	sites, err := freight.LoadSites(path, contextPath, proj, overrides)
	if err != nil {
		return nil, err
	}
	out := make([]topology.FreightSite, 0, len(sites))
	for _, s := range sites {
		out = append(out, topology.FreightSite{
			OSMType: s.OSMType, OSMID: s.OSMID, Name: s.DisplayName(), Category: s.Category.ID,
			Rank: s.Rank, AreaHa: s.AreaHa, Center: s.Center,
			Bound: [4]float64{s.Bound.Min[0], s.Bound.Min[1], s.Bound.Max[0], s.Bound.Max[1]},
			Dist:  s.Dist,
		})
	}
	return out, nil
}
