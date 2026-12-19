// Stationen: Bahnhofsinfo an einer Halteposition und Wartende je Station.

package main

import (
	"context"
	"math"
	"net/http"
	"strconv"

	"github.com/jackc/pgx/v5/pgxpool"

	"trainsimulator/internal/game"
	"trainsimulator/internal/store"
	"trainsimulator/internal/traffic"
)

func registerStationAPI(mux *http.ServeMux, pool *pgxpool.Pool, cache *graphCache, econ *economy) {

	// Station an einer Halteposition: Größe, Preis einer Basis, wartende Fahrgäste.
	mux.HandleFunc("GET /api/stations/at/{node}", func(w http.ResponseWriter, r *http.Request) {
		node, _ := strconv.ParseInt(r.PathValue("node"), 10, 64)
		g, err := cache.get(r.Context())
		if err != nil {
			serverError(w, err)
			return
		}
		st := g.StationAt(node)
		if st == nil {
			http.NotFound(w, r)
			return
		}
		if st.Freight() {
			info, _ := econ.cargo.InfoAt(st.Key, gameNow())
			writeJSON(w, http.StatusOK, map[string]any{"name": st.Name, "freight": info})
			return
		}
		railway, _ := g.RailwayAt(node)
		mode := game.ModeOfRailway(railway)
		out := map[string]any{
			"name": st.Name, "mode": mode, "size_class": st.Class,
			"residents": math.Round(st.Residents), "jobs": math.Round(st.Jobs), "leisure": math.Round(st.Leisure),
			"base_price": game.BasePrice(st.Class, mode), "waiting": econ.engine.WaitingAt(st.Key, gameNow()),
			"bus": map[string]any{"feeders": math.Round(st.BusFeeders), "lines": st.BusLines, "source": st.BusSource,
				"bonus": traffic.BusBonus(st.Class, st.BusFeeders)},
		}
		if st.IsHandover() {
			out["handover"] = st.Handover
		}
		if len(st.Ferry) > 0 {
			out["ferry"] = st.Ferry
		}
		var venues []traffic.Venue
		for _, v := range st.Venues {
			venues = append(venues, traffic.Venue{Name: v.Name, Kind: v.Kind, Visitors: v.Visitors, PerWeek: v.PerWeek,
				Departs: v.Departs, Arrives: v.Arrives})
		}
		if f := traffic.Ferries(venues); len(f) > 0 {
			out["ferries"] = f
		}
		if info, ok := econ.cargo.InfoAt(st.Key, gameNow()); ok { // Übergabepunkt bzw. Umschlagplatz
			out["freight"] = info
		}
		p, perr := currentPlayer(r, pool)
		pid := 0
		if perr == nil {
			pid = p.ID
		}
		deps, err := stationDepartures(r.Context(), pool, g, st.Key, pid, gameNow(), 3)
		if err != nil {
			serverError(w, err)
			return
		}
		out["departures"] = deps
		if perr == nil {
			bases, err := store.ListBases(r.Context(), pool, p.ID)
			if err != nil {
				serverError(w, err)
				return
			}
			place := g.PlaceOf(node)
			has := false
			for _, b := range bases {
				if b.Mode == mode && placeOf(g, b.Stop) == place {
					has = true
				}
			}
			out["has_base"] = has
			out["free_start"] = len(bases) == 0 && st.Class >= game.StartBaseClass
			out["first_base"] = len(bases) == 0
		}
		writeJSON(w, http.StatusOK, out)
	})

	// Wartende je Station – für die Anzeige auf der Karte (an der ersten Halteposition).
	mux.HandleFunc("GET /api/waiting", func(w http.ResponseWriter, r *http.Request) {
		res, err := waitingList(r.Context(), cache, econ)
		if err != nil {
			serverError(w, err)
			return
		}
		writeJSON(w, http.StatusOK, res)
	})
}

// waitingStation: Wartende an einer Station (an ihrer ersten Halteposition), für die Karte.
type waitingStation struct {
	ID   int     `json:"id"` // Station
	Name string  `json:"name"`
	Lon  float64 `json:"lon"`
	Lat  float64 `json:"lat"`
	N    float64 `json:"n"`
}

// waitingList: Wartende je Station – für /api/waiting und den Push-Kanal (events.go).
func waitingList(ctx context.Context, cache *graphCache, econ *economy) ([]waitingStation, error) {
	g, err := cache.get(ctx)
	if err != nil {
		return nil, err
	}
	totals := econ.engine.WaitingTotals(gameNow(), 1)
	res := []waitingStation{}
	seen := map[int]bool{}
	for _, s := range g.Stops {
		st := g.Stations[s.Station]
		if st == nil || seen[st.ID] {
			continue
		}
		if n, ok := totals[st.Key]; ok {
			seen[st.ID] = true
			res = append(res, waitingStation{st.ID, st.Name, s.Lon, s.Lat, math.Round(n)})
		}
	}
	return res, nil
}
