package main

import (
	"context"
	"errors"
	"fmt"
	"log"
	"math"
	"net/http"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"trainsimulator/internal/game"
	"trainsimulator/internal/network"
	"trainsimulator/internal/store"
)

// requireUnlocked: Fehlermeldung, wenn eines der Fahrzeuge noch nicht freigeschaltet ist.
func requireUnlocked(ctx context.Context, db store.Querier, playerID int, ids []string) error {
	prog, err := store.LoadProgress(ctx, db, playerID)
	if err != nil {
		return err
	}
	if miss := prog.MissingUnlock(ids); miss != "" {
		u, _ := game.UnlockByID(miss)
		return userErr("Dafür brauchst du die Freischaltung „%s“", u.Name)
	}
	return nil
}

// Takt in Spielminuten je Verkehrsart.
var intervalBounds = map[string][2]int{game.ModeRail: {60, 1440}, game.ModeNarrowGauge: {60, 1440}, game.ModeTram: {10, 480}}

func registerScheduleAPI(mux *http.ServeMux, pool *pgxpool.Pool, cache *graphCache) {
	// Freischaltungen mit Stand des Spielers
	mux.HandleFunc("GET /api/unlocks", func(w http.ResponseWriter, r *http.Request) {
		p, ok := requirePlayer(w, r, pool)
		if !ok {
			return
		}
		prog, err := store.LoadProgress(r.Context(), pool, p.ID)
		if err != nil {
			serverError(w, err)
			return
		}
		type out struct {
			game.Unlock
			Has    bool   `json:"has"`
			CanBuy bool   `json:"can_buy"`
			Reason string `json:"reason,omitempty"`
		}
		list := []out{}
		for _, u := range game.Unlocks {
			can, why := prog.CanBuy(u.ID)
			list = append(list, out{u, prog.Has(u.ID), can, why})
		}
		writeJSON(w, http.StatusOK, map[string]any{"passengers": math.Floor(prog.Passengers), "unlocks": list})
	})

	mux.HandleFunc("POST /api/unlocks/{id}", func(w http.ResponseWriter, r *http.Request) {
		p, ok := requirePlayer(w, r, pool)
		if !ok {
			return
		}
		id := r.PathValue("id")
		err := inTx(r.Context(), pool, func(tx pgx.Tx) error {
			prog, err := store.LoadProgress(r.Context(), tx, p.ID)
			if err != nil {
				return err
			}
			if can, why := prog.CanBuy(id); !can {
				return userError{why}
			}
			u, _ := game.UnlockByID(id)
			if err := store.InsertUnlock(r.Context(), tx, p.ID, id); err != nil {
				return err
			}
			return charge(r.Context(), tx, p.ID, u.Price, "unlock", "Freischaltung "+u.Name, nil)
		})
		if err != nil {
			writeErr(w, err)
			return
		}
		w.WriteHeader(http.StatusNoContent)
	})

	mux.HandleFunc("GET /api/schedules", func(w http.ResponseWriter, r *http.Request) {
		p, ok := requirePlayer(w, r, pool)
		if !ok {
			return
		}
		list, err := store.ListSchedules(r.Context(), pool, p.ID)
		if err != nil {
			serverError(w, err)
			return
		}
		type out struct {
			*store.Schedule
			Next float64 `json:"next"` // nächste Taktabfahrt (Spielsekunden)
		}
		res := []out{}
		now := gameNow()
		for _, s := range list {
			res = append(res, out{s, nextDeparture(s, now)})
		}
		writeJSON(w, http.StatusOK, res)
	})

	// Umlauf anlegen (POST) bzw. ändern (PUT): Zugläufe, die sich zu einem Kreis schließen,
	// Takt, Fahrzeuge.
	saveSchedule := func(w http.ResponseWriter, r *http.Request, id int) {
		p, ok := requirePlayer(w, r, pool)
		if !ok {
			return
		}
		var req struct {
			Name        string `json:"name"`
			Routes      []int  `json:"routes"`
			IntervalMin int    `json:"interval_min"`
			OffsetMin   int    `json:"offset_min"`
			Vehicles    []int  `json:"vehicles"`
			HourFrom    *int   `json:"hour_from"`
			HourTo      *int   `json:"hour_to"`
			Days        *int   `json:"days"`
		}
		if !decode(w, r, &req) {
			return
		}
		g, routes, err := loadRoutes(r.Context(), pool, cache, p.ID)
		if err != nil {
			serverError(w, err)
			return
		}
		s := &store.Schedule{ID: id, PlayerID: p.ID, Name: strings.TrimSpace(req.Name), Routes: req.Routes,
			IntervalMin: req.IntervalMin, OffsetMin: req.OffsetMin, Active: true, HourFrom: 0, HourTo: 24, Days: game.AllDays}
		if req.HourFrom != nil && req.HourTo != nil {
			s.HourFrom, s.HourTo = *req.HourFrom, *req.HourTo
		}
		if req.Days != nil {
			s.Days = *req.Days & game.AllDays
		}
		err = inTx(r.Context(), pool, func(tx pgx.Tx) error {
			prog, err := store.LoadProgress(r.Context(), tx, p.ID)
			if err != nil {
				return err
			}
			if !prog.Has(game.UnlockSchedule) {
				u, _ := game.UnlockByID(game.UnlockSchedule)
				return userErr("Den Takt schaltest du mit %.0f beförderten Fahrgästen frei (bisher %.0f)", u.Passengers, prog.Passengers)
			}
			if id == 0 {
				existing, err := store.ListSchedules(r.Context(), tx, p.ID)
				if err != nil {
					return err
				}
				if limit := game.ScheduleLimit(prog.Passengers); len(existing) >= limit {
					return userErr("Einen %d. Umlauf gibt es ab %.0f beförderten Fahrgästen (bisher %.0f)",
						len(existing)+1, game.ScheduleThreshold(len(existing)+1), prog.Passengers)
				}
			}
			if s.HourFrom < 0 || s.HourFrom > 23 || s.HourTo < 1 || s.HourTo > 24 {
				return userErr("Betriebszeit: Stunden 0–24")
			}
			if !(s.HourFrom == 0 && s.HourTo == 24) && s.HourFrom != s.HourTo && !prog.Has(game.UnlockScheduleHours) {
				return userErr("Eingeschränkte Betriebszeiten brauchen die Freischaltung „Betriebszeiten“")
			}
			if s.HourFrom == s.HourTo {
				s.HourFrom, s.HourTo = 0, 24
			}
			if s.Days == 0 {
				return userErr("Mindestens ein Wochentag")
			}
			if s.Days != game.AllDays && !prog.Has(game.UnlockScheduleDays) {
				return userErr("Einzelne Wochentage brauchen die Freischaltung „Betriebstage“")
			}
			if s.Name == "" {
				return userErr("Name fehlt")
			}
			if err := checkCycle(g, routes, req.Routes); err != nil {
				return err
			}
			if len(req.Vehicles) == 0 {
				return userErr("Mindestens ein Zug muss im Umlauf fahren")
			}
			mode := ""
			var trains []game.Train
			for _, vid := range req.Vehicles {
				v, err := store.GetVehicle(r.Context(), tx, vid)
				if err != nil || v.PlayerID != p.ID {
					return userErr("Fahrzeug nicht gefunden")
				}
				if sid, name, _ := store.ScheduleOf(r.Context(), tx, vid); sid != 0 && sid != id {
					return userErr("%s fährt schon im Umlauf „%s“", v.Name, name)
				}
				train, err := trainOf(v)
				if err != nil {
					return err
				}
				if mode != "" && train.Mode() != mode {
					return userErr("Alle Züge eines Umlaufs müssen dieselbe Verkehrsart haben")
				}
				mode = train.Mode()
				s.Vehicles = append(s.Vehicles, store.ScheduleVehicle{VehicleID: vid})
				trains = append(trains, train)
			}
			b := intervalBounds[mode]
			if s.IntervalMin < b[0] || s.IntervalMin > b[1] {
				return userErr("Takt %d min – erlaubt sind %d bis %d Minuten", s.IntervalMin, b[0], b[1])
			}
			// Genug Züge für den Takt? Ein Zug ist erst nach einem ganzen Umlauf wieder am Start.
			cycle, err := cycleMinutes(g, routes, req.Routes, trains)
			if err != nil {
				return err
			}
			if need := neededVehicles(cycle, s.IntervalMin); len(trains) < need {
				return userErr("Ein Umlauf dauert etwa %.0f min – für einen %d-min-Takt braucht es mindestens %d Züge (ausgewählt: %d)",
					cycle, s.IntervalMin, need, len(trains))
			}
			s.OffsetMin = ((s.OffsetMin % s.IntervalMin) + s.IntervalMin) % s.IntervalMin
			// Abfahrten neu zählen: Die nächste kommt mit dem nächsten Takt, nichts wird nachgeholt.
			slot := currentSlot(s, gameNow())
			s.LastSlot = &slot
			if id == 0 {
				return store.InsertSchedule(r.Context(), tx, s)
			}
			found, err := store.UpdateSchedule(r.Context(), tx, s)
			if err == nil && !found {
				return userErr("Umlauf nicht gefunden")
			}
			return err
		})
		if err != nil {
			writeErr(w, err)
			return
		}
		writeJSON(w, http.StatusOK, s)
	}
	// Umlaufzeit für das Formular (Hinweis, wie viele Züge der Takt braucht)
	mux.HandleFunc("POST /api/schedules/check", func(w http.ResponseWriter, r *http.Request) {
		p, ok := requirePlayer(w, r, pool)
		if !ok {
			return
		}
		var req struct {
			Routes   []int `json:"routes"`
			Vehicles []int `json:"vehicles"`
		}
		if !decode(w, r, &req) {
			return
		}
		g, routes, err := loadRoutes(r.Context(), pool, cache, p.ID)
		if err != nil {
			serverError(w, err)
			return
		}
		var trains []game.Train
		for _, vid := range req.Vehicles {
			v, err := store.GetVehicle(r.Context(), pool, vid)
			if err != nil || v.PlayerID != p.ID {
				continue
			}
			if t, err := trainOf(v); err == nil {
				trains = append(trains, t)
			}
		}
		out := map[string]any{}
		if len(trains) > 0 && len(req.Routes) > 0 {
			cycle, err := cycleMinutes(g, routes, req.Routes, trains)
			if err != nil {
				out["error"] = err.Error()
			} else {
				out["cycle_min"] = math.Round(cycle)
			}
		}
		writeJSON(w, http.StatusOK, out)
	})
	mux.HandleFunc("POST /api/schedules", func(w http.ResponseWriter, r *http.Request) { saveSchedule(w, r, 0) })
	mux.HandleFunc("PUT /api/schedules/{id}", func(w http.ResponseWriter, r *http.Request) {
		id, err := strconv.Atoi(r.PathValue("id"))
		if err != nil || id <= 0 {
			clientError(w, "ungültige ID")
			return
		}
		saveSchedule(w, r, id)
	})

	mux.HandleFunc("PATCH /api/schedules/{id}", func(w http.ResponseWriter, r *http.Request) {
		p, ok := requirePlayer(w, r, pool)
		if !ok {
			return
		}
		var req struct {
			Active bool `json:"active"`
		}
		if !decode(w, r, &req) {
			return
		}
		id, _ := strconv.Atoi(r.PathValue("id"))
		list, err := store.ListSchedules(r.Context(), pool, p.ID)
		if err != nil {
			serverError(w, err)
			return
		}
		var slot *int64
		for _, s := range list {
			if s.ID == id && req.Active && !s.Active {
				x := currentSlot(s, gameNow()) // verpasste Abfahrten nicht nachholen
				slot = &x
			}
		}
		found, err := store.SetScheduleActive(r.Context(), pool, id, p.ID, req.Active, slot)
		if err != nil {
			serverError(w, err)
			return
		}
		if !found {
			http.NotFound(w, r)
			return
		}
		w.WriteHeader(http.StatusNoContent)
	})

	mux.HandleFunc("DELETE /api/schedules/{id}", func(w http.ResponseWriter, r *http.Request) {
		p, ok := requirePlayer(w, r, pool)
		if !ok {
			return
		}
		id, _ := strconv.Atoi(r.PathValue("id"))
		found, err := store.DeleteSchedule(r.Context(), pool, id, p.ID)
		if err != nil {
			serverError(w, err)
			return
		}
		if !found {
			http.NotFound(w, r)
			return
		}
		w.WriteHeader(http.StatusNoContent)
	})
}

