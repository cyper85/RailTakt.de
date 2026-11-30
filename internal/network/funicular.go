package network

import (
	"math"
	"slices"
)

// Standseilbahnen (railway=funicular, z. B. Oberweißbacher Bergbahn) befahren Züge nicht. Sie
// verbinden aber ihre Tal- und Bergstation: Fahrgäste steigen dort um wie zwischen Nachbarbahnhöfen,
// Güterwagen fahren auf der Güterbühne mit (siehe cmd/server: Umsteigeknoten, Umladestellen).

// funicularStationRadius: so weit darf die Station vom Ende der Standseilbahn entfernt sein (m).
const funicularStationRadius = 300.0

// FunicularLink: zwei Stationen, die eine Standseilbahn verbindet.
type FunicularLink struct {
	A, B int // Stations-IDs
	Name string
}

// FunicularLinks liefert die Stationspaare an den Enden jeder Standseilbahn (zusammenhängende
// Standseilbahn-Gleise; an jedem Ende die nächste Fahrgaststation im Umkreis).
func (g *Graph) FunicularLinks() []FunicularLink {
	parent := map[int64]int64{}
	var find func(int64) int64
	find = func(x int64) int64 {
		if _, ok := parent[x]; !ok {
			parent[x] = x
		}
		for parent[x] != x {
			parent[x] = parent[parent[x]]
			x = parent[x]
		}
		return x
	}
	degree := map[int64]int{}
	name := map[int64]string{}
	var ids []int
	for id, p := range g.Paths {
		if p.Railway == "funicular" {
			ids = append(ids, id)
		}
	}
	slices.Sort(ids)
	for _, id := range ids {
		p := g.Paths[id]
		parent[find(p.From)] = find(p.To)
		degree[p.From]++
		degree[p.To]++
	}
	for _, id := range ids {
		if p := g.Paths[id]; p.Name != "" {
			name[find(p.From)] = p.Name
		}
	}
	// Stationen an den Enden je Standseilbahn
	stations := map[int64][]int{}
	for _, id := range ids {
		p := g.Paths[id]
		for _, n := range []int64{p.From, p.To} {
			if degree[n] != 1 {
				continue
			}
			if st := g.nearestStation(n); st != 0 {
				root := find(n)
				if !slices.Contains(stations[root], st) {
					stations[root] = append(stations[root], st)
				}
			}
		}
	}
	var out []FunicularLink
	roots := make([]int64, 0, len(stations))
	for r := range stations {
		roots = append(roots, r)
	}
	slices.Sort(roots)
	for _, r := range roots {
		sts := stations[r]
		slices.Sort(sts)
		for i, a := range sts {
			for _, b := range sts[i+1:] {
				out = append(out, FunicularLink{A: a, B: b, Name: name[r]})
			}
		}
	}
	return out
}

// nearestStation: die nächste Fahrgaststation (über ihre Haltepositionen) im Umkreis eines Knotens.
func (g *Graph) nearestStation(node int64) int {
	n := g.Nodes[node]
	if n == nil {
		return 0
	}
	best, bestM := 0, funicularStationRadius
	for _, s := range g.Stops {
		st := g.Stations[s.Station]
		if st == nil || st.Freight() {
			continue
		}
		if d := haversineM(n.Lon, n.Lat, s.Lon, s.Lat); d <= bestM {
			best, bestM = s.Station, d
		}
	}
	return best
}

// haversineM: Entfernung zweier Punkte in Metern.
func haversineM(lon1, lat1, lon2, lat2 float64) float64 {
	const r = 6371008.8
	la1, la2 := lat1*math.Pi/180, lat2*math.Pi/180
	dla, dlo := la2-la1, (lon2-lon1)*math.Pi/180
	h := math.Sin(dla/2)*math.Sin(dla/2) + math.Cos(la1)*math.Cos(la2)*math.Sin(dlo/2)*math.Sin(dlo/2)
	return 2 * r * math.Asin(math.Sqrt(h))
}
