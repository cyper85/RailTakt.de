package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"math/rand/v2"
	"net/http"
	"os"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"trainsimulator/internal/freight"
	"trainsimulator/internal/game"
	"trainsimulator/internal/network"
	"trainsimulator/internal/store"
	"trainsimulator/internal/traffic"
)

// Spieler werden vorerst nur über einen Namen angemeldet. Der Browser schickt die
// Spieler-ID im Header X-Player mit – ohne Passwort, also nur für die Entwicklung.

func currentPlayer(r *http.Request, pool *pgxpool.Pool) (*store.Player, error) {
	id, err := strconv.Atoi(r.Header.Get("X-Player"))
	if err != nil {
		return nil, store.ErrNotFound
	}
	return store.GetPlayer(r.Context(), pool, id)
}

func requirePlayer(w http.ResponseWriter, r *http.Request, pool *pgxpool.Pool) (*store.Player, bool) {
	p, err := currentPlayer(r, pool)
	if err != nil {
		writeJSON(w, http.StatusUnauthorized, map[string]string{"error": "nicht angemeldet"})
		return nil, false
	}
	return p, true
}

func decode(w http.ResponseWriter, r *http.Request, v any) bool {
	if err := json.NewDecoder(r.Body).Decode(v); err != nil {
		clientError(w, "ungültiges JSON: "+err.Error())
		return false
	}
	return true
}

// inTx führt fn in einer Transaktion aus. Gibt fn einen Fehler zurück, wird alles
// zurückgerollt – z. B. wird dann auch kein Kontingent verbraucht.
func inTx(ctx context.Context, pool *pgxpool.Pool, fn func(tx pgx.Tx) error) error {
	tx, err := pool.Begin(ctx)
	if err != nil {
		return err
	}
	defer tx.Rollback(ctx)
	if err := fn(tx); err != nil {
		return err
	}
	return tx.Commit(ctx)
}

// userError ist ein Fehler, der dem Spieler angezeigt wird (HTTP 400).
type userError struct{ msg string }

func (e userError) Error() string { return e.msg }

func userErr(format string, args ...any) error { return userError{fmt.Sprintf(format, args...)} }

func writeErr(w http.ResponseWriter, err error) {
	var ue userError
	if errors.As(err, &ue) {
		clientError(w, ue.msg)
		return
	}
	serverError(w, err)
}

// money formatiert Cent als Euro für Meldungen.
func money(c int64) string {
	s := strconv.FormatFloat(float64(c)/100, 'f', 2, 64)
	return strings.Replace(s, ".", ",", 1) + " €"
}

// charge bucht eine Ausgabe; reicht das Geld nicht, gibt es eine verständliche Meldung.
func charge(ctx context.Context, tx pgx.Tx, playerID int, amount int64, kind, text string, runID *int) error {
	if amount == 0 {
		return nil
	}
	err := store.Book(ctx, tx, playerID, -amount, kind, text, runID)
	if errors.Is(err, store.ErrNoMoney) {
		return userErr("Nicht genug Geld: %s kostet %s", text, money(amount))
	}
	return err
}

