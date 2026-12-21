// Fahrten: losschicken, Live-Karte und Status, entstören, Fahrgäste an Bord;
// Planung einer Fahrt (Trasse, Gebühr, Wenden und Schieben am Start).

package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"math"
	"math/rand/v2"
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

func registerRunAPI(mux *http.ServeMux, pool *pgxpool.Pool, cache *graphCache, econ *economy) {

	// Fahrgäste einer Fahrt nach Ziel.
	mux.HandleFunc("GET /api/runs/{id}/load", func(w http.ResponseWriter, r *http.Request) {
		id := pathID(r)
		load, capacity, err := store.RunLoad(r.Context(), pool, id)
		if errors.Is(err, store.ErrNotFound) {
			http.NotFound(w, r)
			return
		}
		if err != nil {
			serverError(w, err)
			return
		}
		total := 0.0
		for _, g := range load {
			total += g.N
		}
		cargo, cargoCap, err := store.RunCargo(r.Context(), pool, id)
		if err != nil {
			serverError(w, err)
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{
			"on_board": round1(total), "capacity": capacity, "by_destination": econ.engine.LoadByDestination(load),
			"cargo": cargoView(econ.cargo, cargo), "cargo_capacity": cargoCap,
		})
	})

	// Losschicken: Fahrzeug fährt jetzt auf einem gespeicherten Zuglauf los. Die
	// Trassengebühr wird vorher bezahlt.
	mux.HandleFunc("POST /api/runs", withPlayer(pool, func(w http.ResponseWriter, r *http.Request, p *store.Player) {
		var req struct {
			VehicleID int   `json:"vehicle_id"`
			RouteID   int   `json:"route_id"`
			Attach    []int `json:"attach"` // Flügelzug: angekuppelte eigene Züge
		}
		if !decode(w, r, &req) {
			return
		}
		if sid, name, _ := store.ScheduleOf(r.Context(), pool, req.VehicleID); sid != 0 {
			clientError(w, msg.New("err.trainInSchedule", "schedule", name))
			return
		}
		bookMu.Lock()
		defer bookMu.Unlock()
		run, err := dispatchRun(r.Context(), pool, cache, p, req.VehicleID, req.RouteID, req.Attach, 0, nil, nil, nil, nil, nil)
		if err != nil {
			writeErr(w, err)
			return
		}
		writeJSON(w, http.StatusCreated, run)
	}))

	// Alle laufenden Fahrten aller Spieler – für die Live-Karte.
	// ?ids=1,2,3: nur diese Fahrten (die Live-Karte lädt neue und neu geplante einzeln nach – alle
	// Fahrten samt Fahrkurve sind mehrere MB, das Einlesen ließ die Animation ruckeln).
	mux.HandleFunc("GET /api/runs", func(w http.ResponseWriter, r *http.Request) {
		if err := store.SettleRuns(r.Context(), pool); err != nil {
			serverError(w, err)
			return
		}
		var runs []*store.Run
		var err error
		if q := r.URL.Query().Get("ids"); q != "" {
			var ids []int
			for _, s := range strings.Split(q, ",") {
				if id, e := strconv.Atoi(s); e == nil && len(ids) < 500 {
					ids = append(ids, id)
				}
			}
			runs, err = store.ListActiveRunsByID(r.Context(), pool, ids)
		} else {
			runs, err = store.ListActiveRuns(r.Context(), pool)
		}
		if err != nil {
			serverError(w, err)
			return
		}
		g, err := cache.get(r.Context())
		if err != nil {
			serverError(w, err)
			return
		}
		// Fahrten aus einem älteren Import lassen sich nicht mehr zeichnen (Pfad-IDs
		// stimmen nicht) – sie laufen weiter, erscheinen aber nicht auf der Karte.
		// Einnahmen und Trassengebühr sieht nur der Besitzer (Mitspieler und Zuschauer nicht).
		viewer := viewerID(r, pool)
		out := []*store.Run{}
		for _, run := range runs {
			if run.PlayerID != viewer {
				run.Revenue, run.Fee = 0, 0
			}
			if len(run.Composition) == 0 { // Zug aus der Zeit vor der Zugbildung
				run.Composition = game.LegacyComposition(run.VehicleType)
			}
			run.OnBoard, run.Passengers = round1(run.OnBoard), round1(run.Passengers)
			if run.BrokenSince != nil {
				run.FixPrice = game.FixPrice(run.Composition)
			}
			if run.NetworkVersion == g.Version {
				out = append(out, run)
			}
		}
		writeJSON(w, http.StatusOK, map[string]any{
			"runs": out, "server_time": time.Now(), "game_speed": game.GameSpeed, "game_time": gameNow(),
		})
	})

	// Schneller Status aller laufenden Fahrten (Besetzung, Störung, Ankunft) – die Live-Karte
	// fragt ihn alle paar Sekunden ab; den vollen Fahrtverlauf holt sie nur bei Änderungen.
	mux.HandleFunc("GET /api/runs/status", func(w http.ResponseWriter, r *http.Request) {
		res, err := runStatusList(r.Context(), pool)
		if err != nil {
			serverError(w, err)
			return
		}
		writeJSON(w, http.StatusOK, ownStatus(res, viewerID(r, pool)))
	})

	// Entstören: Der liegengebliebene Zug fährt gegen Bezahlung sofort weiter.
	mux.HandleFunc("POST /api/runs/{id}/fix", withPlayer(pool, func(w http.ResponseWriter, r *http.Request, p *store.Player) {
		id := pathID(r)
		t0 := time.Now()
		if !lockBookWithin(fixLockWait) {
			log.Printf("Entstören Fahrt %d: Betriebstakt hält die Buchung länger als %v", id, fixLockWait)
			clientError(w, msg.New("err.busyFix"))
			return
		}
		defer bookMu.Unlock()
		if d := time.Since(t0); d > slowPhase {
			log.Printf("Entstören Fahrt %d: %v auf den Betriebstakt gewartet", id, d.Round(time.Millisecond))
		}
		runs, err := store.ListActiveRuns(r.Context(), pool)
		if err != nil {
			serverError(w, err)
			return
		}
		var run *store.Run
		for _, x := range runs {
			if x.ID == id && x.PlayerID == p.ID {
				run = x
			}
		}
		if run == nil || run.BrokenSince == nil {
			clientError(w, msg.New("err.nothingToFix"))
			return
		}
		comp := run.Composition
		if len(comp) == 0 {
			comp = game.LegacyComposition(run.VehicleType)
		}
		g, err := cache.get(r.Context())
		if err != nil {
			serverError(w, err)
			return
		}
		// Bezahlen und den Zug sofort weiterfahren lassen (eine Transaktion); die übrigen Fahrten plant
		// der nächste Betriebstakt nach (siehe fixRun) – das dauert und soll den Klick nicht aufhalten.
		err = inTx(r.Context(), pool, func(tx pgx.Tx) error {
			price := game.FixPrice(comp)
			if err := charge(r.Context(), tx, p.ID, price, "repair", msg.New("lg.fix", "name", run.VehicleName), &run.ID); err != nil {
				return err
			}
			sched, err := store.ScheduleOfRun(r.Context(), tx, run.ID)
			if err != nil {
				return err
			}
			if err := store.AddScheduleStat(r.Context(), tx, store.ScheduleStat{ScheduleID: sched, PlayerID: p.ID, Hour: statHour(time.Now()),
				ScheduleFinance: store.ScheduleFinance{Repairs: price}}); err != nil {
				return err
			}
			return econ.fixRun(r.Context(), tx, g, run)
		})
		if err != nil {
			writeErr(w, err)
			return
		}
		w.WriteHeader(http.StatusNoContent)
	}))
}

