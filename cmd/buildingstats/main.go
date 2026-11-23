// buildingstats wertet Gebäude und Wohnflächen im Umkreis einzelner Punkte aus.
// Analysewerkzeug zum Kalibrieren der Bahnhofsgröße – nicht Teil des Spiels.
//
//	docker compose run --rm --no-deps go go run ./cmd/buildingstats -in data/jena-buildings.osm.pbf
package main

import (
	"flag"
	"fmt"
	"log"
	"math"
	"sort"
	"strconv"
	"strings"

	"trainsimulator/internal/geo"
	"trainsimulator/internal/osmdata"
)

type probe struct {
	name     string
	lon, lat float64
}

var probes = []probe{
	{"Lobeda-West (Plattenbau)", 11.60340, 50.88288},
	{"Lobeda-Ost (Plattenbau)", 11.63466, 50.87959},
	{"Winzerla (Plattenbau)", 11.58297, 50.89482},
	{"Jena Ost (niedrig)", 11.61991, 50.93366},
	{"Löbstedt (dörflich)", 11.61137, 50.95075},
	{"Zwätzen (dörflich)", 11.61679, 50.95681},
	{"Paradiesbahnhof (Zentrum)", 11.58766, 50.92493},
}

// Gebäudearten, in denen gewohnt wird, und Standard-Geschosszahl ohne Angabe.
var residentialLevels = map[string]float64{
	"apartments": 4, "residential": 3, "house": 1.5, "detached": 1.5, "semidetached_house": 2,
	"terrace": 2, "farm": 1.5, "dormitory": 4,
}

func main() {
	in := flag.String("in", "data/jena-buildings.osm.pbf", "")
	radius := flag.Float64("r", 500, "Radius in Metern")
	flag.Parse()
	data, err := osmdata.Load(*in)
	if err != nil {
		log.Fatal(err)
	}
	proj := geo.NewProjection(11.6, 50.92)

	type bld struct {
		x, y, area, levels float64
		hasLevels          bool
		kind               string
	}
	var buildings []bld
	type poly struct {
		x, y, area             float64
		ring                   [][2]float64
		minX, minY, maxX, maxY float64
	}
	var residential []poly
	for _, w := range data.Ways {
		pts := data.WayPoints(w)
		if len(pts) < 4 || pts[0] != pts[len(pts)-1] {
			continue
		}
		area, cx, cy := polygon(proj, pts)
		if w.Tags["landuse"] == "residential" {
			p := poly{x: cx, y: cy, area: area, minX: math.Inf(1), minY: math.Inf(1), maxX: math.Inf(-1), maxY: math.Inf(-1)}
			for _, pt := range pts {
				x, y := proj.ToXY(pt)
				p.ring = append(p.ring, [2]float64{x, y})
				p.minX, p.minY, p.maxX, p.maxY = math.Min(p.minX, x), math.Min(p.minY, y), math.Max(p.maxX, x), math.Max(p.maxY, y)
			}
			residential = append(residential, p)
		}
		kind := w.Tags["building"]
		if kind == "" {
			continue
		}
		b := bld{x: cx, y: cy, area: area, kind: kind}
		if v, err := strconv.ParseFloat(strings.TrimSpace(w.Tags["building:levels"]), 64); err == nil && v > 0 {
			b.levels, b.hasLevels = v, true
		}
		buildings = append(buildings, b)
	}
	fmt.Printf("%d Gebäude, %d Wohnflächen (geschlossene Ways)\n\n", len(buildings), len(residential))

	kinds := map[string]int{}
	withLevels := 0
	for _, b := range buildings {
		kinds[b.kind]++
		if b.hasLevels {
			withLevels++
		}
	}
	fmt.Printf("Gebäude mit building:levels: %d von %d (%.0f %%)\n", withLevels, len(buildings), 100*float64(withLevels)/float64(len(buildings)))
	type kv struct {
		k string
		n int
	}
	var top []kv
	for k, n := range kinds {
		top = append(top, kv{k, n})
	}
	sort.Slice(top, func(i, j int) bool { return top[i].n > top[j].n })
	fmt.Print("Häufigste Gebäudearten: ")
	for i := 0; i < 8 && i < len(top); i++ {
		fmt.Printf("%s %d  ", top[i].k, top[i].n)
	}
	fmt.Print("\n\n")

	fmt.Printf("%-28s %10s %8s %10s %12s %8s %7s\n", "Umkreis "+strconv.Itoa(int(*radius))+" m", "Wohnfl. ha", "Gebäude", "Grundfl. ha", "Geschossfl.ha", "mit Ges.", "Ø Ges.")
	for _, p := range probes {
		px, py := proj.ToXY(geo.Point{Lon: p.lon, Lat: p.lat})
		var resArea float64
		for _, r := range residential {
			if math.Hypot(r.x-px, r.y-py) <= *radius {
				resArea += r.area
			}
		}
		var n, nLevels int
		var foot, floor float64
		for _, b := range buildings {
			if math.Hypot(b.x-px, b.y-py) > *radius {
				continue
			}
			levels, ok := residentialLevels[b.kind]
			if !ok && b.kind != "yes" {
				continue // Garagen, Schuppen, Gewerbe … zählen nicht als Wohnraum
			}
			if b.kind == "yes" {
				// ohne Art: nur als Wohngebäude zählen, wenn es in einer Wohnfläche steht
				inside := false
				for _, r := range residential {
					if b.x >= r.minX && b.x <= r.maxX && b.y >= r.minY && b.y <= r.maxY && pointInRing(b.x, b.y, r.ring) {
						inside = true
						break
					}
				}
				if !inside {
					continue
				}
				levels = 2
			}
			if b.hasLevels {
				levels = b.levels
				nLevels++
			}
			if b.area < 30 { // Nebengebäude ohne Art
				continue
			}
			n++
			foot += b.area
			floor += b.area * levels
		}
		fmt.Printf("%-28s %10.1f %8d %10.1f %12.1f %7.0f%% %7.1f\n", p.name, resArea/1e4, n, foot/1e4, floor/1e4,
			100*float64(nLevels)/math.Max(1, float64(n)), floor/math.Max(1, foot))
	}
}

// polygon liefert Fläche (m²) und Schwerpunkt eines geschlossenen Linienzugs.
func polygon(proj geo.Projection, pts []geo.Point) (area, cx, cy float64) {
	var a, x, y float64
	for i := 0; i+1 < len(pts); i++ {
		x0, y0 := proj.ToXY(pts[i])
		x1, y1 := proj.ToXY(pts[i+1])
		c := x0*y1 - x1*y0
		a += c
		x += (x0 + x1) * c
		y += (y0 + y1) * c
	}
	if a == 0 {
		return 0, 0, 0
	}
	return math.Abs(a / 2), x / (3 * a), y / (3 * a)
}

func pointInRing(x, y float64, ring [][2]float64) bool {
	in := false
	for i, j := 0, len(ring)-1; i < len(ring); j, i = i, i+1 {
		xi, yi, xj, yj := ring[i][0], ring[i][1], ring[j][0], ring[j][1]
		if (yi > y) != (yj > y) && x < (xj-xi)*(y-yi)/(yj-yi)+xi {
			in = !in
		}
	}
	return in
}
