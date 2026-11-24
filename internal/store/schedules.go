package store

import (
	"context"
	"encoding/json"
	"time"

	"trainsimulator/internal/game"
)

// ── Freischaltungen ──────────────────────────────────────────────────────────

// LoadProgress: beförderte Fahrgäste und gekaufte Freischaltungen eines Spielers.
func LoadProgress(ctx context.Context, db Querier, playerID int) (game.Progress, error) {
	p := game.Progress{Bought: map[string]bool{}}
	if err := db.QueryRow(ctx, `SELECT coalesce(sum(passengers), 0) FROM game.run WHERE player_id = $1`, playerID).
		Scan(&p.Passengers); err != nil {
		return p, err
	}
	rows, err := db.Query(ctx, `SELECT unlock_id FROM game.unlock WHERE player_id = $1`, playerID)
	if err != nil {
		return p, err
	}
	defer rows.Close()
	for rows.Next() {
		var id string
		if err := rows.Scan(&id); err != nil {
			return p, err
		}
		p.Bought[id] = true
	}
	return p, rows.Err()
}

func InsertUnlock(ctx context.Context, db Querier, playerID int, unlockID string) error {
	_, err := db.Exec(ctx, `INSERT INTO game.unlock (player_id, unlock_id) VALUES ($1, $2) ON CONFLICT DO NOTHING`,
		playerID, unlockID)
	return err
}

