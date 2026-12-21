package store

import (
	"context"
	"fmt"
)

// RouteStat ist ein Beitrag zur Statistik eines Zuglaufs in einer Spielstunde (alles wird
// aufaddiert; Peak nur, wenn höher).
type RouteStat struct {
	PlayerID, RouteID  int
	Hour               int64
	RouteName          string
	Runs, StarterRuns  int
	HistoricRuns       int // Fahrten mit historischen Zügen (Ansehen)
	Halts              int // Halte der Fahrten (ohne Start und Betriebshalte)
	TrackChanges       int // davon mit festem Gleis auf ein anderes ausgewichen (Ansehen)
	Boarded, Alighted  float64
	LeftBehind         float64
	PKM, CKM, CrowdPKM float64
	CrowdWPKM          float64 // Stehende, gewichtet nach Zugart (game.StandingWeight)
	Peak               float64
	PeakAt             string
	Fares, Freight     int64
	Fees               int64
	Wagons             int
	DelayS             float64
	Breakdowns         int
}

// AddRouteStat addiert einen Beitrag.
func AddRouteStat(ctx context.Context, db Querier, s RouteStat) error {
	_, err := db.Exec(ctx, `
		INSERT INTO game.stat_route (player_id, route_id, hour, route_name, runs, starter_runs, boarded, alighted,
		    left_behind, pkm, ckm, crowd_pkm, peak, peak_at, fares, freight, fees, wagons, delay_s, breakdowns, historic_runs, crowd_wpkm,
		    halts, track_changes)
		VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12,$13,$14,$15,$16,$17,$18,$19,$20,$21,$22,$23,$24)
		ON CONFLICT (player_id, route_id, hour) DO UPDATE SET
		    route_name = CASE WHEN excluded.route_name <> '' THEN excluded.route_name ELSE game.stat_route.route_name END,
		    runs = game.stat_route.runs + excluded.runs,
		    starter_runs = game.stat_route.starter_runs + excluded.starter_runs,
		    historic_runs = game.stat_route.historic_runs + excluded.historic_runs,
		    halts = game.stat_route.halts + excluded.halts,
		    track_changes = game.stat_route.track_changes + excluded.track_changes,
		    boarded = game.stat_route.boarded + excluded.boarded,
		    alighted = game.stat_route.alighted + excluded.alighted,
		    left_behind = game.stat_route.left_behind + excluded.left_behind,
		    pkm = game.stat_route.pkm + excluded.pkm,
		    ckm = game.stat_route.ckm + excluded.ckm,
		    crowd_pkm = game.stat_route.crowd_pkm + excluded.crowd_pkm,
		    crowd_wpkm = game.stat_route.crowd_wpkm + excluded.crowd_wpkm,
		    peak_at = CASE WHEN excluded.peak > game.stat_route.peak THEN excluded.peak_at ELSE game.stat_route.peak_at END,
		    peak = GREATEST(game.stat_route.peak, excluded.peak),
		    fares = game.stat_route.fares + excluded.fares,
		    freight = game.stat_route.freight + excluded.freight,
		    fees = game.stat_route.fees + excluded.fees,
		    wagons = game.stat_route.wagons + excluded.wagons,
		    delay_s = game.stat_route.delay_s + excluded.delay_s,
		    breakdowns = game.stat_route.breakdowns + excluded.breakdowns`,
		s.PlayerID, s.RouteID, s.Hour, s.RouteName, s.Runs, s.StarterRuns, s.Boarded, s.Alighted,
		s.LeftBehind, s.PKM, s.CKM, s.CrowdPKM, s.Peak, s.PeakAt, s.Fares, s.Freight, s.Fees, s.Wagons, s.DelayS, s.Breakdowns, s.HistoricRuns, s.CrowdWPKM,
		s.Halts, s.TrackChanges)
	return err
}

// AddStationStat addiert Ein-, Aus- und Stehengebliebene an einer Station.
func AddStationStat(ctx context.Context, db Querier, playerID int, key string, hour int64, boarded, alighted, left float64) error {
	_, err := db.Exec(ctx, `
		INSERT INTO game.stat_station (player_id, station_key, hour, boarded, alighted, left_behind, halts)
		VALUES ($1,$2,$3,$4,$5,$6,1)
		ON CONFLICT (player_id, station_key, hour) DO UPDATE SET
		    boarded = game.stat_station.boarded + excluded.boarded,
		    alighted = game.stat_station.alighted + excluded.alighted,
		    left_behind = game.stat_station.left_behind + excluded.left_behind,
		    halts = game.stat_station.halts + 1`,
		playerID, key, hour, boarded, alighted, left)
	return err
}

