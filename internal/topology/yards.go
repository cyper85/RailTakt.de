package topology

import (
	"fmt"
	"math"
	"sort"

	"trainsimulator/internal/geo"
	"trainsimulator/internal/uf"
)

// Rangiergleise je Bahnhof (Umschlagplätze, docs/spielkonzept.md 9b): Gleise mit service=yard auf
// Regelspur werden zu Gleisgruppen zusammengefasst (höchstens yardGapM auseinander) und ihre Länge
// dem nächsten Personenbahnhof der Eisenbahn im Umkreis von yardStationM gutgeschrieben
// (Station.YardKm; richtige Bahnhöfe vor Haltepunkten: Abstand doppelt gezählt). Gleise auf
// Werksflächen (Flächen der Güterkunden) und außerhalb des Kerngebiets zählen nicht – die Werksbahn
// eines Stahlwerks und Basel-Muttenz sind keine Rangierbahnhöfe der Spielwelt. Ob daraus ein Umschlagplatz wird (Schwelle, Abstand,
// Ausschlüsse), entscheidet der Server (cmd/server/hubs.go).

const (
	yardGapM     = 250.0  // m: Gleise mit kleinerem Abstand gehören zu einer Gleisgruppe
	yardSampleM  = 100.0  // m: Abstand der Stützpunkte je Gleis für die Gruppierung
	yardStationM = 3000.0 // m: so weit darf der Bahnhof von der Mitte der Gleisgruppe entfernt sein
	yardMinKm    = 1.0    // kleinere Gleisgruppen werden nicht zugeordnet
)

// yardTrack: Rangiergleis auf Regelspur.
func yardTrack(a TrackAttrs) bool {
	return a.Service == "yard" && a.Railway == "rail" && (a.Gauge == "" || gaugesCompatible(a.Gauge, "1435"))
}

// measureYards setzt Station.YardKm.
func (b *builder) measureYards() {
	onSite := b.onFreightSite()
	type sample struct {
		path   int
		x, y   float64
		weight float64
	}
	var samples []sample
	for i, p := range b.net.Paths {
		if !yardTrack(p.Attrs) || p.Length <= 0 {
			continue
		}
		mid := geo.PointAlong(p.Points, p.Length/2)
		if onSite(mid) || (b.opts.Core != nil && !b.opts.Core.Contains(mid)) {
			continue // Werksbahn bzw. Rangierbahnhof jenseits der Grenze (Basel-Muttenz)
		}
		n := int(math.Ceil(p.Length / yardSampleM))
		for k := 0; k <= n; k++ {
			x, y := b.proj.ToXY(geo.PointAlong(p.Points, p.Length*float64(k)/float64(n)))
			samples = append(samples, sample{i, x, y, p.Length / float64(n+1)})
		}
	}
	if len(samples) == 0 {
		return
	}
	// Gleisgruppen: Stützpunkte im Raster, benachbarte Zellen vergleichen
	cell := func(v float64) int { return int(math.Floor(v / yardGapM)) }
	grid := map[[2]int][]int{}
	for i, s := range samples {
		k := [2]int{cell(s.x), cell(s.y)}
		grid[k] = append(grid[k], i)
	}
	sets := uf.New[int]()
	for i, s := range samples {
		sets.Add(s.path)
		cx, cy := cell(s.x), cell(s.y)
		for dx := -1; dx <= 1; dx++ {
			for dy := -1; dy <= 1; dy++ {
				for _, j := range grid[[2]int{cx + dx, cy + dy}] {
					if j <= i || samples[j].path == s.path {
						continue
					}
					if math.Hypot(samples[j].x-s.x, samples[j].y-s.y) <= yardGapM {
						sets.Add(samples[j].path)
						sets.Union(s.path, samples[j].path)
					}
				}
			}
		}
	}
	type group struct{ km, sx, sy, w float64 }
	groups := map[int]*group{}
	for _, s := range samples {
		r := sets.Find(s.path)
		g := groups[r]
		if g == nil {
			g = &group{}
			groups[r] = g
		}
		g.sx += s.x * s.weight
		g.sy += s.y * s.weight
		g.w += s.weight
	}
	for _, p := range sets.Elements() {
		groups[sets.Find(p)].km += b.net.Paths[p].Length / 1000
	}
	// Personenbahnhöfe der Eisenbahn mit einem Halt an einem Vollbahngleis (keine Stadtbahn-
	// Haltestellen, Übergabebahnhöfe und Güterkunden)
	railNode := map[int64]bool{}
	for _, p := range b.net.Paths {
		if p.Attrs.Railway == "rail" {
			railNode[p.From], railNode[p.To] = true, true
		}
	}
	heavy := map[int]bool{}
	for _, sp := range b.net.Stops {
		if railNode[sp.Node] {
			heavy[sp.Station] = true
		}
	}
	type cand struct {
		st   *Station
		x, y float64
	}
	var stations []cand
	for _, st := range b.net.Stations {
		if st.Mode == "rail" && st.Kind == "" && heavy[st.ID] {
			x, y := b.proj.ToXY(st.Point)
			stations = append(stations, cand{st, x, y})
		}
	}
	assigned := 0
	for _, g := range groups {
		if g.km < yardMinKm || g.w <= 0 {
			continue
		}
		x, y := g.sx/g.w, g.sy/g.w
		var best *Station
		bestD := math.Inf(1)
		for _, c := range stations {
			d := math.Hypot(c.x-x, c.y-y)
			if d > yardStationM {
				continue
			}
			if c.st.Halt {
				d *= 2 // richtige Bahnhöfe vor Haltepunkten (Köln-Gremberghoven: nicht die S-Bahn-Station am Flughafen)
			}
			if d < bestD || (d == bestD && best != nil && c.st.ID < best.ID) {
				best, bestD = c.st, d
			}
		}
		if best != nil {
			best.YardKm += g.km
			assigned++
		}
	}
	b.net.Stats["yards.groups"] = assigned
}