// checkCycle: Die Zugläufe müssen aneinander anschließen und zum Start zurückführen.
func checkCycle(g *network.Graph, routes []*store.RouteRecord, ids []int) error {
	if len(ids) == 0 {
		return userErr("Mindestens ein Zuglauf")
	}
	byID := map[int]*store.RouteRecord{}
	for _, r := range routes {
		byID[r.ID] = r
	}
	for i, id := range ids {
		r := byID[id]
		if r == nil || r.Status != "ok" {
			return userErr("Zuglauf %d nicht gefunden oder muss geprüft werden", id)
		}
		next := byID[ids[(i+1)%len(ids)]]
		if next == nil {
			return userErr("Zuglauf %d nicht gefunden", ids[(i+1)%len(ids)])
		}
		if endPlace(g, r) != g.PlaceOf(g.NodeAt(next.Route, 0)) {
			if len(ids) == 1 {
				return userErr("„%s“ endet nicht dort, wo er beginnt – nimm die Rückfahrt als weiteren Zuglauf dazu", r.Name)
			}
			return userErr("„%s“ endet nicht dort, wo „%s“ beginnt", r.Name, next.Name)
		}
	}
	return nil
}

func endPlace(g *network.Graph, r *store.RouteRecord) string {
	return g.PlaceOf(g.NodeAt(r.Route, r.Route.Halts[len(r.Route.Halts)-1]))
}

