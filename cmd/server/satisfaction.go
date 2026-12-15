package main

import (
	"context"
	"log"
	"sort"
	"time"

	"trainsimulator/internal/game"
	"trainsimulator/internal/network"
	"trainsimulator/internal/store"
)

// Kundenzufriedenheit: aus der Statistik der letzten game.SatisfactionHours Spielstunden
// (game.Rate). Jede Minute geht sie als Nachfragefaktor ans Fahrgastmodell.

func satisfactionFrom(now time.Time) int64 { return statHour(now) - game.SatisfactionHours + 1 }

func ageDays(p *store.Player, now time.Time) float64 {
	return (game.GameTime(now) - game.GameTime(p.CreatedAt)) / 86400
}

// playerSatisfaction: Zufriedenheit eines Spielers jetzt. withPeaks: im Text auch, wann es meist voll ist
// (eine Abfrage mehr – nur für die Anzeige).
func playerSatisfaction(ctx context.Context, db store.Querier, p *store.Player, now time.Time, withPeaks bool) (game.Satisfaction, error) {
	s, err := store.ServiceTotals(ctx, db, p.ID, satisfactionFrom(now))
	if err != nil {
		return game.Satisfaction{}, err
	}
	in := game.ServiceInput{Runs: s.Runs, StarterRuns: s.StarterRuns, HistoricRuns: s.HistoricRuns, Breakdowns: s.Breakdowns,
		Halts: s.Halts, TrackChanges: s.TrackChanges,
		Boarded: s.Boarded, LeftBehind: s.LeftBehind, DelayS: s.DelayS, PKM: s.PKM, CrowdPKM: s.CrowdWPKM, StandPKM: s.CrowdPKM,
		AgeDays: ageDays(p, now)}
	if withPeaks {
		day, err := store.DayProfile(ctx, db, p.ID, satisfactionFrom(now))
		if err != nil {
			return game.Satisfaction{}, err
		}
		left, crowd := make([]float64, 24), make([]float64, 24)
		for i, h := range day {
			left[i], crowd[i] = h.LeftBehind, h.CrowdPKM
		}
		in.LeftPeak, in.CrowdPeak = game.PeakHours(left), game.PeakHours(crowd)
	}
	return game.Rate(in), nil
}

// updateSatisfaction: Faktoren aller Spieler mit Fahrten ans Fahrgastmodell.
func (e *economy) updateSatisfaction(ctx context.Context) {
	now := time.Now()
	ids, err := store.ActiveStatPlayers(ctx, e.pool, satisfactionFrom(now))
	if err != nil {
		log.Printf("Kundenzufriedenheit: %v", err)
		return
	}
	factors := map[int]float64{}
	for _, id := range ids {
		p, err := store.GetPlayer(ctx, e.pool, id)
		if err != nil {
			continue
		}
		s, err := playerSatisfaction(ctx, e.pool, p, now, false)
		if err != nil {
			log.Printf("Kundenzufriedenheit %d: %v", id, err)
			continue
		}
		factors[id] = s.Factor
	}
	e.engine.SetSatisfaction(factors)
}

// stationSat: Zufriedenheit an einer Station – Warten dort, die übrigen Teile aus den eigenen
// Zugläufen, die dort halten.
type stationSat struct {
	Key    string            `json:"key"`
	Name   string            `json:"name"`
	Score  float64           `json:"score"`
	Worst  game.SatPart      `json:"worst"` // der schwächste Teil (Hauptgrund)
	Detail game.Satisfaction `json:"-"`
}

// stationSatisfaction: Top 10 und Bottom 10 der Stationen (mit genug Fahrgästen).
func stationSatisfaction(ctx context.Context, db store.Querier, g *network.Graph, routes []*store.RouteRecord,
	p *store.Player, now time.Time) (top, bottom []stationSat, err error) {
	from := satisfactionFrom(now)
	stations, err := store.StationTotals(ctx, db, p.ID, from)
	if err != nil {
		return nil, nil, err
	}
	totals, err := store.RouteTotals(ctx, db, p.ID, from)
	if err != nil {
		return nil, nil, err
	}
	byRoute := map[int]store.RouteTotal{}
	for _, t := range totals {
		byRoute[t.RouteID] = t
	}
	// Zugläufe je Station
	routesAt := map[string][]store.RouteTotal{}
	for _, rec := range routes {
		t, ok := byRoute[rec.ID]
		if !ok {
			continue
		}
		seen := map[string]bool{}
		for _, st := range g.HaltStations(rec.Route) {
			if st != nil && !seen[st.Key] {
				seen[st.Key] = true
				routesAt[st.Key] = append(routesAt[st.Key], t)
			}
		}
	}
	names := map[string]string{}
	for _, s := range g.Stations {
		names[s.Key] = s.Name
	}
	age := ageDays(p, now)
	var all []stationSat
	for _, s := range stations {
		if s.Boarded+s.LeftBehind < 20 {
			continue // zu wenige Fahrgäste für eine Aussage
		}
		in := game.ServiceInput{Boarded: s.Boarded, LeftBehind: s.LeftBehind, AgeDays: age}
		for _, t := range routesAt[s.Key] {
			in.Runs += t.Runs
			in.StarterRuns += t.StarterRuns
			in.HistoricRuns += t.HistoricRuns
			in.Halts += t.Halts
			in.TrackChanges += t.TrackChanges
			in.Breakdowns += t.Breakdowns
			in.DelayS += t.DelayS
			in.PKM += t.PKM
			in.CrowdPKM += t.CrowdWPKM
			in.StandPKM += t.CrowdPKM
		}
		sat := game.Rate(in)
		ss := stationSat{Key: s.Key, Name: names[s.Key], Score: sat.Score, Detail: sat}
		if ss.Name == "" {
			ss.Name = s.Key
		}
		for i, part := range sat.Parts {
			if i == 0 || part.Score < ss.Worst.Score {
				ss.Worst = part
			}
		}
		all = append(all, ss)
	}
	sort.Slice(all, func(i, j int) bool {
		if all[i].Score != all[j].Score {
			return all[i].Score > all[j].Score
		}
		return all[i].Name < all[j].Name
	})
	top = append([]stationSat{}, all[:min(10, len(all))]...)
	for i := len(all) - 1; i >= 0 && len(bottom) < 10; i-- {
		if all[i].Score < 100 {
			bottom = append(bottom, all[i])
		}
	}
	if bottom == nil {
		bottom = []stationSat{}
	}
	return top, bottom, nil
}
