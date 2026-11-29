package main

import (
	"log"
	"math"
	"net/http"
	"sort"
	"sync"

	"trainsimulator/internal/freight"
	"trainsimulator/internal/network"
)

// Güterverkehr: Kunden für die Karte (Ladestellen mit Angebot).
func registerFreightAPI(mux *http.ServeMux, cache *graphCache, econ *economy) {
	mux.HandleFunc("GET /api/freight/customers", func(w http.ResponseWriter, r *http.Request) {
		g, err := cache.get(r.Context())
		if err != nil {
			serverError(w, err)
			return
		}
		waiting := econ.cargo.WaitingTotals(gameNow(), 0)
		type customer struct {
			Key      string   `json:"key"`
			Name     string   `json:"name"`
			Label    string   `json:"label"`
			Produces []string `json:"produces"`
			Consumes []string `json:"consumes"`
			Waiting  float64  `json:"waiting"`
			Lon      float64  `json:"lon"` // erste Ladestelle
			Lat      float64  `json:"lat"`
			Stops    []int64  `json:"stops"`
			Kind     string   `json:"kind,omitempty"` // gateway (Übergabepunkt) | hub (Umschlagplatz)
		}
		byStation := map[int]*customer{}
		for _, s := range g.Stops {
			st := g.Stations[s.Station]
			if !st.Freight() || st.Isolated {
				continue
			}
			c := byStation[st.ID]
			if c == nil {
				cat := freight.CategoryByID(st.FreightCat)
				if cat == nil {
					cat = freight.CategoryByID(freight.Generic)
				}
				c = &customer{Key: st.Key, Name: st.Name, Label: cat.Label, Produces: nonNilStrings(cat.Produces),
					Consumes: nonNilStrings(cat.Consumes), Waiting: math.Floor(waiting[st.Key]), Lon: s.Lon, Lat: s.Lat}
				byStation[st.ID] = c
			}
			c.Stops = append(c.Stops, s.Node)
		}
		// Übergabepunkte und Umschlagplätze (an Personenbahnhöfen)
		for _, n := range freightNodes(g) {
			cu := nodeCustomer(n)
			info, _ := econ.cargo.InfoAt(cu.Key, gameNow())
			c := &customer{Key: cu.Key, Name: cu.Name, Label: info.Label, Produces: nonNilStrings(info.Produces),
				Consumes: nonNilStrings(info.Consumes), Waiting: math.Floor(waiting[cu.Key]), Lon: n.station.Lon, Lat: n.station.Lat, Kind: cu.Kind}
			for _, s := range g.Stops {
				if s.Station == n.station.ID {
					if len(c.Stops) == 0 {
						c.Lon, c.Lat = s.Lon, s.Lat
					}
					c.Stops = append(c.Stops, s.Node)
				}
			}
			byStation[n.station.ID] = c
		}
		out := make([]*customer, 0, len(byStation))
		for _, c := range byStation {
			out = append(out, c)
		}
		sort.Slice(out, func(i, j int) bool { return out[i].Key < out[j].Key })
		writeJSON(w, http.StatusOK, out)
	})
}

// cargoLine ist eine Zeile der Ladung eines Zuges (für die Anzeige).
type cargoLine struct {
	To     string `json:"to"`
	ToName string `json:"to_name"`
	Via    string `json:"via,omitempty"` // Umschlagplatz, bis zu dem die Ladung fährt
	ViaNam string `json:"via_name,omitempty"`
	Good   string `json:"good"`
	Name   string `json:"good_name"`
	N      int    `json:"n"`
}

func cargoView(e *freight.Engine, lots []freight.Lot) []cargoLine {
	out := []cargoLine{}
	for _, l := range lots {
		name := l.Good
		if g := freight.GoodByID(l.Good); g != nil {
			name = g.Name
		}
		cl := cargoLine{To: l.To, ToName: e.NameOf(l.To), Good: l.Good, Name: name, N: l.N}
		if l.Via != "" {
			cl.Via, cl.ViaNam = l.Via, e.NameOf(l.Via)
		}
		out = append(out, cl)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].N > out[j].N })
	return out
}

func nonNilStrings(s []string) []string {
	if s == nil {
		return []string{}
	}
	return s
}

// freightNode: Übergabepunkt bzw. Umschlagplatz aus der gepflegten Liste, aufgelöst auf einen Bahnhof.
type freightNode struct {
	def     freight.NodeDef
	station *network.Station
}

// freightNodes löst die gepflegte Liste auf: Bahnhof mit diesem Namen im Umkreis von 3 km.
// Nicht gefundene werden gemeldet und übergangen.
func freightNodes(g *network.Graph) []freightNode {
	var out []freightNode
	for _, def := range freight.Nodes {
		var best *network.Station
		bestKm := 3.0
		for _, st := range g.Stations {
			if st == nil || st.Name != def.Station {
				continue
			}
			if km := freight.Kilometers(st.Lon, st.Lat, def.Lon, def.Lat); km <= bestKm {
				best, bestKm = st, km
			}
		}
		if best == nil {
			missingNode(def.Station)
			continue
		}
		out = append(out, freightNode{def, best})
	}
	return out
}

var missingLogged sync.Map

func missingNode(name string) {
	if _, seen := missingLogged.LoadOrStore(name, true); !seen {
		log.Printf("Güterverkehr: Bahnhof „%s“ (Übergabepunkt/Umschlagplatz) nicht gefunden", name)
	}
}

// nodeCustomer: Übergabepunkt bzw. Umschlagplatz als Kunde des Gütermodells.
func nodeCustomer(n freightNode) freight.Customer {
	name := n.def.Name
	if name == "" {
		name = n.station.Name
	}
	return freight.Customer{Key: n.station.Key, Name: name, Kind: n.def.Kind, Lon: n.station.Lon, Lat: n.station.Lat,
		OutsideKm: n.def.OutsideKm, Goods: n.def.Goods}
}