// currentSlot: Nummer der letzten fälligen Taktabfahrt.
func currentSlot(s *store.Schedule, nowGame float64) int64 {
	return int64(math.Floor((nowGame/60 - float64(s.OffsetMin)) / float64(s.IntervalMin)))
}

// gameClock formatiert Spielsekunden als „Mo 07:30“.
func gameClock(t float64) string {
	day := math.Floor(t / 86400)
	sec := t - day*86400
	wd := []string{"Mo", "Di", "Mi", "Do", "Fr", "Sa", "So"}[((int(day)%7)+7)%7]
	return fmt.Sprintf("%s %02d:%02d", wd, int(sec)/3600, int(sec)%3600/60)
}

// scheduleErrors: letzte Fehlermeldung je Umlauf und Fahrzeug – damit das Protokoll nicht alle
// zwei Sekunden dieselbe Meldung bekommt.
var (
	scheduleErrMu  sync.Mutex
	scheduleErrors = map[[2]int]string{}
)

func logOnce(ctx context.Context, pool *pgxpool.Pool, sid, vid int, msg string) {
	scheduleErrMu.Lock()
	defer scheduleErrMu.Unlock()
	if scheduleErrors[[2]int{sid, vid}] == msg {
		return
	}
	scheduleErrors[[2]int{sid, vid}] = msg
	_ = store.LogSchedule(ctx, pool, sid, msg, false)
}

