package store

import (
	"context"
	"time"

	"trainsimulator/internal/network"
)

// Abfahrten an einer Station: Züge, die gerade fahren und dort noch halten, und reservierte
// Takttrassen der nächsten Stunden (für die Bahnhofsinfo).

// RunVia: eine fahrende Fahrt mit ihren Halten.
type RunVia struct {
	PlayerID     int
	ScheduleID   int // 0 = Fahrt ohne Umlauf
	ScheduleName string
	RouteName    string
	EndName      string
	DepartedAt   time.Time
	Keys         []string  // Station je Halt
	Deps         []float64 // Abfahrt je Halt in Spielsekunden ab Abfahrt
}

// RunsVia: fahrende Züge (aller Spieler), deren Fahrt an der Station key hält.
func RunsVia(ctx context.Context, db Querier, key string) ([]RunVia, error) {
	rows, err := db.Query(ctx, `
		SELECT r.player_id, coalesce(s.id, 0), coalesce(s.name, ''), r.route_name, r.end_name, r.departed_at, r.halt_keys,
		       (SELECT coalesce(json_agg((h->>'dep')::float8 ORDER BY i), '[]') FROM jsonb_array_elements(r.profile->'halts') WITH ORDINALITY AS t(h, i))
		FROM game.run r
		LEFT JOIN LATERAL (SELECT schedule_id FROM game.reservation res WHERE res.run_id = r.id LIMIT 1) res ON true
		LEFT JOIN game.schedule s ON s.id = res.schedule_id
		WHERE r.status = 'running' AND r.halt_keys ? $1`, key)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []RunVia
	for rows.Next() {
		var v RunVia
		var keys, deps []byte
		if err := rows.Scan(&v.PlayerID, &v.ScheduleID, &v.ScheduleName, &v.RouteName, &v.EndName, &v.DepartedAt, &keys, &deps); err != nil {
			return nil, err
		}
		if err := unmarshalAll(keys, &v.Keys, deps, &v.Deps); err != nil {
			return nil, err
		}
		out = append(out, v)
	}
	return out, rows.Err()
}

// PlannedRun: eine reservierte Takttrasse, die noch nicht abgefahren ist.
type PlannedRun struct {
	PlayerID     int
	ScheduleID   int
	ScheduleName string
	RouteName    string
	Dep          float64 // Abfahrt am ersten Halt (Spielsekunden)
	Route        network.Route
	Deps         []float64 // Abfahrt je Halt in Spielsekunden ab Abfahrt
}

// PlannedRuns: reservierte Takttrassen (aller Spieler) mit Abfahrt zwischen from und to (Spielsekunden).
func PlannedRuns(ctx context.Context, db Querier, from, to float64) ([]PlannedRun, error) {
	rows, err := db.Query(ctx, `
		SELECT res.player_id, res.schedule_id, s.name, res.route_name, res.dep, res.steps, res.halts,
		       coalesce(rt.op_halts, '[]'::jsonb),
		       (SELECT coalesce(json_agg((h->>'dep')::float8 ORDER BY i), '[]') FROM jsonb_array_elements(res.profile->'halts') WITH ORDINALITY AS t(h, i))
		FROM game.reservation res
		JOIN game.schedule s ON s.id = res.schedule_id
		LEFT JOIN game.route rt ON rt.id = res.route_id
		WHERE res.status = 'reserved' AND res.dep >= $1 AND res.dep < $2`, from, to)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []PlannedRun
	for rows.Next() {
		var v PlannedRun
		var steps, halts, ops, deps []byte
		if err := rows.Scan(&v.PlayerID, &v.ScheduleID, &v.ScheduleName, &v.RouteName, &v.Dep, &steps, &halts, &ops, &deps); err != nil {
			return nil, err
		}
		if err := unmarshalAll(steps, &v.Route.Steps, halts, &v.Route.Halts, ops, &v.Route.OpHalts, deps, &v.Deps); err != nil {
			return nil, err
		}
		out = append(out, v)
	}
	return out, rows.Err()
}
