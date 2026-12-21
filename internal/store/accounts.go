package store

import (
	"context"
	_ "embed"
	"errors"
	"slices"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
)

// Kontenverzeichnis mehrerer Welten (accounts.sql): Portal und Welten teilen es sich, jede Welt hat
// ihren Spielstand in einer eigenen Datenbank. Die Funktionen bekommen die Verbindung zum Verzeichnis.

//go:embed accounts.sql
var accountsSQL string

const (
	TicketTTL     = 2 * time.Minute  // Übergabe Portal → Welt (login, linked): der Browser folgt sofort
	LinkTicketTTL = 10 * time.Minute // Welt → Portal → Anbieter → Portal (link)
)

// Arten der Übergabeschlüssel (accounts.ticket.kind).
const (
	TicketLogin  = "login"
	TicketLink   = "link"
	TicketLinked = "linked"
)

// MigrateAccounts legt das Verzeichnis an bzw. zieht es nach.
func MigrateAccounts(ctx context.Context, db Querier) error {
	_, err := db.Exec(ctx, accountsSQL)
	return err
}

// World: eine Spielwelt im Verzeichnis.
type World struct {
	ID       string `json:"id"`
	Name     string `json:"name"`
	NameEn   string `json:"name_en"`
	Region   string `json:"region"`
	RegionEn string `json:"region_en"`
	URL      string `json:"url"`
	Open     bool   `json:"open"`
	Players  int    `json:"players"` // nur Worlds
}

// RegisterWorld trägt die Welt ein bzw. aktualisiert ihre Angaben (beim Start ihres Servers).
func RegisterWorld(ctx context.Context, db Querier, w World) error {
	_, err := db.Exec(ctx, `
		INSERT INTO accounts.world (id, name, name_en, region, region_en, url, open) VALUES ($1, $2, $3, $4, $5, $6, $7)
		ON CONFLICT (id) DO UPDATE SET name = EXCLUDED.name, name_en = EXCLUDED.name_en, region = EXCLUDED.region,
		  region_en = EXCLUDED.region_en, url = EXCLUDED.url, open = EXCLUDED.open, updated_at = now()`,
		w.ID, w.Name, w.NameEn, w.Region, w.RegionEn, w.URL, w.Open)
	return err
}

const worldCols = `w.id, w.name, w.name_en, w.region, w.region_en, w.url, w.open`

// Worlds: alle Welten mit Spielerzahl, nach ID.
func Worlds(ctx context.Context, db Querier) ([]World, error) {
	rows, err := db.Query(ctx, `SELECT `+worldCols+`, (SELECT count(*) FROM accounts.account a WHERE a.world_id = w.id)
		FROM accounts.world w ORDER BY w.id`)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, func(row pgx.CollectableRow) (World, error) {
		var w World
		err := row.Scan(&w.ID, &w.Name, &w.NameEn, &w.Region, &w.RegionEn, &w.URL, &w.Open, &w.Players)
		return w, err
	})
}

// GetWorld: eine Welt (ErrNotFound, wenn unbekannt).
func GetWorld(ctx context.Context, db Querier, id string) (*World, error) {
	var w World
	err := db.QueryRow(ctx, `SELECT `+worldCols+` FROM accounts.world w WHERE w.id = $1`, id).
		Scan(&w.ID, &w.Name, &w.NameEn, &w.Region, &w.RegionEn, &w.URL, &w.Open)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, ErrNotFound
	}
	return &w, err
}

// Account: Konto im Verzeichnis.
type Account struct {
	ID       int
	Name     string
	WorldID  string
	PlayerID *int // nil, bis die Welt den Spieler angelegt hat
}

func scanAccount(row pgx.Row) (*Account, error) {
	var a Account
	err := row.Scan(&a.ID, &a.Name, &a.WorldID, &a.PlayerID)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, err
	}
	return &a, nil
}

// AccountByIdentity: Konto zu einer Anbieter-Kennung (ErrNotFound, wenn keins).
func AccountByIdentity(ctx context.Context, db Querier, provider, subject string) (*Account, error) {
	return scanAccount(db.QueryRow(ctx, `SELECT a.id, a.name, a.world_id, a.player_id FROM accounts.account a
		JOIN accounts.identity i ON i.account_id = a.id WHERE i.provider = $1 AND i.subject = $2`, provider, subject))
}

// AccountOfPlayer: Konto eines Spielers der Welt (ErrNotFound, wenn keins).
func AccountOfPlayer(ctx context.Context, db Querier, worldID string, playerID int) (*Account, error) {
	return scanAccount(db.QueryRow(ctx, `SELECT id, name, world_id, player_id FROM accounts.account
		WHERE world_id = $1 AND player_id = $2`, worldID, playerID))
}

