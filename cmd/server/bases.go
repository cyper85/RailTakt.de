// Basen: gründen, vergrößern, Züge kaufen.

package main

import (
	"context"
	"fmt"
	"math"
	"net/http"
	"strings"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"trainsimulator/internal/game"
	"trainsimulator/internal/network"
	"trainsimulator/internal/store"
)

func registerBaseAPI(mux *http.ServeMux, pool *pgxpool.Pool, cache *graphCache, econ *economy) {

	// Basis gründen: an der Station einer Halteposition, Verkehrsart nach dem Gleis dort.
	// Die erste Basis an einer kleinen Station (Klasse 6–7) ist kostenlos.
	mux.HandleFunc("POST /api/bases", withPlayer(pool, func(w http.ResponseWriter, r *http.Request, p *store.Player) {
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
		if g.StationAt(req.StopNode).IsHandover() {
			clientError(w, "Übergabebahnhöfe liegen außerhalb des Spielgebiets – dort kann man keine Basis gründen")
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
			if base.Mode == game.ModeSubway {
				if len(existing) == 0 {
					return userErr("Die erste Basis muss an einem Bahnhof oder einer Straßenbahnhaltestelle liegen – U-Bahn-Basen kommen später dazu")
				}
				prog, err := store.LoadProgress(r.Context(), tx, p.ID)
				if err != nil {
					return err
				}
				if !prog.Has(game.UnlockSubway) {
					return userErr("Für eine Basis an einem U-Bahnhof brauchst du die Freischaltung „U-Bahn“")
				}
			}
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
	}))

	// Basis vergrößern: ein Stellplatz mehr.
	mux.HandleFunc("POST /api/bases/{id}/slots", withPlayer(pool, func(w http.ResponseWriter, r *http.Request, p *store.Player) {
		baseID := pathID(r)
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
	}))

	// Neuen Zug an einer Basis kaufen – aus einer Vorlage oder einer eigenen Zusammenstellung.
	// Der Zug belegt einen Stellplatz der Basis.
	// Was kann von dieser Basis nicht losfahren? Für den Katalog (ausgegraut mit Grund).
	mux.HandleFunc("GET /api/bases/{id}/fit", withPlayer(pool, func(w http.ResponseWriter, r *http.Request, p *store.Player) {
		base, err := findBase(r.Context(), pool, p.ID, pathID(r))
		if err != nil {
			writeErr(w, err)
			return
		}
		g, err := cache.get(r.Context())
		if err != nil {
			serverError(w, err)
			return
		}
		writeJSON(w, http.StatusOK, baseFit(g, base))
	}))

	mux.HandleFunc("POST /api/bases/{id}/vehicles", withPlayer(pool, func(w http.ResponseWriter, r *http.Request, p *store.Player) {
		var req struct {
			Preset string   `json:"preset"`
			Units  []string `json:"units"`
		}
		if !decode(w, r, &req) {
			return
		}
		baseID := pathID(r)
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
			g, err := cache.get(r.Context())
			if err != nil {
				return err
			}
			vehicle, err = buyTrain(r.Context(), tx, g, p.ID, base, req.Units, name)
			return err
		})
		if err != nil {
			writeErr(w, err)
			return
		}
		writeJSON(w, http.StatusCreated, vehicle)
	}))

	// Taktplaner Plus: einen gleichen Zug an der Heimatbasis kaufen; slot: bei voller Basis zugleich
	// einen Stellplatz. Zugeordnet wird er vom Umlauf-Formular bzw. Bildfahrplan (Speichern des Umlaufs).
	mux.HandleFunc("POST /api/vehicles/{id}/duplicate", withPlayer(pool, func(w http.ResponseWriter, r *http.Request, p *store.Player) {
		var req struct {
			Slot bool `json:"slot"`
		}
		if !decode(w, r, &req) {
			return
		}
		var vehicle *store.Vehicle
		err := inTx(r.Context(), pool, func(tx pgx.Tx) error {
			prog, err := store.LoadProgress(r.Context(), tx, p.ID)
			if err != nil {
				return err
			}
			if !prog.Has(game.UnlockPlannerPlus) {
				return userErr("Züge duplizieren gehört zur Freischaltung „Taktplaner Plus“")
			}
			src, err := ownVehicle(r.Context(), tx, p.ID, pathID(r))
			if err != nil {
				return err
			}
			if src.HomeBase == nil {
				return userErr("%s hat keine Heimatbasis", src.Name)
			}
			base, err := findBase(r.Context(), tx, p.ID, *src.HomeBase)
			if err != nil {
				return err
			}
			if base.Used >= base.Slots && req.Slot {
				if err := store.AddSlot(r.Context(), tx, base.ID); err != nil {
					return err
				}
				if err := charge(r.Context(), tx, p.ID, game.SlotPrice(base.SizeClass, base.Mode), "slot",
					"Stellplatz in "+base.StationName, nil); err != nil {
					return err
				}
				base.Slots++
			}
			g, err := cache.get(r.Context())
			if err != nil {
				return err
			}
			vehicle, err = buyTrain(r.Context(), tx, g, p.ID, base, src.Composition, baseName(src.Name))
			return err
		})
		if err != nil {
			writeErr(w, err)
			return
		}
		writeJSON(w, http.StatusCreated, vehicle)
	}))
}

// buyTrain: neuen Zug an einer Basis kaufen (belegt einen Stellplatz); name ohne laufende Nummer.
func buyTrain(ctx context.Context, tx pgx.Tx, g *network.Graph, playerID int, base *store.Base, units []string, name string) (*store.Vehicle, error) {
	if base.Used >= base.Slots {
		return nil, userErr("Alle %d Stellplätze in %s sind belegt – vergrößere die Basis oder verkaufe einen Zug",
			base.Slots, base.StationName)
	}
	train, err := buildTrain(units, base)
	if err != nil {
		return nil, err
	}
	if err := checkBaseFit(g, base, train); err != nil {
		return nil, err
	}
	if err := requireUnlocked(ctx, tx, playerID, train.IDs()); err != nil {
		return nil, err
	}
	if name == "" {
		name = game.TrainName(train.IDs())
	}
	vehicles, err := store.ListVehicles(ctx, tx, playerID)
	if err != nil {
		return nil, err
	}
	stop := base.Stop
	vehicle := &store.Vehicle{
		PlayerID: playerID, Type: "train", Name: fmt.Sprintf("%s %d", name, len(vehicles)+1),
		Gauge: train.Gauge, Composition: train.IDs(), Location: &stop, LocationName: base.StationName,
		HomeBase: &base.ID, Condition: 1,
	}
	if err := store.InsertVehicle(ctx, tx, vehicle); err != nil {
		return nil, err
	}
	price := game.Cents(math.Round(float64(game.UnitsPrice(train.IDs())) * priceFactor(ctx, tx))) // Ereignis: Rabatt/Aufschlag
	return vehicle, charge(ctx, tx, playerID, price, "vehicle", "Kauf "+vehicle.Name, nil)
}

// baseName: Zugname ohne laufende Nummer („Talent 7“ → „Talent“).
func baseName(name string) string {
	if i := strings.LastIndexByte(name, ' '); i > 0 && strings.Trim(name[i+1:], "0123456789") == "" {
		return name[:i]
	}
	return name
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
