package main

// Nächste Abfahrten an einer Station (Bahnhofsinfo): fahrende Züge, die dort noch halten, und
// reservierte Takttrassen. Eigene Umläufe mit Verweis, fremde Züge nur mit Ziel.

import (
	"context"
	"sort"

	"trainsimulator/internal/game"
	"trainsimulator/internal/network"
	"trainsimulator/internal/store"
)

type departure struct {
	At         float64 `json:"at"` // Spielsekunden
	Dest       string  `json:"dest"`
	Route      string  `json:"route,omitempty"`       // Zuglauf (nur eigene)
	ScheduleID int     `json:"schedule_id,omitempty"` // eigener Umlauf
	Schedule   string  `json:"schedule,omitempty"`
	Own        bool    `json:"own"`
}

// departureHorizon: so weit (Spielsekunden) schauen die reservierten Takttrassen voraus.
const departureHorizon = 6 * 3600

// stationDepartures: die nächsten n Abfahrten an der Station key ab now (Spielsekunden). playerID 0:
// nicht angemeldet – dann ist kein Zug „eigen“.
func stationDepartures(ctx context.Context, db store.Querier, g *network.Graph, key string, playerID int, now float64, n int) ([]departure, error) {
	var out []departure
	add := func(at float64, dest string, pid, schedID int, sched, route string) {
		d := departure{At: at, Dest: dest}
		if playerID != 0 && pid == playerID {
			d.Own, d.Route, d.ScheduleID, d.Schedule = true, route, schedID, sched
		}
		out = append(out, d)
	}
	runs, err := store.RunsVia(ctx, db, key)
	if err != nil {
		return nil, err
	}
	for _, r := range runs {
		start := game.GameTime(r.DepartedAt)
		for i := 0; i+1 < len(r.Keys) && i < len(r.Deps); i++ { // am Endhalt fährt der Zug nicht weiter
			if r.Keys[i] == key && start+r.Deps[i] > now {
				add(start+r.Deps[i], r.EndName, r.PlayerID, r.ScheduleID, r.ScheduleName, r.RouteName)
			}
		}
	}
	planned, err := store.PlannedRuns(ctx, db, now-departureHorizon, now+departureHorizon)
	if err != nil {
		return nil, err
	}
	for _, p := range planned {
		sts := g.HaltStations(p.Route)
		last := ""
		for i := len(sts) - 1; i >= 0; i-- {
			if sts[i] != nil {
				last = sts[i].Name
				break
			}
		}
		for i := 0; i+1 < len(sts) && i < len(p.Deps); i++ {
			if sts[i] != nil && sts[i].Key == key && p.Dep+p.Deps[i] > now {
				add(p.Dep+p.Deps[i], last, p.PlayerID, p.ScheduleID, p.ScheduleName, p.RouteName)
			}
		}
	}
	sort.SliceStable(out, func(i, j int) bool { return out[i].At < out[j].At })
	if len(out) > n {
		out = out[:n]
	}
	if out == nil {
		out = []departure{}
	}
	return out, nil
}
