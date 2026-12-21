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

// LastArrival: Ankunft der letzten Fahrt eines Fahrzeugs (ok = false, wenn es noch keine gab).
func LastArrival(ctx context.Context, db Querier, vehicleID int) (time.Time, bool, error) {
	var t *time.Time
	// attached @> statt $1 = ANY(attached): nur so nutzt Postgres die Indizes (run_vehicle, run_attached) –
	// sonst liest jede Abfrage die ganze Fahrtentabelle, und der Takt fragt das für jeden wartenden Zug.
	err := db.QueryRow(ctx, `SELECT max(arrives_at) FROM game.run
		WHERE (vehicle_id = $1 OR (attached <> '{}' AND attached @> ARRAY[$1]::int[])) AND status = 'arrived'`, vehicleID).Scan(&t)
	if err != nil || t == nil {
		return time.Time{}, false, err
	}
	return *t, true, nil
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
// das Fahrzeug steht defekt an seiner Heimatbasis (ohne Basis: am Ziel der Fahrt). Beim Flügelzug ist
// nur das ausgefallene Fahrzeug defekt, die anderen stehen unbeschädigt an ihrer eigenen Basis.
func FailRun(ctx context.Context, db Querier, runID int) error {
	_, err := db.Exec(ctx, `
		WITH r AS (
		  UPDATE game.run SET status = 'failed', load = '[]',
		         halts_done = coalesce(jsonb_array_length(halt_keys), halts_done)
		  WHERE id = $1 AND status = 'running'
		  RETURNING vehicle_id, attached, breakdown_vehicle, end_stop, end_name)
		UPDATE game.vehicle v SET broken = v.broken OR v.id = coalesce(r.breakdown_vehicle, r.vehicle_id),
		       location = coalesce((SELECT b.stop FROM game.base b WHERE b.id = v.home_base), r.end_stop),
		       location_name = coalesce((SELECT b.station_name FROM game.base b WHERE b.id = v.home_base), r.end_name)
		FROM r WHERE v.id = r.vehicle_id OR v.id = ANY(r.attached)`, runID)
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

// RunStatus ist der schnell veränderliche Teil einer Fahrt (für die Live-Karte).
type RunStatus struct {
	ID          int        `json:"id"`
	PlayerID    int        `json:"-"`
	OnBoard     float64    `json:"on_board"`
	Wagons      int        `json:"wagons"`            // beladene Güterwagen
	Revenue     int64      `json:"revenue,omitempty"` // nur für den Besitzer (cmd/server/runs.go ownStatus)
	BrokenSince *time.Time `json:"broken_since,omitempty"`
	ArrivesAt   time.Time  `json:"arrives_at"`
	Composition []string   `json:"-"`
}

// ListRunStatus: Besetzung, Einnahmen, Störung und Ankunft aller laufenden Fahrten.
func ListRunStatus(ctx context.Context, db Querier) ([]RunStatus, error) {
	rows, err := db.Query(ctx, `
		SELECT r.id, r.player_id, coalesce((SELECT sum((g->>'n')::float8) FROM jsonb_array_elements(r.load) g), 0),
		       coalesce((SELECT sum((g->>'n')::int) FROM jsonb_array_elements(r.cargo) g), 0),
		       r.revenue, r.broken_since, r.arrives_at, coalesce(r.composition, v.composition)
		FROM game.run r JOIN game.vehicle v ON v.id = r.vehicle_id
		WHERE r.status = 'running' AND r.arrives_at > now() ORDER BY r.id`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []RunStatus{}
	for rows.Next() {
		var s RunStatus
		var comp []byte
		if err := rows.Scan(&s.ID, &s.PlayerID, &s.OnBoard, &s.Wagons, &s.Revenue, &s.BrokenSince, &s.ArrivesAt, &comp); err != nil {
			return nil, err
		}
		if comp != nil {
			_ = json.Unmarshal(comp, &s.Composition)
		}
		out = append(out, s)
	}
	return out, rows.Err()
}

// StopRun: Ein festgefahrener Zug (Blockade mit einem anderen) wird abgeschleppt. Die Fahrt endet
// (Fahrgäste verloren), das Fahrzeug steht unbeschädigt an seiner Heimatbasis (ohne Basis: am Ziel).
func StopRun(ctx context.Context, db Querier, runID int) error {
	_, err := db.Exec(ctx, `
		WITH r AS (
		  UPDATE game.run SET status = 'failed', load = '[]',
		         halts_done = coalesce(jsonb_array_length(halt_keys), halts_done)
		  WHERE id = $1 AND status = 'running'
		  RETURNING vehicle_id, attached, end_stop, end_name)
		UPDATE game.vehicle v SET
		       location = coalesce((SELECT b.stop FROM game.base b WHERE b.id = v.home_base), r.end_stop),
		       location_name = coalesce((SELECT b.station_name FROM game.base b WHERE b.id = v.home_base), r.end_name)
		FROM r WHERE v.id = r.vehicle_id OR v.id = ANY(r.attached)`, runID)
	return err
}

// SetRepairUntil: Fahrzeug bis dahin in der Werkstatt (z. B. Umbau mit Teilen), Zustand bleibt.
func SetRepairUntil(ctx context.Context, db Querier, vehicleID int, until time.Time) error {
	_, err := db.Exec(ctx, `UPDATE game.vehicle SET repair_until = $2 WHERE id = $1`, vehicleID, until)
	return err
}
