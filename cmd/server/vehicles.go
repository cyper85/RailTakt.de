// Fahrzeuge: umbauen, verkaufen, Kostenvoranschläge, Werkstatt.

package main

import (
	"context"
	"math"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"trainsimulator/internal/game"
	"trainsimulator/internal/network"
	"trainsimulator/internal/store"
)

func registerVehicleAPI(mux *http.ServeMux, pool *pgxpool.Pool, cache *graphCache, econ *economy) {

	// Umbauen: neue Zusammenstellung (Fahrzeuge an-/abhängen, umsortieren) – nur an einer Basis.
	// Neue Fahrzeuge kosten den Neupreis, abgehängte bringen den Verkaufserlös.
	mux.HandleFunc("PATCH /api/vehicles/{id}", withPlayer(pool, func(w http.ResponseWriter, r *http.Request, p *store.Player) {
		defer invalidatePlans(0) // Zugumbau: Umlaufpläne rechnen mit langsamstem Zug und größter Länge
		var req struct {
			Units []string `json:"units"`
		}
		if !decode(w, r, &req) {
			return
		}
		id := pathID(r)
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
			// Nur neue Unverträglichkeiten verhindern: Ein Zug, der hier schon vorher nicht fahren
			// konnte (gekauft vor dieser Regel), darf weiter umgebaut werden.
			if g, err := cache.get(r.Context()); err == nil && checkBaseFit(g, base, old) == nil {
				if err := checkBaseFit(g, base, train); err != nil {
					return err
				}
			}
			if added, _ := game.Diff(old.IDs(), train.IDs()); len(added) > 0 {
				if err := requireUnlocked(r.Context(), tx, p.ID, added); err != nil {
					return err
				}
			}
			// Umbau mit Teilen (Gelenkfahrzeug länger/kürzer, Endteil getauscht): nicht im Umlauf,
			// pauschale Werkstattgebühr und Werkstattzeit wie nach einem Ausfall.
			rebuilt := game.PartsRebuild(old.IDs(), train.IDs())
			if len(rebuilt) > 0 {
				if sid, sname, _ := store.ScheduleOf(r.Context(), tx, v.ID); sid != 0 {
					return userErr("%s fährt im Umlauf „%s“ – Teile umbauen geht erst, wenn der Zug dort herausgenommen ist", v.Name, sname)
				}
				if v.RepairUntil != nil && v.RepairUntil.After(time.Now()) {
					return userErr("%s ist gerade in der Werkstatt", v.Name)
				}
			}
			newName := game.Renamed(v.Name, train.IDs()) // Name passt sich der neuen Zusammenstellung an
			if err := store.UpdateComposition(r.Context(), tx, v.ID, train.IDs(), train.Gauge, newName); err != nil {
				return err
			}
			if len(rebuilt) > 0 {
				if err := charge(r.Context(), tx, p.ID, game.PartsFee(rebuilt), "rebuild", "Werkstatt: Umbau "+newName, nil); err != nil {
					return err
				}
				until := time.Now().Add(game.RepairDuration(train, 0, true))
				if err := store.SetRepairUntil(r.Context(), tx, v.ID, until); err != nil {
					return err
				}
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
	}))

	// Verkaufen – nur an einer Basis. Bringt den Verkaufserlös und gibt den Stellplatz frei.
	mux.HandleFunc("DELETE /api/vehicles/{id}", withPlayer(pool, func(w http.ResponseWriter, r *http.Request, p *store.Player) {
		defer invalidatePlans(0)
		id := pathID(r)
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
	}))

	// Kostenvoranschlag: Trassengebühr und Fahrzeit für alle Zugläufe, die das Fahrzeug von
	// seinem Standort aus fahren könnte.
	mux.HandleFunc("GET /api/vehicles/{id}/quotes", withPlayer(pool, func(w http.ResponseWriter, r *http.Request, p *store.Player) {
		id := pathID(r)
		v, err := ownVehicle(r.Context(), pool, p.ID, id)
		if err != nil {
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
		if v.Location == nil {
			writeJSON(w, http.StatusOK, out)
			return
		}
		// Flügelzug: ?attach=12,13 – angekuppelte Züge (Gebühr und Fahrzeit des ganzen Zuges)
		var attach []int
		for _, s := range strings.Split(r.URL.Query().Get("attach"), ",") {
			if s = strings.TrimSpace(s); s != "" {
				n, err := strconv.Atoi(s)
				if err != nil {
					clientError(w, "attach: Fahrzeugnummern mit Komma getrennt")
					return
				}
				attach = append(attach, n)
			}
		}
		train, _, err := coupledTrain(r.Context(), pool, g, p, v, attach, false)
		if err != nil {
			if len(attach) > 0 {
				writeErr(w, err)
				return
			}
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
	}))

	// Werkstatt: Reparatur (nach Ausfall) oder Wartung – nur an einer Basis, dauert eine Weile.
	mux.HandleFunc("POST /api/vehicles/{id}/repair", withPlayer(pool, func(w http.ResponseWriter, r *http.Request, p *store.Player) {
		id := pathID(r)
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
			return charge(r.Context(), tx, p.ID, game.RepairPrice(train, v.Condition, v.Broken), "repair", kind+v.Name, nil)
		})
		if err != nil {
			writeErr(w, err)
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{"repair_until": until})
	}))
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
	t, err := game.NewTrain(ids, v.Gauge)
	t.ETCS = etcsAllowed(v.PlayerID)
	return t, err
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

// baseTracks: Gleise an der Halteposition der Basis (leer, wenn sie im Netz nicht mehr zu finden ist).
func baseTracks(g *network.Graph, base *store.Base) []*network.Path {
	node, ok := g.FindStop(base.Stop)
	if !ok {
		return nil
	}
	return g.PathsAt(node)
}

// checkBaseFit: Kann der Zug von der Basis losfahren (Gleisart, Profil, Stromsystem)?
func checkBaseFit(g *network.Graph, base *store.Base, t game.Train) error {
	if why := game.FitAny(baseTracks(g, base), t.TrackFit); why != "" {
		return userErr("%s kann in %s nicht fahren: %s", game.TrainName(t.IDs()), base.StationName, why)
	}
	return nil
}

// baseFitJSON: Fahrzeuge und Vorlagen der Verkehrsart, die von der Basis nicht losfahren können
// (ID → Grund). Fehlt eine ID, passt sie.
type baseFitJSON struct {
	Units   map[string]string `json:"units"`
	Presets map[string]string `json:"presets"`
}

func baseFit(g *network.Graph, base *store.Base) baseFitJSON {
	out := baseFitJSON{Units: map[string]string{}, Presets: map[string]string{}}
	tracks := baseTracks(g, base)
	if len(tracks) == 0 {
		return out
	}
	for _, u := range game.UnitTypes {
		if u.Mode != base.Mode {
			continue
		}
		if why := game.FitAny(tracks, func(p *network.Path) string { return game.UnitTrackFit(u, p) }); why != "" {
			out.Units[u.ID] = why
		}
	}
	for _, p := range game.Presets {
		if p.Mode != base.Mode {
			continue
		}
		t, err := buildTrain(p.Units, base)
		if err != nil {
			continue // passt ohnehin nicht (Spurweite) – zeigt der Katalog gar nicht erst
		}
		if why := game.FitAny(tracks, t.TrackFit); why != "" {
			out.Presets[p.ID] = why
		}
	}
	return out
}

var modeLabel = map[string]string{game.ModeRail: "Eisenbahn", game.ModeTram: "Straßenbahn", game.ModeNarrowGauge: "Schmalspur", game.ModeSubway: "U-Bahn"}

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