// bookMu: Buchungen nacheinander – sonst könnten zwei gleichzeitige Abfahrten dieselbe
// freie Trasse bekommen.
var bookMu sync.Mutex

// fixLockWait: So lange wartet ein Klick auf Entstören höchstens auf den Betriebstakt, dann bekommt
// der Spieler eine Meldung statt eines hängenden Knopfes.
const fixLockWait = 20 * time.Second

// lockBookWithin sperrt bookMu, wenn das innerhalb von d gelingt (true; der Aufrufer gibt frei).
// Sonst false – die wartende Goroutine gibt die Sperre dann gleich wieder frei, sobald sie sie bekommt.
func lockBookWithin(d time.Duration) bool {
	got := make(chan struct{})
	var mu sync.Mutex
	abandoned := false
	go func() {
		bookMu.Lock()
		mu.Lock()
		defer mu.Unlock()
		if abandoned {
			bookMu.Unlock()
			return
		}
		close(got)
	}()
	timer := time.NewTimer(d)
	defer timer.Stop()
	select {
	case <-got:
		return true
	case <-timer.C:
	}
	mu.Lock()
	defer mu.Unlock()
	select {
	case <-got: // genau jetzt doch noch bekommen
		return true
	default:
		abandoned = true
		return false
	}
}

// plan prüft, ob ein Zug einen Zuglauf fahren kann, und bucht die Trasse gegen die laufenden
// Fahrten (Wartezeiten, spätere Abfahrt) – Ergebnis samt Gebühr.
func plan(g *network.Graph, route network.Route, train game.Train, booked []game.Occupation, feeFactor float64) (game.Booking, game.Fee, error) {
	revs, err := train.Check(g, route) // Gleisart, Spurweite, Fahrdraht, Wenden
	if err != nil {
		return game.Booking{}, game.Fee{}, err
	}
	b, err := game.Book(g, route, train, revs, gameNow(), booked)
	if err != nil {
		return game.Booking{}, game.Fee{}, err
	}
	return b, scaledFee(game.TrackFee(g, route, train), feeFactor), nil
}

