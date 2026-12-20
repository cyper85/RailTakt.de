package store

import (
	"context"
	"time"
)

// Trassenkonflikte (game.schedule_conflict, cmd/server/conflicts.go): Beim Reservieren der Takttrassen
// muss ein Zuglauf wegen der Takttrasse eines anderen Umlaufs mindestens 5 Spielminuten warten. Gespeichert
// je Paar: ScheduleID muss lösen (der jüngere), OtherID hat Vorrang.

// Conflict ist ein beim Reservieren gesehener Trassenkonflikt mit Frist und Stand.
type Conflict struct {
	ScheduleID int // muss lösen (jüngere letzte Änderung)
	OtherID    int // hat Vorrang
	WaitingID  int // dieser Umlauf hat gewartet (einer der beiden)
	RouteName  string
	Wait       float64 // Wartezeit des Zuglaufs (Spielsekunden)
	GameTime   float64 // Abfahrt der Taktfahrt (Spielzeit)
	Seen       int     // so oft beim Reservieren gesehen
	FirstSeen  time.Time
	LastSeen   time.Time
	ShownAt    *time.Time // dem Spieler zuerst gezeigt: Beginn der Frist
	Surcharge  *time.Time // Konfliktzuschlag seit
	CheckedAt  *time.Time // ohne Bildfahrplan und ohne Lösung per Startminute geprüft (keine Strafe)
	SuggestMin *int       // zuletzt vorgeschlagene Verschiebung der Startminute (Minuten)
	SuggestAt  *time.Time
	// aus den Umläufen
	PlayerID      int // Spieler von ScheduleID
	Name          string
	OtherPlayerID int
	OtherName     string
	OtherPlayer   string // Spielername
	Active        bool   // ScheduleID fährt (nicht angehalten, nicht ruhend)
	ChangedAt     time.Time
	OtherChanged  time.Time
}

// Own: beide Umläufe gehören demselben Spieler – nur ein Hinweis, keine Strafe.
func (c *Conflict) Own() bool { return c.PlayerID == c.OtherPlayerID }

// ObserveConflict merkt einen beim Reservieren gesehenen Konflikt (neu oder erneut gesehen).
func ObserveConflict(ctx context.Context, db Querier, c Conflict) error {
	_, err := db.Exec(ctx, `
		INSERT INTO game.schedule_conflict (schedule_id, other_id, waiting_id, route_name, wait_s, game_time)
		VALUES ($1, $2, $3, $4, $5, $6)
		ON CONFLICT (schedule_id, other_id) DO UPDATE SET waiting_id = $3, route_name = $4, wait_s = $5,
		       game_time = $6, seen = schedule_conflict.seen + 1, last_seen = now()`,
		c.ScheduleID, c.OtherID, c.WaitingID, c.RouteName, c.Wait, c.GameTime)
	return err
}

const conflictCols = `c.schedule_id, c.other_id, c.waiting_id, c.route_name, c.wait_s, c.game_time, c.seen,
	c.first_seen, c.last_seen, c.shown_at, c.surcharge_at, c.checked_at, c.suggest_min, c.suggest_at,
	s.player_id, s.name, o.player_id, o.name, coalesce(op.name, ''), s.active,
	coalesce(s.changed_at, s.created_at), coalesce(o.changed_at, o.created_at)`

const conflictFrom = `FROM game.schedule_conflict c
	JOIN game.schedule s ON s.id = c.schedule_id
	JOIN game.schedule o ON o.id = c.other_id
	LEFT JOIN game.player op ON op.id = o.player_id`

