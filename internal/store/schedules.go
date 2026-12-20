package store

import (
	"context"
	"encoding/json"
	"time"
	"trainsimulator/internal/msg"

	"trainsimulator/internal/game"
	"trainsimulator/internal/network"
)

// ── Freischaltungen ──────────────────────────────────────────────────────────

// LoadProgress: beförderte Fahrgäste und gekaufte Freischaltungen eines Spielers.
func LoadProgress(ctx context.Context, db Querier, playerID int) (game.Progress, error) {
	p := game.Progress{Bought: map[string]bool{}}
	if err := db.QueryRow(ctx, `SELECT coalesce((SELECT sum(passengers) FROM game.run WHERE player_id = $1), 0)
		+ coalesce((SELECT passengers FROM game.player_totals WHERE player_id = $1), 0)`, playerID).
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
	ID          int            `json:"id"`
	PlayerID    int            `json:"-"`
	Name        string         `json:"name"`
	Routes      []int          `json:"routes"`
	IntervalMin int            `json:"interval_min"`
	OffsetMin   int            `json:"offset_min"`
	Active      bool           `json:"active"`
	HourFrom    int            `json:"hour_from"` // Betriebszeit ab (Stunde, Spielzeit)
	HourTo      int            `json:"hour_to"`   // bis (ausschließlich); über Mitternacht, wenn kleiner als HourFrom
	Days        int            `json:"days"`      // Wochentage, Bit 0 = Montag
	Holds       []ScheduleHold `json:"holds"`     // planmäßige Wartezeiten (Taktplanung)
	// Parts: Flügelzug – je Zeile (Zuglauf) die Zugteile, die ihn fahren (nil = gewöhnlicher Umlauf)
	Parts [][]int `json:"parts,omitempty"`
	// SymMinute: eigene Symmetrieminute (nil = die des Netzes, siehe PlayerSymMinute)
	SymMinute *int   `json:"sym_minute,omitempty"`
	LastSlot  *int64 `json:"-"`
	// Suspended: vom Spiel deaktiviert (ruhender Umlauf, siehe SuspendSchedule) – SuspendInactive oder
	// SuspendNetwork, leer = nicht; SuspendedNote: Grund für den Spieler.
	Suspended     string   `json:"suspended,omitempty"`
	SuspendedNote *msg.Msg `json:"suspended_note,omitempty"`
	// ChangedAt: letzte Änderung durch den Spieler (sonst Anlegen) – bei einem Trassenkonflikt muss der
	// jüngere Umlauf weichen (cmd/server/conflicts.go)
	ChangedAt time.Time          `json:"-"`
	Vehicles  []ScheduleVehicle  `json:"vehicles"`
	Log       []ScheduleLogEntry `json:"log"`
}

type ScheduleVehicle struct {
	VehicleID int    `json:"vehicle_id"`
	Part      int    `json:"part"` // Zugteil (Flügelzug), sonst 0
	NextIndex int    `json:"next_index"`
	Slot      *int64 `json:"slot,omitempty"` // Taktfahrt, die der Zug gerade fährt
}

// ScheduleLogEntry: Eintrag im Fahrtprotokoll; Msg ist die Meldung, Text nur bei alten Einträgen.
type ScheduleLogEntry struct {
	At   time.Time `json:"at"`
	Text string    `json:"text,omitempty"`
	Msg  *msg.Msg  `json:"msg,omitempty"`
	OK   bool      `json:"ok"`
}

func InsertSchedule(ctx context.Context, db Querier, s *Schedule) error {
	routes, _ := json.Marshal(s.Routes)
	if err := db.QueryRow(ctx, `
		INSERT INTO game.schedule (player_id, name, routes, interval_min, offset_min, active, last_slot, hour_from, hour_to, days, parts)
		VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11) RETURNING id`,
		s.PlayerID, s.Name, routes, s.IntervalMin, s.OffsetMin, s.Active, s.LastSlot, s.HourFrom, s.HourTo, s.Days, partsJSON(s.Parts)).Scan(&s.ID); err != nil {
		return err
	}
	for _, v := range s.Vehicles {
		if _, err := db.Exec(ctx, `INSERT INTO game.schedule_vehicle (schedule_id, vehicle_id, next_index, part) VALUES ($1,$2,$3,$4)`,
			s.ID, v.VehicleID, v.NextIndex, v.Part); err != nil {
			return err
		}
	}
	return nil
}