func getAccount(ctx context.Context, db Querier, id int) (*Account, error) {
	return scanAccount(db.QueryRow(ctx, `SELECT id, name, world_id, player_id FROM accounts.account WHERE id = $1`, id))
}

// CreateAccount legt ein Konto mit seiner ersten Anmeldung an (ErrNameTaken, wenn der Name auf
// irgendeiner Welt schon vergeben ist).
func CreateAccount(ctx context.Context, db Querier, name, worldID, provider, subject string) (*Account, error) {
	a, err := scanAccount(db.QueryRow(ctx, `INSERT INTO accounts.account (name, world_id) VALUES ($1, $2)
		RETURNING id, name, world_id, player_id`, name, worldID))
	var pe *pgconn.PgError
	if errors.As(err, &pe) && pe.Code == "23505" {
		return nil, ErrNameTaken
	}
	if err != nil {
		return nil, err
	}
	if _, err := db.Exec(ctx, `INSERT INTO accounts.identity (provider, subject, account_id) VALUES ($1, $2, $3)`,
		provider, subject, a.ID); err != nil {
		return nil, err
	}
	return a, nil
}

// SetAccountPlayer: Die Welt hat den Spieler angelegt.
func SetAccountPlayer(ctx context.Context, db Querier, accountID, playerID int) error {
	_, err := db.Exec(ctx, `UPDATE accounts.account SET player_id = $2 WHERE id = $1`, accountID, playerID)
	return err
}

// AddAccountIdentity verknüpft eine weitere Anbieter-Kennung. false, wenn sie einem anderen Konto
// gehört oder das Konto bei diesem Anbieter schon eine andere hat.
func AddAccountIdentity(ctx context.Context, db Querier, accountID int, provider, subject string) (bool, error) {
	tag, err := db.Exec(ctx, `INSERT INTO accounts.identity (provider, subject, account_id) VALUES ($1, $2, $3)
		ON CONFLICT DO NOTHING`, provider, subject, accountID)
	if err != nil {
		return false, err
	}
	if tag.RowsAffected() == 1 {
		return true, nil
	}
	owner, err := AccountByIdentity(ctx, db, provider, subject)
	return err == nil && owner.ID == accountID, nil
}

// RemoveAccountIdentity löst eine Verknüpfung (nach UnlinkIdentity in der Welt).
func RemoveAccountIdentity(ctx context.Context, db Querier, worldID string, playerID int, provider string) error {
	_, err := db.Exec(ctx, `DELETE FROM accounts.identity WHERE provider = $3
		AND account_id = (SELECT id FROM accounts.account WHERE world_id = $1 AND player_id = $2)`, worldID, playerID, provider)
	return err
}

// DeleteAccountOf löscht das Konto eines Spielers (nach dem Löschen in der Welt). Der Name wird frei, und
// beim nächsten Anmelden wählt der Spieler wieder eine Welt.
func DeleteAccountOf(ctx context.Context, db Querier, worldID string, playerID int) error {
	_, err := db.Exec(ctx, `DELETE FROM accounts.account WHERE world_id = $1 AND player_id = $2`, worldID, playerID)
	return err
}

// SyncPlayer: Spieler einer Welt, wie er im Verzeichnis stehen soll.
type SyncPlayer struct {
	ID         int
	Name       string
	Identities [][2]string // Anbieter, Kennung
}

// SyncWorldPlayers trägt Spieler der Welt nach, die noch kein Konto im Verzeichnis haben (beim Umstieg
// von einer einzelnen Welt; danach entstehen Konten über das Portal). Liefert die Spieler, die wegen
// eines auf einer anderen Welt vergebenen Namens oder einer dort verknüpften Kennung nicht ganz
// eingetragen werden konnten.
func SyncWorldPlayers(ctx context.Context, db Querier, worldID string, players []SyncPlayer) (added int, skipped []string, err error) {
	for _, p := range players {
		a, err := AccountOfPlayer(ctx, db, worldID, p.ID)
		if errors.Is(err, ErrNotFound) {
			a, err = scanAccount(db.QueryRow(ctx, `INSERT INTO accounts.account (name, world_id, player_id) VALUES ($1, $2, $3)
				ON CONFLICT (name) DO NOTHING RETURNING id, name, world_id, player_id`, p.Name, worldID, p.ID))
			if errors.Is(err, ErrNotFound) {
				skipped = append(skipped, p.Name)
				continue
			}
			if err == nil {
				added++
			}
		}
		if err != nil {
			return added, skipped, err
		}
		for _, id := range p.Identities {
			ok, err := AddAccountIdentity(ctx, db, a.ID, id[0], id[1])
			if err != nil {
				return added, skipped, err
			}
			if !ok {
				skipped = append(skipped, p.Name+" ("+id[0]+")")
			}
		}
	}
	return added, skipped, nil
}