func registerFleetAPI(mux *http.ServeMux, pool *pgxpool.Pool, cache *graphCache, econ *economy) {
	devMode := os.Getenv("DEV_MODE") == "1"

	mux.HandleFunc("POST /api/login", func(w http.ResponseWriter, r *http.Request) {
		var req struct {
			Name string `json:"name"`
		}
		if !decode(w, r, &req) {
			return
		}
		name := strings.TrimSpace(req.Name)
		if name == "" || len(name) > 40 {
			clientError(w, "Name fehlt oder ist zu lang")
			return
		}
		p, err := store.LoginPlayer(r.Context(), pool, name)
		if err != nil {
			serverError(w, err)
			return
		}
		writeJSON(w, http.StatusOK, p)
	})

	// Fahrzeugkatalog und Vorlagen für die Zugbildung.
	mux.HandleFunc("GET /api/units", func(w http.ResponseWriter, r *http.Request) {
		writeJSON(w, http.StatusOK, map[string]any{
			"units": game.UnitTypes, "presets": game.Presets, "game_speed": game.GameSpeed, "goods": freight.Goods,
			"resale_share": game.ResaleShare,
		})
	})

	// Alles, was der Spieler über sich wissen muss: Konto, Basen, Fahrzeuge.
	mux.HandleFunc("GET /api/me", func(w http.ResponseWriter, r *http.Request) {
		p, ok := requirePlayer(w, r, pool)
		if !ok {
			return
		}
		if err := store.SettleRuns(r.Context(), pool); err != nil {
			serverError(w, err)
			return
		}
		g, err := cache.get(r.Context())
		if err != nil {
			serverError(w, err)
			return
		}
		bases, err := store.ListBases(r.Context(), pool, p.ID)
		if err != nil {
			serverError(w, err)
			return
		}
		vehicles, err := store.ListVehicles(r.Context(), pool, p.ID)
		if err != nil {
			serverError(w, err)
			return
		}
		// Für die Anzeige: Ort (Bahnhof bzw. Bahnhofsbereich) je Fahrzeug und Basis.
		type placed struct {
			*store.Vehicle
			Place  string    `json:"place,omitempty"`
			AtBase bool      `json:"at_base"`
			Spec   trainSpec `json:"spec"`
			Value  int64     `json:"value"` // Verkaufserlös (Cent)
			// Werkstatt: Preis und Dauer einer Reparatur bzw. Wartung
			RepairPrice   int64   `json:"repair_price"`
			RepairMinutes float64 `json:"repair_minutes"`
			Schedule      string  `json:"schedule,omitempty"` // Umlauf, in dem der Zug fährt
		}
		basePlaces := map[string]string{} // Ort → Verkehrsart
		type baseOut struct {
			*store.Base
			Place     string `json:"place,omitempty"`
			StopNode  int64  `json:"stop_node,omitempty"` // Knoten der Halteposition im aktuellen Netz (für die Karte)
			SlotPrice int64  `json:"slot_price"`
		}
		outBases := []baseOut{}
		for _, b := range bases {
			place := placeOf(g, b.Stop)
			basePlaces[place+"|"+b.Mode] = b.Mode
			node, _ := g.FindStop(b.Stop)
			outBases = append(outBases, baseOut{b, place, node, game.SlotPrice(b.SizeClass, b.Mode)})
		}
		outVehicles := []placed{}
		for _, v := range vehicles {
			pv := placed{Vehicle: v}
			train, err := trainOf(v)
			if err == nil {
				pv.Composition = train.IDs()
				pv.Spec = specOf(train)
				pv.Value = game.ResaleValue(train.IDs())
				pv.RepairPrice = game.RepairPrice(train.IDs(), v.Condition, v.Broken)
				pv.RepairMinutes = game.RepairDuration(train, v.Condition, v.Broken).Minutes()
			}
			if v.Location != nil {
				pv.Place = placeOf(g, *v.Location)
				if err == nil {
					_, pv.AtBase = basePlaces[pv.Place+"|"+train.Mode()]
				}
			}
			outVehicles = append(outVehicles, pv)
		}
		prog, err := store.LoadProgress(r.Context(), pool, p.ID)
		if err != nil {
			serverError(w, err)
			return
		}
		unlocked := []string{}
		for _, u := range game.Unlocks {
			if prog.Has(u.ID) {
				unlocked = append(unlocked, u.ID)
			}
		}
		// Umlauf je Fahrzeug (für die Anzeige)
		schedules, err := store.ListSchedules(r.Context(), pool, p.ID)
		if err != nil {
			serverError(w, err)
			return
		}
		inSchedule := map[int]string{}
		for _, s := range schedules {
			for _, sv := range s.Vehicles {
				inSchedule[sv.VehicleID] = s.Name
			}
		}
		for i := range outVehicles {
			outVehicles[i].Schedule = inSchedule[outVehicles[i].ID]
		}
		sat, _ := playerSatisfaction(r.Context(), pool, p, time.Now())
		writeJSON(w, http.StatusOK, map[string]any{
			"player": p, "bases": outBases, "vehicles": outVehicles,
			"game_speed": game.GameSpeed, "game_time": gameNow(), "dev_mode": devMode,
			"satisfaction": map[string]any{"score": sat.Score, "factor": sat.Factor, "no_data": sat.NoData},
			"price_factor": priceFactor(r.Context(), pool),
			"progress":     map[string]any{"passengers": math.Floor(prog.Passengers), "unlocked": unlocked},
		})
	})

	// Kontoauszug: die letzten Buchungen.
	mux.HandleFunc("GET /api/ledger", func(w http.ResponseWriter, r *http.Request) {
		p, ok := requirePlayer(w, r, pool)
		if !ok {
			return
		}
		entries, err := store.ListLedger(r.Context(), pool, p.ID, 100)
		if err != nil {
			serverError(w, err)
			return
		}
		writeJSON(w, http.StatusOK, entries)
	})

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
		if info, ok := econ.cargo.InfoAt(st.Key, gameNow()); ok { // Übergabepunkt bzw. Umschlagplatz
			out["freight"] = info
		}
		if p, err := currentPlayer(r, pool); err == nil {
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
		g, err := cache.get(r.Context())
		if err != nil {
			serverError(w, err)
			return
		}
		totals := econ.engine.WaitingTotals(gameNow(), 1)
		type out struct {
			Name string  `json:"name"`
			Lon  float64 `json:"lon"`
			Lat  float64 `json:"lat"`
			N    float64 `json:"n"`
		}
		res := []out{}
		seen := map[int]bool{}
		for _, s := range g.Stops {
			st := g.Stations[s.Station]
			if st == nil || seen[st.ID] {
				continue
			}
			if n, ok := totals[st.Key]; ok {
				seen[st.ID] = true
				res = append(res, out{st.Name, s.Lon, s.Lat, math.Round(n)})
			}
		}
		writeJSON(w, http.StatusOK, res)
	})

	// Fahrgäste einer Fahrt nach Ziel.
	mux.HandleFunc("GET /api/runs/{id}/load", func(w http.ResponseWriter, r *http.Request) {
		id, _ := strconv.Atoi(r.PathValue("id"))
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

	// Basis gründen: an der Station einer Halteposition, Verkehrsart nach dem Gleis dort.
	// Die erste Basis an einer kleinen Station (Klasse 6–7) ist kostenlos.
	mux.HandleFunc("POST /api/bases", func(w http.ResponseWriter, r *http.Request) {
		p, ok := requirePlayer(w, r, pool)
		if !ok {
			return
		}
		var req struct {
			StopNode int64 `json:"stop_node"`
		}
		if !decode(w, r, &req) {
			return
		}
		g, err := cache.get(r.Context())
		if err != nil {
			serverError(w, err)
			return
		}
		stop := g.StopAt(req.StopNode)
		if stop == nil {
			clientError(w, "keine Halteposition")
			return
		}
		if g.StationAt(req.StopNode).Freight() {
			clientError(w, "An einer Ladestelle kann man keine Basis gründen – nur an Bahnhöfen und Haltestellen")
			return
		}
		class := 7
		if st := g.StationAt(req.StopNode); st != nil {
			class = st.Class
		}
		railway, gauge := g.RailwayAt(req.StopNode)
		if network.GaugeClass(gauge) == network.GaugeField {
			clientError(w, "Feldbahnen (unter 700 mm Spurweite) sind im Spiel nicht befahrbar")
			return
		}
		ref, _ := g.HaltRefAt(req.StopNode)
		base := &store.Base{PlayerID: p.ID, Mode: game.ModeOfRailway(railway), StationName: stop.Name, Stop: ref, Gauge: gauge,
			Slots: game.StartSlots, SizeClass: class}
		err = inTx(r.Context(), pool, func(tx pgx.Tx) error {
			existing, err := store.ListBases(r.Context(), tx, p.ID)
			if err != nil {
				return err
			}
			place := g.PlaceOf(req.StopNode)
			for _, b := range existing {
				if b.Mode == base.Mode && placeOf(g, b.Stop) == place {
					return userErr("Hier gibt es schon eine Basis für diese Verkehrsart")
				}
			}
			price := game.BasePrice(class, base.Mode)
			if len(existing) == 0 {
				if class < game.StartBaseClass {
					return userErr("Die erste Basis muss an einem kleinen Bahnhof oder einer kleinen Haltestelle liegen "+
						"(Klasse %d oder kleiner) – %s hat Klasse %d", game.StartBaseClass, stop.Name, class)
				}
				price = 0
			}
			if err := store.InsertBase(r.Context(), tx, base); err != nil {
				return err
			}
			if len(existing) == 0 {
				// Die erste Basis kommt mit einem Einsteigerzug ihrer Verkehrsart.
				if preset, ok := game.StarterPreset(base.Mode, base.Gauge); ok {
					train, err := buildTrain(preset.Units, base)
					if err != nil {
						return err
					}
					stop := base.Stop
					name := preset.Name
					if i := strings.Index(name, " ("); i > 0 {
						name = name[:i]
					}
					v := &store.Vehicle{PlayerID: p.ID, Type: "train", Name: name + " 1", Gauge: train.Gauge,
						Composition: train.IDs(), Location: &stop, LocationName: base.StationName, HomeBase: &base.ID, Condition: 1}
					if err := store.InsertVehicle(r.Context(), tx, v); err != nil {
						return err
					}
				}
			}
			return charge(r.Context(), tx, p.ID, price, "base", "Basis "+stop.Name, nil)
		})
		if err != nil {
			writeErr(w, err)
			return
		}
		writeJSON(w, http.StatusCreated, base)
	})

	// Basis vergrößern: ein Stellplatz mehr.
	mux.HandleFunc("POST /api/bases/{id}/slots", func(w http.ResponseWriter, r *http.Request) {
		p, ok := requirePlayer(w, r, pool)
		if !ok {
			return
		}
		baseID, _ := strconv.Atoi(r.PathValue("id"))
		err := inTx(r.Context(), pool, func(tx pgx.Tx) error {
			base, err := findBase(r.Context(), tx, p.ID, baseID)
			if err != nil {
				return err
			}
			if err := store.AddSlot(r.Context(), tx, base.ID); err != nil {
				return err
			}
			return charge(r.Context(), tx, p.ID, game.SlotPrice(base.SizeClass, base.Mode), "slot",
				"Stellplatz in "+base.StationName, nil)
		})
		if err != nil {
			writeErr(w, err)
			return
		}
		w.WriteHeader(http.StatusNoContent)
	})

	// Neuen Zug an einer Basis kaufen – aus einer Vorlage oder einer eigenen Zusammenstellung.
	// Der Zug belegt einen Stellplatz der Basis.
	mux.HandleFunc("POST /api/bases/{id}/vehicles", func(w http.ResponseWriter, r *http.Request) {
		p, ok := requirePlayer(w, r, pool)
		if !ok {
			return
		}
		var req struct {
			Preset string   `json:"preset"`
			Units  []string `json:"units"`
		}
		if !decode(w, r, &req) {
			return
		}
		baseID, _ := strconv.Atoi(r.PathValue("id"))
		name := ""
		if req.Preset != "" {
			preset, ok := game.PresetByID(req.Preset)
			if !ok {
				clientError(w, "unbekannte Vorlage")
				return
			}
			req.Units, name = preset.Units, preset.Name
			if i := strings.Index(name, " ("); i > 0 {
				name = name[:i]
			}
		}
		var vehicle *store.Vehicle
		err := inTx(r.Context(), pool, func(tx pgx.Tx) error {
			base, err := findBase(r.Context(), tx, p.ID, baseID)
			if err != nil {
				return err
			}
			if base.Used >= base.Slots {
				return userErr("Alle %d Stellplätze in %s sind belegt – vergrößere die Basis oder verkaufe einen Zug",
					base.Slots, base.StationName)
			}
			train, err := buildTrain(req.Units, base)
			if err != nil {
				return err
			}
			if err := requireUnlocked(r.Context(), tx, p.ID, train.IDs()); err != nil {
				return err
			}
			if name == "" {
				name = game.TrainName(train.IDs())
			}
			vehicles, err := store.ListVehicles(r.Context(), tx, p.ID)
			if err != nil {
				return err
			}
			stop := base.Stop
			vehicle = &store.Vehicle{
				PlayerID: p.ID, Type: "train", Name: fmt.Sprintf("%s %d", name, len(vehicles)+1),
				Gauge: train.Gauge, Composition: train.IDs(), Location: &stop, LocationName: base.StationName,
				HomeBase: &base.ID, Condition: 1,
			}
			if err := store.InsertVehicle(r.Context(), tx, vehicle); err != nil {
				return err
			}
			price := game.Cents(math.Round(float64(game.UnitsPrice(train.IDs())) * priceFactor(r.Context(), tx))) // Ereignis: Rabatt/Aufschlag
			return charge(r.Context(), tx, p.ID, price, "vehicle", "Kauf "+vehicle.Name, nil)
		})
		if err != nil {
			writeErr(w, err)
			return
		}
		writeJSON(w, http.StatusCreated, vehicle)
	})

	// Umbauen: neue Zusammenstellung (Fahrzeuge an-/abhängen, umsortieren) – nur an einer Basis.
	// Neue Fahrzeuge kosten den Neupreis, abgehängte bringen den Verkaufserlös.
	mux.HandleFunc("PATCH /api/vehicles/{id}", func(w http.ResponseWriter, r *http.Request) {
		p, ok := requirePlayer(w, r, pool)
		if !ok {
			return
		}
		defer invalidatePlans(0) // Zugumbau: Umlaufpläne rechnen mit langsamstem Zug und größter Länge
		var req struct {
			Units []string `json:"units"`
		}
		if !decode(w, r, &req) {
			return
		}
		id, _ := strconv.Atoi(r.PathValue("id"))
		err := inTx(r.Context(), pool, func(tx pgx.Tx) error {
			v, base, err := vehicleAtBase(r.Context(), tx, cache, p.ID, id)
			if err != nil {
				return err
			}
			old, err := trainOf(v)
			if err != nil {
				return err
			}
			train, err := buildTrain(req.Units, base)
			if err != nil {
				return err
			}
			if added, _ := game.Diff(old.IDs(), train.IDs()); len(added) > 0 {
				if err := requireUnlocked(r.Context(), tx, p.ID, added); err != nil {
					return err
				}
			}
			newName := game.Renamed(v.Name, train.IDs()) // Name passt sich der neuen Zusammenstellung an
			if err := store.UpdateComposition(r.Context(), tx, v.ID, train.IDs(), train.Gauge, newName); err != nil {
				return err
			}
			cost := game.RebuildCost(old.IDs(), train.IDs())
			if cost < 0 {
				return store.Book(r.Context(), tx, p.ID, -cost, "rebuild", "Umbau "+v.Name+" → "+newName+" (Fahrzeuge verkauft)", nil)
			}
			cost = game.Cents(math.Round(float64(cost) * priceFactor(r.Context(), tx)))
			return charge(r.Context(), tx, p.ID, cost, "rebuild", "Umbau "+v.Name+" → "+newName, nil)
		})
		if err != nil {
			writeErr(w, err)
			return
		}
		w.WriteHeader(http.StatusNoContent)
	})

	// Verkaufen – nur an einer Basis. Bringt den Verkaufserlös und gibt den Stellplatz frei.
	mux.HandleFunc("DELETE /api/vehicles/{id}", func(w http.ResponseWriter, r *http.Request) {
		p, ok := requirePlayer(w, r, pool)
		if !ok {
			return
		}
		defer invalidatePlans(0)
		id, _ := strconv.Atoi(r.PathValue("id"))
		err := inTx(r.Context(), pool, func(tx pgx.Tx) error {
			v, _, err := vehicleAtBase(r.Context(), tx, cache, p.ID, id)
			if err != nil {
				return err
			}
			train, err := trainOf(v)
			if err != nil {
				return err
			}
			if err := store.DeleteVehicle(r.Context(), tx, v.ID); err != nil {
				return err
			}
			return store.Book(r.Context(), tx, p.ID, game.ResaleValue(train.IDs()), "sale", "Verkauf "+v.Name, nil)
		})
		if err != nil {
			writeErr(w, err)
			return
		}
		w.WriteHeader(http.StatusNoContent)
	})

	// Kostenvoranschlag: Trassengebühr und Fahrzeit für alle Zugläufe, die das Fahrzeug von
	// seinem Standort aus fahren könnte.
	mux.HandleFunc("GET /api/vehicles/{id}/quotes", func(w http.ResponseWriter, r *http.Request) {
		p, ok := requirePlayer(w, r, pool)
		if !ok {
			return
		}
		id, _ := strconv.Atoi(r.PathValue("id"))
		v, err := store.GetVehicle(r.Context(), pool, id)
		if err != nil || v.PlayerID != p.ID {
			http.NotFound(w, r)
			return
		}
		g, routes, err := loadRoutes(r.Context(), pool, cache, p.ID)
		if err != nil {
			serverError(w, err)
			return
		}
		type quoteOut struct {
			RouteID  int      `json:"route_id"`
			Fee      game.Fee `json:"fee"`
			Duration float64  `json:"duration"` // Spielsekunden (mit Wartezeiten)
			Delay    float64  `json:"delay"`    // spätere Abfahrt (Spielsekunden)
			Wait     float64  `json:"wait"`     // Wartezeit unterwegs (Spielsekunden)
			Error    string   `json:"error,omitempty"`
		}
		out := []quoteOut{}
		train, err := trainOf(v)
		if v.Location == nil || err != nil {
			writeJSON(w, http.StatusOK, out)
			return
		}
		here := placeOf(g, *v.Location)
		booked, err := bookedOccupations(r.Context(), pool, g)
		if err != nil {
			serverError(w, err)
			return
		}
		factors, err := playerFeeFactors(r.Context(), pool, p)
		if err != nil {
			serverError(w, err)
			return
		}
		for _, rec := range routes {
			if rec.Status != "ok" || rec.StartPlace != here {
				continue
			}
			q := quoteOut{RouteID: rec.ID}
			if t, err := planTracks(r.Context(), pool, g, v, train, rec.Route, booked, factors.Total, 0); err != nil {
				q.Error = err.Error()
			} else {
				b := t.booking
				q.Fee, q.Duration, q.Delay, q.Wait = t.fee, b.Profile.Duration, b.Delay, b.TotalWait()-b.Delay
			}
			out = append(out, q)
		}
		writeJSON(w, http.StatusOK, out)
	})

	// Losschicken: Fahrzeug fährt jetzt auf einem gespeicherten Zuglauf los. Die
	// Trassengebühr wird vorher bezahlt.
	mux.HandleFunc("POST /api/runs", func(w http.ResponseWriter, r *http.Request) {
		p, ok := requirePlayer(w, r, pool)
		if !ok {
			return
		}
		var req struct {
			VehicleID int `json:"vehicle_id"`
			RouteID   int `json:"route_id"`
		}
		if !decode(w, r, &req) {
			return
		}
		if sid, name, _ := store.ScheduleOf(r.Context(), pool, req.VehicleID); sid != 0 {
			clientError(w, "Der Zug fährt im Umlauf „"+name+"“ – erst dort herausnehmen")
			return
		}
		bookMu.Lock()
		defer bookMu.Unlock()
		run, err := dispatchRun(r.Context(), pool, cache, p, req.VehicleID, req.RouteID, 0, nil, nil, nil)
		if err != nil {
			writeErr(w, err)
			return
		}
		writeJSON(w, http.StatusCreated, run)
	})

	// Alle laufenden Fahrten aller Spieler – für die Live-Karte.
	mux.HandleFunc("GET /api/runs", func(w http.ResponseWriter, r *http.Request) {
		if err := store.SettleRuns(r.Context(), pool); err != nil {
			serverError(w, err)
			return
		}
		runs, err := store.ListActiveRuns(r.Context(), pool)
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
		out := []*store.Run{}
		for _, run := range runs {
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
		list, err := store.ListRunStatus(r.Context(), pool)
		if err != nil {
			serverError(w, err)
			return
		}
		type out struct {
			store.RunStatus
			FixPrice int64 `json:"fix_price,omitempty"`
		}
		res := make([]out, 0, len(list))
		for _, s := range list {
			o := out{RunStatus: s}
			o.OnBoard = round1(s.OnBoard)
			if s.BrokenSince != nil {
				o.FixPrice = game.FixPrice(s.Composition)
			}
			res = append(res, o)
		}
		writeJSON(w, http.StatusOK, res)
	})

	// Entstören: Der liegengebliebene Zug fährt gegen Bezahlung sofort weiter.
	mux.HandleFunc("POST /api/runs/{id}/fix", func(w http.ResponseWriter, r *http.Request) {
		p, ok := requirePlayer(w, r, pool)
		if !ok {
			return
		}
		id, _ := strconv.Atoi(r.PathValue("id"))
		bookMu.Lock()
		defer bookMu.Unlock()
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
			clientError(w, "Hier gibt es nichts zu entstören")
			return
		}
		comp := run.Composition
		if len(comp) == 0 {
			comp = game.LegacyComposition(run.VehicleType)
		}
		err = inTx(r.Context(), pool, func(tx pgx.Tx) error {
			return charge(r.Context(), tx, p.ID, game.FixPrice(comp), "repair", "Entstören "+run.VehicleName, &run.ID)
		})
		if err != nil {
			writeErr(w, err)
			return
		}
		if err := econ.fixRun(r.Context(), id); err != nil {
			serverError(w, err)
			return
		}
		w.WriteHeader(http.StatusNoContent)
	})

	// Werkstatt: Reparatur (nach Ausfall) oder Wartung – nur an einer Basis, dauert eine Weile.
	mux.HandleFunc("POST /api/vehicles/{id}/repair", func(w http.ResponseWriter, r *http.Request) {
		p, ok := requirePlayer(w, r, pool)
		if !ok {
			return
		}
		id, _ := strconv.Atoi(r.PathValue("id"))
		var until time.Time
		err := inTx(r.Context(), pool, func(tx pgx.Tx) error {
			v, _, err := vehicleAtBase(r.Context(), tx, cache, p.ID, id)
			if err != nil {
				return err
			}
			if v.RepairUntil != nil && v.RepairUntil.After(time.Now()) {
				return userErr("%s ist schon in der Werkstatt", v.Name)
			}
			if !v.Broken && v.Condition >= 0.999 {
				return userErr("%s ist in einwandfreiem Zustand", v.Name)
			}
			train, err := trainOf(v)
			if err != nil {
				return err
			}
			until = time.Now().Add(game.RepairDuration(train, v.Condition, v.Broken))
			if err := store.Repair(r.Context(), tx, v.ID, until); err != nil {
				return err
			}
			kind := "Wartung "
			if v.Broken {
				kind = "Reparatur "
			}
			return charge(r.Context(), tx, p.ID, game.RepairPrice(train.IDs(), v.Condition, v.Broken), "repair", kind+v.Name, nil)
		})
		if err != nil {
			writeErr(w, err)
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{"repair_until": until})
	})

	// Entwicklerfunktion: Wartezeiten aller laufenden Fahrten zurücknehmen und neu planen
	// (falls nach einer Störung etwas hängen geblieben ist).
	mux.HandleFunc("POST /api/dev/replan", func(w http.ResponseWriter, r *http.Request) {
		if !devMode {
			http.NotFound(w, r)
			return
		}
		if err := econ.relaxAndReplan(r.Context()); err != nil {
			serverError(w, err)
			return
		}
		w.WriteHeader(http.StatusNoContent)
	})

	// Entwicklerfunktion: Geld aufs Konto.
	mux.HandleFunc("POST /api/dev/grant", func(w http.ResponseWriter, r *http.Request) {
		if !devMode {
			http.NotFound(w, r)
			return
		}
		p, ok := requirePlayer(w, r, pool)
		if !ok {
			return
		}
		var req struct {
			Euro int64 `json:"euro"`
		}
		if !decode(w, r, &req) {
			return
		}
		if err := store.Book(r.Context(), pool, p.ID, max(req.Euro, 0)*100, "dev", "Entwicklung: Gutschrift", nil); err != nil {
			serverError(w, err)
			return
		}
		w.WriteHeader(http.StatusNoContent)
	})
}

// bookMu: Buchungen nacheinander – sonst könnten zwei gleichzeitige Abfahrten dieselbe
// freie Trasse bekommen.
var bookMu sync.Mutex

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

// bookedOccupations: Belegungen aller laufenden Fahrten und reservierten Takttrassen auf dem aktuellen Netz.
func bookedOccupations(ctx context.Context, db store.Querier, g *network.Graph) ([]game.Occupation, error) {
	runs, err := store.ListActiveRuns(ctx, db)
	if err != nil {
		return nil, err
	}
	var out []game.Occupation
	for _, run := range runs {
		if run.NetworkVersion != g.Version {
			continue
		}
		comp := run.Composition
		if len(comp) == 0 {
			comp = game.LegacyComposition(run.VehicleType)
		}
		train, err := game.NewTrain(comp, "")
		if err != nil {
			continue
		}
		var prof game.Profile
		if err := json.Unmarshal(run.Profile, &prof); err != nil {
			continue
		}
		out = append(out, game.Occupy(g, run.Route, prof, train.Length(), game.GameTime(run.DepartedAt),
			train.Mode() == game.ModeTram, run.ID)...)
	}
	// Takttrassen (Reservierungen) sind ebenfalls belegt
	reserved, err := reservedOccupations(ctx, db, g)
	return append(out, reserved...), err
}

// placeOf liefert den Ort (Bahnhof bzw. Bahnhofsbereich) einer gespeicherten Halteposition.
func placeOf(g *network.Graph, h network.HaltRef) string {
	node, ok := g.FindStop(h)
	if !ok {
		return "unbekannt:" + h.Name
	}
	return g.PlaceOf(node)
}

func findBase(ctx context.Context, db store.Querier, playerID, baseID int) (*store.Base, error) {
	bases, err := store.ListBases(ctx, db, playerID)
	if err != nil {
		return nil, err
	}
	for _, b := range bases {
		if b.ID == baseID {
			return b, nil
		}
	}
	return nil, userErr("Basis nicht gefunden")
}

// vehicleAtBase prüft, dass das Fahrzeug dem Spieler gehört und an einer seiner Basen
// derselben Verkehrsart steht.
func vehicleAtBase(ctx context.Context, tx pgx.Tx, cache *graphCache, playerID, vehicleID int) (*store.Vehicle, *store.Base, error) {
	v, err := store.GetVehicle(ctx, tx, vehicleID)
	if err != nil || v.PlayerID != playerID {
		return nil, nil, userErr("Fahrzeug nicht gefunden")
	}
	if v.Location == nil {
		return nil, nil, userErr("%s ist gerade unterwegs", v.Name)
	}
	g, err := cache.get(ctx)
	if err != nil {
		return nil, nil, err
	}
	train, err := trainOf(v)
	if err != nil {
		return nil, nil, err
	}
	bases, err := store.ListBases(ctx, tx, playerID)
	if err != nil {
		return nil, nil, err
	}
	here := placeOf(g, *v.Location)
	for _, b := range bases {
		if b.Mode == train.Mode() && placeOf(g, b.Stop) == here {
			return v, b, nil
		}
	}
	return nil, nil, userErr("Das geht nur an einer Basis – %s steht in %s", v.Name, v.LocationName)
}

// trainOf liefert den Zug eines Fahrzeugs. Ältere Fahrzeuge ohne Zusammenstellung
// bekommen die ihres früheren Zugtyps.
func trainOf(v *store.Vehicle) (game.Train, error) {
	ids := v.Composition
	if len(ids) == 0 {
		ids = game.LegacyComposition(v.Type)
	}
	return game.NewTrain(ids, v.Gauge)
}

// buildTrain bildet einen Zug an einer Basis: Verkehrsart und Spurklasse müssen passen. Die Spurweite
// ist fest (Eisenbahn, historische Schmalspurfahrzeuge) oder die der Basis (bei mehreren die erste).
func buildTrain(ids []string, base *store.Base) (game.Train, error) {
	gauge := base.Gauge
	if i := strings.IndexByte(gauge, ';'); i >= 0 {
		gauge = gauge[:i]
	}
	train, err := game.NewTrain(ids, gauge)
	if err != nil {
		return game.Train{}, userError{err.Error()}
	}
	if train.Mode() != base.Mode {
		return game.Train{}, userErr("Diese Fahrzeuge passen nicht zu einer %s-Basis", modeLabel[base.Mode])
	}
	if !network.GaugesCompatible(train.Gauge, base.Gauge) {
		return game.Train{}, userErr("Der Zug fährt auf %s, die Basis liegt an %s",
			network.GaugeClassNames[network.GaugeClass(train.Gauge)], network.GaugeClassNames[network.GaugeClass(base.Gauge)])
	}
	return train, nil
}

var modeLabel = map[string]string{game.ModeRail: "Eisenbahn", game.ModeTram: "Straßenbahn", game.ModeNarrowGauge: "Schmalspur"}

// trainSpec sind die abgeleiteten Werte eines Zuges für die Anzeige.
type trainSpec struct {
	Summary       string   `json:"summary"`
	LengthM       float64  `json:"length_m"`
	MassT         float64  `json:"mass_t"`
	PowerKW       float64  `json:"power_kw"`
	VmaxKmh       float64  `json:"vmax_kmh"`
	Seats         int      `json:"seats"`
	Capacity      int      `json:"capacity"`
	Price         int64    `json:"price"`
	CabBothEnds   bool     `json:"cab_both_ends"`
	NeedsCatenary bool     `json:"needs_catenary"`
	OffWireKm     float64  `json:"off_wire_km"`   // Akku-Reichweite ohne Fahrdraht (-1 = unbegrenzt)
	PowerSystems  []string `json:"power_systems"` // Stromsysteme aus dem Fahrdraht (dc, ac)
	Mode          string   `json:"mode"`
}

func specOf(t game.Train) trainSpec {
	return trainSpec{
		Summary: t.Summary(), LengthM: t.Length(), MassT: t.MassT(), PowerKW: t.PowerKW(), VmaxKmh: t.VmaxKmh(),
		Seats: t.Seats(), Capacity: t.Capacity(), Price: game.UnitsPrice(t.IDs()), CabBothEnds: t.CabBothEnds(), NeedsCatenary: t.NeedsCatenary(), OffWireKm: offWireJSON(t.OffWireKm()), PowerSystems: nonNilSlice(t.PowerSystems()), Mode: t.Mode(),
	}
}

// dispatchRun schickt ein Fahrzeug auf einem Zuglauf los: prüfen, Trasse buchen, Gebühr
// bezahlen, Störung auswürfeln. Der Aufrufer hält bookMu.
func dispatchRun(ctx context.Context, pool *pgxpool.Pool, cache *graphCache, p *store.Player, vehicleID, routeID int, preferEnd int64, fixed *network.Route, res *store.Reservation, own *slotRef) (*store.Run, error) {
	if err := store.SettleRuns(ctx, pool); err != nil {
		return nil, err
	}
	g, routes, err := loadRoutes(ctx, pool, cache, p.ID)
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
	err = inTx(ctx, pool, func(tx pgx.Tx) error {
		if route == nil {
			return userErr("Zuglauf nicht gefunden")
		}
		if route.Status != "ok" {
			return userErr("Zuglauf muss erst geprüft werden: %s", route.Problem)
		}
		v, err := store.GetVehicle(ctx, tx, vehicleID)
		if err != nil || v.PlayerID != p.ID {
			return userErr("Fahrzeug nicht gefunden")
		}
		if v.Location == nil {
			return userErr("%s ist gerade unterwegs", v.Name)
		}
		if v.Broken {
			return userErr("%s ist defekt und muss erst an einer Basis repariert werden", v.Name)
		}
		if v.RepairUntil != nil && v.RepairUntil.After(time.Now()) {
			return userErr("%s ist noch %.0f min in der Werkstatt", v.Name, math.Ceil(time.Until(*v.RepairUntil).Minutes()))
		}
		train, err := trainOf(v)
		if err != nil {
			return userErr("%s: %v", v.Name, err)
		}
		start := g.NodeAt(route.Route, 0)
		if placeOf(g, *v.Location) != g.PlaceOf(start) {
			return userErr("%s steht in %s – der Zuglauf beginnt woanders", v.Name, v.LocationName)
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
			b, fee, err = plan(g, rt, train, booked, factors.Total)
			t = tracked{route: rt, train: train, booking: b, fee: fee}
		} else {
			t, err = planTracks(ctx, tx, g, v, train, rt, booked, factors.Total, preferEnd)
		}
		if err != nil {
			return userError{err.Error()}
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
		// Muss der Zug auf eine freie Trasse warten, fährt er später ab.
		now := time.Now().Add(time.Duration(booking.Delay / game.GameSpeed * float64(time.Second)))
		realDuration := time.Duration(math.Ceil(prof.Duration/game.GameSpeed)) * time.Second
		run = &store.Run{
			VehicleID: v.ID, PlayerID: p.ID, PlayerName: p.Name, VehicleName: v.Name, VehicleType: v.Type,
			Composition: train.IDs(),
			RouteID:     &route.ID, RouteName: route.Name, Route: rr, HaltNames: names,
			Profile: profJSON, NetworkVersion: g.Version, DepartedAt: now, ArrivesAt: now.Add(realDuration),
			EndStop: endRef, EndName: g.StopAt(endNode).Name,
			Fee: fee.Total, Capacity: train.Capacity(), HaltKeys: haltKeys(g, rr),
			Waits: booking.Waits, CargoCap: train.CargoCapacity(),
			PushStart: train.PushStart,
		}
		// Verschleiß: Ob und wo der Zug liegen bleibt, wird jetzt verdeckt ausgewürfelt.
		rng := rand.New(rand.NewPCG(uint64(time.Now().UnixNano()), uint64(v.ID)))
		if d, ok := game.DrawBreakdown(v.Condition, prof.Length, rng); ok {
			run.BreakdownD = &d
		}
		wear := prof.Length / 1000 * train.WearPerKm()
		if err := store.SetCondition(ctx, tx, v.ID, math.Max(0, v.Condition-wear)); err != nil {
			return err
		}
		if err := store.InsertRun(ctx, tx, run); err != nil {
			return err
		}
		if res != nil {
			if err := store.SetReservationStatus(ctx, tx, res.ID, "used", &run.ID); err != nil {
				return err
			}
		}
		st := store.RouteStat{PlayerID: p.ID, RouteID: route.ID, Hour: statHour(now), RouteName: route.Name, Runs: 1,
			Fees: fee.Total, DelayS: booking.TotalWait()}
		if train.Starter() {
			st.StarterRuns = 1
		}
		if err := store.AddRouteStat(ctx, tx, st); err != nil {
			return err
		}
		if err := charge(ctx, tx, p.ID, fee.Total, "fee", "Trassengebühr "+route.Name, &run.ID); err != nil {
			return err
		}
		if err := bookRunInfra(ctx, tx, g, rr, train, p.ID, fee.Total, route.Name, now); err != nil {
			return err
		}
		return store.SetVehicleLocation(ctx, tx, v.ID, nil, "")
	})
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
	if !train.CabBothEnds() || len(r.Steps) == 0 {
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

// planTracks: „beliebiges Gleis“ im Betrieb (network.TrackVariants).
//   - Start: das Gleis, auf dem der Zug steht.
//   - Übrige Halte (vom letzten zurück, damit die früheren Positionen gelten): die Variante mit der
//     frühesten Ankunft; preferEnd (Knoten, 0 = keiner) bekommt am Ziel preferEndBonus.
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
	try := func(r network.Route) (tracked, error) {
		b, fee, err := plan(g, r, train, booked, feeFactor)
		return tracked{route: r, train: train, booking: b, fee: fee}, err
	}
	cur, err := try(r)
	if len(r.Halts) == 0 {
		return cur, err
	}
	last := r.Halts[len(r.Halts)-1]
	positions := append(slices.Clone(r.AnyTrack), r.AnyPass...) // Halte und Durchfahrten mit beliebigem Gleis
	slices.Sort(positions)
	slices.Reverse(positions)
	for _, pos := range positions {
		if pos == 0 {
			continue
		}
		var best *tracked
		bestScore := 0.0
		for i, tv := range g.TrackVariants(cur.route, pos) {
			t, e := cur, err
			if i > 0 {
				t, e = try(tv.Route)
			}
			if e != nil {
				continue
			}
			score := t.booking.Delay + t.booking.Profile.Duration
			if pos == last && preferEnd != 0 && tv.Node == preferEnd {
				score -= preferEndBonus
			}
			if best == nil || score < bestScore-0.5 { // bei Gleichstand das geplante Gleis
				best, bestScore = &t, score
			}
		}
		if best != nil {
			cur, err = *best, nil
		}
	}
	return cur, err
}

// offWireJSON: unbegrenzte Reichweite als -1 (JSON kennt kein Unendlich).
func offWireJSON(km float64) float64 {
	if math.IsInf(km, 1) {
		return -1
	}
	return km
}