// ListSchedules: Umläufe eines Spielers (playerID 0 = alle aktiven), mit Fahrzeugen und
// den letzten Protokolleinträgen.
func ListSchedules(ctx context.Context, db Querier, playerID int) ([]*Schedule, error) {
	rows, err := db.Query(ctx, `
		SELECT id, player_id, name, routes, interval_min, offset_min, active, last_slot, hour_from, hour_to, days, holds, parts, sym_minute,
		       coalesce(suspended, ''), coalesce(suspended_note, ''), coalesce(changed_at, created_at)
		FROM game.schedule WHERE ($1 = 0 AND active) OR player_id = $1 ORDER BY id`, playerID)
	if err != nil {
		return nil, err
	}
	var out []*Schedule
	byID := map[int]*Schedule{}
	for rows.Next() {
		s := &Schedule{Vehicles: []ScheduleVehicle{}, Log: []ScheduleLogEntry{}}
		var routes, holds, parts []byte
		var note string
		if err := rows.Scan(&s.ID, &s.PlayerID, &s.Name, &routes, &s.IntervalMin, &s.OffsetMin, &s.Active, &s.LastSlot, &s.HourFrom, &s.HourTo, &s.Days, &holds, &parts, &s.SymMinute, &s.Suspended, &note, &s.ChangedAt); err != nil {
			rows.Close()
			return nil, err
		}
		s.SuspendedNote = msg.Parse(note)
		if parts != nil {
			_ = json.Unmarshal(parts, &s.Parts)
		}
		if err := json.Unmarshal(holds, &s.Holds); err != nil {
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
	rows, err = db.Query(ctx, `SELECT schedule_id, vehicle_id, next_index, slot, part FROM game.schedule_vehicle ORDER BY vehicle_id`)
	if err != nil {
		return nil, err
	}
	for rows.Next() {
		var sid int
		var v ScheduleVehicle
		if err := rows.Scan(&sid, &v.VehicleID, &v.NextIndex, &v.Slot, &v.Part); err != nil {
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
		SELECT l.schedule_id, l.at, l.text, l.msg, l.ok
		FROM game.schedule s, LATERAL ( -- je Umlauf die letzten 8 über den Index schedule_log_recent
		  SELECT schedule_id, at, text, msg, ok, id FROM game.schedule_log WHERE schedule_id = s.id ORDER BY id DESC LIMIT 8) l
		WHERE s.player_id = $1 ORDER BY l.id DESC`, playerID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var sid int
		var e ScheduleLogEntry
		if err := rows.Scan(&sid, &e.At, &e.Text, &e.Msg, &e.OK); err != nil {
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

// SetScheduleActive: Spieler hält an oder setzt fort. Fortsetzen weckt auch einen ruhenden Umlauf.
func SetScheduleActive(ctx context.Context, db Querier, id, playerID int, active bool, slot *int64) (bool, error) {
	tag, err := db.Exec(ctx, `
		UPDATE game.schedule SET active = $3, last_slot = coalesce($4, last_slot),
		       changed_at = CASE WHEN $3 THEN now() ELSE changed_at END,
		       suspended = CASE WHEN $3 THEN NULL ELSE suspended END,
		       suspended_at = CASE WHEN $3 THEN NULL ELSE suspended_at END,
		       suspended_note = CASE WHEN $3 THEN NULL ELSE suspended_note END
		WHERE id = $1 AND player_id = $2`,
		id, playerID, active, slot)
	return tag.RowsAffected() > 0, err
}

// Gründe für ruhende Umläufe (game.schedule.suspended).
const (
	SuspendInactive = "inactive" // Spieler länger nicht im Spiel
	SuspendNetwork  = "network"  // ein Zuglauf lässt sich im aktuellen Netz nicht fahren
	SuspendConflict = "conflict" // Trassenkonflikt nicht gelöst (cmd/server/conflicts.go)
)

// InactiveDays: So lange ohne Besuch, dann ruhen die Umläufe eines Spielers.
const InactiveDays = 14

// SuspendCandidate: aktiver Umlauf, der ruhen soll.
type SuspendCandidate struct {
	ScheduleID int
	PlayerID   int
	Name       string
	Reason     string
	Note       *msg.Msg
}

// SuspendCandidates: aktive Umläufe von Spielern, die länger als InactiveDays nicht da waren, und
// aktive Umläufe mit einem Zuglauf, der im aktuellen Netz nicht passt (route.status <> 'ok').
func SuspendCandidates(ctx context.Context, db Querier) ([]SuspendCandidate, error) {
	rows, err := db.Query(ctx, `
		SELECT s.id, s.player_id, s.name, 'inactive', '', ''
		FROM game.schedule s JOIN game.player p ON p.id = s.player_id
		WHERE s.active AND p.last_seen_at < now() - make_interval(days => $1)
		UNION ALL
		SELECT DISTINCT ON (s.id) s.id, s.player_id, s.name, 'network', r.name, coalesce(r.problem, '')
		FROM game.schedule s JOIN game.route r ON s.routes @> to_jsonb(r.id)
		JOIN game.player p ON p.id = s.player_id
		WHERE s.active AND r.status <> 'ok' AND p.last_seen_at >= now() - make_interval(days => $1)
		ORDER BY 1`, InactiveDays)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []SuspendCandidate
	for rows.Next() {
		var c SuspendCandidate
		var route, problem string
		if err := rows.Scan(&c.ScheduleID, &c.PlayerID, &c.Name, &c.Reason, &route, &problem); err != nil {
			return nil, err
		}
		if c.Reason == SuspendNetwork {
			why := msg.Parse(problem)
			if why == nil {
				why = msg.New("sched.offNetwork")
			}
			c.Note = msg.New("sched.routeProblem", "route", route, "problem", why)
		}
		out = append(out, c)
	}
	return out, rows.Err()
}

// SuspendSchedule: Umlauf ruht (nur, wenn er noch aktiv ist). Liefert true, wenn er jetzt ruht.
func SuspendSchedule(ctx context.Context, db Querier, id int, reason string, note *msg.Msg) (bool, error) {
	tag, err := db.Exec(ctx, `
		UPDATE game.schedule SET active = false, suspended = $2, suspended_at = now(), suspended_note = nullif($3, '')
		WHERE id = $1 AND active`, id, reason, msg.Store(note))
	return tag.RowsAffected() > 0, err
}

// SuspendedRoutes: Zugläufe, die nur in ruhenden Umläufen fahren (zählen nicht für die Nachfrage).
func SuspendedRoutes(ctx context.Context, db Querier) (map[int]bool, error) {
	rows, err := db.Query(ctx, `
		SELECT r.id FROM game.route r
		WHERE EXISTS (SELECT 1 FROM game.schedule s WHERE s.routes @> to_jsonb(r.id) AND s.suspended IS NOT NULL)
		  AND NOT EXISTS (SELECT 1 FROM game.schedule s WHERE s.routes @> to_jsonb(r.id) AND s.suspended IS NULL)`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := map[int]bool{}
	for rows.Next() {
		var id int
		if err := rows.Scan(&id); err != nil {
			return nil, err
		}
		out[id] = true
	}
	return out, rows.Err()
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

// LogSchedule schreibt einen Eintrag ins Fahrtprotokoll des Umlaufs (Meldung, ok = ohne Fehler).
func LogSchedule(ctx context.Context, db Querier, scheduleID int, m *msg.Msg, ok bool) error {
	_, err := db.Exec(ctx, `INSERT INTO game.schedule_log (schedule_id, text, msg, ok) VALUES ($1,'',$2,$3)`, scheduleID, msg.JSON(m), ok)
	return err
}

// UpdateSchedule übernimmt Änderungen an einem Umlauf. Fahrzeuge, die bleiben, behalten ihren
// Stand im Umlauf; neue beginnen beim ersten Zuglauf, entfernte werden herausgenommen.
func UpdateSchedule(ctx context.Context, db Querier, s *Schedule) (bool, error) {
	routes, _ := json.Marshal(s.Routes)
	tag, err := db.Exec(ctx, `
		UPDATE game.schedule SET changed_at = now(), name = $3, routes = $4, interval_min = $5, offset_min = $6, last_slot = $7,
		       hour_from = $8, hour_to = $9, days = $10, parts = $11
		WHERE id = $1 AND player_id = $2`,
		s.ID, s.PlayerID, s.Name, routes, s.IntervalMin, s.OffsetMin, s.LastSlot, s.HourFrom, s.HourTo, s.Days, partsJSON(s.Parts))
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
	for _, v := range s.Vehicles {
		// anderer Zugteil: beginnt wieder mit der Taktabfahrt
		if _, err := db.Exec(ctx, `
			INSERT INTO game.schedule_vehicle (schedule_id, vehicle_id, next_index, part) VALUES ($1, $2, 0, $4)
			ON CONFLICT (schedule_id, vehicle_id) DO UPDATE SET
			  next_index = CASE WHEN game.schedule_vehicle.part = $4 THEN least(game.schedule_vehicle.next_index, $3) ELSE 0 END,
			  part = $4`,
			s.ID, v.VehicleID, len(s.Routes)-1, v.Part); err != nil {
			return false, err
		}
	}
	return true, nil
}

// PlayerSymMinute: Symmetrieminute des Netzes eines Spielers (0–59).
func PlayerSymMinute(ctx context.Context, db Querier, playerID int) (int, error) {
	var m int
	err := db.QueryRow(ctx, `SELECT sym_minute FROM game.player WHERE id = $1`, playerID).Scan(&m)
	return m, err
}

func SetPlayerSymMinute(ctx context.Context, db Querier, playerID, minute int) error {
	_, err := db.Exec(ctx, `UPDATE game.player SET sym_minute = $2 WHERE id = $1`, playerID, minute)
	return err
}

// SetScheduleSymMinute: eigene Symmetrieminute eines Umlaufs (nil = die des Netzes).
func SetScheduleSymMinute(ctx context.Context, db Querier, id, playerID int, minute *int) error {
	_, err := db.Exec(ctx, `UPDATE game.schedule SET sym_minute = $3, changed_at = now() WHERE id = $1 AND player_id = $2`, id, playerID, minute)
	return err
}

// partsJSON: Zugteile je Zeile für die Datenbank (NULL = gewöhnlicher Umlauf).
func partsJSON(p [][]int) []byte {
	if len(p) == 0 {
		return nil
	}
	raw, _ := json.Marshal(p)
	return raw
}

// Fluegel: Umlauf mit Zugteilen (Flügelzug)?
func (s *Schedule) Fluegel() bool { return len(s.Parts) > 0 }

// NumParts: Zahl der Zugteile (1 beim gewöhnlichen Umlauf).
func (s *Schedule) NumParts() int {
	n := 1
	for _, row := range s.Parts {
		for _, j := range row {
			n = max(n, j+1)
		}
	}
	return n
}

// RowParts: Zugteile, die Zeile i fahren (gewöhnlicher Umlauf: Teil 0).
func (s *Schedule) RowParts(i int) []int {
	if i < len(s.Parts) {
		return s.Parts[i]
	}
	return []int{0}
}

// ScheduleHold: planmäßige Wartezeit im Umlauf – am Halt K des Zuglaufs Nummer R (Route = dessen ID,
// zur Kontrolle nach Änderungen am Umlauf). K = 0: längerer Übergang vor der Abfahrt (nicht beim
// ersten Zuglauf – dort gilt die Startminute des Takts).
type ScheduleHold struct {
	R     int `json:"r"`
	Route int `json:"route"`
	K     int `json:"k"`
	S     int `json:"s"` // Spielsekunden
}

// HoldsFor: Wartezeiten des Zuglaufs Nummer idx – vor der Abfahrt und an den Halten unterwegs.
func (s *Schedule) HoldsFor(idx int) (start float64, holds []network.Hold) {
	for _, h := range s.Holds {
		if h.R != idx || idx >= len(s.Routes) || s.Routes[idx] != h.Route || h.S <= 0 {
			continue
		}
		if h.K == 0 {
			start += float64(h.S)
		} else {
			holds = append(holds, network.Hold{K: h.K, S: float64(h.S)})
		}
	}
	return start, holds
}

func SetScheduleHolds(ctx context.Context, db Querier, id, playerID int, holds []ScheduleHold) (bool, error) {
	raw, _ := json.Marshal(nonNil(holds))
	tag, err := db.Exec(ctx, `UPDATE game.schedule SET holds = $3, changed_at = now() WHERE id = $1 AND player_id = $2`, id, playerID, raw)
	return tag.RowsAffected() > 0, err
}

// SetScheduleOffset verschiebt die Startminute; lastSlot zählt die Abfahrten neu (nichts nachholen).
func SetScheduleOffset(ctx context.Context, db Querier, id, playerID, offset int, lastSlot int64) (bool, error) {
	tag, err := db.Exec(ctx, `UPDATE game.schedule SET offset_min = $3, last_slot = $4, changed_at = now() WHERE id = $1 AND player_id = $2`,
		id, playerID, offset, lastSlot)
	return tag.RowsAffected() > 0, err
}
