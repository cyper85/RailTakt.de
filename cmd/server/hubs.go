package main

import (
	"sort"

	"trainsimulator/internal/freight"
	"trainsimulator/internal/network"
)

// Automatische Umschlagplätze (docs/spielkonzept.md 9b): große Rangierbahnhöfe aus OSM, ergänzt um
// die gepflegte Liste freight.Nodes (Vorrang) und ohne die Ausschlüsse freight.NoHub. Gemessen hat
// der Importer (internal/topology/yards.go: Station.YardKm); Schwelle und Abstand stehen in
// internal/freight/nodes.go und wirken ohne Neuimport.

// autoHubs: Umschlagplätze aus den Rangiergleisen, zusätzlich zu den gepflegten manual.
func autoHubs(g *network.Graph, manual []freightNode) []freightNode {
	var cands []*network.Station
	for _, st := range g.Stations {
		if st == nil || st.Mode != "rail" || st.Freight() || st.IsHandover() || st.YardKm < freight.HubYardKm || st.Isolated {
			continue
		}
		if noHub(st) || len(usableNets(g, g.StationNets(st.ID))) == 0 {
			continue
		}
		cands = append(cands, st)
	}
	sort.Slice(cands, func(i, j int) bool {
		if cands[i].YardKm != cands[j].YardKm {
			return cands[i].YardKm > cands[j].YardKm
		}
		return cands[i].Key < cands[j].Key
	})
	taken := make([]*network.Station, 0, len(manual)+len(cands))
	for _, n := range manual {
		taken = append(taken, n.station)
	}
	var out []freightNode
next:
	for _, st := range cands {
		for _, t := range taken {
			if freight.Kilometers(st.Lon, st.Lat, t.Lon, t.Lat) < freight.HubSpacingKm {
				continue next
			}
		}
		taken = append(taken, st)
		out = append(out, freightNode{freight.NodeDef{Kind: freight.KindHub, Station: st.Name, Lon: st.Lon, Lat: st.Lat,
			Name: "Umschlag " + st.Name}, st})
	}
	return out
}

// noHub: liegt die Station an einem Ausschluss?
func noHub(st *network.Station) bool {
	for _, x := range freight.NoHub {
		if freight.Kilometers(st.Lon, st.Lat, x.Lon, x.Lat) <= freight.NoHubKm {
			return true
		}
	}
	return false
}
