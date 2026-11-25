package store

import (
	"context"
	"encoding/json"
	"time"
)

// PlayerPreset ist eine gespeicherte Zugzusammenstellung (Schnellauswahl) eines Spielers.
type PlayerPreset struct {
	ID        int       `json:"id"`
	Name      string    `json:"name"`
	Mode      string    `json:"mode"`
	Units     []string  `json:"units"`
	CreatedAt time.Time `json:"created_at"`
}

// MaxPlayerPresets: so viele Einträge darf die Schnellauswahl eines Spielers haben.
const MaxPlayerPresets = 40

func ListPlayerPresets(ctx context.Context, db Querier, playerID int) ([]PlayerPreset, error) {
	rows, err := db.Query(ctx, `SELECT id, name, mode, units, created_at FROM game.player_preset
		WHERE player_id = $1 ORDER BY mode, name, id`, playerID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []PlayerPreset{}
	for rows.Next() {
		var p PlayerPreset
		var units []byte
		if err := rows.Scan(&p.ID, &p.Name, &p.Mode, &units, &p.CreatedAt); err != nil {
			return nil, err
		}
		if err := json.Unmarshal(units, &p.Units); err != nil {
			return nil, err
		}
		out = append(out, p)
	}
	return out, rows.Err()
}

func InsertPlayerPreset(ctx context.Context, db Querier, playerID int, p *PlayerPreset) error {
	units, err := json.Marshal(p.Units)
	if err != nil {
		return err
	}
	return db.QueryRow(ctx, `INSERT INTO game.player_preset (player_id, name, mode, units) VALUES ($1, $2, $3, $4)
		RETURNING id, created_at`, playerID, p.Name, p.Mode, units).Scan(&p.ID, &p.CreatedAt)
}

func CountPlayerPresets(ctx context.Context, db Querier, playerID int) (int, error) {
	var n int
	err := db.QueryRow(ctx, `SELECT count(*) FROM game.player_preset WHERE player_id = $1`, playerID).Scan(&n)
	return n, err
}

func DeletePlayerPreset(ctx context.Context, db Querier, playerID, id int) (bool, error) {
	tag, err := db.Exec(ctx, `DELETE FROM game.player_preset WHERE id = $1 AND player_id = $2`, id, playerID)
	return tag.RowsAffected() > 0, err
}
