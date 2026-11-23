package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"net/http"
	"os"
	"strconv"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"trainsimulator/internal/game"
	"trainsimulator/internal/network"
	"trainsimulator/internal/store"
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

func registerFleetAPI(mux *http.ServeMux, pool *pgxpool.Pool, cache *graphCache) {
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

	mux.HandleFunc("GET /api/vehicle-types", func(w http.ResponseWriter, r *http.Request) {
		writeJSON(w, http.StatusOK, map[string]any{"types": game.VehicleTypes, "game_speed": game.GameSpeed})
	})

	// Alles, was der Spieler über sich wissen muss: Kontingente, Basen, Fahrzeuge.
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
			Place  string `json:"place,omitempty"`
			AtBase bool   `json:"at_base"`
		}
		basePlaces := map[string]string{} // Ort → Verkehrsart
		type baseOut struct {
			*store.Base
			Place    string `json:"place,omitempty"`
			StopNode int64  `json:"stop_node,omitempty"` // Knoten der Halteposition im aktuellen Netz (für die Karte)
		}
		outBases := []baseOut{}
		for _, b := range bases {
			place := placeOf(g, b.Stop)
			basePlaces[place+"|"+b.Mode] = b.Mode
			node, _ := g.FindStop(b.Stop)
			outBases = append(outBases, baseOut{b, place, node})
		}
		outVehicles := []placed{}
		for _, v := range vehicles {
			pv := placed{Vehicle: v}
			if v.Location != nil {
				pv.Place = placeOf(g, *v.Location)
				if vt, ok := game.TypeByID(v.Type); ok {
					_, pv.AtBase = basePlaces[pv.Place+"|"+vt.Mode]
				}
			}
			outVehicles = append(outVehicles, pv)
		}
		writeJSON(w, http.StatusOK, map[string]any{
			"player": p, "bases": outBases, "vehicles": outVehicles,
			"game_speed": game.GameSpeed, "dev_mode": devMode,
		})
	})

	// Basis gründen: an der Station einer Halteposition, Verkehrsart nach dem Gleis dort.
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
		railway, gauge := g.RailwayAt(req.StopNode)
		ref, _ := g.HaltRefAt(req.StopNode)
		base := &store.Base{PlayerID: p.ID, Mode: game.ModeOfRailway(railway), StationName: stop.Name, Stop: ref, Gauge: gauge}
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
			if err := store.AddTokens(r.Context(), tx, p.ID, 0, -1); err != nil {
				return userErr("Keine Basis mehr verfügbar")
			}
			return store.InsertBase(r.Context(), tx, base)
		})
		if err != nil {
			writeErr(w, err)
			return
		}
		writeJSON(w, http.StatusCreated, base)
	})

	// Neues Fahrzeug an einer Basis.
	mux.HandleFunc("POST /api/bases/{id}/vehicles", func(w http.ResponseWriter, r *http.Request) {
		p, ok := requirePlayer(w, r, pool)
		if !ok {
			return
		}
		var req struct {
			Type string `json:"type"`
		}
		if !decode(w, r, &req) {
			return
		}
		baseID, _ := strconv.Atoi(r.PathValue("id"))
		vt, ok := game.TypeByID(req.Type)
		if !ok {
			clientError(w, "unbekannter Zugtyp")
			return
		}
		var vehicle *store.Vehicle
		err := inTx(r.Context(), pool, func(tx pgx.Tx) error {
			base, err := findBase(r.Context(), tx, p.ID, baseID)
			if err != nil {
				return err
			}
			if base.Mode != vt.Mode {
				return userErr("%s passt nicht zu dieser Basis", vt.Name)
			}
			if err := store.AddTokens(r.Context(), tx, p.ID, -1, 0); err != nil {
				return userErr("Kein Fahrzeug mehr verfügbar")
			}
			vehicles, err := store.ListVehicles(r.Context(), tx, p.ID)
			if err != nil {
				return err
			}
			stop := base.Stop
			vehicle = &store.Vehicle{
				PlayerID: p.ID, Type: vt.ID, Name: fmt.Sprintf("%s %d", vt.Name, len(vehicles)+1),
				Gauge: vehicleGauge(vt, base.Gauge), Location: &stop, LocationName: base.StationName,
			}
			return store.InsertVehicle(r.Context(), tx, vehicle)
		})
		if err != nil {
			writeErr(w, err)
			return
		}
		writeJSON(w, http.StatusCreated, vehicle)
	})

	// Umbauen (anderer Zugtyp derselben Verkehrsart) – nur an einer Basis.
	mux.HandleFunc("PATCH /api/vehicles/{id}", func(w http.ResponseWriter, r *http.Request) {
		p, ok := requirePlayer(w, r, pool)
		if !ok {
			return
		}
		var req struct {
			Type string `json:"type"`
		}
		if !decode(w, r, &req) {
			return
		}
		id, _ := strconv.Atoi(r.PathValue("id"))
		vt, ok := game.TypeByID(req.Type)
		if !ok {
			clientError(w, "unbekannter Zugtyp")
			return
		}
		err := inTx(r.Context(), pool, func(tx pgx.Tx) error {
			v, base, err := vehicleAtBase(r.Context(), tx, cache, p.ID, id)
			if err != nil {
				return err
			}
			if base.Mode != vt.Mode {
				return userErr("Umbau nur innerhalb derselben Verkehrsart")
			}
			return store.UpdateVehicleType(r.Context(), tx, v.ID, vt.ID, vehicleGauge(vt, base.Gauge))
		})
		if err != nil {
			writeErr(w, err)
			return
		}
		w.WriteHeader(http.StatusNoContent)
	})

	// Verkaufen – nur an einer Basis. Das Kontingent wird zurückgegeben.
	mux.HandleFunc("DELETE /api/vehicles/{id}", func(w http.ResponseWriter, r *http.Request) {
		p, ok := requirePlayer(w, r, pool)
		if !ok {
			return
		}
		id, _ := strconv.Atoi(r.PathValue("id"))
		err := inTx(r.Context(), pool, func(tx pgx.Tx) error {
			v, _, err := vehicleAtBase(r.Context(), tx, cache, p.ID, id)
			if err != nil {
				return err
			}
			if err := store.DeleteVehicle(r.Context(), tx, v.ID); err != nil {
				return err
			}
			return store.AddTokens(r.Context(), tx, p.ID, 1, 0)
		})
		if err != nil {
			writeErr(w, err)
			return
		}
		w.WriteHeader(http.StatusNoContent)
	})

	// Losschicken: Fahrzeug fährt jetzt auf einem gespeicherten Zuglauf los.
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
		if err := store.SettleRuns(r.Context(), pool); err != nil {
			serverError(w, err)
			return
		}
		g, routes, err := loadRoutes(r.Context(), pool, cache, p.ID)
		if err != nil {
			serverError(w, err)
			return
		}
		var route *store.RouteRecord
		for _, rec := range routes {
			if rec.ID == req.RouteID {
				route = rec
			}
		}
		var run *store.Run
		err = inTx(r.Context(), pool, func(tx pgx.Tx) error {
			if route == nil {
				return userErr("Zuglauf nicht gefunden")
			}
			if route.Status != "ok" {
				return userErr("Zuglauf muss erst geprüft werden: %s", route.Problem)
			}
			v, err := store.GetVehicle(r.Context(), tx, req.VehicleID)
			if err != nil || v.PlayerID != p.ID {
				return userErr("Fahrzeug nicht gefunden")
			}
			if v.Location == nil {
				return userErr("%s ist gerade unterwegs", v.Name)
			}
			vt, _ := game.TypeByID(v.Type)
			start := g.NodeAt(route.Route, 0)
			if placeOf(g, *v.Location) != g.PlaceOf(start) {
				return userErr("%s steht in %s – der Zuglauf beginnt woanders", v.Name, v.LocationName)
			}
			if err := game.CheckRoute(g, route.Route, vt, v.Gauge); err != nil {
				return userError{err.Error()}
			}
			prof := game.Compute(g, route.Route, vt)
			profJSON, _ := json.Marshal(prof)
			last := route.Route.Halts[len(route.Route.Halts)-1]
			endNode := g.NodeAt(route.Route, last)
			endRef, _ := g.HaltRefAt(endNode)
			names := make([]string, len(route.Halts))
			for i, h := range route.Halts {
				names[i] = h.Name
			}
			now := time.Now()
			realDuration := time.Duration(math.Ceil(prof.Duration/game.GameSpeed)) * time.Second
			run = &store.Run{
				VehicleID: v.ID, PlayerID: p.ID, PlayerName: p.Name, VehicleName: v.Name, VehicleType: v.Type,
				RouteID: &route.ID, RouteName: route.Name, Route: route.Route, HaltNames: names,
				Profile: profJSON, NetworkVersion: g.Version, DepartedAt: now, ArrivesAt: now.Add(realDuration),
				EndStop: endRef, EndName: g.StopAt(endNode).Name,
			}
			if err := store.InsertRun(r.Context(), tx, run); err != nil {
				return err
			}
			return store.SetVehicleLocation(r.Context(), tx, v.ID, nil, "")
		})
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
			if run.NetworkVersion == g.Version {
				out = append(out, run)
			}
		}
		writeJSON(w, http.StatusOK, map[string]any{
			"runs": out, "server_time": time.Now(), "game_speed": game.GameSpeed,
		})
	})

	// Entwicklerfunktion: Kontingente aufstocken, bis es eine Wirtschaft gibt.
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
			Vehicles int `json:"vehicles"`
			Bases    int `json:"bases"`
		}
		if !decode(w, r, &req) {
			return
		}
		if err := store.AddTokens(r.Context(), pool, p.ID, max(req.Vehicles, 0), max(req.Bases, 0)); err != nil {
			serverError(w, err)
			return
		}
		w.WriteHeader(http.StatusNoContent)
	})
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
	vt, _ := game.TypeByID(v.Type)
	bases, err := store.ListBases(ctx, tx, playerID)
	if err != nil {
		return nil, nil, err
	}
	here := placeOf(g, *v.Location)
	for _, b := range bases {
		if b.Mode == vt.Mode && placeOf(g, b.Stop) == here {
			return v, b, nil
		}
	}
	return nil, nil, userErr("Das geht nur an einer Basis – %s steht in %s", v.Name, v.LocationName)
}

// vehicleGauge: feste Spurweite des Typs, sonst die der Basis (bei mehreren die erste).
func vehicleGauge(vt game.VehicleType, baseGauge string) string {
	if vt.Gauge != "" {
		return vt.Gauge
	}
	if i := strings.IndexByte(baseGauge, ';'); i >= 0 {
		return baseGauge[:i]
	}
	return baseGauge
}
