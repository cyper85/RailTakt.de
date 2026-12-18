package store

import (
	"context"
	"encoding/json"
	"errors"
	"time"

	"github.com/jackc/pgx/v5"

	"trainsimulator/internal/freight"
	"trainsimulator/internal/msg"
	"trainsimulator/internal/traffic"
)

// ErrNoMoney: Der Kontostand reicht nicht.
var ErrNoMoney = errors.New("nicht genug Geld")

// Book bucht einen Betrag (Cent, negativ = Ausgabe) auf das Konto des Spielers; text ist der
// Buchungstext als Meldung (internal/msg). Eine Ausgabe, die das Konto ins Minus brächte, wird
// abgelehnt (ErrNoMoney).
func Book(ctx context.Context, db Querier, playerID int, amount int64, kind string, text *msg.Msg, runID *int) error {
	tag, err := db.Exec(ctx, `UPDATE game.player SET money = money + $2 WHERE id = $1 AND (money + $2 >= 0 OR $2 >= 0)`,
		playerID, amount)
	if err != nil {
		return err
	}
	if tag.RowsAffected() == 0 {
		return ErrNoMoney
	}
	_, err = db.Exec(ctx, `INSERT INTO game.ledger (player_id, amount, kind, text, msg, run_id) VALUES ($1,$2,$3,'',$4,$5)`,
		playerID, amount, kind, msg.JSON(text), runID)
	return err
}

// BookFares schreibt Fahrgeldeinnahmen gut. Je Fahrt gibt es eine Buchung, die mit jedem
// Halt wächst – sonst würde das Konto mit Kleinstbeträgen überschwemmt.
func BookFares(ctx context.Context, db Querier, playerID, runID int, amount int64, text *msg.Msg) error {
	if amount == 0 {
		return nil
	}
	if _, err := db.Exec(ctx, `UPDATE game.player SET money = money + $2 WHERE id = $1`, playerID, amount); err != nil {
		return err
	}
	_, err := db.Exec(ctx, `
		INSERT INTO game.ledger (player_id, amount, kind, text, msg, run_id) VALUES ($1,$2,'fares','',$3,$4)
		ON CONFLICT (run_id) WHERE kind = 'fares' DO UPDATE SET amount = game.ledger.amount + excluded.amount, at = now()`,
		playerID, amount, msg.JSON(text), runID)
	return err
}

// LedgerCompactAge: Ab diesem Alter fasst CompactLedger Routinebuchungen je Stunde zusammen. Länger
// als das Fenster von WeekRevenue (7 Spieltage = 42 echte Stunden), damit dort nichts verschoben wird.
const LedgerCompactAge = 48 * time.Hour

// Routinebuchungen, die bei jeder Fahrt bzw. Taktbuchung entstehen (Fahrgeld, Fracht, Trassengebühren,
// Taktbuchungen), fasst CompactLedger zusammen; alles andere (Käufe, Werkstatt, Ereignisse …) bleibt
// einzeln stehen. Den Text der Stundensumme setzt ListLedger aus Art und Zahl der Buchungen zusammen.

// CompactLedger fasst höchstens limit alte Einzelbuchungen (Fahrgeld, Fracht, Trassengebühren,
// Taktbuchungen) zu einer Zeile je Spieler, Art und Stunde zusammen – sonst wächst das Konto um
// Zehntausende Zeilen je Spieler und Tag. Summen bleiben gleich; eine schon verdichtete Stunde
// nimmt spätere Teile auf. Liefert die Zahl der zusammengefassten Einzelbuchungen.
func CompactLedger(ctx context.Context, db Querier, limit int) (int64, error) {
	var n int64
	err := db.QueryRow(ctx, `
		WITH del AS (
		  DELETE FROM game.ledger WHERE id IN (
		    SELECT id FROM game.ledger
		    WHERE entries IS NULL AND kind IN ('fares', 'freight', 'fee', 'reservation') AND at < now() - make_interval(secs => $2)
		    ORDER BY id LIMIT $1)
		  RETURNING player_id, kind, at, amount
		), ins AS (
		  INSERT INTO game.ledger AS l (player_id, at, amount, kind, text, entries)
		  SELECT player_id, date_trunc('hour', at), sum(amount), kind, '', count(*)
		  FROM del GROUP BY player_id, kind, date_trunc('hour', at)
		  ON CONFLICT (player_id, kind, at) WHERE entries IS NOT NULL DO UPDATE SET
		      amount = l.amount + excluded.amount,
		      entries = l.entries + excluded.entries
		)
		SELECT count(*) FROM del`, limit, LedgerCompactAge.Seconds()).Scan(&n)
	return n, err
}

