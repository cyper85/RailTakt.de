package store

import (
	"context"
	"encoding/json"

	"trainsimulator/internal/network"
)

// Reservation: vorab gebuchte Takttrasse – ein Zuglauf einer Taktfahrt (Ausbaustufe B).
type Reservation struct {
	ID             int
	ScheduleID     int
	PlayerID       int
	Slot           int64
	RouteIdx       int
	RouteID        int
	RouteName      string
	Dep            float64 // Abfahrt (Spielsekunden)
	Route          network.Route
	Profile        json.RawMessage
	Length         float64
	Tram           bool
	NetworkVersion string
	Fee            int64
	Status         string
	RunID          *int
}

func InsertReservation(ctx context.Context, db Querier, r *Reservation) error {
	steps, _ := json.Marshal(r.Route.Steps)
	halts, _ := json.Marshal(r.Route.Halts)
	holds, _ := json.Marshal(nonNil(r.Route.Holds))
	return db.QueryRow(ctx, `
		INSERT INTO game.reservation (schedule_id, player_id, slot, route_idx, route_id, route_name, dep, steps, halts, holds,
		                              profile, length_m, tram, network_version, fee)
		VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12,$13,$14,$15) RETURNING id`,
		r.ScheduleID, r.PlayerID, r.Slot, r.RouteIdx, r.RouteID, r.RouteName, r.Dep, steps, halts, holds,
		[]byte(r.Profile), r.Length, r.Tram, r.NetworkVersion, r.Fee).Scan(&r.ID)
}

// ListReservations: Reservierungen (scheduleID 0 = alle) – nur offene oder alle Zustände.
func ListReservations(ctx context.Context, db Querier, scheduleID int, openOnly bool) ([]*Reservation, error) {
	rows, err := db.Query(ctx, `
		SELECT id, schedule_id, player_id, slot, route_idx, route_id, route_name, dep, steps, halts, holds, profile,
		       length_m, tram, network_version, fee, status, run_id
		FROM game.reservation
		WHERE ($1 = 0 OR schedule_id = $1) AND (NOT $2 OR status = 'reserved')
		ORDER BY id`, scheduleID, openOnly)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []*Reservation
	for rows.Next() {
		r := &Reservation{}
		var steps, halts, holds []byte
		if err := rows.Scan(&r.ID, &r.ScheduleID, &r.PlayerID, &r.Slot, &r.RouteIdx, &r.RouteID, &r.RouteName, &r.Dep,
			&steps, &halts, &holds, &r.Profile, &r.Length, &r.Tram, &r.NetworkVersion, &r.Fee, &r.Status, &r.RunID); err != nil {
			return nil, err
		}
		if err := unmarshalAll(steps, &r.Route.Steps, halts, &r.Route.Halts, holds, &r.Route.Holds); err != nil {
			return nil, err
		}
		out = append(out, r)
	}
	return out, rows.Err()
}

// SetReservationStatus: verbraucht (mit Fahrt) oder verfallen.
func SetReservationStatus(ctx context.Context, db Querier, id int, status string, runID *int) error {
	_, err := db.Exec(ctx, `UPDATE game.reservation SET status = $2, run_id = $3 WHERE id = $1`, id, status, runID)
	return err
}

// ExpireReservations: offene Reservierungen, deren Abfahrt länger als die Toleranz vorbei ist, verfallen.
func ExpireReservations(ctx context.Context, db Querier, before float64) error {
	if _, err := db.Exec(ctx, `UPDATE game.reservation SET status = 'expired' WHERE status = 'reserved' AND dep < $1`, before); err != nil {
		return err
	}
	// Erledigtes nach einem Spieltag aufräumen
	_, err := db.Exec(ctx, `DELETE FROM game.reservation WHERE status <> 'reserved' AND dep < $1`, before-86400)
	return err
}

// ExpireSlot: Die Taktfahrt fällt aus – ihre offenen Reservierungen verfallen.
func ExpireSlot(ctx context.Context, db Querier, scheduleID int, slot int64) error {
	_, err := db.Exec(ctx, `UPDATE game.reservation SET status = 'expired' WHERE schedule_id = $1 AND slot = $2 AND status = 'reserved'`,
		scheduleID, slot)
	return err
}

// DeleteReservations löscht die offenen Reservierungen eines Umlaufs (Storno) und liefert sie.
func DeleteReservations(ctx context.Context, db Querier, scheduleID int) ([]*Reservation, error) {
	rows, err := db.Query(ctx, `DELETE FROM game.reservation WHERE schedule_id = $1 AND status = 'reserved'
		RETURNING id, player_id, route_id, route_name, fee`, scheduleID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []*Reservation
	for rows.Next() {
		r := &Reservation{ScheduleID: scheduleID}
		if err := rows.Scan(&r.ID, &r.PlayerID, &r.RouteID, &r.RouteName, &r.Fee); err != nil {
			return nil, err
		}
		out = append(out, r)
	}
	return out, rows.Err()
}

// SetVehicleSlot merkt sich, welche Taktfahrt ein Zug gerade fährt.
func SetVehicleSlot(ctx context.Context, db Querier, scheduleID, vehicleID int, slot *int64) error {
	_, err := db.Exec(ctx, `UPDATE game.schedule_vehicle SET slot = $3 WHERE schedule_id = $1 AND vehicle_id = $2`,
		scheduleID, vehicleID, slot)
	return err
}