// activeRunOccupations: Belegungen aller laufenden Fahrten auf dem aktuellen Netz. Gemerkt je Fahrt und
// Prüfsumme (store.ActiveRunDigests): Geladen und neu gerechnet werden nur neue und geänderte Fahrten –
// vorher bei jedem Takt alle (ein Viertel der Server-CPU).
func activeRunOccupations(ctx context.Context, db store.Querier, g *network.Graph) ([]game.Occupation, error) {
	digests, err := store.ActiveRunDigests(ctx, db)
	if err != nil {
		return nil, err
	}
	key := func(id int) string { return g.Version + "|" + digests[id] }
	var miss []int
	runOccMu.Lock()
	for id := range digests {
		if e, ok := runOccCache[id]; !ok || e.key != key(id) {
			miss = append(miss, id)
		}
	}
	runOccMu.Unlock()
	runs, err := store.ListActiveRunsByID(ctx, db, miss)
	if err != nil {
		return nil, err
	}
	fresh := map[int]runOccEntry{}
	for _, run := range runs {
		fresh[run.ID] = runOccEntry{key(run.ID), runOccupations(g, run)}
	}
	runOccMu.Lock()
	defer runOccMu.Unlock()
	for id := range runOccCache {
		if _, ok := digests[id]; !ok {
			delete(runOccCache, id) // angekommen oder abgebrochen
		}
	}
	for id, e := range fresh {
		runOccCache[id] = e
	}
	ids := make([]int, 0, len(digests))
	for id := range digests {
		ids = append(ids, id)
	}
	slices.Sort(ids) // feste Reihenfolge wie vorher (nach Fahrt-ID)
	var out []game.Occupation
	for _, id := range ids {
		if e, ok := runOccCache[id]; ok && e.key == key(id) {
			out = append(out, e.occ...)
		}
	}
	return out, nil
}

type runOccEntry struct {
	key string
	occ []game.Occupation
}

var (
	runOccMu    sync.Mutex
	runOccCache = map[int]runOccEntry{} // Fahrt-ID → Belegungen (activeRunOccupations)
)

// runOccupations: Belegungen einer laufenden Fahrt (nil, wenn sie nicht auf dem aktuellen Netz fährt).
func runOccupations(g *network.Graph, run *store.Run) []game.Occupation {
	if run.NetworkVersion != g.Version {
		return nil
	}
	comp := run.Composition
	if len(comp) == 0 {
		comp = game.LegacyComposition(run.VehicleType)
	}
	train, err := game.NewTrain(comp, "")
	if err != nil {
		return nil
	}
	var prof game.Profile
	if err := json.Unmarshal(run.Profile, &prof); err != nil {
		return nil
	}
	return game.Occupy(g, run.Route, prof, train.Length(), game.GameTime(run.DepartedAt),
		train.Mode() == game.ModeTram, run.ID)
}

// tickCache: Während eines Taktdurchlaufs (runSchedules, unter bookMu) ändert sich an den laufenden
// Fahrten nur, was dieser Durchlauf selbst losschickt. Darum werden ihre Belegungen und die Zugläufe
// je Spieler einmal geladen statt bei jeder Abfahrt neu – bei vielen Abfahrten je Takt (dichter
// Straßenbahntakt) dauerte ein Durchlauf sonst über eine Minute und hielt alle Klicks auf.
type tickCache struct {
	version  string
	runs     []game.Occupation // nil = noch nicht geladen
	routes   map[int][]*store.RouteRecord
	vehicles map[int][]*store.Vehicle // je Spieler; nach jeder Abfahrt verworfen (vehiclesTick)
}

type tickCacheKey struct{}

func withTickCache(ctx context.Context) context.Context {
	return context.WithValue(ctx, tickCacheKey{}, &tickCache{routes: map[int][]*store.RouteRecord{}, vehicles: map[int][]*store.Vehicle{}})
}

func tickCacheOf(ctx context.Context) *tickCache {
	tc, _ := ctx.Value(tickCacheKey{}).(*tickCache)
	return tc
}

// bookedOccupations: Belegungen aller laufenden Fahrten und reservierten Takttrassen auf dem aktuellen
// Netz. Die Fahrten im Taktdurchlauf aus dem tickCache, die Takttrassen immer frisch (ihr Status ändert
// sich zwischen den Abfahrten: verbraucht, verfallen).
func bookedOccupations(ctx context.Context, db store.Querier, g *network.Graph) ([]game.Occupation, error) {
	var out []game.Occupation
	if tc := tickCacheOf(ctx); tc != nil && tc.runs != nil && tc.version == g.Version {
		out = slices.Clip(tc.runs)
	} else {
		runs, err := activeRunOccupations(ctx, db, g)
		if err != nil {
			return nil, err
		}
		if tc != nil {
			tc.version, tc.runs = g.Version, slices.Clip(append([]game.Occupation{}, runs...))
		}
		out = runs
	}
	// Takttrassen (Reservierungen) sind ebenfalls belegt
	reserved, err := reservedOccupations(ctx, db, g)
	return append(out, reserved...), err
}

// vehiclesTick: Fahrzeuge eines Spielers, im Taktdurchlauf einmal je Spieler geladen (vorher je Umlauf:
// bei 80 Umläufen und 275 Zügen gut 20 000 Zeilen je Takt). Wer Fahrzeuge verändert (Abfahrt,
// Flügeln), ruft danach forgetVehiclesTick.
func vehiclesTick(ctx context.Context, db store.Querier, playerID int) ([]*store.Vehicle, error) {
	tc := tickCacheOf(ctx)
	if tc == nil {
		return store.ListVehicles(ctx, db, playerID)
	}
	if list, ok := tc.vehicles[playerID]; ok {
		return list, nil
	}
	list, err := store.ListVehicles(ctx, db, playerID)
	if err == nil {
		tc.vehicles[playerID] = list
	}
	return list, err
}

func forgetVehiclesTick(ctx context.Context, playerID int) {
	if tc := tickCacheOf(ctx); tc != nil {
		delete(tc.vehicles, playerID)
	}
}

