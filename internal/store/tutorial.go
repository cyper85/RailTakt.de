package store

import (
	"context"
	"errors"
	"trainsimulator/internal/msg"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
)

// Tutorial: Stand des Tutorials „Erste Schritte“ eines Spielers. Fortschritt wird aus dem
// Spielstand abgeleitet (Basen und Zugläufe im Browser, Fahrten hier), gespeichert ist nur der Zustand.
type Tutorial struct {
	State       string `json:"state"` // "" = läuft, done, skipped
	Rewarded    bool   `json:"rewarded"`
	RunsStarted int    `json:"runs_started"` // gestartete Fahrten
	RunsArrived int    `json:"runs_arrived"` // angekommene Fahrten
	// Hints: schon gezeigte „Hinweise beim ersten Mal“ (Schlüssel aus dem Browser)
	Hints []string `json:"hints"`
}

func LoadTutorial(ctx context.Context, db Querier, playerID int) (Tutorial, error) {
	var t Tutorial
	var state *string
	err := db.QueryRow(ctx, `
		SELECT p.tutorial, p.hints,
		       EXISTS (SELECT 1 FROM game.ledger l WHERE l.player_id = p.id AND l.kind = 'tutorial'),
		       (SELECT count(*) FROM game.run r WHERE r.player_id = p.id),
		       (SELECT count(*) FROM game.run r WHERE r.player_id = p.id AND r.status = 'arrived')
		FROM game.player p WHERE p.id = $1`, playerID).Scan(&state, &t.Hints, &t.Rewarded, &t.RunsStarted, &t.RunsArrived)
	if errors.Is(err, pgx.ErrNoRows) {
		return t, ErrNotFound
	}
	if state != nil {
		t.State = *state
	}
	return t, err
}

// SetTutorial setzt den Zustand ("" = neu starten).
func SetTutorial(ctx context.Context, db Querier, playerID int, state string) error {
	var s *string
	if state != "" {
		s = &state
	}
	_, err := db.Exec(ctx, `UPDATE game.player SET tutorial = $2 WHERE id = $1`, playerID, s)
	return err
}

// ErrRewarded: Die Tutorial-Belohnung wurde schon gebucht.
var ErrRewarded = errors.New("tutorial already rewarded")

// RewardTutorial bucht die Belohnung (einmal je Spieler, eindeutiger Index).
func RewardTutorial(ctx context.Context, db Querier, playerID int, amount int64, text *msg.Msg) error {
	err := Book(ctx, db, playerID, amount, "tutorial", text, nil)
	var pe *pgconn.PgError
	if errors.As(err, &pe) && pe.Code == "23505" {
		return ErrRewarded
	}
	return err
}

// MaxHints begrenzt die gespeicherten Hinweis-Schlüssel je Spieler.
const MaxHints = 64

// AddHint merkt sich einen gezeigten Hinweis (doppelte und zu viele werden ignoriert).
func AddHint(ctx context.Context, db Querier, playerID int, key string) error {
	_, err := db.Exec(ctx, `
		UPDATE game.player SET hints = array_append(hints, $2)
		WHERE id = $1 AND NOT ($2 = ANY (hints)) AND cardinality(hints) < $3`, playerID, key, MaxHints)
	return err
}

// ResetHints: alle Hinweise wieder zeigen.
func ResetHints(ctx context.Context, db Querier, playerID int) error {
	_, err := db.Exec(ctx, `UPDATE game.player SET hints = '{}' WHERE id = $1`, playerID)
	return err
}