func clearErr(sid, vid int) {
	scheduleErrMu.Lock()
	delete(scheduleErrors, [2]int{sid, vid})
	scheduleErrMu.Unlock()
}

// runSchedules: Taktabfahrten und Weiterfahrt im Umlauf (im Takt des Servers).
func (e *economy) runSchedules(ctx context.Context) error {
	schedules, err := store.ListSchedules(ctx, e.pool, 0)
	if err != nil || len(schedules) == 0 {
		return err
	}
	bookMu.Lock()
	defer bookMu.Unlock()
	nowGame := gameNow()
	for _, s := range schedules {
		p, err := store.GetPlayer(ctx, e.pool, s.PlayerID)
		if err != nil {
			continue
		}
		g, routes, err := loadRoutes(ctx, e.pool, e.cache, p.ID)
		if err != nil {
			return err
		}
		byID := map[int]*store.RouteRecord{}
		for _, r := range routes {
			byID[r.ID] = r
		}
		vehicles, err := store.ListVehicles(ctx, e.pool, p.ID)
		if err != nil {
			return err
		}
		vByID := map[int]*store.Vehicle{}
		for _, v := range vehicles {
			vByID[v.ID] = v
		}
		ready := func(v *store.Vehicle) bool {
			return v != nil && v.Location != nil && !v.Broken && (v.RepairUntil == nil || v.RepairUntil.Before(time.Now()))
		}
		send := func(sv store.ScheduleVehicle, idx int, label string) bool {
			v := vByID[sv.VehicleID]
			route := byID[s.Routes[idx]]
			if route == nil {
				logOnce(ctx, e.pool, s.ID, sv.VehicleID, "Zuglauf fehlt – Umlauf prüfen")
				return false
			}
			run, err := dispatchRun(ctx, e.pool, e.cache, p, v.ID, route.ID)
			if err != nil {
				logOnce(ctx, e.pool, s.ID, sv.VehicleID, fmt.Sprintf("%s: %s – %v", label, v.Name, err))
				return false
			}
			clearErr(s.ID, sv.VehicleID)
			_ = store.SetNextIndex(ctx, e.pool, s.ID, v.ID, (idx+1)%len(s.Routes))
			_ = store.LogSchedule(ctx, e.pool, s.ID, fmt.Sprintf("%s: %s fährt „%s“ (Gebühr %s)", label, v.Name, route.Name, money(run.Fee)), true)
			return true
		}

		// 1. Weiterfahrt: Züge mitten im Umlauf fahren den nächsten Zuglauf, sobald sie da sind.
		// Steht ein Zug nicht am Start seines nächsten Zuglaufs (Umlauf geändert, Zug umgesetzt),
		// nimmt er den Zuglauf des Umlaufs, der dort beginnt; beim ersten wartet er auf den Takt.
		startsAt := func(idx int, place string) bool {
			r := byID[s.Routes[idx]]
			return r != nil && len(r.Route.Steps) > 0 && g.PlaceOf(g.NodeAt(r.Route, 0)) == place
		}
		for i, sv := range s.Vehicles {
			v := vByID[sv.VehicleID]
			if !ready(v) {
				continue
			}
			here := placeOf(g, *v.Location)
			next := sv.NextIndex
			if next >= len(s.Routes) || !startsAt(next, here) {
				found := -1
				for j := range s.Routes {
					if startsAt(j, here) {
						found = j
						break
					}
				}
				if found < 0 {
					logOnce(ctx, e.pool, s.ID, sv.VehicleID, fmt.Sprintf("%s steht in %s – dort beginnt kein Zuglauf dieses Umlaufs", v.Name, v.LocationName))
					continue
				}
				if found != next {
					_ = store.SetNextIndex(ctx, e.pool, s.ID, v.ID, found)
					s.Vehicles[i].NextIndex = found
					next = found
				}
			}
			if next == 0 {
				continue // wartet auf die Taktabfahrt
			}
			send(sv, next, "Weiterfahrt")
		}

		// 2. Taktabfahrt des ersten Zuglaufs
		slot := currentSlot(s, nowGame)
		if s.LastSlot != nil && slot <= *s.LastSlot {
			continue
		}
		if err := store.SetScheduleSlot(ctx, e.pool, s.ID, slot); err != nil {
			return err
		}
		label := gameClock(float64(slot*int64(s.IntervalMin)+int64(s.OffsetMin)) * 60)
		if !game.Operates(s.HourFrom, s.HourTo, s.Days, float64(slot*int64(s.IntervalMin)+int64(s.OffsetMin))*60) {
			continue // Betriebsruhe: diese Taktabfahrt entfällt planmäßig
		}
		first := byID[s.Routes[0]]
		if first == nil || len(first.Route.Steps) == 0 {
			_ = store.LogSchedule(ctx, e.pool, s.ID, label+": ausgefallen – erster Zuglauf fehlt oder muss geprüft werden", false)
			continue
		}
		startPlace := g.PlaceOf(g.NodeAt(first.Route, 0))
		sent := false
		for _, sv := range s.Vehicles {
			v := vByID[sv.VehicleID]
			if sv.NextIndex != 0 || !ready(v) || placeOf(g, *v.Location) != startPlace {
				continue
			}
			if sent = send(sv, 0, label); sent {
				break
			}
		}
		if !sent {
			_ = store.LogSchedule(ctx, e.pool, s.ID, label+": ausgefallen – kein Zug bereit in "+first.Halts[0].Name, false)
		}
	}
	return nil
}

