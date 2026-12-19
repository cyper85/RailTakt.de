package main

import (
	"context"
	"fmt"
	"log"
	"math"
	"os"
	"sort"
	"strings"

	"github.com/jackc/pgx/v5/pgxpool"

	"trainsimulator/internal/busfeed"
	"trainsimulator/internal/demand"
	"trainsimulator/internal/ferry"
	"trainsimulator/internal/geo"
	"trainsimulator/internal/topology"
)

// ferryPorts: Fährhäfen (internal/ferry, docs/spielkonzept.md 11h). Die Einwohner der Inseln ohne
// Gleisverbindung zum Festland und ihre Gäste zählen beim Bahnhof am Anleger mit. Liefert Zeilen
// für die Übersicht.
func ferryPorts(net *topology.Network, path string) ([]string, error) {
	if _, err := os.Stat(path); err != nil {
		return nil, fmt.Errorf("%s fehlt (scripts/prepare-bus.sh osm ausführen)", path)
	}
	data, err := ferry.Load(path)
	if err != nil {
		return nil, err
	}
	comp := stationComponents(net)
	byID := map[int]*topology.Station{}
	var sts []ferry.Station
	for _, st := range net.Stations {
		if st.Kind != "" || st.Mode != "rail" {
			continue
		}
		byID[st.ID] = st
		sts = append(sts, ferry.Station{ID: st.ID, Point: st.Point, Component: comp[st.ID]})
	}
	ports := data.Ports(sts)
	var lines []string
	for id, ps := range ports {
		st := byID[id]
		var parts []string
		for _, p := range ps {
			st.Residents += math.Round(ferry.Residents(p.Population))
			st.Leisure += math.Round(ferry.Leisure(p.Population))
			st.Ferry = append(st.Ferry, p.Island)
			parts = append(parts, fmt.Sprintf("%s (%.0f)", p.Island, p.Population))
		}
		st.SizeScore = demand.Score(st.Residents, st.Jobs, st.Leisure)
		st.SizeClass = demand.ClassOf(st.SizeScore, st.Mode)
		lines = append(lines, fmt.Sprintf("%-28s Klasse %d: %s", st.Name, st.SizeClass, strings.Join(parts, ", ")))
		net.Stats["ferry.islands"] += len(ps)
	}
	sort.Strings(lines)
	net.Stats["ferry.ports"] = len(ports)
	net.Stats["ferry.lines"] = len(data.Lines)
	return lines, nil
}

// stationComponents: Gleisnetz-Teil je Station (Stationen mit gleicher Nummer sind durch Gleise
// verbunden). Stationen ohne Halteposition bekommen eine eigene Nummer.
func stationComponents(net *topology.Network) map[int]int {
	parent := map[int64]int64{}
	find := func(n int64) int64 {
		for {
			p, ok := parent[n]
			if !ok || p == n {
				return n
			}
			if gp, ok := parent[p]; ok {
				parent[n] = gp // Pfad halbieren
			}
			n = p
		}
	}
	for _, p := range net.Paths {
		if a, b := find(p.From), find(p.To); a != b {
			parent[a] = b
		}
	}
	roots := map[int64]int{}
	out := map[int]int{}
	for _, s := range net.Stops {
		if _, ok := out[s.Station]; ok {
			continue
		}
		r := find(s.Node)
		if _, ok := roots[r]; !ok {
			roots[r] = len(roots)
		}
		out[s.Station] = roots[r]
	}
	for _, st := range net.Stations {
		if _, ok := out[st.ID]; !ok {
			out[st.ID] = -1 - st.ID
		}
	}
	return out
}

// ferryFeeders: Fähren als Bus-Zubringer (internal/busfeed) – ohne die zu Inseln mit Fährhafen.
// Die Fährhäfen stehen schon in der Datenbank (beim -bus-only aus dem letzten Import).
func ferryFeeders(ctx context.Context, pool *pgxpool.Pool, path string) (busfeed.Ferries, error) {
	if _, err := os.Stat(path); err != nil {
		log.Printf("Bus: keine Fähren (%s, siehe scripts/prepare-bus.sh)", path)
		return busfeed.Ferries{}, nil
	}
	data, err := ferry.Load(path)
	if err != nil {
		return busfeed.Ferries{}, err
	}
	names := map[string]bool{}
	rows, err := pool.Query(ctx, `SELECT coalesce(to_jsonb(s)->>'ferry', '') FROM net.station s`)
	if err != nil {
		return busfeed.Ferries{}, err
	}
	for rows.Next() {
		var f string
		if err := rows.Scan(&f); err != nil {
			rows.Close()
			return busfeed.Ferries{}, err
		}
		for _, n := range topology.SplitFerry(f) {
			names[n] = true
		}
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return busfeed.Ferries{}, err
	}
	islands := data.PortIslands(names)
	fe := busfeed.Ferries{Lines: data.Feeders(islands), Skip: func(p geo.Point) bool { return ferry.OnAny(islands, p) }}
	log.Printf("Bus: %d Fährlinien als Zubringer (ohne %d Inseln mit Fährhafen)", len(fe.Lines), len(islands))
	return fe, nil
}
