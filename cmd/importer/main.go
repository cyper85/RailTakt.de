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

	"trainsimulator/internal/demand"
	"trainsimulator/internal/freight"
	"trainsimulator/internal/geo"
	"trainsimulator/internal/network"
	"trainsimulator/internal/osmdata"
	"trainsimulator/internal/store"
	"trainsimulator/internal/topology"
)

func main() {
	opts := topology.DefaultOptions()
	in := flag.String("in", "data/rail-thueringen.osm.pbf", "gefilterte OSM-Datei")
	bbox := flag.String("bbox", "9.59,50.02,12.94,51.83", "Importgebiet minLon,minLat,maxLon,maxLat")
	dryRun := flag.Bool("dry-run", false, "nur berechnen, nicht in die Datenbank schreiben")
	buildings := flag.String("buildings", "data/buildings-thueringen.osm.pbf", "Gebäude (scripts/prepare-context.sh)")
	contextData := flag.String("context", "data/context-thueringen.geojsonseq", "Flächennutzung, Orte, Freizeitziele")
	freightData := flag.String("freight", "data/freight-thueringen.geojsonseq", "Flächen möglicher Güterkunden (scripts/prepare-freight.sh)")
	busOSM := flag.String("bus", "data/bus-thueringen.osm.pbf", "OSM-Buslinien (scripts/prepare-bus.sh)")
	busGTFS := flag.String("gtfs", "data/gtfs-thueringen.zip", "GTFS-Fahrplan (ZIP oder Verzeichnis) für die Bus-Zubringer (optional, scripts/prepare-bus.sh); "+
		"mehrere mit Komma, fehlt die Datei, gelten <name>-*.zip (ein Feed je Verkehrsbetrieb)")
	categories := flag.String("categories", "", "Stationskategorien außerhalb Deutschlands: NS-Stationsliste (CSV, scripts/prepare-data.sh; optional)")
	gtfsDay := flag.String("gtfs-day", "", "Stichtag JJJJMMTT (leer: Dienstag mit den meisten Busfahrten)")
	places := flag.String("places", "", "Orte jenseits der Grenze (scripts/prepare-data.sh): Einzugsgebiet der Übergabebahnhöfe")
	ferryData := flag.String("ferry", "data/ferry-thueringen.geojsonseq", "Fährlinien, Inseln und Orte (scripts/prepare-bus.sh osm): Fährhäfen und Fähren als Zubringer")
	busOnly := flag.Bool("bus-only", false, "nur die Bus-Zubringer neu berechnen (Netz bleibt)")
	core := flag.String("core", "", "Kerngebiet einer Spielwelt (GeoJSON oder .poly): nur Bahnhöfe darin spielbar, Übergabebahnhöfe an der Grenze "+
		"(leer: Rechteck -bbox; -region germany: data/core-germany.geojson von scripts/prepare-data.sh)")
	margin := flag.Float64("margin", 15, "Rand jenseits des Kerngebiets in km, bis zu dem Gleise bleiben")
	region := flag.String("region", "thueringen", "Importgebiet: thueringen, germany oder benelux – setzt Dateien (data/*-<region>.*) und -bbox, "+
		"soweit nicht einzeln angegeben (Dateien von scripts/prepare-*.sh mit REGION=<region>)")
	flag.Parse()
	if err := applyRegion(*region, map[string]*string{
		"in": in, "bbox": bbox, "core": core, "places": places, "buildings": buildings, "context": contextData, "freight": freightData, "bus": busOSM, "gtfs": busGTFS,
		"ferry": ferryData, "categories": categories,
	}); err != nil {
		log.Fatalf("-region: %v", err)
	}
	log.Printf("Importgebiet %s: %s, Rechteck %s", *region, *in, *bbox)

	if err := parseBBox(*bbox, &opts.BBox); err != nil {
		log.Fatalf("-bbox: %v", err)
	}
	if *core != "" {
		a, err := geo.LoadArea(*core)
		if err != nil {
			log.Fatalf("-core: %v", err)
		}
		opts.Core, opts.Margin = a, *margin*1000
		log.Printf("Spielwelt: Kerngebiet %s, Rand %.0f km", *core, *margin)
	}

	ctx := context.Background()
	var pool *pgxpool.Pool
	if url := os.Getenv("DATABASE_URL"); url != "" {
		p, err := pgxpool.New(ctx, url)
		if err != nil {
			log.Fatalf("Datenbank: %v", err)
		}
		defer p.Close()
		pool = p
	}
	if *busOnly {
		if pool == nil {
			log.Fatal("DATABASE_URL fehlt")
		}
		if err := updateBus(ctx, pool, *busOSM, *busGTFS, *gtfsDay, *ferryData); err != nil {
			log.Fatalf("Bus: %v", err)
		}
		log.Print("Server neu starten, damit er die Werte übernimmt.")
		return
	}
	if sites, err := loadFreightSites(ctx, pool, *freightData, *contextData, opts); err != nil {
		log.Printf("Güterkunden übersprungen: %v", err)
	} else {
		opts.FreightSites = sites
		log.Printf("Güterkunden: %d mögliche Flächen", len(sites))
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
	net.Region = *region

	if err := applyCategories(net, *region, *categories); err != nil {
		log.Fatalf("Stationskategorien: %v", err)
	}

	if err := computeSizes(ctx, pool, net, opts, *buildings, *contextData); err != nil {
		log.Printf("Bahnhofsgröße übersprungen: %v", err)
	}

	if opts.Core != nil {
		if err := handoverSizes(net, opts.Core, *places); err != nil {
			log.Printf("Einzugsgebiet der Übergabebahnhöfe übersprungen: %v", err)
		}
	}

	portLines, err := ferryPorts(net, *ferryData)
	if err != nil {
		log.Printf("Fährhäfen übersprungen: %v", err)
	}

	printStats(net.Stats)
	if len(portLines) > 0 {
		fmt.Println("── Fährhäfen (Inseln mit Einwohnern) ──────")
		for _, l := range portLines {
			fmt.Println("  " + l)
		}
		fmt.Println()
	}
	printProtection(net)
	if opts.Core != nil {
		fmt.Println("── Übergabebahnhöfe ───────────────────────")
		for _, l := range net.WorldSummary() {
			fmt.Println("  " + l)
		}
		fmt.Println()
	}
	fmt.Printf("── Rangierbahnhöfe (ab %.0f km Rangiergleis Umschlagplatz, siehe internal/freight/nodes.go) ──\n", freight.HubYardKm)
	for _, l := range net.YardSummary(freight.HubYardKm * 0.6) {
		fmt.Println("  " + l)
	}
	fmt.Println()

	if *dryRun {
		return
	}
	if pool == nil {
		log.Fatal("DATABASE_URL fehlt")
	}

	t = time.Now()
	if err := store.WriteNetwork(ctx, pool, net); err != nil {
		log.Fatalf("Schreiben: %v", err)
	}
	if err := updateBus(ctx, pool, *busOSM, *busGTFS, *gtfsDay, *ferryData); err != nil {
		log.Printf("Bus-Zubringer übersprungen: %v", err)
	}
	log.Printf("in Datenbank geschrieben (%s), gesamt %s",
		time.Since(t).Round(time.Millisecond), time.Since(start).Round(time.Millisecond))
}

// computeSizes schätzt die Größe aller Stationen (Einwohner, Arbeitsplätze, Freizeit) und
// vergleicht sie zur Kalibrierung mit der Stationskategorie (DB-Preisklasse bzw. Gegenstück), wo diese bekannt ist.
func computeSizes(ctx context.Context, pool *pgxpool.Pool, net *topology.Network, opts topology.Options, buildingsPath, contextPath string) error {
	for _, p := range []string{buildingsPath, contextPath} {
		if _, err := os.Stat(p); err != nil {
			return fmt.Errorf("%s fehlt (scripts/prepare-context.sh ausführen)", p)
		}
	}
	t := time.Now()
	zoneOf := make(map[int64]int) // Halteposition (Knoten) → Bahnhofsbereich
	for _, z := range net.Zones {
		for _, n := range z.Nodes {
			zoneOf[n] = z.ID
		}
	}
	points := make(map[int][]geo.Point)
	zones := make(map[int][]int)
	for _, s := range net.Stops {
		points[s.Station] = append(points[s.Station], s.Point)
		if z, ok := zoneOf[s.Node]; ok && !slices.Contains(zones[s.Station], z) {
			zones[s.Station] = append(zones[s.Station], z)
		}
	}
	var stations []demand.Station
	for _, st := range net.Stations {
		if st.Kind != "" {
			continue // Güterkunden und Übergabebahnhöfe: keine Fahrgäste aus der Umgebung
		}
		// Ohne Halteposition (z. B. U-Bahnhof, dessen Gleise nicht im Netz sind) nimmt die Station
		// den anderen kein Umland weg – sie hat Points = nil und bleibt bei null.
		stations = append(stations, demand.Station{ID: st.ID, Mode: st.Mode, Points: points[st.ID],
			Name: st.Name, Zones: zones[st.ID], Category: st.Category})
	}
	proj := geo.NewProjection((opts.BBox[0]+opts.BBox[2])/2, (opts.BBox[1]+opts.BBox[3])/2)
	overrides, err := loadLeisureOverrides(ctx, pool)
	if err != nil {
		log.Printf("Freizeitziele: keine Korrekturen (%v)", err) // beim allerersten Import gibt es die Tabelle noch nicht
	}
	results, stats, err := demand.Compute(stations, buildingsPath, contextPath, proj, overrides)
	if err != nil {
		return err
	}
	for k, v := range stats {
		net.Stats["size."+k] = v
	}
	for _, st := range net.Stations {
		if st.Kind != "" {
			continue
		}
		r := results[st.ID]
		st.Residents, st.Jobs, st.Leisure, st.SizeScore = r.Residents, r.Jobs, r.Leisure, r.Score
		st.TopLeisure, st.SizeClass = r.TopLeisure, r.Class
		st.Venues = r.Venues
		net.Stats[fmt.Sprintf("size.class_%d", r.Class)]++
		// Kalibrierung: Abweichung von der Stationskategorie
		if st.Category > 0 {
			diff := r.Class - st.Category
			switch {
			case diff == 0:
				net.Stats["size.vs_db.equal"]++
			case diff == 1 || diff == -1:
				net.Stats["size.vs_db.off_by_1"]++
			case diff > 1:
				net.Stats["size.vs_db.smaller_by_2plus"]++
			default:
				net.Stats["size.vs_db.larger_by_2plus"]++
			}
		}
	}
	log.Printf("Bahnhofsgröße berechnet (%s)", time.Since(t).Round(time.Millisecond))
	return nil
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

// printProtection: Gleis-km je Zugsicherung (OSM railway:etcs/lzb/pzb), getrennt nach über/bis 160 km/h.
func printProtection(net *topology.Network) {
	km := map[string]float64{}
	for _, p := range net.Paths {
		np := network.Path{Railway: p.Attrs.Railway, Maxspeed: network.ParseMaxspeed(p.Attrs.Maxspeed),
			Signals: network.ParseSignals(p.Attrs.Protection)}
		if np.Railway != "rail" {
			continue
		}
		band := "bis 160 km/h"
		if np.Maxspeed > network.PZBMaxKmh {
			band = "über 160 km/h"
		}
		tag := p.Attrs.Protection
		if tag == "" {
			tag = "ohne Angabe"
		}
		km[band+", "+tag] += p.Length / 1000
		if np.ETCSOnly() {
			km["nur ETCS befahrbar"] += p.Length / 1000
		}
	}
	keys := make([]string, 0, len(km))
	for k := range km {
		keys = append(keys, k)
	}
	slices.Sort(keys)
	fmt.Println("── Zugsicherung (Gleis-km) ────────────────")
	for _, k := range keys {
		fmt.Printf("  %-40s %8.1f\n", k, km[k])
	}
	fmt.Println()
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

// regionBBox: Importrechteck je Gebiet (wie scripts/region.sh).
var regionBBox = map[string]string{
	"thueringen": "9.59,50.02,12.94,51.83", // Thüringen + ca. 20 km Puffer
	"germany":    "5.5,47.0,15.5,55.2",
	"benelux":    "2.3,49.25,7.45,53.75", // Belgien, Niederlande, Luxemburg samt Rand
}

// regionCore: Kerngebiet je Gebiet (leer: nur das Rechteck).
var regionCore = map[string]string{"germany": "data/core-germany.geojson", "benelux": "data/core-benelux.geojson"}

// regionCategories: Stationsliste für die Kategorien je Gebiet (leer: OSM allein).
var regionCategories = map[string]string{"benelux": "data/categories-benelux.csv"}

// applyRegion setzt die Standarddateien und das Rechteck eines Gebiets – nur für Flags, die nicht
// ausdrücklich angegeben wurden.
func applyRegion(region string, flags map[string]*string) error {
	bb, ok := regionBBox[region]
	if !ok {
		return fmt.Errorf("unbekanntes Gebiet %q (thueringen, germany oder benelux)", region)
	}
	set := map[string]bool{}
	flag.Visit(func(f *flag.Flag) { set[f.Name] = true })
	defaults := map[string]string{
		"in":         "data/rail-" + region + ".osm.pbf",
		"bbox":       bb,
		"core":       regionCore[region],
		"buildings":  "data/buildings-" + region + ".osm.pbf",
		"context":    "data/context-" + region + ".geojsonseq",
		"freight":    "data/freight-" + region + ".geojsonseq",
		"bus":        "data/bus-" + region + ".osm.pbf",
		"gtfs":       "data/gtfs-" + region + ".zip",
		"ferry":      "data/ferry-" + region + ".geojsonseq",
		"places":     "data/places-" + region + ".osm.pbf",
		"categories": regionCategories[region],
	}
	for name, v := range flags {
		if !set[name] {
			*v = defaults[name]
		}
	}
	return nil
}
