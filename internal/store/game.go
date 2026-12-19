package store

import (
	"context"
	_ "embed"
	"encoding/json"
	"fmt"
	"time"
	"trainsimulator/internal/msg"

	"github.com/jackc/pgx/v5/pgxpool"

	"trainsimulator/internal/network"
)

//go:embed game.sql
var gameSQL string

// MigrateGame legt das Spiel-Schema an, falls es fehlt.
func MigrateGame(ctx context.Context, pool *pgxpool.Pool) error {
	_, err := pool.Exec(ctx, gameSQL)
	return err
}

// RouteRecord ist ein gespeicherter Zuglauf.
type RouteRecord struct {
	ID             int               `json:"id"`
	PlayerID       *int              `json:"player_id,omitempty"` // nil = gehört niemandem (ältere Zugläufe)
	Name           string            `json:"name"`
	Plan           network.Plan      `json:"plan"`
	Halts          []network.HaltRef `json:"halts"`                 // Halte in Fahrtreihenfolge (aus dem Plan, für Anzeige)
	StartPlace     string            `json:"start_place,omitempty"` // Bahnhof/Bereich des Starts (nur Laufzeit, nicht gespeichert)
	EndPlace       string            `json:"end_place,omitempty"`   // … und des Ziels (für die Auswahl im Umlauf)
	EndPlaces      []string          `json:"end_places,omitempty"`  // Orte, die vom Ziel mit kurzer Verbindungsfahrt erreichbar sind
	Route          network.Route     `json:"route"`
	Length         float64           `json:"length_m"`
	NetworkVersion string            `json:"-"`
	Status         string            `json:"status"`
	Problem        *msg.Msg          `json:"problem,omitempty"` // Grund bei status = review (gespeichert als JSON-Text)
	CreatedAt      time.Time         `json:"created_at"`
	// Umläufe, in denen der Zuglauf steckt (nur Laufzeit, für die Anzeige; Fahrweg dann nicht änderbar)
	Schedules []RouteSchedule `json:"schedules,omitempty"`
	// Notes: Hinweise zum Fahrweg, z. B. Schnellfahrstrecke oder nur mit ETCS (nur Laufzeit)
	Notes []*msg.Msg `json:"notes,omitempty"`
	// StartNode: Starthalt im aktuellen Netz, wenn der Fahrweg fehlt – zum Neuanlegen im Planer (nur Laufzeit)
	StartNode int64 `json:"start_node,omitempty"`
}

type RouteSchedule struct {
	ID   int    `json:"id"`
	Name string `json:"name"`
}

func InsertRoute(ctx context.Context, pool *pgxpool.Pool, r *RouteRecord) error {
	plan, steps, halts, anyTrack, err := marshalRoute(r)
	if err != nil {
		return err
	}
	anyPass, _ := json.Marshal(nonNil(r.Route.AnyPass))
	opHalts, _ := json.Marshal(nonNil(r.Route.OpHalts))
	return pool.QueryRow(ctx, `
		INSERT INTO game.route (name, plan, steps, halts, any_track, length_m, network_version, status, problem, player_id, any_pass, op_halts)
		VALUES ($1, $2, $3, $4, $5, $6, $7, $8, nullif($9, ''), $10, $11, $12)
		RETURNING id, created_at`,
		r.Name, plan, steps, halts, anyTrack, r.Length, r.NetworkVersion, r.Status, msg.Store(r.Problem), r.PlayerID, anyPass, opHalts,
	).Scan(&r.ID, &r.CreatedAt)
}

// UpdateResolved speichert Name, Plan und aufgelöste Form eines Zuglaufs (nach einem Neuimport,
// beim Umstellen alter Pläne und beim Bearbeiten).
func UpdateResolved(ctx context.Context, pool *pgxpool.Pool, r *RouteRecord) error {
	plan, steps, halts, anyTrack, err := marshalRoute(r)
	if err != nil {
		return err
	}
	anyPass, _ := json.Marshal(nonNil(r.Route.AnyPass))
	opHalts, _ := json.Marshal(nonNil(r.Route.OpHalts))
	_, err = pool.Exec(ctx, `
		UPDATE game.route SET name = $10, plan = $9, steps = $2, halts = $3, any_track = $8, length_m = $4, network_version = $5,
		       status = $6, problem = nullif($7, ''), any_pass = $11, op_halts = $12, updated_at = now()
		WHERE id = $1`,
		r.ID, steps, halts, r.Length, r.NetworkVersion, r.Status, msg.Store(r.Problem), anyTrack, plan, r.Name, anyPass, opHalts)
	return err
}

