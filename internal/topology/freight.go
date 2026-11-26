package topology

import (
	"cmp"
	"fmt"
	"math"
	"slices"

	"trainsimulator/internal/geo"
	"trainsimulator/internal/osmdata"
)

// FreightSite ist eine Fläche, die ein Güterkunde sein kann (siehe internal/freight).
type FreightSite struct {
	OSMType  string
	OSMID    int64
	Name     string // Anzeigename (aus OSM oder erzeugt)
	Category string
	Rank     int // Vorrang bei mehreren Flächen an einem Gleisende (kleiner zuerst)
	AreaHa   float64
	Center   geo.Point
	Bound    [4]float64 // minLon, minLat, maxLon, maxLat
	Dist     func(geo.Point) float64
}

const (
	freightReach    = 60.0 // m: so weit darf ein Gleisende von der Fläche entfernt sein
	freightMaxStops = 4    // Ladestellen je Kunde (große Werke haben Dutzende Gleisenden)
)

// passengerStop: Halteposition für Fahrgäste (Ladestellen zählen für Bahnhofsbereiche und
// Signale nicht mit).
func (b *builder) passengerStop(n int64) bool { return b.stopNodes[n] && !b.freightNodes[n] }

// resolveFreight macht Anschlussgleis-Enden an Güterkunden zu Ladestellen: Jeder Kunde wird eine
// Station (Kind "freight") mit bis zu freightMaxStops Haltepositionen an seinen Gleisenden.
func (b *builder) resolveFreight() {
	sites := b.opts.FreightSites
	if len(sites) == 0 {
		return
	}
	const cell = 0.01
	key := func(lon, lat float64) [2]int { return [2]int{int(math.Floor(lon / cell)), int(math.Floor(lat / cell))} }
	grid := map[[2]int][]int{}
	const pad = 0.001 // ≈ 70–110 m
	for i, s := range sites {
		k0, k1 := key(s.Bound[0]-pad, s.Bound[1]-pad), key(s.Bound[2]+pad, s.Bound[3]+pad)
		if (k1[0]-k0[0]+1)*(k1[1]-k0[1]+1) > 400 {
			continue // riesige Flächen (ganze Gewerbegebiete über Kilometer) sind keine Kunden
		}
		for x := k0[0]; x <= k1[0]; x++ {
			for y := k0[1]; y <= k1[1]; y++ {
				grid[[2]int{x, y}] = append(grid[[2]int{x, y}], i)
			}
		}
	}

	// Gleisenden auf Anschluss-, Abstell- und Rangiergleisen
	endWay := map[int64]*osmdata.Way{}
	for _, w := range b.tracks {
		if r := w.Tags["railway"]; r != "rail" && r != "narrow_gauge" {
			continue
		}
		switch w.Tags["service"] {
		case "spur", "siding", "yard":
		default:
			if w.Tags["usage"] != "industrial" {
				continue
			}
		}
		for i, n := range w.NodeIDs {
			end := (i == 0 || i == len(w.NodeIDs)-1) && b.trackDegree[n] == 1
			if end || b.data.Nodes[n].Tags["railway"] == "buffer_stop" {
				endWay[n] = w
			}
		}
	}

	bySite := map[int][]int64{}
	for _, n := range sortedKeys(endWay) {
		p := b.point(n)
		if b.stopNodes[n] || !b.inBBox(p) {
			continue
		}
		best, bestDist := -1, 0.0
		for _, i := range grid[key(p.Lon, p.Lat)] {
			s := &sites[i]
			d := s.Dist(p)
			if d > freightReach {
				continue
			}
			if best < 0 || better(s, d, &sites[best], bestDist) {
				best, bestDist = i, d
			}
		}
		if best >= 0 {
			bySite[best] = append(bySite[best], n)
		}
	}

	for _, i := range sortedIntKeys(bySite) {
		s := sites[i]
		ends := spreadOut(bySite[i], b.point, freightMaxStops)
		st := &Station{
			ID: len(b.net.Stations) + 1, OSMType: s.OSMType, OSMID: s.OSMID, Name: s.Name, Mode: "rail",
			Point: s.Center, Kind: "freight", FreightCat: s.Category, FreightAreaHa: s.AreaHa, SizeClass: 7,
		}
		b.net.Stations = append(b.net.Stations, st)
		for _, n := range ends {
			b.addStop(st, n, SourceFreight, "", s.Name, "node", n)
			b.freightNodes[n] = true
		}
		b.net.Stats["freight.customers"]++
		b.net.Stats["freight.stops"] += len(ends)
		b.net.Stats["freight.cat."+s.Category]++
	}
}

