package main

import (
	"math"
	"net/http"
	"sort"

	"trainsimulator/internal/freight"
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
		out = append(out, cargoLine{To: l.To, ToName: e.NameOf(l.To), Good: l.Good, Name: name, N: l.N})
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