// CreatePortalPending merkt sich eine bestätigte Kennung, bis der Spieler Welt und Namen gewählt hat.
func CreatePortalPending(ctx context.Context, db Querier, provider, subject string) (string, error) {
	token, hash := NewToken()
	_, err := db.Exec(ctx, `INSERT INTO accounts.pending (token_hash, provider, subject, expires_at) VALUES ($1, $2, $3, $4)`,
		hash, provider, subject, time.Now().Add(PendingTTL))
	return token, err
}

// PortalPending: angefangene Erstanmeldung im Portal (ErrNotFound, wenn abgelaufen oder unbekannt).
func PortalPending(ctx context.Context, db Querier, token string) (provider, subject string, err error) {
	err = db.QueryRow(ctx, `SELECT provider, subject FROM accounts.pending WHERE token_hash = $1 AND expires_at > now()`,
		TokenHash(token)).Scan(&provider, &subject)
	if errors.Is(err, pgx.ErrNoRows) {
		err = ErrNotFound
	}
	return
}

func DeletePortalPending(ctx context.Context, db Querier, token string) error {
	_, err := db.Exec(ctx, `DELETE FROM accounts.pending WHERE token_hash = $1`, TokenHash(token))
	return err
}

// Ticket: einmaliger Schlüssel zwischen Portal und Welt.
type Ticket struct {
	Kind              string
	WorldID           string
	AccountID         int
	Provider, Subject string
}

// NewTicket legt einen Schlüssel an; liefert ihn für die Adresse.
func NewTicket(ctx context.Context, db Querier, t Ticket, ttl time.Duration) (string, error) {
	token, hash := NewToken()
	_, err := db.Exec(ctx, `INSERT INTO accounts.ticket (token_hash, kind, world_id, account_id, provider, subject, expires_at)
		VALUES ($1, $2, $3, $4, $5, $6, $7)`, hash, t.Kind, t.WorldID, t.AccountID, t.Provider, t.Subject, time.Now().Add(ttl))
	return token, err
}

// TakeTicket löst einen Schlüssel ein (danach ist er verbraucht) – nur, wenn er von dieser Art ist, für
// diese Welt gilt (worldID leer: jede Welt, für das Portal) und nicht abgelaufen ist. Liefert ihn mit dem Konto (ErrNotFound sonst).
func TakeTicket(ctx context.Context, db Querier, token, worldID string, kinds ...string) (*Ticket, *Account, error) {
	var t Ticket
	var valid bool
	err := db.QueryRow(ctx, `DELETE FROM accounts.ticket WHERE token_hash = $1
		RETURNING kind, world_id, account_id, provider, subject, expires_at > now()`, TokenHash(token)).
		Scan(&t.Kind, &t.WorldID, &t.AccountID, &t.Provider, &t.Subject, &valid)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, nil, ErrNotFound
	}
	if err != nil {
		return nil, nil, err
	}
	if !valid || worldID != "" && t.WorldID != worldID || !slices.Contains(kinds, t.Kind) {
		return nil, nil, ErrNotFound
	}
	a, err := getAccount(ctx, db, t.AccountID)
	if err != nil {
		return nil, nil, err
	}
	return &t, a, nil
}

// PurgeAccounts löscht abgelaufene Erstanmeldungen und Schlüssel.
func PurgeAccounts(ctx context.Context, db Querier) error {
	_, err := db.Exec(ctx, `DELETE FROM accounts.pending WHERE expires_at < now()`)
	if err == nil {
		_, err = db.Exec(ctx, `DELETE FROM accounts.ticket WHERE expires_at < now()`)
	}
	return err
}

// PlayersForSync: alle Spieler der Welt mit ihren Anmeldungen (aus der Datenbank der Welt).
func PlayersForSync(ctx context.Context, db Querier) ([]SyncPlayer, error) {
	rows, err := db.Query(ctx, `SELECT p.id, p.name, coalesce(array_agg(i.provider) FILTER (WHERE i.provider IS NOT NULL), '{}'),
		coalesce(array_agg(i.subject) FILTER (WHERE i.provider IS NOT NULL), '{}')
		FROM game.player p LEFT JOIN game.identity i ON i.player_id = p.id GROUP BY p.id ORDER BY p.id`)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, func(row pgx.CollectableRow) (SyncPlayer, error) {
		var p SyncPlayer
		var provs, subs []string
		err := row.Scan(&p.ID, &p.Name, &provs, &subs)
		for i := range provs {
			p.Identities = append(p.Identities, [2]string{provs[i], subs[i]})
		}
		return p, err
	})
}
