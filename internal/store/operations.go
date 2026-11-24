package store

import (
	"context"
	"encoding/json"
	"time"

	"trainsimulator/internal/game"
)

// UpdateRunPlan speichert einen neu geplanten Fahrtverlauf (Neuplanung, Störung, Entstören).
func UpdateRunPlan(ctx context.Context, db Querier, runID int, prof game.Profile, waits []game.Wait, arrives time.Time) error {
	p, _ := json.Marshal(prof)
	w, _ := json.Marshal(nonNil(waits))
	_, err := db.Exec(ctx, `UPDATE game.run SET profile = $2, waits = $3, arrives_at = $4 WHERE id = $1`, runID, p, w, arrives)
	return err
}

// MarkBroken: Der Zug ist liegengeblieben (die Störungsstelle ist damit verbraucht).
func MarkBroken(ctx context.Context, db Querier, runID int, since time.Time, atD float64) error {
	_, err := db.Exec(ctx, `UPDATE game.run SET broken_since = $2, broken_at_d = $3, breakdown_d = NULL WHERE id = $1`,
		runID, since, atD)
	return err
}

// MarkFixed: entstört – der Zug fährt weiter.
func MarkFixed(ctx context.Context, db Querier, runID int) error {
	_, err := db.Exec(ctx, `UPDATE game.run SET broken_since = NULL, broken_at_d = NULL WHERE id = $1`, runID)
	return err
}

// FailRun: Der liegengebliebene Zug wird abgeschleppt. Die Fahrt endet (Fahrgäste verloren),
// das Fahrzeug steht defekt an seiner Heimatbasis (ohne Basis: am Ziel der Fahrt).
func FailRun(ctx context.Context, db Querier, runID int) error {
	_, err := db.Exec(ctx, `
		WITH r AS (
		  UPDATE game.run SET status = 'failed', load = '[]',
		         halts_done = coalesce(jsonb_array_length(halt_keys), halts_done)
		  WHERE id = $1 AND status = 'running'
		  RETURNING vehicle_id, end_stop, end_name)
		UPDATE game.vehicle v SET broken = true,
		       location = coalesce((SELECT b.stop FROM game.base b WHERE b.id = v.home_base), r.end_stop),
		       location_name = coalesce((SELECT b.station_name FROM game.base b WHERE b.id = v.home_base), r.end_name)
		FROM r WHERE v.id = r.vehicle_id`, runID)
	return err
}

// SetCondition setzt den Zustand eines Fahrzeugs (Verschleiß beim Losschicken).
func SetCondition(ctx context.Context, db Querier, vehicleID int, condition float64) error {
	_, err := db.Exec(ctx, `UPDATE game.vehicle SET condition = $2 WHERE id = $1`, vehicleID, condition)
	return err
}

// Repair: Fahrzeug wird bis until repariert und ist danach wie neu.
func Repair(ctx context.Context, db Querier, vehicleID int, until time.Time) error {
	_, err := db.Exec(ctx, `UPDATE game.vehicle SET condition = 1, broken = false, repair_until = $2 WHERE id = $1`,
		vehicleID, until)
	return err
}
