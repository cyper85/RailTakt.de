package demand

import (
	"math"
	"slices"

	"trainsimulator/internal/geo"
)

// Compute schätzt die Größe aller Stationen.
//
//	buildingsPath: Gebäude als PBF mit Koordinaten in den Ways (scripts/prepare-context.sh)
//	contextPath:   Flächennutzung, Orte, Freizeitziele als GeoJSON-Zeilen
//
// overrides: eigene Korrekturen von Freizeitzielen (custom.leisure_override), Schlüssel "way/123".
func Compute(stations []Station, buildingsPath, contextPath string, proj geo.Projection, overrides map[string]*Override) (map[int]*Result, map[string]int, error) {
	stats := make(map[string]int)
	ctx, err := loadContext(contextPath, proj)
	if err != nil {
		return nil, nil, err
	}
	stats["context.landuse"] = len(ctx.landuse)
	stats["context.places"] = len(ctx.places)
	stats["context.leisure_pois"] = len(ctx.pois)

	buildings, err := loadBuildings(buildingsPath, proj, ctx, stats)
	if err != nil {
		return nil, nil, err
	}

	// 1. Einwohnerdichte je Ort: Einwohnerzahl verteilt auf die Geschossfläche seiner Wohngebäude.
	placeOf := assignPlaces(buildings, ctx.places)
	floorPerPlace := make([]float64, len(ctx.places))
	for i, b := range buildings {
		if b.resident && placeOf[i] >= 0 {
			floorPerPlace[placeOf[i]] += b.floor
		}
	}
	density := make([]float64, len(ctx.places))
	for i, p := range ctx.places {
		d := defaultDensity
		if p.population > 0 && floorPerPlace[i] > 0 {
			d = math.Max(minDensity, math.Min(maxDensity, p.population/floorPerPlace[i]))
		}
		density[i] = d
	}

	// 2. Gebäude der nächstgelegenen Station (je Verkehrsart) zuordnen.
	results := make(map[int]*Result, len(stations))
	for _, s := range stations {
		results[s.ID] = &Result{}
	}
	indexes := map[string]*stationIndex{
		ModeRail:     newStationIndex(proj, stations, ModeRail, 500),
		ModeTram:     newStationIndex(proj, stations, ModeTram, 250),
		ModeSubway:   newStationIndex(proj, stations, ModeSubway, 300),
		ModeMonorail: newStationIndex(proj, stations, ModeMonorail, 250),
	}
	for i, b := range buildings {
		residents := 0.0
		if b.resident {
			d := defaultDensity
			if placeOf[i] >= 0 {
				d = density[placeOf[i]]
			}
			residents = b.floor * d
		}
		for mode, idx := range indexes {
			if id, ok := idx.nearest(b.x, b.y, catchment[mode]); ok {
				results[id].Residents += residents
				results[id].Jobs += b.jobs
			}
		}
	}
	for _, a := range ctx.amenity {
		for mode, idx := range indexes {
			if id, ok := idx.nearest(a.x, a.y, leisureCatchment[mode]); ok {
				results[id].Jobs += amenityJobs[a.key]
			}
		}
	}

	// 3. Freizeitziele und Veranstaltungsorte – je Verkehrsart an die nächste Station (vom Rand
	//    der Fläche gemessen), siehe leisure.go
	top := make(map[int]float64)
	for i := range ctx.pois {
		p := &ctx.pois[i]
		weight, venue := leisureOf(p, overrides[OverrideKey(p.osmType, p.osmID)])
		if weight == 0 && venue == nil {
			continue
		}
		stats["context.leisure_counted"]++
		if venue != nil {
			stats["context.venues"]++
		}
		for mode, idx := range indexes {
			r := leisureCatchment[mode]
			if slices.Contains(p.keys, "natural=peak") {
				r = peakCatchment
			}
			id, ok := idx.nearestToShape(p, r)
			if !ok {
				continue
			}
			res := results[id]
			res.Leisure += weight
			if weight > top[id] && p.name != "" {
				top[id], res.TopLeisure = weight, p.name
			}
			if venue != nil {
				res.Venues = append(res.Venues, *venue)
			}
		}
	}

	for _, s := range stations {
		r := results[s.ID]
		r.Residents = math.Round(r.Residents)
		r.Jobs = math.Round(r.Jobs)
		r.Score = r.Residents + jobWeight*r.Jobs + r.Leisure
	}
	stats["groups.stations"] = applyGroups(stations, results, proj) // Klasse je Gruppe, DB-Preisklasse als Untergrenze
	stats["buildings.total_used"] = len(buildings)
	return results, stats, nil
}

// assignPlaces ordnet jedes Wohngebäude dem nächstgelegenen Ort zu (−1 = keiner).
// Ein Ort „reicht“ je nach Art unterschiedlich weit (Stadt 12 km, Dorf 2,5 km).
func assignPlaces(buildings []building, places []place) []int {
	const cell = 2500.0
	grid := make(map[[2]int32][]int)
	for i, p := range places {
		if placeRadius[p.kind] == 0 {
			continue // Stadtteile o. Ä.: Einwohner sind in der Stadt schon enthalten
		}
		k := [2]int32{int32(math.Floor(p.x / cell)), int32(math.Floor(p.y / cell))}
		grid[k] = append(grid[k], i)
	}
	reach := int32(math.Ceil(12000 / cell))
	out := make([]int, len(buildings))
	for bi, b := range buildings {
		out[bi] = -1
		if !b.resident {
			continue
		}
		best := math.Inf(1)
		cx, cy := int32(math.Floor(b.x/cell)), int32(math.Floor(b.y/cell))
		for i := cx - reach; i <= cx+reach; i++ {
			for j := cy - reach; j <= cy+reach; j++ {
				for _, pi := range grid[[2]int32{i, j}] {
					p := places[pi]
					d := math.Hypot(p.x-b.x, p.y-b.y)
					if d <= placeRadius[p.kind] && d < best {
						best, out[bi] = d, pi
					}
				}
			}
		}
	}
	return out
}