// ListRoutes liefert die Zugläufe eines Spielers plus die ohne Besitzer (playerID 0 = alle).
func ListRoutes(ctx context.Context, pool *pgxpool.Pool, playerID int) ([]*RouteRecord, error) {
	rows, err := pool.Query(ctx, `
		SELECT id, player_id, name, plan, steps, halts, any_track, length_m, network_version, status, coalesce(problem, ''), created_at,
		       any_pass, op_halts
		FROM game.route WHERE $1 = 0 OR player_id = $1 OR player_id IS NULL ORDER BY id`, playerID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var out []*RouteRecord
	for rows.Next() {
		r := &RouteRecord{}
		var plan, steps, halts, anyTrack, anyPass, opHalts []byte
		var problem string
		if err := rows.Scan(&r.ID, &r.PlayerID, &r.Name, &plan, &steps, &halts, &anyTrack, &r.Length, &r.NetworkVersion,
			&r.Status, &problem, &r.CreatedAt, &anyPass, &opHalts); err != nil {
			return nil, err
		}
		if err := unmarshalAll(plan, &r.Plan, steps, &r.Route.Steps, halts, &r.Route.Halts, anyTrack, &r.Route.AnyTrack,
			anyPass, &r.Route.AnyPass, opHalts, &r.Route.OpHalts); err != nil {
			return nil, fmt.Errorf("Zuglauf %d: %w", r.ID, err)
		}
		r.Halts = r.Plan.Halts()
		r.Problem = msg.Parse(problem)
		out = append(out, r)
	}
	return out, rows.Err()
}

// DeleteRoute löscht einen eigenen (oder besitzerlosen) Zuglauf.
func DeleteRoute(ctx context.Context, pool *pgxpool.Pool, id, playerID int) (bool, error) {
	tag, err := pool.Exec(ctx, `DELETE FROM game.route WHERE id = $1 AND (player_id = $2 OR player_id IS NULL)`, id, playerID)
	return tag.RowsAffected() > 0, err
}

func marshalRoute(r *RouteRecord) (plan, steps, halts, anyTrack []byte, err error) {
	if plan, err = json.Marshal(r.Plan); err != nil {
		return
	}
	if steps, err = json.Marshal(nonNil(r.Route.Steps)); err != nil {
		return
	}
	if halts, err = json.Marshal(nonNil(r.Route.Halts)); err != nil {
		return
	}
	anyTrack, err = json.Marshal(nonNil(r.Route.AnyTrack))
	return
}

// nonNil sorgt dafür, dass leere Listen als [] statt null gespeichert werden.
func nonNil[T any](s []T) []T {
	if s == nil {
		return []T{}
	}
	return s
}

// unmarshalAll dekodiert Paare aus (JSON, Ziel).
func unmarshalAll(pairs ...any) error {
	for i := 0; i < len(pairs); i += 2 {
		if err := json.Unmarshal(pairs[i].([]byte), pairs[i+1]); err != nil {
			return err
		}
	}
	return nil
}

// MigrateCompositions schreibt gespeicherte Zusammenstellungen (Fahrzeuge, Schnellauswahl) mit
// expand um – z. B. frühere Einzel-Einheiten in die Teile der Gelenkfahrzeuge. Nur geänderte
// Zeilen werden geschrieben; ein zweiter Lauf ändert nichts mehr.
func MigrateCompositions(ctx context.Context, pool *pgxpool.Pool, expand func([]string) []string) (int, error) {
	n := 0
	for _, t := range []struct{ table, col string }{{"game.vehicle", "composition"}, {"game.player_preset", "units"}} {
		rows, err := pool.Query(ctx, fmt.Sprintf(`SELECT id, %s FROM %s WHERE %s IS NOT NULL`, t.col, t.table, t.col))
		if err != nil {
			return n, err
		}
		updates := map[int][]string{}
		for rows.Next() {
			var id int
			var raw []byte
			if err := rows.Scan(&id, &raw); err != nil {
				rows.Close()
				return n, err
			}
			var ids []string
			if json.Unmarshal(raw, &ids) != nil {
				continue
			}
			if next := expand(ids); len(next) != len(ids) || fmt.Sprint(next) != fmt.Sprint(ids) {
				updates[id] = next
			}
		}
		rows.Close()
		for id, ids := range updates {
			b, _ := json.Marshal(ids)
			if _, err := pool.Exec(ctx, fmt.Sprintf(`UPDATE %s SET %s = $2 WHERE id = $1`, t.table, t.col), id, b); err != nil {
				return n, err
			}
			n++
		}
	}
	return n, nil
}