// loadRoutesTick: loadRoutes, im Taktdurchlauf einmal je Spieler.
func loadRoutesTick(ctx context.Context, pool *pgxpool.Pool, cache *graphCache, playerID int) (*network.Graph, []*store.RouteRecord, error) {
	tc := tickCacheOf(ctx)
	if tc == nil {
		return loadRoutes(ctx, pool, cache, playerID)
	}
	g, err := cache.get(ctx)
	if err != nil {
		return nil, nil, err
	}
	if routes, ok := tc.routes[playerID]; ok && tc.version == g.Version {
		return g, routes, nil
	}
	g, routes, err := loadRoutes(ctx, pool, cache, playerID)
	if err == nil && tc.version == g.Version {
		tc.routes[playerID] = routes
	}
	return g, routes, err
}

// nearPlaces: zwischengespeichert je Netzstand und Knoten (network.NearPlacesAt).
var nearPlaces sync.Map

// atPlace: Kann ein Zug an der Halteposition h den Zuglauf beginnen, der am Ort place startet? Am
// selben Ort ja; sonst, wenn place mit einer kurzen Verbindungsfahrt erreichbar ist (z. B. Ankunft
// am einen Bahnsteig einer Wendeschleife, Abfahrt am anderen – MVG Museum). Ob die Verbindung zum
// Zug passt, hat schon das Speichern des Umlaufs geprüft (transitionTime).
func atPlace(g *network.Graph, h network.HaltRef, place string) bool {
	if placeOf(g, h) == place {
		return true
	}
	node, ok := g.FindStop(h)
	if !ok {
		return false
	}
	key := fmt.Sprintf("%s|%d", g.Version, node)
	near, ok := nearPlaces.Load(key)
	if !ok {
		near = g.NearPlacesAt(node, linkMaxLen)
		nearPlaces.Store(key, near)
	}
	return slices.Contains(near.([]string), place)
}

// placeOf liefert den Ort (Bahnhof bzw. Bahnhofsbereich) einer gespeicherten Halteposition.
func placeOf(g *network.Graph, h network.HaltRef) string {
	node, ok := g.FindStop(h)
	if !ok {
		return "unbekannt:" + h.Name
	}
	return g.PlaceOf(node)
}

// maxAttached: höchstens so viele Züge lassen sich an den führenden kuppeln (Flügelzug).
const maxAttached = 3

// vehicleReady: Kann das Fahrzeug jetzt losfahren (steht, nicht defekt, nicht in der Werkstatt)?
func vehicleReady(v *store.Vehicle) error {
	if v.Location == nil {
		return msg.New("err.onTheMove", "name", v.Name)
	}
	if v.Broken {
		return msg.New("err.brokenRepair", "name", v.Name)
	}
	if v.RepairUntil != nil && v.RepairUntil.After(time.Now()) {
		return msg.New("err.workshopLeft", "name", v.Name, "min", msg.Min(math.Ceil(time.Until(*v.RepairUntil).Minutes())))
	}
	return nil
}

// compositionOf: Zugbildung eines Fahrzeugs (auch aus der Zeit vor der Zugbildung).
func compositionOf(v *store.Vehicle) []string {
	if len(v.Composition) == 0 {
		return game.LegacyComposition(v.Type)
	}
	return v.Composition
}

// coupledTrain bildet den Zug einer Fahrt: das führende Fahrzeug und – beim Flügelzug – die
// angekuppelten eigenen Züge, die am selben Ort bereitstehen. Die Reihenfolge im Zug spielt keine
// Rolle; jeder Zugteil bleibt ein eigenes Fahrzeug und steht nach der Fahrt wieder für sich da.
// inSchedule: Der Umlauf schickt die Teile selbst los (sie dürfen dann im Umlauf fahren).
func coupledTrain(ctx context.Context, db store.Querier, g *network.Graph, p *store.Player, lead *store.Vehicle, attach []int, inSchedule bool) (game.Train, []*store.Vehicle, error) {
	if len(attach) == 0 {
		t, err := trainOf(lead)
		if err != nil {
			return t, nil, msg.New("err.named", "name", lead.Name, "reason", err)
		}
		return t, nil, nil
	}
	if len(attach) > maxAttached {
		return game.Train{}, nil, msg.New("err.maxAttached", "n", maxAttached)
	}
	if lead.Location == nil {
		return game.Train{}, nil, msg.New("err.onTheMove", "name", lead.Name)
	}
	here := placeOf(g, *lead.Location)
	ids := slices.Clone(compositionOf(lead))
	seen := map[int]bool{lead.ID: true}
	var parts []*store.Vehicle
	for _, id := range attach {
		if seen[id] {
			return game.Train{}, nil, msg.New("err.attachTwice")
		}
		seen[id] = true
		v, err := ownVehicle(ctx, db, p.ID, id)
		if err != nil {
			return game.Train{}, nil, err
		}
		if err := vehicleReady(v); err != nil {
			return game.Train{}, nil, err
		}
		if placeOf(g, *v.Location) != here {
			return game.Train{}, nil, msg.New("err.attachElsewhere", "name", v.Name, "place", v.LocationName, "lead", lead.LocationName)
		}
		if sid, name, _ := store.ScheduleOf(ctx, db, v.ID); sid != 0 && !inSchedule {
			return game.Train{}, nil, msg.New("err.vehicleInSchedule", "name", v.Name, "schedule", name)
		}
		if v.Gauge != lead.Gauge {
			return game.Train{}, nil, msg.New("err.attachGauge", "name", v.Name, "lead", lead.Name)
		}
		ids = append(ids, compositionOf(v)...)
		parts = append(parts, v)
	}
	t, err := game.NewTrain(ids, lead.Gauge)
	if err != nil {
		return t, nil, msg.New("err.couple", "reason", err)
	}
	t.ETCS = etcsAllowed(lead.PlayerID)
	return t, parts, nil
}