func scanConflicts(ctx context.Context, db Querier, where string, args ...any) ([]*Conflict, error) {
	rows, err := db.Query(ctx, `SELECT `+conflictCols+` `+conflictFrom+` WHERE `+where+
		` ORDER BY c.schedule_id, c.other_id`, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []*Conflict
	for rows.Next() {
		c := &Conflict{}
		if err := rows.Scan(&c.ScheduleID, &c.OtherID, &c.WaitingID, &c.RouteName, &c.Wait, &c.GameTime, &c.Seen,
			&c.FirstSeen, &c.LastSeen, &c.ShownAt, &c.Surcharge, &c.CheckedAt, &c.SuggestMin, &c.SuggestAt,
			&c.PlayerID, &c.Name, &c.OtherPlayerID, &c.OtherName, &c.OtherPlayer, &c.Active,
			&c.ChangedAt, &c.OtherChanged); err != nil {
			return nil, err
		}
		out = append(out, c)
	}
	return out, rows.Err()
}

// PlayerConflicts: Konflikte, die ein Spieler lösen muss (seine Umläufe als ScheduleID).
func PlayerConflicts(ctx context.Context, db Querier, playerID int) ([]*Conflict, error) {
	return scanConflicts(ctx, db, `s.player_id = $1`, playerID)
}

// ScheduleConflicts: die Konflikte, die ein Umlauf lösen muss.
func ScheduleConflicts(ctx context.Context, db Querier, scheduleID int) ([]*Conflict, error) {
	return scanConflicts(ctx, db, `c.schedule_id = $1`, scheduleID)
}

// AllConflicts: alle offenen Konflikte (Fristen prüfen).
func AllConflicts(ctx context.Context, db Querier) ([]*Conflict, error) {
	return scanConflicts(ctx, db, `true`)
}

// MarkConflictsShown: Die Frist beginnt, wenn der Spieler den Hinweis zum ersten Mal sieht.
func MarkConflictsShown(ctx context.Context, db Querier, playerID int) error {
	_, err := db.Exec(ctx, `
		UPDATE game.schedule_conflict c SET shown_at = now()
		FROM game.schedule s WHERE s.id = c.schedule_id AND s.player_id = $1 AND c.shown_at IS NULL`, playerID)
	return err
}

// SetConflictSurcharge: Konfliktzuschlag ab jetzt.
func SetConflictSurcharge(ctx context.Context, db Querier, scheduleID, otherID int) error {
	_, err := db.Exec(ctx, `UPDATE game.schedule_conflict SET surcharge_at = now()
		WHERE schedule_id = $1 AND other_id = $2`, scheduleID, otherID)
	return err
}

// SetConflictChecked: ohne Bildfahrplan und ohne Lösung per Startminute – keine Strafe (ein schon
// laufender Konfliktzuschlag endet), nach einem Tag wieder prüfen.
func SetConflictChecked(ctx context.Context, db Querier, scheduleID, otherID int) error {
	_, err := db.Exec(ctx, `UPDATE game.schedule_conflict SET checked_at = now(), surcharge_at = NULL
		WHERE schedule_id = $1 AND other_id = $2`, scheduleID, otherID)
	return err
}

// SetConflictSuggestion merkt die zuletzt vorgeschlagene Verschiebung der Startminute (nil = keine).
func SetConflictSuggestion(ctx context.Context, db Querier, scheduleID int, minutes *int) error {
	_, err := db.Exec(ctx, `UPDATE game.schedule_conflict SET suggest_min = $2, suggest_at = now()
		WHERE schedule_id = $1`, scheduleID, minutes)
	return err
}

// ClearConflictSuggestion: Vorschlag verwerfen (Umlauf verschoben – beim nächsten Mal neu suchen).
func ClearConflictSuggestion(ctx context.Context, db Querier, scheduleID int) error {
	_, err := db.Exec(ctx, `UPDATE game.schedule_conflict SET suggest_min = NULL, suggest_at = NULL
		WHERE schedule_id = $1`, scheduleID)
	return err
}

// DeleteConflicts: Konflikte eines Umlaufs (als ScheduleID) entfernen – gelöst oder Umlauf ruht.
func DeleteConflicts(ctx context.Context, db Querier, scheduleID int) error {
	_, err := db.Exec(ctx, `DELETE FROM game.schedule_conflict WHERE schedule_id = $1`, scheduleID)
	return err
}

// ResolveStaleConflicts löscht Konflikte, die seit before nicht mehr gesehen wurden (gelöst), und
// liefert sie.
func ResolveStaleConflicts(ctx context.Context, db Querier, before time.Time) ([]*Conflict, error) {
	list, err := scanConflicts(ctx, db, `c.last_seen < $1`, before)
	if err != nil || len(list) == 0 {
		return list, err
	}
	_, err = db.Exec(ctx, `DELETE FROM game.schedule_conflict WHERE last_seen < $1`, before)
	return list, err
}

// SurchargedSchedules: Umläufe mit Konfliktzuschlag (ihre Takttrassen kosten mehr).
func SurchargedSchedules(ctx context.Context, db Querier) (map[int]bool, error) {
	rows, err := db.Query(ctx, `SELECT DISTINCT schedule_id FROM game.schedule_conflict WHERE surcharge_at IS NOT NULL`)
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