// onFreightSite: liegt ein Punkt auf einer Werksfläche (Fläche eines möglichen Güterkunden)?
// Riesige Flächen (ganze Gewerbegebiete) zählen wie bei den Güterkunden nicht.
func (b *builder) onFreightSite() func(geo.Point) bool {
	sites := b.opts.FreightSites
	const cell = 0.01
	key := func(lon, lat float64) [2]int { return [2]int{int(math.Floor(lon / cell)), int(math.Floor(lat / cell))} }
	grid := map[[2]int][]int{}
	for i, s := range sites {
		k0, k1 := key(s.Bound[0], s.Bound[1]), key(s.Bound[2], s.Bound[3])
		if (k1[0]-k0[0]+1)*(k1[1]-k0[1]+1) > 400 || s.Dist == nil {
			continue
		}
		for x := k0[0]; x <= k1[0]; x++ {
			for y := k0[1]; y <= k1[1]; y++ {
				grid[[2]int{x, y}] = append(grid[[2]int{x, y}], i)
			}
		}
	}
	return func(p geo.Point) bool {
		for _, i := range grid[key(p.Lon, p.Lat)] {
			s := sites[i]
			if p.Lon >= s.Bound[0] && p.Lon <= s.Bound[2] && p.Lat >= s.Bound[1] && p.Lat <= s.Bound[3] && s.Dist(p) == 0 {
				return true
			}
		}
		return false
	}
}

// YardSummary: Bahnhöfe mit mindestens minKm Rangiergleis, die größten zuerst – zum Prüfen im
// Importprotokoll.
func (n *Network) YardSummary(minKm float64) []string {
	var list []*Station
	for _, st := range n.Stations {
		if st.YardKm >= minKm {
			list = append(list, st)
		}
	}
	sort.Slice(list, func(i, j int) bool {
		if list[i].YardKm != list[j].YardKm {
			return list[i].YardKm > list[j].YardKm
		}
		return list[i].ID < list[j].ID
	})
	out := make([]string, 0, len(list))
	for _, st := range list {
		out = append(out, fmt.Sprintf("%-40s %6.1f km  %.4f,%.4f", st.Name, st.YardKm, st.Point.Lat, st.Point.Lon))
	}
	return out
}
