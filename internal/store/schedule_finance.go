package store

import (
	"context"
	"errors"

	"github.com/jackc/pgx/v5"
)

// ScheduleFinance: Einnahmen und Ausgaben eines Umlaufs in einem Zeitraum (Cent; Ausgaben positiv).
// Gezählt wird beim Buchen je Umlauf und Spielstunde (game.stat_schedule) – unabhängig von den Fahrten,
// die nach einiger Zeit gelöscht werden (PurgeRuns). Werkstattbesuche ohne Fahrtbezug fehlen.
type ScheduleFinance struct {
	Runs        int     `json:"runs"`        // Fahrten
	Passengers  float64 `json:"passengers"`  // eingestiegene Fahrgäste
	Revenue     int64   `json:"revenue"`     // Fahrgeld, Fracht, Sonderzug-Pauschalen
	Fees        int64   `json:"fees"`        // Trassengebühren
	Reservation int64   `json:"reservation"` // Takttrassen (Reservierungsgebühren, abzüglich Erstattungen)
	Surcharge   int64   `json:"surcharge"`   // Betriebszuschlag historischer Züge
	Repairs     int64   `json:"repairs"`     // Entstören unterwegs
}

// ScheduleStat: ein Beitrag zur Statistik eines Umlaufs in einer Spielstunde.
type ScheduleStat struct {
	ScheduleID, PlayerID int
	Hour                 int64
	ScheduleFinance
}

// AddScheduleStat addiert einen Beitrag (ScheduleID 0: nichts zu tun).
func AddScheduleStat(ctx context.Context, db Querier, s ScheduleStat) error {
	if s.ScheduleID == 0 {
		return nil
	}
	_, err := db.Exec(ctx, `
		INSERT INTO game.stat_schedule (schedule_id, player_id, hour, runs, passengers, revenue, fees, reservation, surcharge, repairs)
		VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10)
		ON CONFLICT (schedule_id, hour) DO UPDATE SET
		    runs = game.stat_schedule.runs + excluded.runs,
		    passengers = game.stat_schedule.passengers + excluded.passengers,
		    revenue = game.stat_schedule.revenue + excluded.revenue,
		    fees = game.stat_schedule.fees + excluded.fees,
		    reservation = game.stat_schedule.reservation + excluded.reservation,
		    surcharge = game.stat_schedule.surcharge + excluded.surcharge,
		    repairs = game.stat_schedule.repairs + excluded.repairs`,
		s.ScheduleID, s.PlayerID, s.Hour, s.Runs, s.Passengers, s.Revenue, s.Fees, s.Reservation, s.Surcharge, s.Repairs)
	return err
}

// ScheduleFinances: je Umlauf des Spielers die Summen ab Spielstunde fromHour.
func ScheduleFinances(ctx context.Context, db Querier, playerID int, fromHour int64) (map[int]*ScheduleFinance, error) {
	rows, err := db.Query(ctx, `
		SELECT schedule_id, sum(runs), sum(passengers), sum(revenue), sum(fees), sum(reservation), sum(surcharge), sum(repairs)
		FROM game.stat_schedule WHERE player_id = $1 AND hour >= $2 GROUP BY schedule_id`, playerID, fromHour)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := map[int]*ScheduleFinance{}
	for rows.Next() {
		var id int
		f := &ScheduleFinance{}
		if err := rows.Scan(&id, &f.Runs, &f.Passengers, &f.Revenue, &f.Fees, &f.Reservation, &f.Surcharge, &f.Repairs); err != nil {
			return nil, err
		}
		out[id] = f
	}
	return out, rows.Err()
}

// ScheduleOfRun: Umlauf einer Fahrt (über ihre Takttrasse), 0 = keiner.
func ScheduleOfRun(ctx context.Context, db Querier, runID int) (int, error) {
	var id int
	err := db.QueryRow(ctx, `SELECT schedule_id FROM game.reservation WHERE run_id = $1 LIMIT 1`, runID).Scan(&id)
	if errors.Is(err, pgx.ErrNoRows) {
		return 0, nil
	}
	return id, err
}

// PurgeRuns löscht gefahrene Fahrten, deren Daten nur noch statistisch gebraucht werden: beendet
// (angekommen oder abgeschleppt), vollständig abgerechnet, mindestens 10 Minuten her, dasselbe Fahrzeug
// hat danach schon eine weitere Fahrt beendet (die letzte Fahrt je Fahrzeug bleibt – aus ihr folgt, wo
// die Lok steht), und kein offener Sonderzug-Auftrag hängt daran. Fahrten, Fahrgäste und Einnahmen
// wandern vorher in die Gesamtsummen des Spielers (game.player_totals). Höchstens limit Fahrten je Aufruf.
func PurgeRuns(ctx context.Context, db Querier, limit int) (int64, error) {
	tag, err := db.Exec(ctx, `
		WITH del AS (
		  SELECT r.id, r.player_id, r.passengers, r.revenue FROM game.run r
		  WHERE r.status <> 'running'
		    AND (r.halt_keys IS NULL OR r.halts_done >= jsonb_array_length(r.halt_keys))
		    AND r.arrives_at < now() - interval '10 minutes'
		    AND EXISTS (SELECT 1 FROM game.run n WHERE n.vehicle_id = r.vehicle_id AND n.id > r.id AND n.status <> 'running')
		    AND NOT EXISTS (SELECT 1 FROM game.charter c WHERE c.run_id = r.id AND c.status IN ('accepted', 'running'))
		  ORDER BY r.id LIMIT $1
		), totals AS (
		  INSERT INTO game.player_totals (player_id, runs, passengers, revenue)
		  SELECT player_id, count(*), sum(passengers), sum(revenue) FROM del GROUP BY player_id
		  ON CONFLICT (player_id) DO UPDATE SET
		      runs = game.player_totals.runs + excluded.runs,
		      passengers = game.player_totals.passengers + excluded.passengers,
		      revenue = game.player_totals.revenue + excluded.revenue
		)
		DELETE FROM game.run WHERE id IN (SELECT id FROM del)`, limit)
	return tag.RowsAffected(), err
}
