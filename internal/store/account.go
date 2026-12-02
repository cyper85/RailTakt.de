package store

import (
	"context"
)

// AccountStats: Kennzahlen für die Seite „Nutzerkonto“.
type AccountStats struct {
	Runs       int     `json:"runs"`
	Passengers float64 `json:"passengers"`
	Revenue    int64   `json:"revenue"` // Fahrgeld insgesamt (Cent)
	Vehicles   int     `json:"vehicles"`
	Bases      int     `json:"bases"`
	Routes     int     `json:"routes"`
	Schedules  int     `json:"schedules"`
}

func LoadAccountStats(ctx context.Context, db Querier, playerID int) (AccountStats, error) {
	var s AccountStats
	err := db.QueryRow(ctx, `
		SELECT (SELECT count(*) FROM game.run WHERE player_id = $1)
		         + coalesce((SELECT runs FROM game.player_totals WHERE player_id = $1), 0),
		       (SELECT coalesce(sum(passengers), 0) FROM game.run WHERE player_id = $1)
		         + coalesce((SELECT passengers FROM game.player_totals WHERE player_id = $1), 0),
		       (SELECT coalesce(sum(revenue), 0) FROM game.run WHERE player_id = $1)
		         + coalesce((SELECT revenue FROM game.player_totals WHERE player_id = $1), 0),
		       (SELECT count(*) FROM game.vehicle WHERE player_id = $1),
		       (SELECT count(*) FROM game.base WHERE player_id = $1),
		       (SELECT count(*) FROM game.route WHERE player_id = $1),
		       (SELECT count(*) FROM game.schedule WHERE player_id = $1)`, playerID).
		Scan(&s.Runs, &s.Passengers, &s.Revenue, &s.Vehicles, &s.Bases, &s.Routes, &s.Schedules)
	return s, err
}

// DeletePlayer löscht einen Spieler mit allem, was ihm gehört: Umläufe, Freischaltungen,
// Buchungen, Fahrten (auch laufende), Fahrzeuge, Basen, Zugläufe und Schnellauswahl.
func DeletePlayer(ctx context.Context, db Querier, playerID int) error {
	for _, q := range []string{
		`DELETE FROM game.schedule WHERE player_id = $1`, // mit Fahrzeugzuordnung und Protokoll
		`DELETE FROM game.unlock WHERE player_id = $1`,
		`DELETE FROM game.ledger WHERE player_id = $1`,
		`DELETE FROM game.run WHERE player_id = $1`,
		`DELETE FROM game.vehicle WHERE player_id = $1`,
		`DELETE FROM game.base WHERE player_id = $1`,
		`DELETE FROM game.route WHERE player_id = $1`,
		`DELETE FROM game.player_preset WHERE player_id = $1`,
		`DELETE FROM game.player WHERE id = $1`,
	} {
		if _, err := db.Exec(ctx, q, playerID); err != nil {
			return err
		}
	}
	return nil
}