// dispatchRun schickt ein Fahrzeug auf einem Zuglauf los: prüfen, Trasse buchen, Gebühr
// bezahlen, Störung auswürfeln. attach: angekuppelte Züge (Flügelzug) – eine gemeinsame Trasse,
// eine Gebühr, die Plätze aller Teile. Der Aufrufer hält bookMu.
// ahead: Haltekeys der folgenden Zugläufe im Umlauf (Güter über Zuglaufgrenzen, nil = keine);
// paxAhead: Weiterfahrten desselben Zuges für durchgehende Fahrgäste (paxahead.go, nil = keine).
func dispatchRun(ctx context.Context, pool *pgxpool.Pool, cache *graphCache, p *store.Player, vehicleID, routeID int, attach []int, preferEnd int64, fixed *network.Route, res *store.Reservation, own *slotRef, ahead []string, paxAhead [][]string) (*store.Run, error) {
	if err := store.SettleRuns(ctx, pool); err != nil {
		return nil, err
	}
	g, routes, err := loadRoutesTick(ctx, pool, cache, p.ID)
	if err != nil {
		return nil, err
	}
	var route *store.RouteRecord
	for _, rec := range routes {
		if rec.ID == routeID {
			route = rec
		}
	}
	booked, err := bookedOccupations(ctx, pool, g)
	if err != nil {
		return nil, err
	}
	if own != nil {
		// Die Takttrassen der eigenen Taktfahrt (auch der weiteren Zugläufe) sind kein Hindernis
		booked = withoutReservations(booked, ownSlotIDs(ctx, pool, *own))
	}
	var run *store.Run
	lost, lostName := 0, "" // Güter, die der neue Zuglauf nicht mehr ans Ziel bringt
	err = inTx(ctx, pool, func(tx pgx.Tx) error {
		if route == nil {
			return msg.New("err.routeNotFound")
		}
		if route.Status != "ok" {
			return msg.New("err.routeReview", "problem", route.Problem)
		}
		v, err := ownVehicle(ctx, tx, p.ID, vehicleID)
		if err != nil {
			return err
		}
		if err := vehicleReady(v); err != nil {
			return err
		}
		train, parts, err := coupledTrain(ctx, tx, g, p, v, attach, fixed != nil || res != nil)
		if err != nil {
			return err
		}
		start := g.NodeAt(route.Route, 0)
		// Umlauf (fester Weg bzw. Takttrasse): auch von einem nahen Bahnsteig, den der Umlauf mit einer
		// Verbindungsfahrt erreicht; von Hand nur am selben Ort.
		if here := placeOf(g, *v.Location); here != g.PlaceOf(start) &&
			!((fixed != nil || res != nil) && atPlace(g, *v.Location, g.PlaceOf(start))) {
			return msg.New("err.wrongStart", "name", v.Name, "place", v.LocationName)
		}
		factors, err := playerFeeFactors(ctx, tx, p)
		if err != nil {
			return err
		}
		// Gleiswahl („beliebiges Gleis“), Schiebefahrt ab dem Start und Buchung
		var t tracked
		rt := route.Route
		if res != nil || fixed != nil {
			// Umlauf: der beim Speichern geplante Weg (Gleise gewählt, Wartezeiten) bzw. genau die
			// reservierte Takttrasse – zur Laufzeit wird nichts mehr probiert.
			if res != nil {
				rt = res.Route
			} else {
				rt = *fixed
				if here, ok := g.FindStop(*v.Location); ok && slices.Contains(rt.AnyTrack, 0) {
					for _, tv := range g.TrackVariants(rt, 0) { // Start auf beliebigem Gleis: wo er steht
						if tv.Node == here {
							rt = tv.Route
						}
					}
				}
			}
			train.PushStart = startPush(ctx, tx, g, v, train, rt)
			train.Flipped = startFlip(ctx, tx, g, v, train, rt) // Wendezug: Steuerwagen vorn?
			var b game.Booking
			var fee game.Fee
			// Takttrassen, die erst nach ihm durch sein Startgleis können, halten ihn nicht auf
			b, fee, err = plan(g, rt, train, withoutReservationsBehindStart(g, rt, train, booked, gameNow()), factors.Total)
			t = tracked{route: rt, train: train, booking: b, fee: fee}
		} else {
			t, err = planTracks(ctx, tx, g, v, train, rt, booked, factors.Total, preferEnd)
		}
		if err != nil {
			return msg.Of(err)
		}
		train, booking, fee, rr := t.train, t.booking, t.fee, t.route
		prof := booking.Profile
		profJSON, _ := json.Marshal(prof)
		last := rr.Halts[len(rr.Halts)-1]
		endNode := g.NodeAt(rr, last)
		endRef, _ := g.HaltRefAt(endNode)
		names := make([]string, len(route.Halts))
		for i, h := range route.Halts {
			names[i] = h.Name
		}
		// Halte mit festem Gleis, an denen der Zug wegen eines Konflikts auf ein anderes ausweicht (Ansehen,
		// Anzeige „Gl. 3 statt 2“)
		changed, countedHalts := g.TrackChanges(route.Route, rr)
		var haltTracks []string
		for _, i := range changed {
			if haltTracks == nil {
				haltTracks = make([]string, len(rr.Halts))
			}
			want, got := g.StopAt(g.NodeAt(route.Route, route.Route.Halts[i])), g.StopAt(g.NodeAt(rr, rr.Halts[i]))
			if want != nil && got != nil && want.TrackRef != "" && got.TrackRef != "" {
				haltTracks[i] = got.TrackRef + "|" + want.TrackRef // Anzeige im Frontend
			} else {
				haltTracks[i] = "|"
			}
		}
		// Muss der Zug auf eine freie Trasse warten, fährt er später ab.
		now := time.Now().Add(time.Duration(booking.Delay / game.GameSpeed * float64(time.Second)))
		realDuration := time.Duration(math.Ceil(prof.Duration/game.GameSpeed)) * time.Second
		vehicleName := v.Name
		for _, part := range parts {
			vehicleName += " + " + part.Name
		}
		run = &store.Run{
			VehicleID: v.ID, PlayerID: p.ID, PlayerName: p.Name, VehicleName: vehicleName, VehicleType: v.Type,
			Composition: train.IDs(),
			RouteID:     &route.ID, RouteName: route.Name, Route: rr, HaltNames: names, HaltTracks: haltTracks,
			Profile: profJSON, NetworkVersion: g.Version, DepartedAt: now, ArrivesAt: now.Add(realDuration),
			EndStop: endRef, EndName: g.StopAt(endNode).Name,
			Fee: fee.Total, Capacity: train.Capacity(), HaltKeys: haltKeys(g, rr),
			Waits: booking.Waits, CargoCap: train.CargoCapacity(),
			PushStart: train.PushStart,
		}
		// Güter aus dem vorigen Zuglauf (Umlauf): weiter, wenn ihr Ziel noch auf dem Weg liegt
		vs := append([]*store.Vehicle{v}, parts...)
		if run.StartCargo, lost, err = carriedCargo(ctx, tx, vs, run.HaltKeys, ahead, run.CargoCap, len(parts) > 0); err != nil {
			return err
		}
		lostName = v.Name
		if len(parts) == 0 {
			run.CargoAhead = ahead
		}
		run.PaxAhead = paxAhead
		// Verschleiß: Ob und wo der Zug liegen bleibt, wird jetzt verdeckt ausgewürfelt – beim
		// Flügelzug für jeden Zugteil nach seinem Zustand; der erste Ausfall hält den ganzen Zug an.
		rng := rand.New(rand.NewPCG(uint64(time.Now().UnixNano()), uint64(v.ID)))
		for i, part := range append([]*store.Vehicle{v}, parts...) {
			partTrain := train
			if len(parts) > 0 {
				if partTrain, err = trainOf(part); err != nil {
					return msg.New("err.named", "name", part.Name, "reason", err)
				}
			}
			if d, ok := game.DrawBreakdown(part.Condition, prof.Length, partTrain.MileageFactor(), rng); ok && (run.BreakdownD == nil || d < *run.BreakdownD) {
				run.BreakdownD = &d
				run.BreakdownVehicle = nil
				if i > 0 {
					run.BreakdownVehicle = &part.ID
				}
			}
			wear := prof.Length / 1000 * partTrain.WearPerKm()
			if err := store.SetCondition(ctx, tx, part.ID, math.Max(0, part.Condition-wear)); err != nil {
				return err
			}
			if i > 0 {
				run.Attached = append(run.Attached, part.ID)
				if err := store.SetVehicleLocation(ctx, tx, part.ID, nil, ""); err != nil {
					return err
				}
			}
		}
		if err := store.InsertRun(ctx, tx, run); err != nil {
			return err
		}
		if _, err := matchCharter(ctx, tx, run, train, prof); err != nil { // Sonderzug-Auftrag?
			return err
		}
		if res != nil {
			if err := store.SetReservationStatus(ctx, tx, res.ID, "used", &run.ID); err != nil {
				return err
			}
		}
		// Historischer Zug: Betriebszuschlag (Kohle, Wasser, Personal) in Höhe der Trassengebühr; zählt in
		// der Statistik zu den Gebühren des Zuglaufs und als historische Fahrt (Ansehen).
		surcharge := train.HistoricSurchargeOf(fee.Total)
		st := store.RouteStat{PlayerID: p.ID, RouteID: route.ID, Hour: statHour(now), RouteName: route.Name, Runs: 1,
			Fees: fee.Total + surcharge, DelayS: booking.TotalWait()}
		if train.Starter() {
			st.StarterRuns = 1
		}
		if train.Historic() {
			st.HistoricRuns = 1
		}
		st.TrackChanges, st.Halts = len(changed), countedHalts
		if err := store.AddRouteStat(ctx, tx, st); err != nil {
			return err
		}
		if err := charge(ctx, tx, p.ID, fee.Total, "fee", msg.New("lg.fee", "name", route.Name), &run.ID); err != nil {
			return err
		}
		if surcharge > 0 {
			if err := charge(ctx, tx, p.ID, surcharge, "historic", msg.New("lg.historic", "name", route.Name), &run.ID); err != nil {
				return err
			}
		}
		if res != nil {
			if err := store.AddScheduleStat(ctx, tx, store.ScheduleStat{ScheduleID: res.ScheduleID, PlayerID: p.ID, Hour: statHour(now),
				ScheduleFinance: store.ScheduleFinance{Runs: 1, Fees: fee.Total, Surcharge: surcharge}}); err != nil {
				return err
			}
		}
		if err := bookRunInfra(ctx, tx, g, rr, train, p.ID, fee.Total, route.Name, now); err != nil {
			return err
		}
		return store.SetVehicleLocation(ctx, tx, v.ID, nil, "")
	})
	if tc := tickCacheOf(ctx); err == nil && tc != nil && tc.runs != nil && tc.version == g.Version {
		tc.runs = slices.Clip(append(tc.runs, runOccupations(g, run)...)) // die neue Fahrt belegt ab jetzt
	}
	if err == nil && lost > 0 && own != nil {
		_ = store.LogSchedule(ctx, pool, own.sched, msg.New("slog.cargoLost", "name", lostName, "n", lost), false)
	}
	return run, err
}

