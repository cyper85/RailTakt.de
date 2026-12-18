package main

// Fahrgastfluss: Ein-, Aus- und Zurückgelassene sowie die Besetzung je Halt – für einen Umlauf
// (alle seine Zugläufe) oder einen Zuglauf, der ohne Umlauf fährt. Aus game.stat_halt
// (7 Spieltage), wahlweise nur zu bestimmten Tageszeiten.

import (
	"net/http"
	"sort"
	"strconv"
	"strings"
	"time"
	"trainsimulator/internal/msg"

	"github.com/jackc/pgx/v5/pgxpool"

	"trainsimulator/internal/store"
)

type flowTarget struct {
	Key     string  `json:"key"`  // „s:12“ = Umlauf 12, „r:7“ = Zuglauf 7 ohne Umlauf
	Name    any     `json:"name"` // Text oder Meldung (pf.deletedSchedule, pf.route)
	Boarded float64 `json:"boarded"`
}

type flowRoute struct {
	RouteID int              `json:"route_id"`
	Name    string           `json:"name"`
	Runs    int              `json:"runs"` // Fahrten (größte Zahl an einem Halt)
	Halts   []store.HaltFlow `json:"halts"`
}

// flowHours: Tageszeit-Filter → [von, bis) in Stunden.
func flowHours(v string) (int, int) {
	switch v {
	case "am":
		return 6, 9
	case "pm":
		return 15, 19
	}
	if h, err := strconv.Atoi(v); err == nil && h >= 0 && h < 24 {
		return h, h + 1
	}
	return 0, 24
}

func registerPassengerFlowAPI(mux *http.ServeMux, pool *pgxpool.Pool) {
	mux.HandleFunc("GET /api/statistics/flow", withPlayer(pool, func(w http.ResponseWriter, r *http.Request, p *store.Player) {
		ctx := r.Context()
		from := statHour(time.Now()) - haltKeepHours + 1
		hFrom, hTo := flowHours(r.URL.Query().Get("hours"))
		all, err := store.HaltFlows(ctx, pool, p.ID, from, 0, 24)
		if err != nil {
			serverError(w, err)
			return
		}
		scheds, err := store.ListSchedules(ctx, pool, p.ID)
		if err != nil {
			serverError(w, err)
			return
		}
		totals, err := store.RouteTotals(ctx, pool, p.ID, from-24*30) // Namen auch älterer Zugläufe
		if err != nil {
			serverError(w, err)
			return
		}
		routeName := map[int]string{}
		for _, t := range totals {
			routeName[t.RouteID] = t.RouteName
		}
		schedByID := map[int]*store.Schedule{}
		for _, s := range scheds {
			schedByID[s.ID] = s
		}

		// Auswahl: Umläufe und Zugläufe ohne Umlauf, die im Zeitraum gefahren sind (meiste Fahrgäste zuerst)
		key := func(h store.HaltFlow) string {
			if h.ScheduleID != 0 {
				return "s:" + strconv.Itoa(h.ScheduleID)
			}
			return "r:" + strconv.Itoa(h.RouteID)
		}
		byKey := map[string]*flowTarget{}
		var targets []*flowTarget
		for _, h := range all {
			k := key(h)
			t := byKey[k]
			if t == nil {
				t = &flowTarget{Key: k}
				if s := schedByID[h.ScheduleID]; h.ScheduleID != 0 && s != nil {
					t.Name = "⟳ " + s.Name
				} else if h.ScheduleID != 0 {
					t.Name = msg.New("pf.deletedSchedule")
				} else {
					t.Name = routeName[h.RouteID]
					if routeName[h.RouteID] == "" {
						t.Name = msg.New("pf.route", "id", h.RouteID)
					}
				}
				byKey[k] = t
				targets = append(targets, t)
			}
			t.Boarded += h.Boarded
		}
		sort.SliceStable(targets, func(i, j int) bool { return targets[i].Boarded > targets[j].Boarded })

		target := r.URL.Query().Get("target")
		if byKey[target] == nil {
			target = ""
			if len(targets) > 0 {
				target = targets[0].Key
			}
		}
		out := map[string]any{"targets": nonNilSlice(targets), "target": target, "routes": []flowRoute{},
			"hours": [2]int{hFrom, hTo}, "keep_days": haltKeepHours / 24}
		if target == "" {
			writeJSON(w, http.StatusOK, out)
			return
		}
		halts := all
		if hFrom != 0 || hTo != 24 {
			if halts, err = store.HaltFlows(ctx, pool, p.ID, from, hFrom, hTo); err != nil {
				serverError(w, err)
				return
			}
		}
		routes := map[int]*flowRoute{}
		var order []int
		for _, h := range halts {
			if key(h) != target {
				continue
			}
			fr := routes[h.RouteID]
			if fr == nil {
				fr = &flowRoute{RouteID: h.RouteID, Name: routeName[h.RouteID]}
				routes[h.RouteID] = fr
				order = append(order, h.RouteID)
			}
			fr.Halts = append(fr.Halts, h)
			fr.Runs = max(fr.Runs, h.Runs)
		}
		// Reihenfolge wie im Umlauf, übrige (geänderte Umläufe) dahinter
		if strings.HasPrefix(target, "s:") {
			id, _ := strconv.Atoi(target[2:])
			if s := schedByID[id]; s != nil {
				pos := map[int]int{}
				for i, rid := range s.Routes {
					if _, ok := pos[rid]; !ok {
						pos[rid] = i
					}
				}
				rank := func(rid int) int {
					if p, ok := pos[rid]; ok {
						return p
					}
					return len(s.Routes) + rid
				}
				sort.SliceStable(order, func(i, j int) bool { return rank(order[i]) < rank(order[j]) })
			}
		}
		list := make([]flowRoute, 0, len(order))
		for _, rid := range order {
			fr := routes[rid]
			sort.Slice(fr.Halts, func(i, j int) bool { return fr.Halts[i].Idx < fr.Halts[j].Idx })
			list = append(list, *fr)
		}
		out["routes"] = list
		writeJSON(w, http.StatusOK, out)
	}))
}