// autoRepair: Automatische Wartung für Spieler mit dieser Freischaltung – Züge an einer eigenen
// Basis ab 80 % Zustand abwärts (oder defekt) gehen von selbst in die Werkstatt, wenn das Geld reicht.
func (e *economy) autoRepair(ctx context.Context) error {
	players, err := store.PlayersWith(ctx, e.pool, game.UnlockAutoRepair)
	if err != nil || len(players) == 0 {
		return err
	}
	g, err := e.cache.get(ctx)
	if err != nil {
		return err
	}
	for _, pid := range players {
		bases, err := store.ListBases(ctx, e.pool, pid)
		if err != nil {
			return err
		}
		basePlaces := map[string]bool{}
		for _, b := range bases {
			basePlaces[placeOf(g, b.Stop)+"|"+b.Mode] = true
		}
		vehicles, err := store.ListVehicles(ctx, e.pool, pid)
		if err != nil {
			return err
		}
		for _, v := range vehicles {
			if v.Location == nil || (v.RepairUntil != nil && v.RepairUntil.After(time.Now())) || (!v.Broken && v.Condition > 0.8) {
				continue
			}
			train, err := trainOf(v)
			if err != nil || !basePlaces[placeOf(g, *v.Location)+"|"+train.Mode()] {
				continue
			}
			err = inTx(ctx, e.pool, func(tx pgx.Tx) error {
				if err := store.Repair(ctx, tx, v.ID, time.Now().Add(game.RepairDuration(train, v.Condition, v.Broken))); err != nil {
					return err
				}
				return charge(ctx, tx, pid, game.RepairPrice(train.IDs(), v.Condition, v.Broken), "repair", "Automatische Wartung "+v.Name, nil)
			})
			var ue userError
			if err != nil && !errors.As(err, &ue) { // Geldmangel: beim nächsten Mal wieder versuchen
				log.Printf("Automatische Wartung %s: %v", v.Name, err)
			}
		}
	}
	return nil
}

