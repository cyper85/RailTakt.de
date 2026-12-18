package store

import (
	"context"
	"time"
	"trainsimulator/internal/msg"
)

// Infra ist der Zustand der Infrastrukturkasse (eine Zeile, siehe game.sql).
type Infra struct {
	Balance         int64
	FeeLevel        float64
	LastHour        int64
	LastDay         int64
	EventFee        float64
	EventFeeUntil   int64
	EventPrice      float64
	EventPriceUntil int64
}

// EnsureInfra legt die Kasse an, falls es sie noch nicht gibt.
func EnsureInfra(ctx context.Context, db Querier, startCents, hour int64) error {
	_, err := db.Exec(ctx, `INSERT INTO game.infra (id, balance, last_hour, last_day) VALUES (1, $1, $2, $3)
		ON CONFLICT (id) DO NOTHING`, startCents, hour, hour/24)
	return err
}

func GetInfra(ctx context.Context, db Querier) (Infra, error) {
	var i Infra
	err := db.QueryRow(ctx, `SELECT balance, fee_level, last_hour, last_day, event_fee, event_fee_until, event_price, event_price_until
		FROM game.infra WHERE id = 1`).Scan(&i.Balance, &i.FeeLevel, &i.LastHour, &i.LastDay, &i.EventFee, &i.EventFeeUntil,
		&i.EventPrice, &i.EventPriceUntil)
	return i, err
}

// SaveInfraState schreibt Regelkreis, Abrechnungsstand und Ereignisse (nicht den Kassenstand –
// der ändert sich nur über InfraBook).
func SaveInfraState(ctx context.Context, db Querier, i Infra) error {
	_, err := db.Exec(ctx, `UPDATE game.infra SET fee_level = $1, last_hour = $2, last_day = $3, event_fee = $4,
		event_fee_until = $5, event_price = $6, event_price_until = $7 WHERE id = 1`,
		i.FeeLevel, i.LastHour, i.LastDay, i.EventFee, i.EventFeeUntil, i.EventPrice, i.EventPriceUntil)
	return err
}

// InfraBook bucht auf die Kasse (amount > 0: Einnahme, < 0: Ausgabe).
func InfraBook(ctx context.Context, db Querier, hour, amount int64, kind string, playerID *int, text string) error {
	if amount == 0 {
		return nil
	}
	if _, err := db.Exec(ctx, `INSERT INTO game.infra_ledger (hour, amount, kind, player_id, text) VALUES ($1,$2,$3,$4,$5)`,
		hour, amount, kind, playerID, text); err != nil {
		return err
	}
	_, err := db.Exec(ctx, `UPDATE game.infra SET balance = balance + $1 WHERE id = 1`, amount)
	return err
}

// MarkPathUse merkt sich, dass diese Strecken in dieser Spielstunde befahren wurden.
func MarkPathUse(ctx context.Context, db Querier, paths []int, hour int64) error {
	_, err := db.Exec(ctx, `INSERT INTO game.infra_path_use (path_id, last_hour) SELECT DISTINCT unnest($1::int[]), $2::bigint
		ON CONFLICT (path_id) DO UPDATE SET last_hour = GREATEST(game.infra_path_use.last_hour, excluded.last_hour)`, paths, hour)
	return err
}

// MarkStationUse merkt sich angefahrene Stationen (mit Größenklasse).
func MarkStationUse(ctx context.Context, db Querier, keys []string, classes []int, hour int64) error {
	_, err := db.Exec(ctx, `INSERT INTO game.infra_station_use (station_key, class, last_hour)
		SELECT DISTINCT ON (k) k, c, $3::bigint FROM unnest($1::text[], $2::int[]) AS t(k, c)
		ON CONFLICT (station_key) DO UPDATE SET last_hour = GREATEST(game.infra_station_use.last_hour, excluded.last_hour),
		    class = excluded.class`, keys, classes, hour)
	return err
}