// better: Welche Fläche gehört zum Gleisende? Erst der Vorrang (erkennbare Ware vor Silo vor
// Gewerbe), dann die nähere, dann die kleinere (das Werk im Gewerbegebiet).
func better(a *FreightSite, da float64, b *FreightSite, db float64) bool {
	if a.Rank != b.Rank {
		return a.Rank < b.Rank
	}
	if (da == 0) != (db == 0) {
		return da == 0
	}
	if da != db && (da > 0 || db > 0) {
		return da < db
	}
	return a.AreaHa < b.AreaHa
}

// spreadOut wählt bis zu max Punkte, die möglichst weit auseinander liegen (verschiedene Gleise
// eines Werks statt zehn Enden derselben Gleisharfe).
func spreadOut(nodes []int64, point func(int64) geo.Point, max int) []int64 {
	if len(nodes) <= max {
		return nodes
	}
	chosen := []int64{nodes[0]}
	for len(chosen) < max {
		var pick int64
		pickD := -1.0
		for _, n := range nodes {
			if slices.Contains(chosen, n) {
				continue
			}
			d := math.Inf(1)
			for _, c := range chosen {
				d = math.Min(d, geo.Distance(point(n), point(c)))
			}
			if d > pickD {
				pick, pickD = n, d
			}
		}
		chosen = append(chosen, pick)
	}
	slices.SortFunc(chosen, func(a, c int64) int { return cmp.Compare(a, c) })
	return chosen
}

func sortedIntKeys[V any](m map[int]V) []int {
	keys := make([]int, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	slices.Sort(keys)
	return keys
}

// isolatedMinStops: So viele Fahrgast-Haltepositionen braucht ein zusammenhängendes Gleisnetz,
// damit es als befahrbar gilt (gleiche Regel wie network.markIsolated im Server).
const isolatedMinStops = 3

// checkFreightIsolated meldet Güterkunden, deren Ladestellen alle auf einem Gleisstück ohne
// Verbindung zum übrigen Netz liegen (einzeln erfasste oder unterbrochene Anschlussgleise).
// Der Server bietet ihnen keine Güter an; die Meldung zeigt, wo sich in OSM eine Lücke schließen
// ließe. Zusammenhang ungerichtet über die Pfade.
func (b *builder) checkFreightIsolated() {
	adj := map[int64][]int64{}
	for _, p := range b.net.Paths {
		adj[p.From] = append(adj[p.From], p.To)
		adj[p.To] = append(adj[p.To], p.From)
	}
	comp := map[int64]int{}
	size := map[int]float64{} // Gleislänge je Stück (m)
	n := 0
	for _, start := range sortedKeys(adj) {
		if comp[start] != 0 {
			continue
		}
		n++
		comp[start] = n
		for q := []int64{start}; len(q) > 0; q = q[1:] {
			for _, y := range adj[q[0]] {
				if comp[y] == 0 {
					comp[y] = n
					q = append(q, y)
				}
			}
		}
	}
	for _, p := range b.net.Paths {
		size[comp[p.From]] += p.Length
	}
	kind := map[int]*Station{}
	for _, st := range b.net.Stations {
		kind[st.ID] = st
	}
	passengers := map[int]int{}
	for _, s := range b.net.Stops {
		if st := kind[s.Station]; st != nil && st.Kind != "freight" {
			passengers[comp[s.Node]]++
		}
	}
	connected := map[int]bool{}
	first := map[int]*StopPosition{}
	for _, s := range b.net.Stops {
		if first[s.Station] == nil {
			first[s.Station] = s
		}
		if c := comp[s.Node]; c != 0 && passengers[c] >= isolatedMinStops {
			connected[s.Station] = true
		}
	}
	for _, st := range b.net.Stations {
		s := first[st.ID]
		if st.Kind != "freight" || connected[st.ID] || s == nil {
			continue
		}
		b.issue("freight_isolated",
			fmt.Sprintf("Güterkunde %q: Anschlussgleis ohne Verbindung zum Netz (Gleisstück %.0f m) – bekommt keine Güter; in OSM fehlt vermutlich ein Gleisstück",
				st.Name, size[comp[s.Node]]), "node", s.Node, s.Point)
	}
}