// arrivalState: Wie steht der Zug da? Ankunftsrichtung und ob er geschoben ankam (Lok hinten) –
// aus seiner letzten Fahrt. ok = false: unbekannt (noch keine Fahrt, Netz neu importiert, Zug
// seitdem versetzt) – dann gilt „Lok vorn“.
func arrivalState(ctx context.Context, db store.Querier, g *network.Graph, v *store.Vehicle, train game.Train) (network.Step, bool, bool) {
	arrival, endPush, _, ok := lastRunEnd(ctx, db, g, v, train)
	if !ok {
		return network.Step{}, false, false
	}
	if node, found := g.FindStop(*v.Location); !found || node != g.Exit(arrival) {
		return network.Step{}, false, false
	}
	return arrival, endPush, true
}

// lastRunEnd: Wie endete die letzte Fahrt des Zuges? Ankunftsschritt, geschoben (Lok hinten) und
// umgedreht (Führerstand an beiden Enden, Steuerwagen vorn). ok = false: unbekannt.
func lastRunEnd(ctx context.Context, db store.Querier, g *network.Graph, v *store.Vehicle, train game.Train) (arrival network.Step, endPush, endFlip, ok bool) {
	r, push, flip, version, found, err := store.LastRunOf(ctx, db, v.ID)
	if err != nil || !found || version != g.Version || len(r.Halts) == 0 || v.Location == nil {
		return network.Step{}, false, false, false
	}
	last := r.Halts[len(r.Halts)-1]
	if last < 1 || last > len(r.Steps) {
		return network.Step{}, false, false, false
	}
	train.PushStart, train.Flipped = push, flip
	revs, err := train.Check(g, r)
	if err != nil {
		return network.Step{}, false, false, false
	}
	return r.Steps[last-1], train.EndPushing(revs), train.EndFlipped(revs), true
}