// UsedPaths: seit Spielstunde from genutzte Strecken.
func UsedPaths(ctx context.Context, db Querier, from int64) ([]int, error) {
	rows, err := db.Query(ctx, `SELECT path_id FROM game.infra_path_use WHERE last_hour >= $1`, from)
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

// UsedStationClasses: Größenklassen der seit Spielstunde from angefahrenen Stationen.
func UsedStationClasses(ctx context.Context, db Querier, from int64) ([]int, error) {
	rows, err := db.Query(ctx, `SELECT class FROM game.infra_station_use WHERE last_hour >= $1`, from)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []int
	for rows.Next() {
		var c int
		if err := rows.Scan(&c); err != nil {
			return nil, err
		}
		out = append(out, c)
	}
	return out, rows.Err()
}

// InfraPoint: Bewegungen der Kasse je Zeitabschnitt.
type InfraPoint struct {
	Bucket   int64 `json:"bucket"`
	Fees     int64 `json:"fees"`     // Gebühren aller Spieler (+)
	Own      int64 `json:"own"`      // davon eigene (+)
	Wear     int64 `json:"wear"`     // Verschleiß (−)
	Track    int64 `json:"track"`    // Grundkosten Strecken (−)
	Stations int64 `json:"stations"` // Grundkosten Stationen (−)
	State    int64 `json:"state"`    // Entnahme des Landes (−)
	Other    int64 `json:"other"`    // Ereignisse u. a.
}

// InfraSeries: Kassenbewegungen je Stunde (bucket 1) bzw. Tag (24) ab Spielstunde from.
func InfraSeries(ctx context.Context, db Querier, playerID int, from, bucket int64) ([]InfraPoint, error) {
	rows, err := db.Query(ctx, `
		SELECT floor(hour::float8 / $3)::bigint AS b,
		       coalesce(sum(amount) FILTER (WHERE kind = 'fees'), 0),
		       coalesce(sum(amount) FILTER (WHERE kind = 'fees' AND player_id = $1), 0),
		       coalesce(sum(amount) FILTER (WHERE kind = 'wear'), 0),
		       coalesce(sum(amount) FILTER (WHERE kind = 'track'), 0),
		       coalesce(sum(amount) FILTER (WHERE kind = 'stations'), 0),
		       coalesce(sum(amount) FILTER (WHERE kind = 'state'), 0),
		       coalesce(sum(amount) FILTER (WHERE kind NOT IN ('fees', 'wear', 'track', 'stations', 'state')), 0)
		FROM game.infra_ledger WHERE hour >= $2 GROUP BY b ORDER BY b`, playerID, from, bucket)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []InfraPoint{}
	for rows.Next() {
		var p InfraPoint
		if err := rows.Scan(&p.Bucket, &p.Fees, &p.Own, &p.Wear, &p.Track, &p.Stations, &p.State, &p.Other); err != nil {
			return nil, err
		}
		out = append(out, p)
	}
	return out, rows.Err()
}

// UpkeepSince: Instandhaltung (Cent, positiv) seit Spielstunde from.
func UpkeepSince(ctx context.Context, db Querier, from int64) (int64, error) {
	var s int64
	err := db.QueryRow(ctx, `SELECT coalesce(-sum(amount), 0) FROM game.infra_ledger
		WHERE hour >= $1 AND kind IN ('wear', 'track', 'stations')`, from).Scan(&s)
	return s, err
}

// WeekRevenue: Fahrgeld und Fracht eines Spielers seit since (echte Zeit), Cent.
func WeekRevenue(ctx context.Context, db Querier, playerID int, since time.Time) (int64, error) {
	var s int64
	err := db.QueryRow(ctx, `SELECT coalesce(sum(amount), 0) FROM game.ledger
		WHERE player_id = $1 AND kind IN ('fares', 'freight') AND at >= $2`, playerID, since).Scan(&s)
	return s, err
}

// ── Nachrichten ──────────────────────────────────────────────────────────────

type News struct {
	ID       int64     `json:"id"`
	At       time.Time `json:"at"`
	GameTime float64   `json:"game_time"`
	PlayerID *int      `json:"-"`
	Kind     string    `json:"kind"`
	Key      string    `json:"-"`
	Title    *msg.Msg  `json:"title"` // Meldungen, gespeichert als JSON-Text (alte Nachrichten: Klartext)
	Body     *msg.Msg  `json:"body,omitempty"`
	Lon      *float64  `json:"lon,omitempty"`
	Lat      *float64  `json:"lat,omitempty"`
}

// AddNews legt eine Nachricht an – gibt es sie (gleicher Schlüssel) schon, passiert nichts.
// Liefert true, wenn sie neu war.
func AddNews(ctx context.Context, db Querier, n News) (bool, error) {
	tag, err := db.Exec(ctx, `INSERT INTO game.news (game_time, player_id, kind, key, title, body, lon, lat)
		VALUES ($1,$2,$3,$4,$5,$6,$7,$8) ON CONFLICT DO NOTHING`,
		n.GameTime, n.PlayerID, n.Kind, n.Key, msg.Store(n.Title), msg.Store(n.Body), n.Lon, n.Lat)
	if err != nil {
		return false, err
	}
	return tag.RowsAffected() > 0, nil
}

// ListNews: die letzten Nachrichten für einen Spieler (globale und eigene).
func ListNews(ctx context.Context, db Querier, playerID, limit int) ([]News, error) {
	rows, err := db.Query(ctx, `SELECT id, at, game_time, kind, title, body, lon, lat FROM game.news
		WHERE player_id IS NULL OR player_id = $1 ORDER BY id DESC LIMIT $2`, playerID, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []News{}
	for rows.Next() {
		var n News
		var title, body string
		if err := rows.Scan(&n.ID, &n.At, &n.GameTime, &n.Kind, &title, &body, &n.Lon, &n.Lat); err != nil {
			return nil, err
		}
		n.Title, n.Body = msg.Parse(title), msg.Parse(body)
		out = append(out, n)
	}
	return out, rows.Err()
}

// ── Nachfrage-Ereignisse ─────────────────────────────────────────────────────

// AddDemandEvent: Nachfrage an einer Station × factor bis zur Spielstunde until.
func AddDemandEvent(ctx context.Context, db Querier, key string, factor float64, until int64) error {
	_, err := db.Exec(ctx, `INSERT INTO game.demand_event (station_key, factor, until_hour) VALUES ($1,$2,$3)
		ON CONFLICT DO NOTHING`, key, factor, until)
	return err
}

// ActiveDemandEvents: Faktor je Station (bei mehreren das Produkt) für Ereignisse bis mindestens hour.
func ActiveDemandEvents(ctx context.Context, db Querier, hour int64) (map[string]float64, error) {
	rows, err := db.Query(ctx, `SELECT station_key, factor FROM game.demand_event WHERE until_hour >= $1`, hour)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := map[string]float64{}
	for rows.Next() {
		var k string
		var f float64
		if err := rows.Scan(&k, &f); err != nil {
			return nil, err
		}
		if old, ok := out[k]; ok {
			f *= old
		}
		out[k] = f
	}
	return out, rows.Err()
}

// InfraFirstHour: erste Spielstunde mit Kassenbuchungen (ok = false: noch keine).
func InfraFirstHour(ctx context.Context, db Querier) (int64, bool, error) {
	var h *int64
	if err := db.QueryRow(ctx, `SELECT min(hour) FROM game.infra_ledger`).Scan(&h); err != nil {
		return 0, false, err
	}
	if h == nil {
		return 0, false, nil
	}
	return *h, true, nil
}
