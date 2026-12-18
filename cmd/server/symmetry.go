package main

// Symmetrieminute (Freischaltung „Symmetrieminute“): Im integralen Taktfahrplan liegen die Fahrten beider
// Richtungen spiegelbildlich zu einer Minute s: An jedem Bahnhof ist Ankunft der einen plus Abfahrt der
// anderen Richtung = 2·s (modulo Takt). Dann passen Anschlüsse in beiden Richtungen, und mehrere Takte
// lassen sich an Knoten aufeinander abstimmen. Die Minute gilt für alle Umläufe eines Spielers (Netz),
// ein Umlauf kann eine eigene haben. Das Spiel zeigt die Symmetrieachsen und die Abweichung je Bahnhof im
// Bildfahrplan und richtet einen Umlauf auf Wunsch aus (Startminute verschieben) – ein Planungswerkzeug,
// ohne Einfluss auf Fahrgäste.

import (
	"context"
	"math"
	"net/http"
	"trainsimulator/internal/msg"

	"github.com/jackc/pgx/v5/pgxpool"

	"trainsimulator/internal/game"
	"trainsimulator/internal/store"
)

// wrapHalf bringt x (modulo m) in (−m/2, m/2].
func wrapHalf(x, m float64) float64 {
	x = math.Mod(x, m)
	if x > m/2 {
		x -= m
	} else if x <= -m/2 {
		x += m
	}
	return x
}

// symmetryDeviations: je Station der Achse, die der Umlauf in beiden Richtungen bedient, die Abweichung
// von der Symmetrie (Spielsekunden; so weit müsste jede Richtung verschoben werden, positiv = zu spät).
// Gemessen an der Mitte des Aufenthalts: (m⁺ + m⁻ − 2s) mod T, halbiert. start: Abfahrt der Taktfahrt
// (modulo T), sym: Symmetriezeit (Sekunden), interval: Takt (Sekunden).
func symmetryDeviations(chain []chainItem, axisOf map[string]int, start, sym, interval float64) map[int]float64 {
	type key struct{ station, dir int }
	mid := map[key]float64{}
	for _, it := range chain {
		// Richtung des Zuglaufs auf der Achse: erste und letzte Achsenstation
		first, last := -1, -1
		for _, v := range it.visits {
			if i, ok := axisOf[v.Place]; ok {
				if first < 0 {
					first = i
				}
				last = i
			}
		}
		if first < 0 || first == last {
			continue
		}
		dir := 1
		if last < first {
			dir = -1
		}
		for _, v := range it.visits {
			i, ok := axisOf[v.Place]
			if !ok {
				continue
			}
			if _, seen := mid[key{i, dir}]; !seen {
				mid[key{i, dir}] = start + it.off + (v.A+v.B)/2
			}
		}
	}
	out := map[int]float64{}
	for k, up := range mid {
		if k.dir != 1 {
			continue
		}
		if down, ok := mid[key{k.station, -1}]; ok {
			out[k.station] = wrapHalf(up+down-2*sym, interval) / 2
		}
	}
	return out
}

// alignOffset: Startminute, mit der der Umlauf im Mittel symmetrisch liegt (ganze Minuten).
func alignOffset(offsetMin, intervalMin int, devs map[int]float64) (int, bool) {
	if len(devs) == 0 {
		return offsetMin, false
	}
	sum := 0.0
	for _, d := range devs {
		sum += d
	}
	shift := int(math.Round(sum / float64(len(devs)) / 60))
	return ((offsetMin-shift)%intervalMin + intervalMin) % intervalMin, true
}

// symMinuteOf: gültige Symmetrieminute eines Umlaufs (eigene oder die des Netzes).
func symMinuteOf(ctx context.Context, db store.Querier, s *store.Schedule) (minute int, own bool) {
	if s.SymMinute != nil {
		return *s.SymMinute, true
	}
	m, _ := store.PlayerSymMinute(ctx, db, s.PlayerID)
	return m, false
}

func requireSymmetry(ctx context.Context, db store.Querier, playerID int) error {
	prog, err := store.LoadProgress(ctx, db, playerID)
	if err != nil {
		return err
	}
	if !prog.Has(game.UnlockSymmetry) {
		u, _ := game.UnlockByID(game.UnlockSymmetry)
		return msg.New("err.needUnlockPrice", "unlock", unlockName(u.ID), "price", msg.Eur(u.Price))
	}
	return nil
}

func registerSymmetryAPI(mux *http.ServeMux, pool *pgxpool.Pool) {
	// Symmetrieminute setzen: scope "network" (alle Umläufe ohne eigene), "schedule" (nur dieser Umlauf)
	// oder "reset" (Umlauf folgt wieder dem Netz).
	mux.HandleFunc("PUT /api/schedules/{id}/symmetry", withPlayer(pool, func(w http.ResponseWriter, r *http.Request, p *store.Player) {
		if err := requireSymmetry(r.Context(), pool, p.ID); err != nil {
			writeErr(w, err)
			return
		}
		var req struct {
			Minute int    `json:"minute"`
			Scope  string `json:"scope"`
		}
		if !decode(w, r, &req) {
			return
		}
		id := pathID(r)
		if scheduleByID(r.Context(), pool, p.ID, id, nil) == nil {
			http.NotFound(w, r)
			return
		}
		m := ((req.Minute % 60) + 60) % 60
		var err error
		switch req.Scope {
		case "network":
			err = store.SetPlayerSymMinute(r.Context(), pool, p.ID, m)
		case "schedule":
			err = store.SetScheduleSymMinute(r.Context(), pool, id, p.ID, &m)
		case "reset":
			err = store.SetScheduleSymMinute(r.Context(), pool, id, p.ID, nil)
		default:
			clientError(w, msg.New("err.badScope"))
			return
		}
		if err != nil {
			serverError(w, err)
			return
		}
		w.WriteHeader(http.StatusNoContent)
	}))
}