// startFlip: Beginnt ein Zug mit Führerstand an beiden Enden umgedreht (Steuerwagen vorn)? Wie er
// die letzte Fahrt beendet hat – und noch einmal umgedreht, wenn er im selben Bahnhof in die
// Gegenrichtung abfährt (auch von einem anderen Gleis). Nur für die Darstellung.
func startFlip(ctx context.Context, db store.Querier, g *network.Graph, v *store.Vehicle, train game.Train, r network.Route) bool {
	if !train.CabBothEnds() || len(r.Steps) == 0 || startsAtHandover(g, r) {
		return false
	}
	arrival, _, endFlip, ok := lastRunEnd(ctx, db, g, v, train)
	if !ok {
		return false
	}
	if g.PlaceOf(g.Exit(arrival)) != g.PlaceOf(g.Entry(r.Steps[0])) {
		return endFlip // anderswo weiter (z. B. über die Abstellung): bleibt, wie er ankam
	}
	ax, ay := heading(g, arrival, true)
	dx, dy := heading(g, r.Steps[0], false)
	return endFlip != (ax*dx+ay*dy < 0) // Gegenrichtung: gewendet
}

// startsAtHandover: An Übergabebahnhöfen beginnen Zugläufe stets vorwärts – Lok vorn, nicht umgedreht
// (der Zug kommt aus dem Ausland; siehe handoverSeconds).
func startsAtHandover(g *network.Graph, r network.Route) bool {
	return len(r.Steps) > 0 && g.StationAt(g.NodeAt(r, 0)).IsHandover()
}

// heading: Fahrtrichtung (Vektor, Ost/Nord) am Ende bzw. am Anfang eines Schritts.
func heading(g *network.Graph, s network.Step, atEnd bool) (float64, float64) {
	c := g.Paths[s.Path].Coords
	if len(c) < 2 {
		return 0, 0
	}
	a, b := c[0], c[1] // Anfang in Pfadrichtung
	if atEnd == (s.Dir > 0) {
		a, b = c[len(c)-2], c[len(c)-1] // Ende in Pfadrichtung
	}
	if s.Dir < 0 {
		a, b = b, a
	}
	k := math.Cos(a[1] * math.Pi / 180)
	return (b[0] - a[0]) * k, b[1] - a[1]
}

