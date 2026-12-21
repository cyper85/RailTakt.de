package main

import (
	"log"
	"slices"
	"strings"
	"sync"

	"trainsimulator/internal/freight"
	"trainsimulator/internal/network"
	"trainsimulator/internal/traffic"
	"trainsimulator/internal/world"
)

// Übergabebahnhöfe als Quelle und Ziel (docs/spielkonzept.md 11a-2, Stufe 2 und 3):
//   - Fahrgäste aus dem Umland jenseits der Grenze: Größe vom Importer (Einwohner, Arbeitsplätze),
//     wirkt wie an jedem Bahnhof;
//   - Fernreisende und Güter großer Ströme: Korridore (internal/world), hier an den nächsten
//     Übergabebahnhof mit Güter- und Fernverkehr gehängt;
//   - jeder Übergabebahnhof mit Güter- und Fernverkehr ist ein Übergabepunkt für Güter – ohne Korridor
//     mit kleiner Obergrenze (freight.GatewayMax).

// corridorsAt: Korridore je Station (ID). Ohne Übergabebahnhöfe (Thüringen-Rechteck) keine.
func corridorsAt(g *network.Graph) map[int][]world.Corridor {
	var handovers []*network.Station
	for _, s := range g.Stations {
		if s.IsHandover() && s.Handover == "all" && s.Mode == "rail" {
			handovers = append(handovers, s)
		}
	}
	if len(handovers) == 0 {
		return nil
	}
	out := map[int][]world.Corridor{}
	for _, c := range world.Corridors(g.Region) {
		var best *network.Station
		bestKm := world.AnchorKm
		for _, s := range handovers {
			if km := freight.Kilometers(s.Lon, s.Lat, c.Lon, c.Lat); km <= bestKm {
				best, bestKm = s, km
			}
		}
		if best == nil {
			missingCorridor(c.Name)
			continue
		}
		out[best.ID] = append(out[best.ID], c)
	}
	return out
}

var missingCorridorLogged sync.Map

func missingCorridor(name string) {
	if _, seen := missingCorridorLogged.LoadOrStore(name, true); !seen {
		log.Printf("Korridor „%s“: kein Übergabebahnhof mit Güter- und Fernverkehr im Umkreis von %.0f km", name, world.AnchorKm)
	}
}

// trafficCorridors: Fernreisende der Korridore an einer Station.
func trafficCorridors(cs []world.Corridor) []traffic.Corridor {
	var out []traffic.Corridor
	for _, c := range cs {
		if c.Passengers > 0 {
			out = append(out, traffic.Corridor{Name: c.Name, Lon: c.ToLon, Lat: c.ToLat, Daily: c.Passengers})
		}
	}
	return out
}

// handoverGateways: Übergabebahnhöfe mit Güterverkehr als Übergabepunkte des Gütermodells.
func handoverGateways(g *network.Graph, corridors map[int][]world.Corridor) []freight.Customer {
	var out []freight.Customer
	for _, s := range g.Stations {
		if !s.IsHandover() || s.Handover != "all" || s.Mode != "rail" || s.Isolated {
			continue
		}
		nets := usableNets(g, g.StationNets(s.ID))
		if len(nets) == 0 {
			continue
		}
		c := freight.Customer{Key: s.Key, Name: "Übergabe " + s.Name, Kind: freight.KindGateway, Lon: s.Lon, Lat: s.Lat,
			OutsideKm: freight.GatewayOutsideKm, Nets: nets}
		if cs := corridors[s.ID]; len(cs) > 0 {
			var names []string
			var goods []string
			all := false
			for _, k := range cs {
				names = append(names, k.Name)
				c.Max += k.Freight
				c.OutsideKm = max(c.OutsideKm, k.OutsideKm)
				if len(k.Goods) == 0 {
					all = true
				}
				for _, gd := range k.Goods {
					if !slices.Contains(goods, gd) {
						goods = append(goods, gd)
					}
				}
			}
			if !all {
				c.Goods = goods
			}
			c.Name = "Übergabe " + strings.Join(names, ", ") + " (" + s.Name + ")"
			c.Transit = c.Max > 0
		}
		out = append(out, c)
	}
	slices.SortFunc(out, func(a, b freight.Customer) int { return strings.Compare(a.Key, b.Key) })
	return out
}
