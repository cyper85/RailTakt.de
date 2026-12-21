// Spieler: Anmelden, Fahrzeugkatalog, eigener Stand und Kontoauszug; Buchungen.

package main

import (
	"context"
	"errors"
	"fmt"
	"math"
	"net/http"
	"strconv"
	"time"
	"trainsimulator/internal/msg"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"trainsimulator/internal/freight"
	"trainsimulator/internal/game"
	"trainsimulator/internal/release"
	"trainsimulator/internal/store"
)

func registerPlayerAPI(mux *http.ServeMux, pool *pgxpool.Pool, cache *graphCache, econ *economy) {

	// Fahrzeugkatalog und Vorlagen für die Zugbildung.
	mux.HandleFunc("GET /api/units", func(w http.ResponseWriter, r *http.Request) {
		writeJSON(w, http.StatusOK, map[string]any{
			"units": game.UnitTypes, "presets": game.Presets, "game_speed": game.GameSpeed, "goods": freight.Goods,
			"resale_share": game.ResaleShare, "families": game.Families(), "parts_fee_share": game.PartsFeeShare,
		})
	})

	// Alles, was der Spieler über sich wissen muss: Konto, Basen, Fahrzeuge.
	mux.HandleFunc("GET /api/me", withPlayer(pool, func(w http.ResponseWriter, r *http.Request, p *store.Player) {
		if err := store.TouchPlayer(r.Context(), pool, p.ID); err != nil { // Besuch (ruhende Umläufe)
			serverError(w, err)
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
			RepairPrice   int64       `json:"repair_price"`
			RepairMinutes float64     `json:"repair_minutes"`
			Schedule      string      `json:"schedule,omitempty"`    // Umlauf, in dem der Zug fährt
			ScheduleID    int         `json:"schedule_id,omitempty"` // … und seine Nummer (Sprung in den Reiter Takt)
			Cargo         []cargoLine `json:"cargo,omitempty"`       // Güter für den nächsten Zuglauf im Umlauf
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
			if len(v.Cargo) > 0 {
				pv.Cargo = cargoView(econ.cargo, v.Cargo)
			}
			train, err := trainOf(v)
			if err == nil {
				pv.Composition = train.IDs()
				pv.Spec = specOf(train, p.Lang)
				pv.Value = game.ResaleValue(train.IDs())
				pv.RepairPrice = game.RepairPrice(train, v.Condition, v.Broken)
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
		inSchedule := map[int]*store.Schedule{}
		type suspendedOut struct {
			ID     int      `json:"id"`
			Name   string   `json:"name"`
			Reason string   `json:"reason"`
			Note   *msg.Msg `json:"note,omitempty"`
		}
		suspended := []suspendedOut{} // ruhende Umläufe (Hinweis beim Besuch)
		for _, s := range schedules {
			for _, sv := range s.Vehicles {
				inSchedule[sv.VehicleID] = s
			}
			if s.Suspended != "" {
				suspended = append(suspended, suspendedOut{s.ID, s.Name, s.Suspended, s.SuspendedNote})
			}
		}
		seen, err := store.SeenRelease(r.Context(), pool, p.ID)
		if err != nil {
			serverError(w, err)
			return
		}
		for i := range outVehicles {
			if s := inSchedule[outVehicles[i].ID]; s != nil {
				outVehicles[i].Schedule, outVehicles[i].ScheduleID = s.Name, s.ID
			}
		}
		conflicts, err := playerConflicts(r.Context(), pool, p.ID) // markiert sie als gezeigt: Beginn der Frist
		if err != nil {
			serverError(w, err)
			return
		}
		sat, _ := playerSatisfaction(r.Context(), pool, p, time.Now(), false)
		tut, err := store.LoadTutorial(r.Context(), pool, p.ID)
		if err != nil {
			serverError(w, err)
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{
			"player": p, "bases": outBases, "vehicles": outVehicles,
			"game_speed": game.GameSpeed, "game_time": gameNow(), "dev_mode": devMode,
			"satisfaction": map[string]any{"score": sat.Score, "factor": sat.Factor, "no_data": sat.NoData},
			"price_factor": priceFactor(r.Context(), pool),
			"progress":     map[string]any{"passengers": math.Floor(prog.Passengers), "unlocked": unlocked},
			"tutorial":     tut,
			"release":      map[string]any{"current": release.Current(), "unseen": release.Since(seen)},
			"suspended":    suspended,
			"conflicts":    conflicts,
			"world":        meWorld(),
		})
	}))

	// Kontoauszug: die letzten Buchungen.
	mux.HandleFunc("GET /api/ledger", withPlayer(pool, func(w http.ResponseWriter, r *http.Request, p *store.Player) {
		entries, err := store.ListLedger(r.Context(), pool, p.ID, 100)
		if err != nil {
			serverError(w, err)
			return
		}
		writeJSON(w, http.StatusOK, entries)
	}))
}

// money formatiert Cent als Euro für Meldungen.
// money: Betrag in Cent als „109.020,00 €“ (Tausenderpunkte, Komma).
func money(c int64) string {
	sign := ""
	if c < 0 {
		sign, c = "-", -c
	}
	e := strconv.FormatInt(c/100, 10)
	for i := len(e) - 3; i > 0; i -= 3 {
		e = e[:i] + "." + e[i:]
	}
	return fmt.Sprintf("%s%s,%02d €", sign, e, c%100)
}

// charge bucht eine Ausgabe; reicht das Geld nicht, gibt es eine verständliche Meldung.
func charge(ctx context.Context, tx pgx.Tx, playerID int, amount int64, kind string, text *msg.Msg, runID *int) error {
	if amount == 0 {
		return nil
	}
	err := store.Book(ctx, tx, playerID, -amount, kind, text, runID)
	if errors.Is(err, store.ErrNoMoney) {
		return msg.New("err.noMoney", "what", text, "price", msg.Eur(amount))
	}
	return err
}