// PlayersWith: Spieler, die eine Freischaltung gekauft haben.
func PlayersWith(ctx context.Context, db Querier, unlockID string) ([]int, error) {
	rows, err := db.Query(ctx, `SELECT player_id FROM game.unlock WHERE unlock_id = $1`, unlockID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []int
	for rows.Next() {
		var id int
		if err := rows.Scan(&id); err != nil {
			return nil, err
		}
		out = append(out, id)
	}
	return out, rows.Err()
}

// ── Takt (Umläufe) ───────────────────────────────────────────────────────────

type Schedule struct {
	ID          int                `json:"id"`
	PlayerID    int                `json:"-"`
	Name        string             `json:"name"`
	Routes      []int              `json:"routes"`
	IntervalMin int                `json:"interval_min"`
	OffsetMin   int                `json:"offset_min"`
	Active      bool               `json:"active"`
	HourFrom    int                `json:"hour_from"` // Betriebszeit ab (Stunde, Spielzeit)
	HourTo      int                `json:"hour_to"`   // bis (ausschließlich); über Mitternacht, wenn kleiner als HourFrom
	Days        int                `json:"days"`      // Wochentage, Bit 0 = Montag
	LastSlot    *int64             `json:"-"`
	Vehicles    []ScheduleVehicle  `json:"vehicles"`
	Log         []ScheduleLogEntry `json:"log"`
}

type ScheduleVehicle struct {
	VehicleID int `json:"vehicle_id"`
	NextIndex int `json:"next_index"`
}

type ScheduleLogEntry struct {
	At   time.Time `json:"at"`
	Text string    `json:"text"`
	OK   bool      `json:"ok"`
}

func InsertSchedule(ctx context.Context, db Querier, s *Schedule) error {
	routes, _ := json.Marshal(s.Routes)
	if err := db.QueryRow(ctx, `
		INSERT INTO game.schedule (player_id, name, routes, interval_min, offset_min, active, last_slot, hour_from, hour_to, days)
		VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10) RETURNING id`,
		s.PlayerID, s.Name, routes, s.IntervalMin, s.OffsetMin, s.Active, s.LastSlot, s.HourFrom, s.HourTo, s.Days).Scan(&s.ID); err != nil {
		return err
	}
	for _, v := range s.Vehicles {
		if _, err := db.Exec(ctx, `INSERT INTO game.schedule_vehicle (schedule_id, vehicle_id, next_index) VALUES ($1,$2,$3)`,
			s.ID, v.VehicleID, v.NextIndex); err != nil {
			return err
		}
	}
	return nil
}

// ListSchedules: Umläufe eines Spielers (playerID 0 = alle aktiven), mit Fahrzeugen und
// den letzten Protokolleinträgen.
func ListSchedules(ctx context.Context, db Querier, playerID int) ([]*Schedule, error) {
	rows, err := db.Query(ctx, `
		SELECT id, player_id, name, routes, interval_min, offset_min, active, last_slot, hour_from, hour_to, days
		FROM game.schedule WHERE ($1 = 0 AND active) OR player_id = $1 ORDER BY id`, playerID)
	if err != nil {
		return nil, err
	}
	var out []*Schedule
	byID := map[int]*Schedule{}
	for rows.Next() {
		s := &Schedule{Vehicles: []ScheduleVehicle{}, Log: []ScheduleLogEntry{}}
		var routes []byte
		if err := rows.Scan(&s.ID, &s.PlayerID, &s.Name, &routes, &s.IntervalMin, &s.OffsetMin, &s.Active, &s.LastSlot, &s.HourFrom, &s.HourTo, &s.Days); err != nil {
			rows.Close()
			return nil, err
		}
		if err := json.Unmarshal(routes, &s.Routes); err != nil {
			rows.Close()
			return nil, err
		}
		out = append(out, s)
		byID[s.ID] = s
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return nil, err
	}
	rows, err = db.Query(ctx, `SELECT schedule_id, vehicle_id, next_index FROM game.schedule_vehicle ORDER BY vehicle_id`)
	if err != nil {
		return nil, err
	}
	for rows.Next() {
		var sid int
		var v ScheduleVehicle
		if err := rows.Scan(&sid, &v.VehicleID, &v.NextIndex); err != nil {
			rows.Close()
			return nil, err
		}
		if s := byID[sid]; s != nil {
			s.Vehicles = append(s.Vehicles, v)
		}
	}
	rows.Close()
	if playerID == 0 {
		return out, rows.Err()
	}
	rows, err = db.Query(ctx, `
		SELECT schedule_id, at, text, ok FROM (
		  SELECT l.*, row_number() OVER (PARTITION BY l.schedule_id ORDER BY l.id DESC) AS n
		  FROM game.schedule_log l JOIN game.schedule s ON s.id = l.schedule_id WHERE s.player_id = $1) t
		WHERE n <= 8 ORDER BY id DESC`, playerID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var sid int
		var e ScheduleLogEntry
		if err := rows.Scan(&sid, &e.At, &e.Text, &e.OK); err != nil {
			return nil, err
		}
		if s := byID[sid]; s != nil {
			s.Log = append(s.Log, e)
		}
	}
	return out, rows.Err()
}

func SetScheduleSlot(ctx context.Context, db Querier, id int, slot int64) error {
	_, err := db.Exec(ctx, `UPDATE game.schedule SET last_slot = $2 WHERE id = $1`, id, slot)
	return err
}

func SetScheduleActive(ctx context.Context, db Querier, id, playerID int, active bool, slot *int64) (bool, error) {
	tag, err := db.Exec(ctx, `UPDATE game.schedule SET active = $3, last_slot = coalesce($4, last_slot) WHERE id = $1 AND player_id = $2`,
		id, playerID, active, slot)
	return tag.RowsAffected() > 0, err
}

func SetNextIndex(ctx context.Context, db Querier, scheduleID, vehicleID, next int) error {
	_, err := db.Exec(ctx, `UPDATE game.schedule_vehicle SET next_index = $3 WHERE schedule_id = $1 AND vehicle_id = $2`,
		scheduleID, vehicleID, next)
	return err
}

func DeleteSchedule(ctx context.Context, db Querier, id, playerID int) (bool, error) {
	tag, err := db.Exec(ctx, `DELETE FROM game.schedule WHERE id = $1 AND player_id = $2`, id, playerID)
	return tag.RowsAffected() > 0, err
}

// ScheduleOf: Umlauf, in dem ein Fahrzeug fährt (0 = keiner).
func ScheduleOf(ctx context.Context, db Querier, vehicleID int) (int, string, error) {
	var id int
	var name string
	err := db.QueryRow(ctx, `
		SELECT s.id, s.name FROM game.schedule_vehicle v JOIN game.schedule s ON s.id = v.schedule_id
		WHERE v.vehicle_id = $1`, vehicleID).Scan(&id, &name)
	if err != nil {
		return 0, "", nil //nolint:nilerr // kein Umlauf
	}
	return id, name, nil
}

func LogSchedule(ctx context.Context, db Querier, scheduleID int, text string, ok bool) error {
	_, err := db.Exec(ctx, `INSERT INTO game.schedule_log (schedule_id, text, ok) VALUES ($1,$2,$3)`, scheduleID, text, ok)
	return err
}

// UpdateSchedule übernimmt Änderungen an einem Umlauf. Fahrzeuge, die bleiben, behalten ihren
// Stand im Umlauf; neue beginnen beim ersten Zuglauf, entfernte werden herausgenommen.
func UpdateSchedule(ctx context.Context, db Querier, s *Schedule) (bool, error) {
	routes, _ := json.Marshal(s.Routes)
	tag, err := db.Exec(ctx, `
		UPDATE game.schedule SET name = $3, routes = $4, interval_min = $5, offset_min = $6, last_slot = $7,
		       hour_from = $8, hour_to = $9, days = $10
		WHERE id = $1 AND player_id = $2`,
		s.ID, s.PlayerID, s.Name, routes, s.IntervalMin, s.OffsetMin, s.LastSlot, s.HourFrom, s.HourTo, s.Days)
	if err != nil || tag.RowsAffected() == 0 {
		return false, err
	}
	ids := make([]int, len(s.Vehicles))
	for i, v := range s.Vehicles {
		ids[i] = v.VehicleID
	}
	if _, err := db.Exec(ctx, `DELETE FROM game.schedule_vehicle WHERE schedule_id = $1 AND NOT (vehicle_id = ANY($2))`, s.ID, ids); err != nil {
		return false, err
	}
	for _, id := range ids {
		if _, err := db.Exec(ctx, `
			INSERT INTO game.schedule_vehicle (schedule_id, vehicle_id, next_index) VALUES ($1, $2, 0)
			ON CONFLICT (schedule_id, vehicle_id) DO UPDATE SET next_index = least(game.schedule_vehicle.next_index, $3)`,
			s.ID, id, len(s.Routes)-1); err != nil {
			return false, err
		}
	}
	return true, nil
}