// startPush: Beginnt der Zuglauf geschoben? Kam der Zug geschoben an und fährt weiter in dieselbe
// Richtung, schiebt er weiter; wendet er am Start, zieht er (oder schiebt, wenn er gezogen kam und
// nicht umsetzen kann – game.Train.Turn).
func startPush(ctx context.Context, db store.Querier, g *network.Graph, v *store.Vehicle, train game.Train, r network.Route) bool {
	if startsAtHandover(g, r) {
		return false
	}
	arrival, endPush, ok := arrivalState(ctx, db, g, v, train)
	if !ok || len(r.Steps) == 0 || g.Entry(r.Steps[0]) != g.Exit(arrival) {
		return false
	}
	if first := r.Steps[0]; first.Path == arrival.Path && first.Dir == -arrival.Dir {
		rev, err := train.Turn(g, g.Exit(arrival), endPush, nil)
		return err == nil && rev.PushAfter
	}
	return endPush
}

// tracked: Zuglauf mit gewählten Gleisen, dazu Zug (Schiebefahrt ab Start), Buchung und Gebühr.
type tracked struct {
	route   network.Route
	train   game.Train
	booking game.Booking
	fee     game.Fee
}

// preferEndBonus: So viel früher (Spielsekunden) zählt die Ankunft auf dem Gleis, auf dem der
// nächste Zuglauf des Umlaufs beginnt – dort wendet der Zug ohne Umweg über die Abstellung.
const preferEndBonus = 600.0

// planTracks: Gleiswahl beim Losschicken (network.TrackVariants, pickTracks).
//   - Start: das Gleis, auf dem der Zug steht („Gleis egal“).
//   - Übrige Halte und Durchfahrten (vom letzten zurück, damit die früheren Positionen gelten): bei
//     „Gleis egal“ die Variante mit der frühesten Ankunft, bei festem Gleis nur bei einem Konflikt mit
//     mindestens fixedSwitchGain Gewinn; preferEnd (Knoten, 0 = keiner) bekommt am Ziel preferEndBonus.
func planTracks(ctx context.Context, db store.Querier, g *network.Graph, v *store.Vehicle, train game.Train,
	r network.Route, booked []game.Occupation, feeFactor float64, preferEnd int64) (tracked, error) {
	if v.Location != nil {
		if here, ok := g.FindStop(*v.Location); ok {
			for _, tv := range g.TrackVariants(r, 0) {
				if tv.Node == here {
					r = tv.Route
				}
			}
		}
	}
	train.PushStart = startPush(ctx, db, g, v, train, r) // z. B. aus einem Anschlussgleis
	train.Flipped = startFlip(ctx, db, g, v, train, r)   // Wendezug: Steuerwagen vorn?
	try := func(r network.Route) (tracked, float64, float64, error) {
		b, fee, err := plan(g, r, train, booked, feeFactor)
		return tracked{route: r, train: train, booking: b, fee: fee}, b.Delay + b.Profile.Duration, b.TotalWait(), err
	}
	if len(r.Halts) == 0 {
		cur, _, _, err := try(r)
		return cur, err
	}
	last := r.Halts[len(r.Halts)-1]
	_, cur, err := pickTracks(g, r, switchOpts{
		freeAlways: true,
		bonus: func(sp network.SwitchPos, node int64) float64 {
			if sp.Halt && sp.Pos == last && preferEnd != 0 && node == preferEnd {
				return preferEndBonus
			}
			return 0
		},
	}, try)
	return cur, err
}

// offWireJSON: unbegrenzte Reichweite als -1 (JSON kennt kein Unendlich).
func offWireJSON(km float64) float64 {
	if math.IsInf(km, 1) {
		return -1
	}
	return km
}

// ConflictPositions: wo die Buchung auf andere Züge wartet (pickTracks probiert nur dort).
func (t tracked) ConflictPositions() []float64 { return t.booking.Conflicts }

// runStatus: schlanker Stand einer laufenden Fahrt; bei einer Störung mit Preis fürs Entstören.
type runStatus struct {
	store.RunStatus
	FixPrice int64 `json:"fix_price,omitempty"`
}

// viewerID: angemeldeter Spieler der Anfrage, 0 für Zuschauer.
func viewerID(r *http.Request, pool *pgxpool.Pool) int {
	if p, err := currentPlayer(r, pool); err == nil {
		return p.ID
	}
	return 0
}

// ownStatus: Einnahmen nur bei den Fahrten des Betrachters (0: bei keiner). Ändert list.
func ownStatus(list []runStatus, viewer int) []runStatus {
	for i := range list {
		if list[i].PlayerID != viewer || viewer == 0 {
			list[i].Revenue = 0
		}
	}
	return list
}

// runStatusList: Stand aller laufenden Fahrten samt Einnahmen – für /api/runs/status und den
// Push-Kanal (events.go), die beide die fremden Einnahmen entfernen (ownStatus).
func runStatusList(ctx context.Context, db store.Querier) ([]runStatus, error) {
	list, err := store.ListRunStatus(ctx, db)
	if err != nil {
		return nil, err
	}
	res := make([]runStatus, 0, len(list))
	for _, s := range list {
		o := runStatus{RunStatus: s}
		o.OnBoard = round1(s.OnBoard)
		if s.BrokenSince != nil {
			o.FixPrice = game.FixPrice(s.Composition)
		}
		res = append(res, o)
	}
	return res, nil
}