// PruneStats löscht Statistik, die älter als keepHours Spielstunden ist.
func PruneStats(ctx context.Context, db Querier, nowHour, keepHours int64) error {
	for _, t := range []string{"game.stat_route", "game.stat_station"} {
		if _, err := db.Exec(ctx, `DELETE FROM `+t+` WHERE hour < $1`, nowHour-keepHours); err != nil {
			return err
		}
	}
	return nil
}

// SeriesPoint: Summen eines Zeitabschnitts (Stunde oder Tag).
type SeriesPoint struct {
	Bucket     int64   `json:"bucket"` // Spielstunde bzw. Spieltag
	Runs       int     `json:"runs"`
	Boarded    float64 `json:"boarded"`
	Wagons     int     `json:"wagons"`
	Fares      int64   `json:"fares"`
	Freight    int64   `json:"freight"`
	Fees       int64   `json:"fees"`
	LeftBehind float64 `json:"left_behind"`
	DelayS     float64 `json:"delay_s"`
	Breakdowns int     `json:"breakdowns"`
	PKM        float64 `json:"pkm"`
	CKM        float64 `json:"ckm"`
}

// StatSeries summiert die Zuglauf-Statistik eines Spielers je Stunde (bucket = 1) oder Tag (24)
// ab der Spielstunde from.
func StatSeries(ctx context.Context, db Querier, playerID int, from, bucket int64) ([]SeriesPoint, error) {
	rows, err := db.Query(ctx, `
		SELECT floor(hour::float8 / $3)::bigint AS b, sum(runs), sum(boarded), sum(wagons), sum(fares), sum(freight), sum(fees),
		       sum(left_behind), sum(delay_s), sum(breakdowns), sum(pkm), sum(ckm)
		FROM game.stat_route WHERE player_id = $1 AND hour >= $2 GROUP BY b ORDER BY b`, playerID, from, bucket)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []SeriesPoint{}
	for rows.Next() {
		var p SeriesPoint
		if err := rows.Scan(&p.Bucket, &p.Runs, &p.Boarded, &p.Wagons, &p.Fares, &p.Freight, &p.Fees, &p.LeftBehind,
			&p.DelayS, &p.Breakdowns, &p.PKM, &p.CKM); err != nil {
			return nil, err
		}
		out = append(out, p)
	}
	return out, rows.Err()
}

// CostPoint: Ausgaben außer Trassengebühren je Zeitabschnitt (aus dem Kontoauszug).
type CostPoint struct {
	Bucket int64 `json:"bucket"`
	Repair int64 `json:"repair"` // Werkstatt, Entstören (negativ)
	Invest int64 `json:"invest"` // Fahrzeuge, Basen, Stellplätze, Umbau, Freischaltungen (negativ)
	Sales  int64 `json:"sales"`  // Verkäufe (positiv)
}

// LedgerSeries: Ausgaben aus dem Kontoauszug je Zeitabschnitt. epoch und speed rechnen echte Zeit in
// Spielzeit um (Spielsekunden = (at − epoch) · speed).
func LedgerSeries(ctx context.Context, db Querier, playerID int, from, bucket int64, epoch string, speed float64) ([]CostPoint, error) {
	rows, err := db.Query(ctx, fmt.Sprintf(`
		SELECT floor(extract(epoch FROM at - '%s'::timestamptz) * $3 / 3600 / $4)::bigint AS b,
		       coalesce(sum(amount) FILTER (WHERE kind = 'repair'), 0),
		       coalesce(sum(amount) FILTER (WHERE kind IN ('vehicle', 'base', 'slot', 'rebuild', 'unlock')), 0),
		       coalesce(sum(amount) FILTER (WHERE kind = 'sale'), 0)
		FROM game.ledger
		WHERE player_id = $1 AND extract(epoch FROM at - '%s'::timestamptz) * $3 / 3600 >= $2
		GROUP BY b ORDER BY b`, epoch, epoch), playerID, from, speed, bucket)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []CostPoint{}
	for rows.Next() {
		var p CostPoint
		if err := rows.Scan(&p.Bucket, &p.Repair, &p.Invest, &p.Sales); err != nil {
			return nil, err
		}
		out = append(out, p)
	}
	return out, rows.Err()
}