// compactKind: Art einer Stundensumme (Schlüssel ledger.sum.*).
func compactKind(kind string) string {
	switch kind {
	case "fares", "freight", "fee":
		return kind
	}
	return "reservation"
}

// LedgerEntry: eine Buchung. Msg ist der Buchungstext als Meldung; Text nur bei alten Einträgen.
type LedgerEntry struct {
	At     time.Time `json:"at"`
	Amount int64     `json:"amount"`
	Kind   string    `json:"kind"`
	Text   string    `json:"text,omitempty"`
	Msg    *msg.Msg  `json:"msg,omitempty"`
	RunID  *int      `json:"run_id,omitempty"`
}

func ListLedger(ctx context.Context, db Querier, playerID, limit int) ([]LedgerEntry, error) {
	rows, err := db.Query(ctx, `
		SELECT at, amount, kind, text, msg, entries, run_id FROM game.ledger WHERE player_id = $1 ORDER BY at DESC, id DESC LIMIT $2`,
		playerID, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []LedgerEntry{}
	for rows.Next() {
		var e LedgerEntry
		var entries *int
		if err := rows.Scan(&e.At, &e.Amount, &e.Kind, &e.Text, &e.Msg, &entries, &e.RunID); err != nil {
			return nil, err
		}
		if entries != nil { // Stundensumme (CompactLedger)
			e.Text, e.Msg = "", msg.New("lg.compact", "kind", msg.New("lg.sum."+compactKind(e.Kind)), "n", *entries)
		}
		out = append(out, e)
	}
	return out, rows.Err()
}

// AddSlot erweitert eine Basis um einen Stellplatz.
func AddSlot(ctx context.Context, db Querier, baseID int) error {
	_, err := db.Exec(ctx, `UPDATE game.base SET slots = slots + 1 WHERE id = $1`, baseID)
	return err
}

// SetHomeBase ordnet ein Fahrzeug einer Basis zu.
func SetHomeBase(ctx context.Context, db Querier, vehicleID, baseID int) error {
	_, err := db.Exec(ctx, `UPDATE game.vehicle SET home_base = $2 WHERE id = $1`, vehicleID, baseID)
	return err
}

// ── Abrechnung der Halte ─────────────────────────────────────────────────────

// PendingRun ist eine Fahrt mit noch nicht abgerechneten Halten.
type PendingRun struct {
	ID          int
	PlayerID    int
	RouteID     int // 0 = Zuglauf gelöscht
	RouteName   string
	DepartedAt  time.Time
	HaltKeys    []string
	HaltArr     []float64 // Ankunft je Halt in Spielsekunden ab Abfahrt
	HaltD       []float64 // Halteposition je Halt (m ab Start) – für Personenkilometer
	HaltNames   []string
	Composition []string
	HaltsDone   int
	Load        []traffic.Group
	Capacity    int
	Cargo       []freight.Lot
	CargoCap    map[string]int
	FirstPath   int    // erstes Gleisstück des Zuglaufs (Güternetz des Zuges, siehe freight.HaltInput.Net)
	Gauge       string // Spurweite des Zuges (bei Dreischienengleisen entscheidet sie das Netz)
	ScheduleID  int    // Umlauf (über die Takttrasse), 0 = keiner – für die Statistik je Umlauf
	VehicleID   int
	Ahead       []string   // Haltekeys der folgenden Zugläufe im Umlauf (nur Güter, siehe Run.CargoAhead)
	PaxAhead    [][]string // Fahrgäste: Halte der Weiterfahrt desselben Zuges (siehe Run.PaxAhead)
}

// ListPendingRuns liefert alle Fahrten, deren Halte noch nicht alle abgerechnet sind.
func ListPendingRuns(ctx context.Context, db Querier) ([]*PendingRun, error) {
	rows, err := db.Query(ctx, `
		SELECT r.id, r.player_id, r.route_name, r.departed_at, r.halt_keys,
		       (SELECT coalesce(json_agg((h->>'arr')::float8 ORDER BY i), '[]') FROM jsonb_array_elements(r.profile->'halts') WITH ORDINALITY AS t(h, i)),
		       r.halts_done, r.load, r.capacity, r.cargo, r.cargo_capacity, coalesce(r.route_id, 0),
		       (SELECT coalesce(json_agg((h->>'d')::float8 ORDER BY i), '[]') FROM jsonb_array_elements(r.profile->'halts') WITH ORDINALITY AS t(h, i)),
		       coalesce(r.halt_names, '[]'::jsonb), coalesce(r.composition, v.composition, '[]'::jsonb),
		       coalesce((r.steps->0->>'path')::int, 0), coalesce(v.gauge, ''),
		       coalesce((SELECT schedule_id FROM game.reservation res WHERE res.run_id = r.id LIMIT 1), 0),
		       r.vehicle_id, coalesce(r.cargo_ahead, '[]'::jsonb), coalesce(r.pax_ahead, '[]'::jsonb)
		FROM game.run r JOIN game.vehicle v ON v.id = r.vehicle_id
		WHERE r.departed_at > now() - interval '12 hours' -- Index run_departed; längste Fahrten etwa 6 h
		  AND r.halt_keys IS NOT NULL AND r.halts_done < jsonb_array_length(r.halt_keys)`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []*PendingRun
	for rows.Next() {
		r := &PendingRun{}
		var keys, arr, load, cargo, cargoCap, hd, names, comp, ahead, paxAhead []byte
		if err := rows.Scan(&r.ID, &r.PlayerID, &r.RouteName, &r.DepartedAt, &keys, &arr, &r.HaltsDone, &load, &r.Capacity, &cargo, &cargoCap,
			&r.RouteID, &hd, &names, &comp, &r.FirstPath, &r.Gauge, &r.ScheduleID, &r.VehicleID, &ahead, &paxAhead); err != nil {
			return nil, err
		}
		if err := unmarshalAll(keys, &r.HaltKeys, arr, &r.HaltArr, load, &r.Load, cargo, &r.Cargo, cargoCap, &r.CargoCap,
			hd, &r.HaltD, names, &r.HaltNames, comp, &r.Composition, ahead, &r.Ahead, paxAhead, &r.PaxAhead); err != nil {
			return nil, err
		}
		out = append(out, r)
	}
	return out, rows.Err()
}

// SaveRunProgress speichert den Stand einer Fahrt nach einem Halt.
func SaveRunProgress(ctx context.Context, db Querier, runID, haltsDone int, load []traffic.Group, revenue int64, boarded float64,
	cargo []freight.Lot, loaded int) error {
	raw, _ := json.Marshal(nonNil(load))
	craw, _ := json.Marshal(nonNil(cargo))
	_, err := db.Exec(ctx, `
		UPDATE game.run SET halts_done = $2, load = $3, revenue = revenue + $4, passengers = passengers + $5,
		       cargo = $6, wagons_loaded = wagons_loaded + $7 WHERE id = $1`,
		runID, haltsDone, raw, revenue, boarded, craw, loaded)
	return err
}

// ── Zustand des Fahrgastmodells ──────────────────────────────────────────────

func SaveTrafficState(ctx context.Context, db Querier, s traffic.Snapshot) error {
	raw, err := json.Marshal(s)
	if err != nil {
		return err
	}
	_, err = db.Exec(ctx, `
		INSERT INTO game.traffic_state (id, data, saved_at) VALUES (1, $1, now())
		ON CONFLICT (id) DO UPDATE SET data = excluded.data, saved_at = now()`, raw)
	return err
}

func LoadTrafficState(ctx context.Context, db Querier) (traffic.Snapshot, error) {
	var s traffic.Snapshot
	var raw []byte
	err := db.QueryRow(ctx, `SELECT data FROM game.traffic_state WHERE id = 1`).Scan(&raw)
	if errors.Is(err, pgx.ErrNoRows) {
		return s, nil
	}
	if err != nil {
		return s, err
	}
	err = json.Unmarshal(raw, &s)
	return s, err
}

// RunLoad liefert Fahrgäste und Plätze einer Fahrt.
func RunLoad(ctx context.Context, db Querier, runID int) ([]traffic.Group, int, error) {
	var raw []byte
	var capacity int
	err := db.QueryRow(ctx, `SELECT load, capacity FROM game.run WHERE id = $1`, runID).Scan(&raw, &capacity)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, 0, ErrNotFound
	}
	if err != nil {
		return nil, 0, err
	}
	var load []traffic.Group
	err = json.Unmarshal(raw, &load)
	return load, capacity, err
}

// ── Zustand des Gütermodells ─────────────────────────────────────────────────

func SaveFreightState(ctx context.Context, db Querier, s freight.Snapshot) error {
	raw, err := json.Marshal(s)
	if err != nil {
		return err
	}
	_, err = db.Exec(ctx, `
		INSERT INTO game.traffic_state (id, data, saved_at) VALUES (2, $1, now())
		ON CONFLICT (id) DO UPDATE SET data = excluded.data, saved_at = now()`, raw)
	return err
}

func LoadFreightState(ctx context.Context, db Querier) (freight.Snapshot, error) {
	var s freight.Snapshot
	var raw []byte
	err := db.QueryRow(ctx, `SELECT data FROM game.traffic_state WHERE id = 2`).Scan(&raw)
	if errors.Is(err, pgx.ErrNoRows) {
		return s, nil
	}
	if err != nil {
		return s, err
	}
	err = json.Unmarshal(raw, &s)
	return s, err
}

// RunCargo liefert die Wagenladungen und Güterwagen einer Fahrt.
func RunCargo(ctx context.Context, db Querier, runID int) ([]freight.Lot, map[string]int, error) {
	var raw, capRaw []byte
	err := db.QueryRow(ctx, `SELECT cargo, cargo_capacity FROM game.run WHERE id = $1`, runID).Scan(&raw, &capRaw)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, nil, ErrNotFound
	}
	if err != nil {
		return nil, nil, err
	}
	var lots []freight.Lot
	var capacity map[string]int
	err = unmarshalAll(raw, &lots, capRaw, &capacity)
	return lots, capacity, err
}

