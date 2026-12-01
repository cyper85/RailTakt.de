package store

import (
	"context"
	"time"
)

// Charter: Sonderzug-Auftrag (Stufe D der historischen Züge, siehe cmd/server/charters.go).
// Zeiten in Spielsekunden. Status: offered → accepted → running → done | late; offered → expired |
// declined; accepted → failed (kein passender Zug im Zeitfenster) bzw. running → failed.
type Charter struct {
	ID        int       `json:"id"`
	PlayerID  int       `json:"-"`
	Title     string    `json:"title"` // Besteller, z. B. „Eisenbahnverein“
	FromKey   string    `json:"-"`
	ToKey     string    `json:"-"`
	FromName  string    `json:"from_name"`
	ToName    string    `json:"to_name"`
	Mode      string    `json:"mode"`
	Gauge     string    `json:"gauge"`     // Spurweite des Zuges, für den der Auftrag gedacht ist
	DepartAt  float64   `json:"depart_at"` // Abfahrt in A (Spielzeit)
	AcceptBy  float64   `json:"accept_by"` // annehmen bis
	Fee       int64     `json:"fee"`       // Pauschale (Cent)
	Penalty   int64     `json:"penalty"`   // Vertragsstrafe bei Ausfall (Cent)
	Status    string    `json:"status"`
	RunID     *int      `json:"run_id,omitempty"`
	ToIndex   int       `json:"-"`    // Halt der Fahrt, an dem B erreicht ist
	Paid      int64     `json:"paid"` // ausgezahlt (Cent; bei Ausfall negativ: Strafe)
	CreatedAt time.Time `json:"-"`
}

const charterCols = `id, player_id, title, from_key, to_key, from_name, to_name, mode, gauge, depart_at, accept_by,
	fee, penalty, status, run_id, to_index, paid, created_at`

func scanCharters(ctx context.Context, db Querier, sql string, args ...any) ([]*Charter, error) {
	rows, err := db.Query(ctx, sql, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []*Charter{}
	for rows.Next() {
		c := &Charter{}
		if err := rows.Scan(&c.ID, &c.PlayerID, &c.Title, &c.FromKey, &c.ToKey, &c.FromName, &c.ToName, &c.Mode, &c.Gauge,
			&c.DepartAt, &c.AcceptBy, &c.Fee, &c.Penalty, &c.Status, &c.RunID, &c.ToIndex, &c.Paid, &c.CreatedAt); err != nil {
			return nil, err
		}
		out = append(out, c)
	}
	return out, rows.Err()
}

func InsertCharter(ctx context.Context, db Querier, c *Charter) error {
	return db.QueryRow(ctx, `
		INSERT INTO game.charter (player_id, title, from_key, to_key, from_name, to_name, mode, gauge, depart_at, accept_by, fee, penalty, status)
		VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12,'offered') RETURNING id, created_at`,
		c.PlayerID, c.Title, c.FromKey, c.ToKey, c.FromName, c.ToName, c.Mode, c.Gauge, c.DepartAt, c.AcceptBy, c.Fee, c.Penalty).
		Scan(&c.ID, &c.CreatedAt)
}

// PlayerCharters: offene und laufende Aufträge eines Spielers sowie die abgeschlossenen ab Spielzeit since.
func PlayerCharters(ctx context.Context, db Querier, playerID int, since float64) ([]*Charter, error) {
	return scanCharters(ctx, db, `SELECT `+charterCols+` FROM game.charter
		WHERE player_id = $1 AND (status IN ('offered', 'accepted', 'running') OR depart_at >= $2)
		ORDER BY depart_at`, playerID, since)
}

// ChartersByStatus: alle Aufträge mit diesem Status (alle Spieler).
func ChartersByStatus(ctx context.Context, db Querier, status string) ([]*Charter, error) {
	return scanCharters(ctx, db, `SELECT `+charterCols+` FROM game.charter WHERE status = $1 ORDER BY id`, status)
}

// LastCharterAt: wann der Spieler zuletzt einen Auftrag angeboten bekam (Nullzeit: noch nie).
func LastCharterAt(ctx context.Context, db Querier, playerID int) (time.Time, error) {
	var t *time.Time
	err := db.QueryRow(ctx, `SELECT max(created_at) FROM game.charter WHERE player_id = $1`, playerID).Scan(&t)
	if t == nil {
		return time.Time{}, err
	}
	return *t, err
}

// SetCharterStatus ändert den Status, aber nur aus einem der erlaubten Vorzustände. Liefert false, wenn
// der Auftrag nicht (mehr) in einem davon war.
func SetCharterStatus(ctx context.Context, db Querier, id int, status string, from ...string) (bool, error) {
	tag, err := db.Exec(ctx, `UPDATE game.charter SET status = $2 WHERE id = $1 AND status = ANY($3)`, id, status, from)
	return tag.RowsAffected() == 1, err
}

// StartCharter verknüpft einen angenommenen Auftrag mit der Fahrt, die ihn erfüllt.
func StartCharter(ctx context.Context, db Querier, id, runID, toIndex int) (bool, error) {
	tag, err := db.Exec(ctx, `UPDATE game.charter SET status = 'running', run_id = $2, to_index = $3
		WHERE id = $1 AND status = 'accepted'`, id, runID, toIndex)
	return tag.RowsAffected() == 1, err
}

// FinishCharter schließt einen Auftrag ab (done, late, failed) und merkt sich die Zahlung.
func FinishCharter(ctx context.Context, db Querier, id int, status string, paid int64) (bool, error) {
	tag, err := db.Exec(ctx, `UPDATE game.charter SET status = $2, paid = $3 WHERE id = $1 AND status IN ('accepted', 'running')`,
		id, status, paid)
	return tag.RowsAffected() == 1, err
}

// RunningCharterRuns: Fahrten, die gerade einen Sonderzug-Auftrag fahren (Fahrt → Auftrag).
func RunningCharterRuns(ctx context.Context, db Querier) (map[int]*Charter, error) {
	list, err := ChartersByStatus(ctx, db, "running")
	if err != nil {
		return nil, err
	}
	out := make(map[int]*Charter, len(list))
	for _, c := range list {
		if c.RunID != nil {
			out[*c.RunID] = c
		}
	}
	return out, nil
}

// RunBrokeBefore: Ist die Fahrt vor der Position d (m ab Start) liegen geblieben bzw. hat sie dort eine
// Störung ausgewürfelt bekommen?
func RunBrokeBefore(ctx context.Context, db Querier, runID int, d float64) (bool, error) {
	var broke bool
	err := db.QueryRow(ctx, `SELECT broken_since IS NOT NULL OR coalesce(breakdown_d <= $2, false) FROM game.run WHERE id = $1`,
		runID, d).Scan(&broke)
	return broke, err
}

// RunState: Status der Fahrt (running, arrived; failed = abgeschleppt) und abgerechnete Halte.
// Beim Abschleppen gelten alle Halte als erledigt – ob das Ziel erreicht wurde, sagt also nur der Status.
func RunState(ctx context.Context, db Querier, runID int) (status string, haltsDone int, err error) {
	err = db.QueryRow(ctx, `SELECT status, halts_done FROM game.run WHERE id = $1`, runID).Scan(&status, &haltsDone)
	return status, haltsDone, err
}