// RouteTotal: Summen eines Zuglaufs über einen Zeitraum.
type RouteTotal struct {
	RouteID      int     `json:"route_id"`
	RouteName    string  `json:"route_name"`
	Runs         int     `json:"runs"`
	StarterRuns  int     `json:"starter_runs"`
	HistoricRuns int     `json:"historic_runs"`
	Halts        int     `json:"-"`
	TrackChanges int     `json:"-"`
	Boarded      float64 `json:"boarded"`
	LeftBehind   float64 `json:"left_behind"`
	PKM          float64 `json:"pkm"`
	CKM          float64 `json:"ckm"`
	CrowdPKM     float64 `json:"crowd_pkm"`
	CrowdWPKM    float64 `json:"-"`
	Peak         float64 `json:"peak"`
	PeakAt       string  `json:"peak_at"`
	Fares        int64   `json:"fares"`
	Freight      int64   `json:"freight"`
	Fees         int64   `json:"fees"`
	Wagons       int     `json:"wagons"`
	DelayS       float64 `json:"delay_s"`
	Breakdowns   int     `json:"breakdowns"`
}

// RouteTotals: je Zuglauf ab Spielstunde from (Peak: höchster Wert samt Abschnitt).
func RouteTotals(ctx context.Context, db Querier, playerID int, from int64) ([]RouteTotal, error) {
	rows, err := db.Query(ctx, `
		SELECT route_id, max(route_name), sum(runs), sum(starter_runs), sum(boarded), sum(left_behind), sum(pkm), sum(ckm),
		       sum(crowd_pkm), max(peak), coalesce((array_agg(peak_at ORDER BY peak DESC))[1], ''),
		       sum(fares), sum(freight), sum(fees), sum(wagons), sum(delay_s), sum(breakdowns), sum(historic_runs), sum(crowd_wpkm),
		       sum(halts), sum(track_changes)
		FROM game.stat_route WHERE player_id = $1 AND hour >= $2 AND route_id <> 0
		GROUP BY route_id`, playerID, from)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []RouteTotal{}
	for rows.Next() {
		var t RouteTotal
		if err := rows.Scan(&t.RouteID, &t.RouteName, &t.Runs, &t.StarterRuns, &t.Boarded, &t.LeftBehind, &t.PKM, &t.CKM,
			&t.CrowdPKM, &t.Peak, &t.PeakAt, &t.Fares, &t.Freight, &t.Fees, &t.Wagons, &t.DelayS, &t.Breakdowns, &t.HistoricRuns, &t.CrowdWPKM,
			&t.Halts, &t.TrackChanges); err != nil {
			return nil, err
		}
		out = append(out, t)
	}
	return out, rows.Err()
}

// StationTotal: Summen einer Station über einen Zeitraum.
type StationTotal struct {
	Key        string  `json:"key"`
	Name       string  `json:"name"`
	Boarded    float64 `json:"boarded"`
	Alighted   float64 `json:"alighted"`
	LeftBehind float64 `json:"left_behind"`
	Halts      int     `json:"halts"`
}

// StationTotals: je Station ab Spielstunde from.
func StationTotals(ctx context.Context, db Querier, playerID int, from int64) ([]StationTotal, error) {
	rows, err := db.Query(ctx, `
		SELECT station_key, sum(boarded), sum(alighted), sum(left_behind), sum(halts)
		FROM game.stat_station WHERE player_id = $1 AND hour >= $2 GROUP BY station_key`, playerID, from)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []StationTotal{}
	for rows.Next() {
		var t StationTotal
		if err := rows.Scan(&t.Key, &t.Boarded, &t.Alighted, &t.LeftBehind, &t.Halts); err != nil {
			return nil, err
		}
		out = append(out, t)
	}
	return out, rows.Err()
}

// FirstStatHour: erste Spielstunde mit Statistik eines Spielers (ok = false: noch keine).
func FirstStatHour(ctx context.Context, db Querier, playerID int) (int64, bool, error) {
	var h *int64
	if err := db.QueryRow(ctx, `SELECT min(hour) FROM game.stat_route WHERE player_id = $1`, playerID).Scan(&h); err != nil {
		return 0, false, err
	}
	if h == nil {
		return 0, false, nil
	}
	return *h, true, nil
}

// ServiceSums: Summen der Zuglauf-Statistik eines Spielers ab Spielstunde from (für die
// Kundenzufriedenheit).
type ServiceSums struct {
	Runs, StarterRuns, Breakdowns int
	HistoricRuns                  int
	Halts, TrackChanges           int
	Boarded, LeftBehind           float64
	DelayS, PKM, CrowdPKM         float64
	CrowdWPKM                     float64
}

