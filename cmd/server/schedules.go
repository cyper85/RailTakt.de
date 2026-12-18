package main

import (
	"context"
	"fmt"
	"log"
	"math"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"
	"trainsimulator/internal/msg"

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
		return msg.New("err.needUnlock", "unlock", unlockName(u.ID))
	}
	return nil
}

// hoursMinutes: Minuten als „20 min“, „8 h“, „1 h 30 min“ (wie im Frontend).
func hoursMinutes(min int) string {
	h, m := min/60, min%60
	switch {
	case h == 0:
		return fmt.Sprintf("%d min", m)
	case m == 0:
		return fmt.Sprintf("%d h", h)
	}
	return fmt.Sprintf("%d h %d min", h, m)
}

// Takt in Spielminuten je Verkehrsart.
var intervalBounds = map[string][2]int{game.ModeRail: {60, 1440}, game.ModeNarrowGauge: {60, 1440}, game.ModeTram: {10, 480}, game.ModeSubway: {5, 480}, game.ModeMonorail: {5, 480}}

func registerScheduleAPI(mux *http.ServeMux, pool *pgxpool.Pool, cache *graphCache, econ *economy) {
	// Freischaltungen mit Stand des Spielers
	mux.HandleFunc("GET /api/unlocks", withPlayer(pool, func(w http.ResponseWriter, r *http.Request, p *store.Player) {
		prog, err := store.LoadProgress(r.Context(), pool, p.ID)
		if err != nil {
			serverError(w, err)
			return
		}
		type out struct {
			game.Unlock
			Has    bool     `json:"has"`
			CanBuy bool     `json:"can_buy"`
			Reason *msg.Msg `json:"reason,omitempty"`
		}
		list := []out{}
		for _, u := range game.Unlocks {
			can, why := prog.CanBuy(u.ID)
			list = append(list, out{u, prog.Has(u.ID), can, why})
		}
		writeJSON(w, http.StatusOK, map[string]any{"passengers": math.Floor(prog.Passengers), "unlocks": list})
	}))

	mux.HandleFunc("POST /api/unlocks/{id}", withPlayer(pool, func(w http.ResponseWriter, r *http.Request, p *store.Player) {
		id := r.PathValue("id")
		err := inTx(r.Context(), pool, func(tx pgx.Tx) error {
			prog, err := store.LoadProgress(r.Context(), tx, p.ID)
			if err != nil {
				return err
			}
			if can, why := prog.CanBuy(id); !can {
				return why
			}
			u, _ := game.UnlockByID(id)
			if err := store.InsertUnlock(r.Context(), tx, p.ID, id); err != nil {
				return err
			}
			return charge(r.Context(), tx, p.ID, u.Price, "unlock", msg.New("lg.unlock", "unlock", unlockName(u.ID)), nil)
		})
		if err != nil {
			writeErr(w, err)
			return
		}
		if id == game.UnlockETCS {
			_ = refreshETCS(r.Context(), pool)
			invalidatePlans(0) // Fahrzeiten der ETCS-Züge ändern sich
		}
		w.WriteHeader(http.StatusNoContent)
	}))

	mux.HandleFunc("GET /api/schedules", withPlayer(pool, func(w http.ResponseWriter, r *http.Request, p *store.Player) {
		list, err := store.ListSchedules(r.Context(), pool, p.ID)
		if err != nil {
			serverError(w, err)
			return
		}
		type out struct {
			*store.Schedule
			Next    float64                `json:"next"`    // nächste Taktabfahrt (Spielsekunden)
			Finance *store.ScheduleFinance `json:"finance"` // Einnahmen und Ausgaben der letzten 24 Spielstunden
		}
		res := []out{}
		now := gameNow()
		fin, err := store.ScheduleFinances(r.Context(), pool, p.ID, statHour(time.Now())-23) // letzte 24 Spielstunden
		if err != nil {
			serverError(w, err)
			return
		}
		for _, s := range list {
			f := fin[s.ID]
			if f == nil {
				f = &store.ScheduleFinance{}
			}
			res = append(res, out{s, nextDeparture(s, now), f})
		}
		writeJSON(w, http.StatusOK, res)
	}))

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
			// Flügelzug: Zugteile je Zeile und Zugteil je Fahrzeug (gleiche Reihenfolge wie vehicles)
			Parts        [][]int `json:"parts"`
			VehicleParts []int   `json:"vehicle_parts"`
			HourFrom     *int    `json:"hour_from"`
			HourTo       *int    `json:"hour_to"`
			Days         *int    `json:"days"`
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
			IntervalMin: req.IntervalMin, OffsetMin: req.OffsetMin, Active: true, HourFrom: 0, HourTo: 24, Days: game.AllDays,
			Parts: req.Parts}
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
				return msg.New("err.taktLocked", "need", math.Floor(u.Passengers), "have", math.Floor(prog.Passengers))
			}
			if id == 0 {
				existing, err := store.ListSchedules(r.Context(), tx, p.ID)
				if err != nil {
					return err
				}
				if limit := game.ScheduleLimit(prog.Passengers); len(existing) >= limit {
					return msg.New("err.scheduleLimit", "n", len(existing)+1,
						"need", math.Floor(game.ScheduleThreshold(len(existing)+1)), "have", math.Floor(prog.Passengers))
				}
			}
			if s.HourFrom < 0 || s.HourFrom > 23 || s.HourTo < 1 || s.HourTo > 24 {
				return msg.New("err.badHours")
			}
			if !(s.HourFrom == 0 && s.HourTo == 24) && s.HourFrom != s.HourTo && !prog.Has(game.UnlockScheduleHours) {
				return msg.New("err.needUnlock", "unlock", unlockName(game.UnlockScheduleHours))
			}
			if s.HourFrom == s.HourTo {
				s.HourFrom, s.HourTo = 0, 24
			}
			if s.Days == 0 {
				return msg.New("err.noDays")
			}
			if s.Days != game.AllDays && !prog.Has(game.UnlockScheduleDays) {
				return msg.New("err.needUnlock", "unlock", unlockName(game.UnlockScheduleDays))
			}
			if s.Name == "" {
				return msg.New("err.nameMissing")
			}
			if s.Fluegel() && !prog.Has(game.UnlockFluegel) {
				return msg.New("err.needUnlock", "unlock", unlockName(game.UnlockFluegel))
			}
			if err := checkParts(g, routes, s); err != nil {
				return err
			}
			if s.Fluegel() && len(req.VehicleParts) != len(req.Vehicles) {
				return msg.New("err.partPerTrain")
			}
			old := scheduleByID(r.Context(), tx, p.ID, id, req.Routes)
			if len(req.Vehicles) == 0 {
				return msg.New("err.noTrains")
			}
			mode := ""
			var trains []game.Train
			for _, vid := range req.Vehicles {
				v, err := ownVehicle(r.Context(), tx, p.ID, vid)
				if err != nil {
					return err
				}
				if sid, name, _ := store.ScheduleOf(r.Context(), tx, vid); sid != 0 && sid != id {
					return msg.New("err.alreadyInSchedule", "name", v.Name, "schedule", name)
				}
				train, err := trainOf(v)
				if err != nil {
					return err
				}
				if mode != "" && train.Mode() != mode {
					return msg.New("err.sameMode")
				}
				mode = train.Mode()
				sv := store.ScheduleVehicle{VehicleID: vid}
				if s.Fluegel() {
					sv.Part = req.VehicleParts[len(s.Vehicles)]
					if sv.Part < 0 || sv.Part >= s.NumParts() {
						return msg.New("err.badPart", "name", v.Name)
					}
				}
				s.Vehicles = append(s.Vehicles, sv)
				trains = append(trains, train)
			}
			b := intervalBounds[mode]
			if s.IntervalMin < b[0] || s.IntervalMin > b[1] {
				return msg.New("err.interval", "interval", msg.Min(s.IntervalMin), "min", msg.Min(b[0]), "max", msg.Min(b[1]))
			}
			// Genug Züge für den Takt? Ein Zug ist erst nach einem ganzen Umlauf wieder am Start.
			if s.Fluegel() {
				if err := checkFluegelVehicles(g, routes, s, old, trains); err != nil {
					return err
				}
			} else if cycle, err := cycleMinutes(g, routes, req.Routes, trains, old); err != nil {
				return err
			} else if need := neededVehicles(cycle, s.IntervalMin); len(trains) < need {
				return msg.New("err.tooFewTrains", "cycle", math.Round(cycle), "interval", s.IntervalMin, "need", need, "n", len(trains))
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
				return msg.New("err.scheduleNotFound")
			}
			return err
		})
		if err != nil {
			writeErr(w, err)
			return
		}
		if id != 0 {
			bookMu.Lock()
			err = cancelReservations(r.Context(), pool, id) // Umlauf geändert: Takttrassen neu reservieren
			bookMu.Unlock()
			if err != nil {
				serverError(w, err)
				return
			}
		}
		warmPlan(r.Context(), pool, cache, p.ID, s.ID) // Umlaufplan jetzt rechnen
		writeJSON(w, http.StatusOK, s)
	}
	// Umlaufzeit für das Formular (Hinweis, wie viele Züge der Takt braucht)
	mux.HandleFunc("POST /api/schedules/check", withPlayer(pool, func(w http.ResponseWriter, r *http.Request, p *store.Player) {
		var req struct {
			Routes       []int   `json:"routes"`
			Vehicles     []int   `json:"vehicles"`
			ID           int     `json:"id"` // beim Bearbeiten: Wartezeiten des Umlaufs mitrechnen
			Parts        [][]int `json:"parts"`
			VehicleParts []int   `json:"vehicle_parts"`
			IntervalMin  int     `json:"interval_min"` // Flügelzug: Takt – ein Teil kann mit einer früheren Taktfahrt vereinigen
		}
		if !decode(w, r, &req) {
			return
		}
		g, routes, err := loadRoutes(r.Context(), pool, cache, p.ID)
		if err != nil {
			serverError(w, err)
			return
		}
		old := scheduleByID(r.Context(), pool, p.ID, req.ID, req.Routes)
		var trains []game.Train
		for _, vid := range req.Vehicles {
			v, err := ownVehicle(r.Context(), pool, p.ID, vid)
			if err != nil {
				continue
			}
			if t, err := trainOf(v); err == nil {
				trains = append(trains, t)
			}
		}
		out := map[string]any{}
		if len(req.Parts) > 0 {
			// Flügelzug: Umlaufzeit je Zugteil
			s := &store.Schedule{Routes: req.Routes, Parts: req.Parts, IntervalMin: max(req.IntervalMin, 0)}
			if old != nil {
				s.Holds = old.Holds
			}
			byPart := make([][]game.Train, s.NumParts())
			for k, vid := range req.Vehicles {
				v, err := ownVehicle(r.Context(), pool, p.ID, vid)
				if err != nil || k >= len(req.VehicleParts) || req.VehicleParts[k] < 0 || req.VehicleParts[k] >= len(byPart) {
					continue
				}
				if t, err := trainOf(v); err == nil {
					byPart[req.VehicleParts[k]] = append(byPart[req.VehicleParts[k]], t)
				}
			}
			cycles, err := fluegelCycles(g, routes, s, byPart)
			if err != nil {
				out["error"] = msg.Of(err)
			} else {
				mins := make([]float64, len(cycles))
				for j, c := range cycles {
					mins[j] = math.Round(c / 60)
				}
				out["parts_cycle_min"] = mins
			}
			writeJSON(w, http.StatusOK, out)
			return
		}
		if len(trains) > 0 && len(req.Routes) > 0 {
			cycle, err := cycleMinutes(g, routes, req.Routes, trains, old)
			if err != nil {
				out["error"] = msg.Of(err)
			} else {
				out["cycle_min"] = math.Round(cycle)
			}
		}
		writeJSON(w, http.StatusOK, out)
	}))
	// Welche eigenen Züge können die Zugläufe eines Umlaufs nicht fahren (Gleisart, Spurweite, Strom,
	// Profil, Wenden)? Für die Zugauswahl im Umlauf-Formular: Vehikel-ID → Grund.
	mux.HandleFunc("POST /api/schedules/fit", withPlayer(pool, func(w http.ResponseWriter, r *http.Request, p *store.Player) {
		var req struct {
			Routes []int `json:"routes"`
		}
		if !decode(w, r, &req) {
			return
		}
		g, routes, err := loadRoutes(r.Context(), pool, cache, p.ID)
		if err != nil {
			serverError(w, err)
			return
		}
		byID := map[int]*store.RouteRecord{}
		for _, rec := range routes {
			byID[rec.ID] = rec
		}
		vehicles, err := store.ListVehicles(r.Context(), pool, p.ID)
		if err != nil {
			serverError(w, err)
			return
		}
		unfit := map[int]*msg.Msg{}
		for _, v := range vehicles {
			t, err := trainOf(v)
			if err != nil {
				continue
			}
			seen := map[int]bool{}
			for _, id := range req.Routes {
				rec := byID[id]
				if rec == nil || seen[id] {
					continue
				}
				seen[id] = true
				if _, err := t.Check(g, rec.Route); err != nil {
					unfit[v.ID] = msg.New("err.namedQuoted", "name", rec.Name, "reason", err)
					break
				}
			}
		}
		writeJSON(w, http.StatusOK, map[string]any{"unfit": unfit})
	}))
	mux.HandleFunc("POST /api/schedules", func(w http.ResponseWriter, r *http.Request) { saveSchedule(w, r, 0) })
	mux.HandleFunc("PUT /api/schedules/{id}", func(w http.ResponseWriter, r *http.Request) {
		id, err := strconv.Atoi(r.PathValue("id"))
		if err != nil || id <= 0 {
			clientError(w, msg.New("err.badID"))
			return
		}
		saveSchedule(w, r, id)
	})

	mux.HandleFunc("PATCH /api/schedules/{id}", withPlayer(pool, func(w http.ResponseWriter, r *http.Request, p *store.Player) {
		var req struct {
			Active bool `json:"active"`
		}
		if !decode(w, r, &req) {
			return
		}
		id := pathID(r)
		list, err := store.ListSchedules(r.Context(), pool, p.ID)
		if err != nil {
			serverError(w, err)
			return
		}
		var slot *int64
		resumed := false
		for _, s := range list {
			if s.ID == id && req.Active && !s.Active {
				if s.Suspended != "" { // ruhender Umlauf: erst prüfen, ob er wieder fahrbar ist
					if err := checkResume(r.Context(), pool, cache, s); err != nil {
						writeErr(w, err)
						return
					}
					resumed = true
				}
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
		if resumed {
			_ = store.LogSchedule(r.Context(), pool, id, msg.New("slog.resumed"), true)
			go econ.routesChanged(context.Background()) // Zugläufe zählen wieder für die Nachfrage
		}
		if !req.Active {
			bookMu.Lock()
			err = cancelReservations(r.Context(), pool, id) // angehalten: Takttrassen freigeben (erstattet)
			bookMu.Unlock()
			if err != nil {
				serverError(w, err)
				return
			}
		}
		w.WriteHeader(http.StatusNoContent)
	}))

	mux.HandleFunc("DELETE /api/schedules/{id}", withPlayer(pool, func(w http.ResponseWriter, r *http.Request, p *store.Player) {
		id := pathID(r)
		invalidatePlans(id)
		if scheduleByID(r.Context(), pool, p.ID, id, nil) != nil {
			bookMu.Lock()
			err := cancelReservations(r.Context(), pool, id) // erst erstatten, dann löschen
			bookMu.Unlock()
			if err != nil {
				serverError(w, err)
				return
			}
		}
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
	}))
}

// fluegelCycles: Umlaufzeit je Zugteil (Spielsekunden) eines Flügelzugs.
func fluegelCycles(g *network.Graph, routes []*store.RouteRecord, s *store.Schedule, byPart [][]game.Train) ([]float64, error) {
	if err := checkParts(g, routes, s); err != nil {
		return nil, err
	}
	byID := byRouteID(routes)
	recs := make([]*store.RouteRecord, len(s.Routes))
	for i, id := range s.Routes {
		recs[i] = byID[id]
	}
	items, err := planFluegel(g, recs, s, byPart)
	if err != nil {
		return nil, err
	}
	return partCycles(s, items), nil
}

// checkFluegelVehicles: Jeder Zugteil braucht genug Züge für den Takt.
func checkFluegelVehicles(g *network.Graph, routes []*store.RouteRecord, s, old *store.Schedule, trains []game.Train) error {
	byPart := make([][]game.Train, s.NumParts())
	for k, sv := range s.Vehicles {
		byPart[sv.Part] = append(byPart[sv.Part], trains[k])
	}
	c := *s
	if old != nil {
		c.Holds = old.Holds
	}
	cycles, err := fluegelCycles(g, routes, &c, byPart)
	if err != nil {
		return err
	}
	for j, cyc := range cycles {
		min := cyc / 60
		if need := neededVehicles(min, s.IntervalMin); len(byPart[j]) < need {
			return msg.New("err.partTooFewTrains", "part", partName(j), "cycle", math.Round(min), "interval", s.IntervalMin, "need", need, "n", len(byPart[j]))
		}
	}
	return nil
}

// checkCycle: Die Zugläufe müssen aneinander anschließen und zum Start zurückführen.
func checkCycle(g *network.Graph, routes []*store.RouteRecord, ids []int) error {
	if len(ids) == 0 {
		return msg.New("err.noRoutes")
	}
	byID := map[int]*store.RouteRecord{}
	for _, r := range routes {
		byID[r.ID] = r
	}
	for i, id := range ids {
		r := byID[id]
		if r == nil || r.Status != "ok" {
			return msg.New("err.routeMissingOrReview")
		}
		next := byID[ids[(i+1)%len(ids)]]
		if next == nil {
			return msg.New("err.routeNotFound")
		}
		if start := g.PlaceOf(g.NodeAt(next.Route, 0)); endPlace(g, r) != start && !slices.Contains(g.NearPlaces(arrivalStep(r), linkMaxLen), start) {
			if len(ids) == 1 {
				return msg.New("err.notCircular", "name", r.Name)
			}
			return msg.New("err.notChained", "name", r.Name, "next", next.Name)
		}
	}
	return nil
}

// arrivalStep: der Schritt, mit dem der Zuglauf an seinem letzten Halt ankommt.
func arrivalStep(r *store.RouteRecord) network.Step {
	if n := len(r.Route.Halts); n > 0 {
		if last := r.Route.Halts[n-1]; last > 0 && last <= len(r.Route.Steps) {
			return r.Route.Steps[last-1]
		}
	}
	return r.Route.Steps[len(r.Route.Steps)-1]
}

func endPlace(g *network.Graph, r *store.RouteRecord) string {
	return g.PlaceOf(g.NodeAt(r.Route, r.Route.Halts[len(r.Route.Halts)-1]))
}

// currentSlot: Nummer der letzten fälligen Taktabfahrt.
func currentSlot(s *store.Schedule, nowGame float64) int64 {
	return int64(math.Floor((nowGame/60 - float64(s.OffsetMin)) / float64(s.IntervalMin)))
}

// gameClock formatiert Spielsekunden als „Mo 07:30“.
// clockHM: Uhrzeit einer Spielzeit (ohne Wochentag), für Beschriftungen im Bildfahrplan.
func clockHM(t float64) string {
	sec := math.Mod(math.Mod(t, 86400)+86400, 86400)
	return fmt.Sprintf("%02d:%02d", int(sec)/3600, int(sec)%3600/60)
}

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

func logOnce(ctx context.Context, pool *pgxpool.Pool, sid, vid int, m *msg.Msg) {
	key := msg.JSON(m)
	scheduleErrMu.Lock()
	defer scheduleErrMu.Unlock()
	if scheduleErrors[[2]int{sid, vid}] == key {
		return
	}
	scheduleErrors[[2]int{sid, vid}] = key
	_ = store.LogSchedule(ctx, pool, sid, m, false)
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
	ctx = withTickCache(ctx) // laufende Fahrten und Zugläufe einmal je Durchlauf laden (tickCache)
	ctx, qs := withQueryStats(ctx)
	t0 := time.Now()
	var tReserve, tLoop time.Duration
	defer func() {
		if d := time.Since(t0); d > slowPhase {
			log.Printf("Langsam: Takt aufgeteilt – Takttrassen reservieren %v, %d Umläufe %v, Rest %v; Datenbank: %s", tReserve.Round(time.Millisecond),
				len(schedules), tLoop.Round(time.Millisecond), (d - tReserve - tLoop).Round(time.Millisecond), qs.summary(8))
		}
	}()
	// Takttrassen im Vorlauf reservieren (Ausbaustufe B)
	if err := e.reserveSchedules(ctx, schedules); err != nil {
		log.Printf("Takttrassen: %v", err)
	}
	tReserve = time.Since(t0)
	open, err := store.OpenReservations(ctx, e.pool, 0) // Profile braucht das Losschicken nicht
	if err != nil {
		return err
	}
	resOf := map[int][]*store.Reservation{}
	for _, r := range open {
		resOf[r.ScheduleID] = append(resOf[r.ScheduleID], r)
	}
	nowGame := gameNow()
	tl := time.Now()
	defer func() { tLoop = time.Since(tl) }()
	for _, s := range schedules {
		t1 := time.Now()
		if err := e.runSchedule(ctx, s, resOf, nowGame); err != nil {
			return err
		}
		if d := time.Since(t1); d > slowPhase {
			log.Printf("Langsam: Umlauf %d (%s) %v", s.ID, s.Name, d.Round(time.Millisecond))
		}
	}
	return nil
}

// runSchedule: Weiterfahrt und Taktabfahrt eines Umlaufs (Teil von runSchedules, hält bookMu).
func (e *economy) runSchedule(ctx context.Context, s *store.Schedule, resOf map[int][]*store.Reservation, nowGame float64) error {
	p, err := store.GetPlayer(ctx, e.pool, s.PlayerID)
	if err != nil {
		return nil
	}
	g, err := e.cache.get(ctx)
	if err != nil {
		return err
	}
	// Umlaufplan (Gleise, Übergänge, Wartezeiten) – beim Speichern gerechnet, hier nur gelesen
	plan, err := umlaufPlanFor(ctx, e.pool, e.cache, s)
	if err != nil {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		logOnce(ctx, e.pool, s.ID, 0, msg.New("err.scheduleInvalid", "reason", err))
		return nil
	}
	items := plan.items
	vehicles, err := vehiclesTick(ctx, e.pool, p.ID)
	if err != nil {
		return err
	}
	vByID := map[int]*store.Vehicle{}
	for _, v := range vehicles {
		vByID[v.ID] = v
	}
	if s.Fluegel() {
		defer forgetVehiclesTick(ctx, p.ID) // Flügeln kuppelt und trennt Fahrzeuge
		if err := e.runFluegel(ctx, g, p, s, items, resOf[s.ID], vByID, nowGame); err != nil {
			return err
		}
		return nil
	}
	ready := func(v *store.Vehicle) bool {
		return v != nil && v.Location != nil && !v.Broken && (v.RepairUntil == nil || v.RepairUntil.Before(time.Now()))
	}
	// send schickt den Zug auf Zuglauf idx (mit Takttrasse res, falls reserviert); slot: beim ersten
	// Zuglauf die Taktfahrt, die er damit beginnt.
	send := func(sv store.ScheduleVehicle, idx int, label *msg.Msg, res *store.Reservation, slot *int64) bool {
		v := vByID[sv.VehicleID]
		route, fixed := items[idx].rec, items[idx].route
		var own *slotRef
		if slot == nil {
			slot = sv.Slot
		}
		if slot != nil {
			own = &slotRef{s.ID, *slot}
		}
		run, err := dispatchRun(ctx, e.pool, e.cache, p, v.ID, route.ID, nil, 0, &fixed, res, own, cargoAhead(g, items, idx),
			paxAhead(g, s, items, idx, nil))
		forgetVehiclesTick(ctx, p.ID) // der Zug ist unterwegs (bzw. sicherheitshalber neu laden)
		if err != nil {
			logOnce(ctx, e.pool, s.ID, sv.VehicleID, msg.New("slog.failed", "label", label, "trains", v.Name, "reason", err))
			return false
		}
		clearErr(s.ID, sv.VehicleID)
		_ = store.SetNextIndex(ctx, e.pool, s.ID, v.ID, (idx+1)%len(s.Routes))
		if slot != nil {
			_ = store.SetVehicleSlot(ctx, e.pool, s.ID, v.ID, slot)
		}
		_ = store.LogSchedule(ctx, e.pool, s.ID, msg.New("slog.departs", "label", label, "trains", v.Name, "route", route.Name, "fee", msg.Eur(run.Fee)), true)
		return true
	}

	// turned: Ist der Zug nach der Ankunft vom vorigen Zuglauf bereit für den Zuglauf idx
	// (Wenden bzw. Verbindungsfahrt erledigt)? Passt der Übergang nicht, fährt er nicht weiter.
	turned := func(v *store.Vehicle, idx int) bool {
		sec := items[(idx-1+len(items))%len(items)].turn // Übergang laut Umlaufplan
		start, _ := s.HoldsFor(idx)                      // planmäßig längerer Übergang
		sec += start
		if sec <= 0 {
			return true
		}
		at, ok, err := store.LastArrival(ctx, e.pool, v.ID)
		if err != nil || !ok {
			return true
		}
		return time.Since(at) >= time.Duration(sec/game.GameSpeed*float64(time.Second))
	}

	// 1. Weiterfahrt: Züge mitten im Umlauf fahren den nächsten Zuglauf, sobald sie da sind.
	// Steht ein Zug nicht am Start seines nächsten Zuglaufs (Umlauf geändert, Zug umgesetzt),
	// nimmt er den Zuglauf des Umlaufs, der dort beginnt; beim ersten wartet er auf den Takt.
	// startsAt: Kann der Zug an h den Zuglauf idx beginnen? near: auch über eine kurze
	// Verbindungsfahrt (anderer Bahnsteig, Wendeschleife) – ein Zuglauf genau hier geht vor.
	startsAt := func(idx int, h network.HaltRef, near bool) bool {
		r := items[idx].route
		if len(r.Steps) == 0 {
			return false
		}
		start := g.PlaceOf(g.NodeAt(r, 0))
		return placeOf(g, h) == start || (near && atPlace(g, h, start))
	}
	for i, sv := range s.Vehicles {
		v := vByID[sv.VehicleID]
		if !ready(v) {
			continue
		}
		next := sv.NextIndex
		if next >= len(s.Routes) || !startsAt(next, *v.Location, true) {
			found := -1
			for _, near := range []bool{false, true} {
				for j := range s.Routes {
					if found < 0 && startsAt(j, *v.Location, near) {
						found = j
					}
				}
			}
			if found < 0 {
				logOnce(ctx, e.pool, s.ID, sv.VehicleID, msg.New("slog.noStart", "name", v.Name, "place", v.LocationName))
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
		if !turned(v, next) {
			continue // wendet noch bzw. Übergang passt nicht
		}
		// Takttrasse: erst zur reservierten Zeit; ist der Zug zu spät, verfällt sie
		res := reservationFor(resOf[s.ID], sv.Slot, next)
		if res != nil && nowGame < res.Dep {
			continue
		}
		if res != nil && nowGame > res.Dep+reserveTolerance {
			_ = store.SetReservationStatus(ctx, e.pool, res.ID, "expired", nil)
			_ = store.LogSchedule(ctx, e.pool, s.ID, msg.New("slog.pathExpiredTrain", "name", v.Name, "route", res.RouteName), false)
			res = nil
		}
		send(sv, next, msg.New("slog.onward"), res, nil)
	}

	// 2. Taktabfahrt des ersten Zuglaufs
	slot := currentSlot(s, nowGame)
	if s.LastSlot != nil && slot <= *s.LastSlot {
		return nil
	}
	res := reservationFor(resOf[s.ID], &slot, 0)
	if res != nil && nowGame < res.Dep {
		return nil // die Takttrasse beginnt etwas später (bei der Reservierung verschoben)
	}
	if err := store.SetScheduleSlot(ctx, e.pool, s.ID, slot); err != nil {
		return err
	}
	label := msg.New("fmt.plain", "text", msg.Clock(float64(slot*int64(s.IntervalMin)+int64(s.OffsetMin))*60))
	if !game.Operates(s.HourFrom, s.HourTo, s.Days, float64(slot*int64(s.IntervalMin)+int64(s.OffsetMin))*60) {
		return nil // Betriebsruhe: diese Taktabfahrt entfällt planmäßig
	}
	first := items[0].rec
	startPlace := g.PlaceOf(g.NodeAt(items[0].route, 0))
	sent := false
	for _, sv := range s.Vehicles {
		v := vByID[sv.VehicleID]
		if sv.NextIndex != 0 || !ready(v) || !atPlace(g, *v.Location, startPlace) || !turned(v, 0) {
			continue
		}
		if sent = send(sv, 0, label, res, &slot); sent {
			break
		}
	}
	if !sent {
		_ = store.ExpireSlot(ctx, e.pool, s.ID, slot) // Takttrassen der ausgefallenen Fahrt werden frei
		_ = store.LogSchedule(ctx, e.pool, s.ID, msg.New("slog.cancelled", "label", label, "place", first.Halts[0].Name), false)
	}
	return nil
}

// cycleMinutes: Dauer eines ganzen Umlaufs (Spielminuten) – Summe der Fahrzeiten aller Zugläufe,
// gerechnet mit dem langsamsten der Züge (ohne Wartezeiten der Trassenbuchung).
// holds: planmäßige Wartezeiten des Umlaufs (nil = keine).
func cycleMinutes(g *network.Graph, routes []*store.RouteRecord, ids []int, trains []game.Train, holds *store.Schedule) (float64, error) {
	byID := map[int]*store.RouteRecord{}
	for _, r := range routes {
		byID[r.ID] = r
	}
	// round: eine Runde, beginnend mit der Lok vorn (push = false) oder hinten (geschoben).
	// Liefert die Dauer und wie die nächste Runde beginnt.
	round := func(t game.Train, push bool) (float64, bool, error) {
		total := 0.0
		for i, id := range ids {
			rec, next := byID[id], byID[ids[(i+1)%len(ids)]]
			if rec == nil || next == nil {
				return 0, false, msg.New("err.routeNotFound")
			}
			t.PushStart = push
			revs, err := t.Check(g, rec.Route)
			if err != nil {
				return 0, false, msg.New("err.named", "name", rec.Name, "reason", err)
			}
			r := rec.Route
			if holds != nil {
				var start float64
				start, r.Holds = holds.HoldsFor(i)
				total += start
			}
			total += game.Compute(g, r, t, revs).Duration
			turn, startPush, err := transitionTime(g, rec, next, t, t.EndPushing(revs))
			if err != nil && i == len(ids)-1 {
				// Ende des Umlaufs: Bis zur nächsten Taktabfahrt kann der Zug über die Abstellung
				// ans richtige Gleis (gleicher Bahnhof – das prüft checkCycle).
				turn, startPush, err = layoverSeconds, false, nil
			}
			if err != nil {
				return 0, false, err
			}
			total += turn
			push = startPush
		}
		return total, push, nil
	}
	longest := 0.0
	for _, t := range trains {
		// Der Umlauf muss mit der Lok am selben Ende enden, wie er beginnt. Üblich ist „Lok vorn“; ein
		// Lokzug, der an einem Kopfbahnhof im Bahnhof schiebt und erst vor der Ausfahrt umsetzt (z. B.
		// Nordhausen – Brocken), endet aber mit der Lok hinten – dann beginnt er auch so.
		total, push, err := round(t, false)
		if err == nil && push {
			total, push, err = round(t, true)
			if err == nil && !push {
				// Lok wechselt jede Runde das Ende – die nächste Runde passte nicht.
				return 0, msg.New("err.locoWrongEnd")
			}
		}
		if err != nil {
			return 0, err
		}
		longest = math.Max(longest, total)
	}
	return longest / 60, nil
}

// layoverSeconds: Bereitstellung am Ende eines Umlaufs, wenn der Zug nicht direkt vom letzten Zuglauf
// in den ersten übergehen kann (anderes Gleis, andere Richtung): Er fährt in die Abstellung und
// steht zur nächsten Taktabfahrt am richtigen Gleis bereit (Spielsekunden). Danach Lok vorn.
const layoverSeconds = 15 * 60.0

// handoverSeconds: Übergang an einem Übergabebahnhof (Rand des Spielgebiets): Der Zug fährt ins
// Ausland weiter und kommt später zurück. Dafür darf der nächste Zuglauf auf einem anderen Gleis und in
// jeder Richtung beginnen – stets vorwärts (Lok vorn, nicht umgedreht). Die lange Zeit macht den
// Übergabebahnhof nicht zur bequemen Wende und entspricht dem Auslandsumlauf.
const handoverSeconds = 60 * 60.0

// handoverAt: Endet a an einem Übergabebahnhof, an dem b beginnt?
func handoverAt(g *network.Graph, a, b network.Route) bool {
	if len(a.Halts) == 0 || len(b.Steps) == 0 {
		return false
	}
	end, start := g.NodeAt(a, a.Halts[len(a.Halts)-1]), g.NodeAt(b, 0)
	return g.StationAt(end).IsHandover() && g.PlaceOf(end) == g.PlaceOf(start)
}

// linkMaxLen: so lang darf eine Verbindungsfahrt zwischen zwei Zugläufen höchstens sein (m).
const linkMaxLen = 1000.0

// transitionTime: Übergang vom Ende des Zuglaufs a zum Start von b (Spielsekunden).
//   - Weiterfahrt vom selben Punkt in dieselbe Richtung: 0
//   - Verbindungsfahrt ohne Wenden (z. B. durch eine Wendeschleife): Fahrzeit mit Anfahren und Bremsen
//   - Wenden am Endpunkt, unterwegs oder am Start von b – wie im Zuglauf (game.Train.Turn):
//     Führerstand wechseln, Lok umsetzen (nur im Bahnhof) oder Kopf machen und schieben
//   - Übergabebahnhof: handoverSeconds, beliebiges Gleis, b beginnt vorwärts
//
// endPush: Der Zug kommt geschoben an (Lok hinten). Liefert auch, ob b geschoben beginnt.
// Sonst passen die Zugläufe nicht zusammen – ein Sprung aufs Gegengleis wäre ein Wenden ohne Wendestelle.
func transitionTime(g *network.Graph, a, b *store.RouteRecord, t game.Train, endPush bool) (float64, bool, error) {
	if len(a.Route.Steps) == 0 || len(b.Route.Steps) == 0 || len(a.Route.Halts) == 0 {
		return 0, false, msg.New("err.routesEmpty", "a", a.Name, "b", b.Name)
	}
	if handoverAt(g, a.Route, b.Route) {
		return handoverSeconds, false, nil
	}
	arrival := a.Route.Steps[a.Route.Halts[len(a.Route.Halts)-1]-1]
	first := b.Route.Steps[0]
	// Übergang als Folge Ankunft → Verbindungsfahrt → Start durch die Zugprüfung: Wenden an den
	// Rändern zählen hier, Wenden mitten in der Verbindungsfahrt rechnet Compute mit.
	over := func(steps []network.Step) (float64, bool, error) {
		seq := slices.Concat([]network.Step{arrival}, steps, []network.Step{first})
		tt := t
		tt.PushStart = endPush
		revs, err := tt.Check(g, network.Route{Steps: seq, Halts: []int{0, len(seq)}})
		if err != nil {
			return 0, false, err
		}
		sec, midPush := 0.0, endPush && !t.CabBothEnds()
		for _, r := range revs {
			if r.Pos == 1 {
				midPush = r.PushAfter
			}
			if r.Pos == 1 || r.Pos == len(seq)-1 {
				sec += r.TurnTime()
			}
		}
		if len(steps) > 0 {
			tm := t
			tm.PushStart = midPush
			mid := network.Route{Steps: steps, Halts: []int{0, len(steps)}}
			mrevs, err := tm.Check(g, mid)
			if err != nil {
				return 0, false, err
			}
			sec += game.Compute(g, mid, tm, mrevs).Duration
		}
		return sec, tt.EndPushing(revs), nil
	}
	best, bestPush, why := -1.0, false, error(nil)
	try := func(steps []network.Step) {
		sec, push, err := over(steps)
		if err != nil {
			if why == nil {
				why = err
			}
			return
		}
		if best < 0 || sec < best {
			best, bestPush = sec, push
		}
	}
	if steps, ok := g.Link(arrival, first, false, linkMaxLen, 0); ok {
		try(steps)
	}
	// Mit einmal Wenden – am Endpunkt, unterwegs (z. B. im Abstellgleis hinter einem Stumpfgleis-Halt)
	// oder erst am Start des nächsten Zuglaufs.
	if steps, ok := g.Link(arrival, first, true, linkMaxLen, t.Length()); ok {
		try(steps)
	}
	if best >= 0 {
		return best, bestPush, nil
	}
	node := g.Exit(arrival)
	// „Gleis egal“ im Bahnhofsbereich: Welches Gleis es wird, entscheidet erst die Trassenbuchung –
	// dann gilt der Übergang als Wenden im Bahnhof (im Bahnhofsbereich darf auch die Lok umsetzen).
	if z := g.ZoneOf(node); z != nil && why == nil &&
		(slices.Contains(a.Route.AnyTrack, a.Route.Halts[len(a.Route.Halts)-1]) || slices.Contains(b.Route.AnyTrack, 0)) {
		rev, err := t.Turn(g, node, endPush, nil)
		if err != nil {
			return 0, false, msg.New("err.transition", "a", a.Name, "b", b.Name, "reason", err)
		}
		return rev.TurnTime(), rev.PushAfter, nil
	}
	where := a.Halts[len(a.Halts)-1].Name
	if why != nil {
		return 0, false, msg.New("err.transition", "a", a.Name, "b", b.Name, "reason", why)
	}
	return 0, false, msg.New("err.noLink", "a", a.Name, "place", where, "b", b.Name, "max", math.Round(linkMaxLen))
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

// scheduleByID: gespeicherter Umlauf (für seine Wartezeiten) mit den Zugläufen routes – nil, wenn
// es ihn nicht gibt. Wartezeiten zu Zugläufen, die nicht mehr an derselben Stelle stehen, zählen nicht.
func scheduleByID(ctx context.Context, db store.Querier, playerID, id int, routes []int) *store.Schedule {
	if id == 0 {
		return nil
	}
	list, err := store.ListSchedules(ctx, db, playerID)
	if err != nil {
		return nil
	}
	for _, s := range list {
		if s.ID == id {
			c := *s
			c.Routes = routes
			return &c
		}
	}
	return nil
}