// BookFreight schreibt Fracht gut – wie BookFares eine wachsende Buchung je Fahrt.
func BookFreight(ctx context.Context, db Querier, playerID, runID int, amount int64, text *msg.Msg) error {
	if amount == 0 {
		return nil
	}
	if _, err := db.Exec(ctx, `UPDATE game.player SET money = money + $2 WHERE id = $1`, playerID, amount); err != nil {
		return err
	}
	_, err := db.Exec(ctx, `
		INSERT INTO game.ledger (player_id, amount, kind, text, msg, run_id) VALUES ($1,$2,'freight','',$3,$4)
		ON CONFLICT (run_id) WHERE kind = 'freight' DO UPDATE SET amount = game.ledger.amount + excluded.amount, at = now()`,
		playerID, amount, msg.JSON(text), runID)
	return err
}

// ListRunHaltsSince liefert Halte (Schlüssel, Ankunft ab Abfahrt, abgerechnete Halte) aller
// Fahrten, die seit since abgefahren sind – zum Nachtragen des Takts je Relation.
func ListRunHaltsSince(ctx context.Context, db Querier, since time.Time) ([]*PendingRun, error) {
	rows, err := db.Query(ctx, `
		SELECT id, departed_at, halt_keys, halts_done,
		       (SELECT coalesce(json_agg((h->>'arr')::float8 ORDER BY i), '[]') FROM jsonb_array_elements(profile->'halts') WITH ORDINALITY AS t(h, i))
		FROM game.run
		WHERE halt_keys IS NOT NULL AND departed_at >= $1`, since)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []*PendingRun
	for rows.Next() {
		r := &PendingRun{}
		var keys, arr []byte
		if err := rows.Scan(&r.ID, &r.DepartedAt, &keys, &r.HaltsDone, &arr); err != nil {
			return nil, err
		}
		if err := unmarshalAll(keys, &r.HaltKeys, arr, &r.HaltArr); err != nil {
			return nil, err
		}
		out = append(out, r)
	}
	return out, rows.Err()
}
