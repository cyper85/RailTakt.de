package network

import (
	"slices"

	"trainsimulator/internal/uf"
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
	sets := uf.New[int64]()
	find := sets.Find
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
		sets.Union(p.From, p.To)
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
		if d := dist(n.Lon, n.Lat, s.Lon, s.Lat); d <= bestM {
			best, bestM = s.Station, d
		}
	}
	return best
}
