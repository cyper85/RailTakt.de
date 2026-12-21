package main

import (
	"context"
	"errors"
	"fmt"
	"log"
	"os"
	"path/filepath"
	"strings"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"trainsimulator/internal/busfeed"
)

// updateBus berechnet die Bus-Zubringer aller Stationen neu (net.station_bus): GTFS, wo der
// Fahrplan die Station abdeckt, sonst OSM-Buslinien und -Fährlinien. Fehlt eine Quelle, wird sie
// übersprungen.
func updateBus(ctx context.Context, pool *pgxpool.Pool, osmPath, gtfsDir, day, ferryPath string) error {
	rows, err := pool.Query(ctx, `SELECT id, ST_X(geom), ST_Y(geom) FROM net.station WHERE kind <> 'freight'`)
	if err != nil {
		return err
	}
	points, err := pgx.CollectRows(rows, func(r pgx.CollectableRow) (busfeed.Station, error) {
		var s busfeed.Station
		err := r.Scan(&s.ID, &s.Lon, &s.Lat)
		return s, err
	})
	if err != nil {
		return err
	}

	fe, err := ferryFeeders(ctx, pool, ferryPath)
	if err != nil {
		return fmt.Errorf("Fähren: %w", err)
	}
	var osm, gtfs map[int]busfeed.Result
	if _, err := os.Stat(osmPath); err != nil {
		log.Printf("Bus: keine OSM-Buslinien (%s, siehe scripts/prepare-bus.sh)", osmPath)
		osmPath = ""
	}
	if osmPath != "" || len(fe.Lines) > 0 {
		if osm, err = busfeed.FromOSM(osmPath, fe, points); err != nil {
			return fmt.Errorf("OSM-Buslinien: %w", err)
		}
	}
	if feeds := gtfsFeeds(gtfsDir); len(feeds) > 0 {
		for _, f := range feeds {
			g, used, err := busfeed.FromGTFS(f, day, fe, points)
			if err != nil {
				return fmt.Errorf("GTFS %s: %w", f, err)
			}
			log.Printf("Bus: GTFS %s, Stichtag %s", f, used)
			gtfs = busfeed.Merge(gtfs, g)
		}
		perLine, n := busfeed.Calibrate(osm, gtfs)
		log.Printf("Bus: Abgleich an %d Stationen: %.1f Busse je OSM-Zubringer-Linie (eingestellt %.0f)",
			n, perLine, busfeed.OSMBusesPerLine)
	} else {
		log.Printf("Bus: kein GTFS-Fahrplan (%s)", gtfsDir)
	}
	if osm == nil && gtfs == nil {
		return errors.New("keine Busdaten")
	}
	if osm == nil {
		osm = map[int]busfeed.Result{}
	}
	comb := busfeed.Combine(osm, gtfs)

	tx, err := pool.Begin(ctx)
	if err != nil {
		return err
	}
	defer tx.Rollback(ctx)
	if _, err := tx.Exec(ctx, `DELETE FROM net.station_bus`); err != nil {
		return err
	}
	src := map[string]int{}
	var data [][]any
	for id, c := range comb {
		if c.Lines == 0 && c.Feeders == 0 {
			continue
		}
		data = append(data, []any{id, c.Feeders, c.Lines, c.Source})
		src[c.Source]++
	}
	if _, err := tx.CopyFrom(ctx, pgx.Identifier{"net", "station_bus"}, []string{"station_id", "feeders", "lines", "source"},
		pgx.CopyFromRows(data)); err != nil {
		return err
	}
	if err := tx.Commit(ctx); err != nil {
		return err
	}
	log.Printf("Bus: %d Stationen mit Busanbindung (%d aus GTFS, %d aus OSM)", len(data), src["gtfs"], src["osm"])
	return nil
}

// gtfsFeeds: die GTFS-Feeds zu -gtfs – mehrere mit Komma getrennt; gibt es die Datei nicht, die Feeds
// <name>-*.zip (scripts/prepare-bus.sh legt bei mehreren Quellen je eine an).
func gtfsFeeds(arg string) []string {
	var out []string
	for _, p := range strings.Split(arg, ",") {
		if p = strings.TrimSpace(p); p == "" {
			continue
		}
		if _, err := os.Stat(p); err == nil {
			out = append(out, p)
			continue
		}
		more, _ := filepath.Glob(strings.TrimSuffix(p, ".zip") + "-*.zip")
		out = append(out, more...)
	}
	return out
}