func ServiceTotals(ctx context.Context, db Querier, playerID int, from int64) (ServiceSums, error) {
	var s ServiceSums
	err := db.QueryRow(ctx, `
		SELECT coalesce(sum(runs), 0), coalesce(sum(starter_runs), 0), coalesce(sum(breakdowns), 0),
		       coalesce(sum(boarded), 0), coalesce(sum(left_behind), 0), coalesce(sum(delay_s), 0),
		       coalesce(sum(pkm), 0), coalesce(sum(crowd_pkm), 0), coalesce(sum(historic_runs), 0), coalesce(sum(crowd_wpkm), 0),
		       coalesce(sum(halts), 0), coalesce(sum(track_changes), 0)
		FROM game.stat_route WHERE player_id = $1 AND hour >= $2`, playerID, from).
		Scan(&s.Runs, &s.StarterRuns, &s.Breakdowns, &s.Boarded, &s.LeftBehind, &s.DelayS, &s.PKM, &s.CrowdPKM, &s.HistoricRuns, &s.CrowdWPKM,
			&s.Halts, &s.TrackChanges)
	return s, err
}

// ActiveStatPlayers: Spieler mit Statistik ab Spielstunde from.
func ActiveStatPlayers(ctx context.Context, db Querier, from int64) ([]int, error) {
	rows, err := db.Query(ctx, `SELECT DISTINCT player_id FROM game.stat_route WHERE hour >= $1`, from)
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

// HaltStat: ein Halt einer Fahrt (für den Fahrgastfluss je Umlauf und Zuglauf).
type HaltStat struct {
	PlayerID, ScheduleID, RouteID, Idx int
	Hour                               int64
	Key, Name                          string
	Boarded, Alighted, LeftBehind      float64 // ohne Durchfahrende
	Through                            float64 // Durchfahrende (Umlauf, Flügelzug): bleiben im Zug
	Load                               float64 // Fahrgäste im Zug nach dem Halt
	Seats, Capacity                    int
}

// AddHaltStat addiert einen Halt.
func AddHaltStat(ctx context.Context, db Querier, s HaltStat) error {
	_, err := db.Exec(ctx, `
		INSERT INTO game.stat_halt (player_id, schedule_id, route_id, idx, hour, station_key, name, runs,
		                            boarded, alighted, left_behind, load, seats, capacity, through)
		VALUES ($1,$2,$3,$4,$5,$6,$7,1,$8,$9,$10,$11,$12,$13,$14)
		ON CONFLICT (player_id, schedule_id, route_id, idx, hour) DO UPDATE SET
		    station_key = excluded.station_key, name = excluded.name,
		    runs = game.stat_halt.runs + 1,
		    boarded = game.stat_halt.boarded + excluded.boarded,
		    alighted = game.stat_halt.alighted + excluded.alighted,
		    left_behind = game.stat_halt.left_behind + excluded.left_behind,
		    load = game.stat_halt.load + excluded.load,
		    seats = game.stat_halt.seats + excluded.seats,
		    capacity = game.stat_halt.capacity + excluded.capacity,
		    through = game.stat_halt.through + excluded.through`,
		s.PlayerID, s.ScheduleID, s.RouteID, s.Idx, s.Hour, s.Key, s.Name, s.Boarded, s.Alighted, s.LeftBehind,
		s.Load, float64(s.Seats), float64(s.Capacity), s.Through)
	return err
}

// PruneHaltStats löscht den Fahrgastfluss, der älter als keepHours Spielstunden ist.
func PruneHaltStats(ctx context.Context, db Querier, nowHour, keepHours int64) error {
	_, err := db.Exec(ctx, `DELETE FROM game.stat_halt WHERE hour < $1`, nowHour-keepHours)
	return err
}

// HaltFlow: Summen eines Halts über einen Zeitraum (geteilt durch Runs: Mittel je Fahrt).
type HaltFlow struct {
	ScheduleID int     `json:"-"`
	RouteID    int     `json:"-"`
	Idx        int     `json:"idx"`
	Key        string  `json:"key"`
	Name       string  `json:"name"`
	Runs       int     `json:"runs"`
	Boarded    float64 `json:"boarded"`
	Alighted   float64 `json:"alighted"`
	LeftBehind float64 `json:"left_behind"`
	Load       float64 `json:"load"`
	Seats      float64 `json:"seats"`
	Capacity   float64 `json:"capacity"`
	Through    float64 `json:"through"` // Durchfahrende (bleiben im Zug)
}

// HaltFlows: Halte eines Spielers ab Spielstunde from, nur zu Tagesstunden in [hourFrom, hourTo)
// (0 und 24: ganzer Tag), sortiert nach Umlauf, Zuglauf und Halt.
func HaltFlows(ctx context.Context, db Querier, playerID int, from int64, hourFrom, hourTo int) ([]HaltFlow, error) {
	rows, err := db.Query(ctx, `
		SELECT schedule_id, route_id, idx, coalesce((array_agg(station_key ORDER BY hour DESC))[1], ''),
		       coalesce((array_agg(name ORDER BY hour DESC))[1], ''), sum(runs), sum(boarded), sum(alighted),
		       sum(left_behind), sum(load), sum(seats), sum(capacity), sum(through)
		FROM game.stat_halt
		WHERE player_id = $1 AND hour >= $2 AND (hour % 24) >= $3 AND (hour % 24) < $4
		GROUP BY schedule_id, route_id, idx
		ORDER BY schedule_id, route_id, idx`, playerID, from, hourFrom, hourTo)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []HaltFlow{}
	for rows.Next() {
		var h HaltFlow
		if err := rows.Scan(&h.ScheduleID, &h.RouteID, &h.Idx, &h.Key, &h.Name, &h.Runs, &h.Boarded, &h.Alighted,
			&h.LeftBehind, &h.Load, &h.Seats, &h.Capacity, &h.Through); err != nil {
			return nil, err
		}
		out = append(out, h)
	}
	return out, rows.Err()
}

// HourSums: Summen je Tagesstunde (0–23) – wann es voll ist.
type HourSums struct {
	Hour       int     `json:"hour"`
	Boarded    float64 `json:"boarded"`
	LeftBehind float64 `json:"left_behind"`
	PKM        float64 `json:"pkm"`
	CrowdPKM   float64 `json:"crowd_pkm"`
}

// DayProfile: Zuglauf-Statistik eines Spielers ab Spielstunde from, nach Tagesstunde summiert
// (immer 24 Einträge).
func DayProfile(ctx context.Context, db Querier, playerID int, from int64) ([]HourSums, error) {
	out := make([]HourSums, 24)
	for i := range out {
		out[i].Hour = i
	}
	rows, err := db.Query(ctx, `
		SELECT (hour % 24)::int, sum(boarded), sum(left_behind), sum(pkm), sum(crowd_pkm)
		FROM game.stat_route WHERE player_id = $1 AND hour >= $2 GROUP BY 1`, playerID, from)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var h HourSums
		if err := rows.Scan(&h.Hour, &h.Boarded, &h.LeftBehind, &h.PKM, &h.CrowdPKM); err != nil {
			return nil, err
		}
		if h.Hour >= 0 && h.Hour < 24 {
			out[h.Hour] = h
		}
	}
	return out, rows.Err()
}

