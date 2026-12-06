package store

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"errors"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"

	"trainsimulator/internal/release"
)

// Anmeldung: Identitäten bei OAuth-Anbietern, Sitzungen und angefangene Erstanmeldungen.

const (
	SessionTTL = 30 * 24 * time.Hour // Sitzung gilt so lange nach der letzten Nutzung
	PendingTTL = 30 * time.Minute    // Zeit, um bei der Erstanmeldung einen Namen zu wählen
)

// ErrNameTaken: Spielername schon vergeben.
var ErrNameTaken = errors.New("name taken")

// NewToken: zufälliger Schlüssel (für das Cookie) und sein Hash (für die Datenbank).
func NewToken() (token string, hash []byte) {
	b := make([]byte, 32)
	_, _ = rand.Read(b) // crypto/rand scheitert nicht
	token = base64.RawURLEncoding.EncodeToString(b)
	return token, TokenHash(token)
}

func TokenHash(token string) []byte {
	h := sha256.Sum256([]byte(token))
	return h[:]
}

// PlayerByIdentity: Spieler zu einer Anbieter-Kennung (ErrNotFound, wenn keiner).
func PlayerByIdentity(ctx context.Context, db Querier, provider, subject string) (int, error) {
	var id int
	err := db.QueryRow(ctx, `SELECT player_id FROM game.identity WHERE provider = $1 AND subject = $2`, provider, subject).Scan(&id)
	if errors.Is(err, pgx.ErrNoRows) {
		return 0, ErrNotFound
	}
	return id, err
}

// LinkIdentity verknüpft eine Anbieter-Kennung mit einem Spieler. Gehört sie schon einem anderen
// Spieler oder hat der Spieler bei diesem Anbieter schon eine andere, liefert sie false.
func LinkIdentity(ctx context.Context, db Querier, playerID int, provider, subject string) (bool, error) {
	tag, err := db.Exec(ctx, `INSERT INTO game.identity (provider, subject, player_id) VALUES ($1, $2, $3)
		ON CONFLICT DO NOTHING`, provider, subject, playerID)
	if err != nil {
		return false, err
	}
	if tag.RowsAffected() == 1 {
		return true, nil
	}
	owner, err := PlayerByIdentity(ctx, db, provider, subject)
	return err == nil && owner == playerID, nil
}

// UnlinkIdentity löst eine Verknüpfung – nur, wenn danach noch eine bleibt.
func UnlinkIdentity(ctx context.Context, db Querier, playerID int, provider string) (bool, error) {
	tag, err := db.Exec(ctx, `DELETE FROM game.identity WHERE player_id = $1 AND provider = $2
		AND (SELECT count(*) FROM game.identity WHERE player_id = $1) > 1`, playerID, provider)
	return tag.RowsAffected() == 1, err
}

// Identities: verknüpfte Anbieter eines Spielers.
func Identities(ctx context.Context, db Querier, playerID int) ([]string, error) {
	rows, err := db.Query(ctx, `SELECT provider FROM game.identity WHERE player_id = $1 ORDER BY created_at`, playerID)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, pgx.RowTo[string])
}

// CreatePlayerWithIdentity legt bei der Erstanmeldung Spieler und Identität an.
func CreatePlayerWithIdentity(ctx context.Context, db Querier, name, provider, subject string) (*Player, error) {
	// Neue Spieler kennen die aktuelle Version schon (keine Neuigkeiten von früher).
	p, err := scanPlayer(db.QueryRow(ctx, `INSERT INTO game.player (name, seen_release) VALUES ($1, $2) RETURNING `+playerCols,
		name, release.Current()))
	var pe *pgconn.PgError
	if errors.As(err, &pe) && pe.Code == "23505" {
		return nil, ErrNameTaken
	}
	if err != nil {
		return nil, err
	}
	if _, err := db.Exec(ctx, `INSERT INTO game.identity (provider, subject, player_id) VALUES ($1, $2, $3)`,
		provider, subject, p.ID); err != nil {
		return nil, err
	}
	return p, nil
}

// CreateSession: neue Sitzung; liefert den Schlüssel fürs Cookie.
func CreateSession(ctx context.Context, db Querier, playerID int) (string, error) {
	token, hash := NewToken()
	_, err := db.Exec(ctx, `INSERT INTO game.session (token_hash, player_id, expires_at) VALUES ($1, $2, $3)`,
		hash, playerID, time.Now().Add(SessionTTL))
	return token, err
}

// SessionPlayer: Spieler einer gültigen Sitzung. Die Laufzeit wird verlängert, höchstens einmal am Tag
// (die Abfrage läuft bei jedem Aufruf, also alle paar Sekunden).
func SessionPlayer(ctx context.Context, db Querier, token string) (*Player, error) {
	hash := TokenHash(token)
	var playerID int
	var expires time.Time
	err := db.QueryRow(ctx, `SELECT player_id, expires_at FROM game.session WHERE token_hash = $1 AND expires_at > now()`,
		hash).Scan(&playerID, &expires)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, err
	}
	if time.Until(expires) < SessionTTL-24*time.Hour {
		if _, err := db.Exec(ctx, `UPDATE game.session SET expires_at = $2 WHERE token_hash = $1`,
			hash, time.Now().Add(SessionTTL)); err != nil {
			return nil, err
		}
	}
	return GetPlayer(ctx, db, playerID)
}

// DeleteSession: abmelden.
func DeleteSession(ctx context.Context, db Querier, token string) error {
	_, err := db.Exec(ctx, `DELETE FROM game.session WHERE token_hash = $1`, TokenHash(token))
	return err
}

// CreatePending merkt sich eine bestätigte Anbieter-Kennung, bis der Spieler einen Namen gewählt hat.
func CreatePending(ctx context.Context, db Querier, provider, subject string) (string, error) {
	token, hash := NewToken()
	_, err := db.Exec(ctx, `INSERT INTO game.auth_pending (token_hash, provider, subject, expires_at) VALUES ($1, $2, $3, $4)`,
		hash, provider, subject, time.Now().Add(PendingTTL))
	return token, err
}

// Pending: angefangene Erstanmeldung (ErrNotFound, wenn abgelaufen oder unbekannt).
func Pending(ctx context.Context, db Querier, token string) (provider, subject string, err error) {
	err = db.QueryRow(ctx, `SELECT provider, subject FROM game.auth_pending WHERE token_hash = $1 AND expires_at > now()`,
		TokenHash(token)).Scan(&provider, &subject)
	if errors.Is(err, pgx.ErrNoRows) {
		err = ErrNotFound
	}
	return
}

func DeletePending(ctx context.Context, db Querier, token string) error {
	_, err := db.Exec(ctx, `DELETE FROM game.auth_pending WHERE token_hash = $1`, TokenHash(token))
	return err
}

// PurgeAuth löscht abgelaufene Sitzungen und Erstanmeldungen.
func PurgeAuth(ctx context.Context, db Querier) error {
	_, err := db.Exec(ctx, `DELETE FROM game.session WHERE expires_at < now()`)
	if err == nil {
		_, err = db.Exec(ctx, `DELETE FROM game.auth_pending WHERE expires_at < now()`)
	}
	return err
}