// cycleMinutes: Dauer eines ganzen Umlaufs (Spielminuten) – Summe der Fahrzeiten aller Zugläufe,
// gerechnet mit dem langsamsten der Züge (ohne Wartezeiten der Trassenbuchung).
func cycleMinutes(g *network.Graph, routes []*store.RouteRecord, ids []int, trains []game.Train) (float64, error) {
	byID := map[int]*store.RouteRecord{}
	for _, r := range routes {
		byID[r.ID] = r
	}
	longest := 0.0
	for _, t := range trains {
		total := 0.0
		for _, id := range ids {
			rec := byID[id]
			if rec == nil {
				return 0, userErr("Zuglauf %d nicht gefunden", id)
			}
			revs, err := t.Check(g, rec.Route)
			if err != nil {
				return 0, userErr("„%s“: %v", rec.Name, err)
			}
			total += game.Compute(g, rec.Route, t, revs).Duration
		}
		longest = math.Max(longest, total)
	}
	return longest / 60, nil
}

// neededVehicles: so viele Züge braucht ein Takt mindestens.
func neededVehicles(cycleMin float64, intervalMin int) int {
	if intervalMin <= 0 {
		return 1
	}
	return max(1, int(math.Ceil(cycleMin/float64(intervalMin))))
}

// nextDeparture: nächste planmäßige Taktabfahrt (Spielsekunden) – Abfahrten außerhalb der
// Betriebszeit überspringen (höchstens eine Woche voraus; -1, wenn keine).
func nextDeparture(s *store.Schedule, now float64) float64 {
	slot := currentSlot(s, now) + 1
	for range 7 * 1440 / s.IntervalMin {
		t := float64(slot*int64(s.IntervalMin)+int64(s.OffsetMin)) * 60
		if game.Operates(s.HourFrom, s.HourTo, s.Days, t) {
			return t
		}
		slot++
	}
	return -1
}