// RankRow: ein Spieler in der Rangliste der Welt – Verkehrsleistung, kein Geld (Einnahmen sieht nur
// der Spieler selbst).
type RankRow struct {
	PlayerID int     `json:"-"`
	Name     string  `json:"name"`
	Boarded  float64 `json:"boarded"` // Fahrgäste
	PKM      float64 `json:"pkm"`     // Personenkilometer
	Wagons   int64   `json:"wagons"`  // beladene Güterwagen
}

// Ranking: Spieler mit Verkehr ab der Spielstunde fromHour, nach Fahrgästen, dann Güterwagen.
func Ranking(ctx context.Context, db Querier, fromHour int64) ([]RankRow, error) {
	rows, err := db.Query(ctx, `
		SELECT p.id, p.name, sum(s.boarded), sum(s.pkm), sum(s.wagons)
		FROM game.stat_route s JOIN game.player p ON p.id = s.player_id
		WHERE s.hour >= $1
		GROUP BY p.id, p.name
		HAVING sum(s.boarded) >= 1 OR sum(s.wagons) > 0
		ORDER BY sum(s.boarded) DESC, sum(s.wagons) DESC, p.name`, fromHour)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []RankRow{}
	for rows.Next() {
		var r RankRow
		if err := rows.Scan(&r.PlayerID, &r.Name, &r.Boarded, &r.PKM, &r.Wagons); err != nil {
			return nil, err
		}
		out = append(out, r)
	}
	return out, rows.Err()
}
