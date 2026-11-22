// Der Importer liest die gefilterten OSM-Daten, baut daraus das Gleisnetz und
// schreibt es in die Datenbank.
//
//	docker compose run --rm go go run ./cmd/importer
package main

import (
	"context"
	"flag"
	"fmt"
	"log"
	"os"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	"trainsimulator/internal/osmdata"
	"trainsimulator/internal/store"
	"trainsimulator/internal/topology"
)

func main() {
	opts := topology.DefaultOptions()
	in := flag.String("in", "data/rail-thueringen.osm.pbf", "gefilterte OSM-Datei")
	bbox := flag.String("bbox", "9.59,50.02,12.94,51.83", "Importgebiet minLon,minLat,maxLon,maxLat")
	dryRun := flag.Bool("dry-run", false, "nur berechnen, nicht in die Datenbank schreiben")
	flag.Parse()

	if err := parseBBox(*bbox, &opts.BBox); err != nil {
		log.Fatalf("-bbox: %v", err)
	}

	start := time.Now()
	data, err := osmdata.Load(*in)
	if err != nil {
		log.Fatalf("OSM-Daten laden: %v", err)
	}
	log.Printf("geladen: %d Nodes, %d Ways, %d Relationen (%s)",
		len(data.Nodes), len(data.Ways), len(data.Relations), time.Since(start).Round(time.Millisecond))

	t := time.Now()
	net, err := topology.Build(data, opts)
	if err != nil {
		log.Fatalf("Netz bauen: %v", err)
	}
	log.Printf("Netz gebaut: %d Knoten, %d Pfade, %d Übergänge, %d Stationen, %d Haltepositionen, %d Signale (%s)",
		len(net.Nodes), len(net.Paths), len(net.Transitions), len(net.Stations), len(net.Stops), len(net.Signals),
		time.Since(t).Round(time.Millisecond))

	printStats(net.Stats)

	if *dryRun {
		return
	}
	ctx := context.Background()
	pool, err := pgxpool.New(ctx, os.Getenv("DATABASE_URL"))
	if err != nil {
		log.Fatalf("Datenbank: %v", err)
	}
	defer pool.Close()

	t = time.Now()
	if err := store.WriteNetwork(ctx, pool, net); err != nil {
		log.Fatalf("Schreiben: %v", err)
	}
	log.Printf("in Datenbank geschrieben (%s), gesamt %s",
		time.Since(t).Round(time.Millisecond), time.Since(start).Round(time.Millisecond))
}

func parseBBox(s string, out *[4]float64) error {
	parts := strings.Split(s, ",")
	if len(parts) != 4 {
		return fmt.Errorf("4 Werte erwartet, %d bekommen", len(parts))
	}
	for i, p := range parts {
		v, err := strconv.ParseFloat(strings.TrimSpace(p), 64)
		if err != nil {
			return err
		}
		out[i] = v
	}
	return nil
}

func printStats(stats map[string]int) {
	keys := make([]string, 0, len(stats))
	for k := range stats {
		keys = append(keys, k)
	}
	slices.Sort(keys)
	fmt.Println("\n── Statistik ──────────────────────────────")
	for _, k := range keys {
		fmt.Printf("  %-40s %8d\n", k, stats[k])
	}
	fmt.Println()
}
