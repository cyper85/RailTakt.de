// busstats wertet die Busanbindung der Bahn- und Straßenbahnstationen aus (siehe internal/busfeed):
// Stichproben, Verteilung je Größenklasse und der Abgleich OSM ↔ GTFS (Busse je Zubringer-Linie).
// Analysewerkzeug zum Abstimmen des Bus-Zubringer-Bonus – nicht Teil des Spiels.
//
//	docker compose run --rm osmium sh scripts/prepare-bus.sh osm
//	docker compose run --rm --no-deps go sh scripts/prepare-bus.sh gtfs
//	docker compose run --rm go go run ./cmd/busstats -gtfs data/gtfs-thueringen.zip -probe "Kahla,Jena West"
package main

import (
	"context"
	"flag"
	"fmt"
	"log"
	"os"
	"sort"
	"strings"

	"github.com/jackc/pgx/v5/pgxpool"

	"trainsimulator/internal/busfeed"
	"trainsimulator/internal/traffic"
)

type station struct {
	busfeed.Station
	name, mode string
	class      int
}

func main() {
	osmPath := flag.String("in", "data/bus-thueringen.osm.pbf", "OSM-Buslinien (scripts/prepare-bus.sh)")
	gtfsDir := flag.String("gtfs", "", "GTFS-Fahrplan (ZIP oder Verzeichnis), z. B. data/gtfs-thueringen.zip")
	day := flag.String("day", "", "Stichtag JJJJMMTT (leer: Dienstag in der Mitte der Gültigkeit)")
	only := flag.String("probe", "", "Stationen, deren Name dies enthält (Komma-getrennt)")
	flag.Parse()

	ctx := context.Background()
	pool, err := pgxpool.New(ctx, os.Getenv("DATABASE_URL"))
	if err != nil {
		log.Fatal(err)
	}
	rows, err := pool.Query(ctx, `SELECT id, coalesce(name, ''), mode, coalesce(size_class, 7), ST_X(geom), ST_Y(geom)
		FROM net.station WHERE kind <> 'freight'`)
	if err != nil {
		log.Fatal(err)
	}
	var stations []station
	var points []busfeed.Station
	for rows.Next() {
		var s station
		if err := rows.Scan(&s.ID, &s.name, &s.mode, &s.class, &s.Lon, &s.Lat); err != nil {
			log.Fatal(err)
		}
		stations = append(stations, s)
		points = append(points, s.Station)
	}
	if err := rows.Err(); err != nil {
		log.Fatal(err)
	}

	osm, err := busfeed.FromOSM(*osmPath, busfeed.Ferries{}, points)
	if err != nil {
		log.Fatal(err)
	}
	var gtfs map[int]busfeed.Result
	if *gtfsDir != "" {
		var used string
		gtfs, used, err = busfeed.FromGTFS(*gtfsDir, *day, busfeed.Ferries{}, points)
		if err != nil {
			log.Fatal(err)
		}
		perLine, n := busfeed.Calibrate(osm, gtfs)
		fmt.Printf("GTFS %s, Stichtag %s. Abgleich an %d Stationen: %.1f Zubringer-Busse je OSM-Zubringer-Linie (eingestellt: %.0f)\n\n",
			*gtfsDir, used, n, perLine, busfeed.OSMBusesPerLine)
	}
	comb := busfeed.Combine(osm, gtfs)

	var probes []string
	if *only != "" {
		probes = strings.Split(*only, ",")
	}
	for _, s := range stations {
		for _, p := range probes {
			if strings.Contains(s.name, strings.TrimSpace(p)) {
				o, g, c := osm[s.ID], gtfs[s.ID], comb[s.ID]
				fmt.Printf("%-30s %-4s Kl.%d  OSM: %2d Linien, %2d Zubr.   GTFS: %2d Linien, %4.0f Busse, %4.0f Zubr.   → %4.0f (%s) Bonus %+.0f %%\n",
					s.name, s.mode, s.class, o.Lines, o.FeederLines, g.Lines, g.Buses, g.Feeders, c.Feeders, c.Source,
					100*traffic.BusBonus(s.class, c.Feeders))
				break
			}
		}
	}

	fmt.Println("\nZubringer-Busse je Tag (Median / 75 % / 90 %) und mittlerer Bonus, je Quelle:")
	for _, mode := range []string{"rail", "tram"} {
		for c := 1; c <= 7; c++ {
			for _, src := range []string{"gtfs", "osm"} {
				var v []float64
				bonus := 0.0
				for _, s := range stations {
					if r := comb[s.ID]; s.mode == mode && s.class == c && r.Source == src {
						v = append(v, r.Feeders)
						bonus += traffic.BusBonus(c, r.Feeders)
					}
				}
				if len(v) == 0 {
					continue
				}
				sort.Float64s(v)
				q := func(p float64) float64 { return v[int(p*float64(len(v)-1))] }
				fmt.Printf("%-4s Kl.%d %-4s n=%4d  %4.0f / %4.0f / %4.0f   Bonus Ø %+4.1f %%\n",
					mode, c, src, len(v), q(0.5), q(0.75), q(0.9), 100*bonus/float64(len(v)))
			}
		}
	}
}
