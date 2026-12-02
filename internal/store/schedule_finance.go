package store

import (
	"context"
	"time"
)

// ScheduleFinance: Einnahmen und Ausgaben eines Umlaufs in einem Zeitraum (Cent; Ausgaben positiv).
// Zugeordnet über die Takttrassen: Jede Fahrt eines Umlaufs ist mit ihrer Reservierung verknüpft.
// Werkstattbesuche ohne Fahrtbezug lassen sich keinem Umlauf zuordnen und fehlen hier.
type ScheduleFinance struct {
	Runs        int     `json:"runs"`        // Fahrten
	Passengers  float64 `json:"passengers"`  // eingestiegene Fahrgäste
	Revenue     int64   `json:"revenue"`     // Fahrgeld und Fracht
	Fees        int64   `json:"fees"`        // Trassengebühren
	Reservation int64   `json:"reservation"` // Takttrassen (Reservierungsgebühren)
	Surcharge   int64   `json:"surcharge"`   // Betriebszuschlag historischer Züge
	Repairs     int64   `json:"repairs"`     // Entstören unterwegs
}

// ScheduleFinances: je Umlauf des Spielers die Summen der Fahrten, die seit since (echte Zeit) abgefahren
// sind, und der Takttrassen mit Abfahrt ab sinceGame (Spielsekunden, derselbe Zeitpunkt).
func ScheduleFinances(ctx context.Context, db Querier, playerID int, since time.Time, sinceGame float64) (map[int]*ScheduleFinance, error) {
	out := map[int]*ScheduleFinance{}
	get := func(id int) *ScheduleFinance {
		if out[id] == nil {
			out[id] = &ScheduleFinance{}
		}
		return out[id]
	}
	// Fahrten des Umlaufs (über die Takttrassen), dazu ihre Buchungen in einem Durchgang je Fahrt
	rows, err := db.Query(ctx, `
		WITH rs AS (
		  SELECT res.schedule_id, r.id, r.passengers, r.revenue
		  FROM game.reservation res JOIN game.run r ON r.id = res.run_id
		  WHERE res.player_id = $1 AND r.departed_at >= $2
		), l AS (
		  SELECT run_id,
		         coalesce(-sum(amount) FILTER (WHERE kind = 'fee'), 0) AS fee,
		         coalesce(-sum(amount) FILTER (WHERE kind = 'historic'), 0) AS historic,
		         coalesce(-sum(amount) FILTER (WHERE kind = 'repair'), 0) AS repair
		  FROM game.ledger WHERE run_id IN (SELECT id FROM rs) AND kind IN ('fee', 'historic', 'repair')
		  GROUP BY run_id
		)
		SELECT rs.schedule_id, count(*), coalesce(sum(rs.passengers), 0), coalesce(sum(rs.revenue), 0)::bigint,
		       coalesce(sum(l.fee), 0)::bigint, coalesce(sum(l.historic), 0)::bigint, coalesce(sum(l.repair), 0)::bigint
		FROM rs LEFT JOIN l ON l.run_id = rs.id
		GROUP BY rs.schedule_id`, playerID, since)
	if err != nil {
		return nil, err
	}
	for rows.Next() {
		var id int
		var f ScheduleFinance
		if err := rows.Scan(&id, &f.Runs, &f.Passengers, &f.Revenue, &f.Fees, &f.Surcharge, &f.Repairs); err != nil {
			rows.Close()
			return nil, err
		}
		*get(id) = f
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return nil, err
	}
	// Takttrassen: Gebühr der Reservierungen, deren Abfahrt im Zeitraum lag (genutzt oder verfallen)
	rows, err = db.Query(ctx, `
		SELECT schedule_id, coalesce(sum(fee), 0) FROM game.reservation
		WHERE player_id = $1 AND status IN ('used', 'expired') AND dep >= $2
		GROUP BY schedule_id`, playerID, sinceGame)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var id int
		var fee int64
		if err := rows.Scan(&id, &fee); err != nil {
			return nil, err
		}
		get(id).Reservation = fee
	}
	return out, rows.Err()
}
