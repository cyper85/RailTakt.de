package store

import (
	"context"
	"encoding/json"
	"errors"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"

	"trainsimulator/internal/freight"
	"trainsimulator/internal/game"
	"trainsimulator/internal/network"
)

// Querier ist das Gemeinsame von Verbindungspool und Transaktion. So funktionieren
// dieselben Funktionen innerhalb und außerhalb einer Transaktion.
type Querier interface {
	Exec(ctx context.Context, sql string, args ...any) (pgconn.CommandTag, error)
	Query(ctx context.Context, sql string, args ...any) (pgx.Rows, error)
	QueryRow(ctx context.Context, sql string, args ...any) pgx.Row
}

var ErrNotFound = errors.New("nicht gefunden")

// ── Spieler ──────────────────────────────────────────────────────────────────

type Player struct {
	ID        int       `json:"id"`
	Name      string    `json:"name"`
	Money     int64     `json:"money"` // Cent
	CreatedAt time.Time `json:"created_at"`
	Lang      string    `json:"lang"` // Spielersprache ('de', 'en'; '' = noch nicht gewählt)
}

const playerCols = `id, name, money, created_at, lang`

func scanPlayer(row pgx.Row) (*Player, error) {
	p := &Player{}
	err := row.Scan(&p.ID, &p.Name, &p.Money, &p.CreatedAt, &p.Lang)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, ErrNotFound
	}
	return p, err
}

func GetPlayer(ctx context.Context, db Querier, id int) (*Player, error) {
	return scanPlayer(db.QueryRow(ctx, `SELECT `+playerCols+` FROM game.player WHERE id = $1`, id))
}

// ── Basen ────────────────────────────────────────────────────────────────────

type Base struct {
	ID          int             `json:"id"`
	PlayerID    int             `json:"-"`
	Mode        string          `json:"mode"`
	StationName string          `json:"station_name"`
	Stop        network.HaltRef `json:"stop"`
	Gauge       string          `json:"gauge"`
	Slots       int             `json:"slots"`      // Stellplätze (Fahrzeuglimit)
	SizeClass   int             `json:"size_class"` // Größenklasse beim Kauf (bestimmt den Preis weiterer Stellplätze)
	Used        int             `json:"used"`       // belegte Stellplätze
}

func InsertBase(ctx context.Context, db Querier, b *Base) error {
	stop, _ := json.Marshal(b.Stop)
	return db.QueryRow(ctx, `
		INSERT INTO game.base (player_id, mode, station_name, stop, gauge, slots, size_class) VALUES ($1,$2,$3,$4,$5,$6,$7) RETURNING id`,
		b.PlayerID, b.Mode, b.StationName, stop, b.Gauge, b.Slots, b.SizeClass).Scan(&b.ID)
}

func ListBases(ctx context.Context, db Querier, playerID int) ([]*Base, error) {
	rows, err := db.Query(ctx, `
		SELECT b.id, b.player_id, b.mode, b.station_name, b.stop, b.gauge, b.slots, b.size_class,
		       (SELECT count(*) FROM game.vehicle v WHERE v.home_base = b.id)
		FROM game.base b WHERE b.player_id = $1 ORDER BY b.id`, playerID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []*Base{}
	for rows.Next() {
		b := &Base{}
		var stop []byte
		if err := rows.Scan(&b.ID, &b.PlayerID, &b.Mode, &b.StationName, &stop, &b.Gauge, &b.Slots, &b.SizeClass, &b.Used); err != nil {
			return nil, err
		}
		if err := json.Unmarshal(stop, &b.Stop); err != nil {
			return nil, err
		}
		out = append(out, b)
	}
	return out, rows.Err()
}

// BaseStop: Halt einer Basis und der gespeicherte Stationsname (Namen nach einem Import nachziehen).
type BaseStop struct {
	ID          int
	StationName string
	Stop        network.HaltRef
}

// AllBaseStops: Halte aller Basen aller Spieler.
func AllBaseStops(ctx context.Context, db Querier) ([]BaseStop, error) {
	rows, err := db.Query(ctx, `SELECT id, station_name, stop FROM game.base ORDER BY id`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []BaseStop
	for rows.Next() {
		var b BaseStop
		var stop []byte
		if err := rows.Scan(&b.ID, &b.StationName, &stop); err != nil {
			return nil, err
		}
		if err := json.Unmarshal(stop, &b.Stop); err != nil {
			return nil, err
		}
		out = append(out, b)
	}
	return out, rows.Err()
}

// RenameBaseStation: neuer Stationsname einer Basis; Züge, die dort mit dem alten Namen stehen,
// bekommen ihn auch.
func RenameBaseStation(ctx context.Context, db Querier, id int, oldName, name string) error {
	if _, err := db.Exec(ctx, `UPDATE game.base SET station_name = $2 WHERE id = $1`, id, name); err != nil {
		return err
	}
	_, err := db.Exec(ctx, `UPDATE game.vehicle SET location_name = $3 WHERE home_base = $1 AND location_name = $2`, id, oldName, name)
	return err
}

// ── Fahrzeuge ────────────────────────────────────────────────────────────────

type Vehicle struct {
	ID           int              `json:"id"`
	PlayerID     int              `json:"-"`
	Type         string           `json:"type"`
	Name         string           `json:"name"`
	Gauge        string           `json:"gauge"`
	Composition  []string         `json:"composition"`        // Fahrzeuge vorne → hinten
	Location     *network.HaltRef `json:"location,omitempty"` // nil = unterwegs
	LocationName string           `json:"location_name,omitempty"`
	HomeBase     *int             `json:"home_base,omitempty"` // Basis, deren Stellplatz es belegt
	Condition    float64          `json:"condition"`           // 1 = neu … 0 = verschlissen
	Broken       bool             `json:"broken"`              // nach Ausfall defekt – Reparatur nötig
	RepairUntil  *time.Time       `json:"repair_until,omitempty"`
	// Cargo: Güter, die der Zug im Umlauf in den nächsten Zuglauf mitnimmt (siehe TakeVehicleCargo)
	Cargo []freight.Lot `json:"-"`
}

const vehicleCols = `id, player_id, type, name, gauge, location, coalesce(location_name, ''), composition, home_base, condition, broken, repair_until,
	coalesce(cargo, '[]'::jsonb)`

func scanVehicle(row pgx.Row) (*Vehicle, error) {
	v := &Vehicle{}
	var loc, comp, cargo []byte
	err := row.Scan(&v.ID, &v.PlayerID, &v.Type, &v.Name, &v.Gauge, &loc, &v.LocationName, &comp, &v.HomeBase, &v.Condition, &v.Broken, &v.RepairUntil, &cargo)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, err
	}
	if err := json.Unmarshal(cargo, &v.Cargo); err != nil {
		return nil, err
	}
	if loc != nil {
		v.Location = &network.HaltRef{}
		if err := json.Unmarshal(loc, v.Location); err != nil {
			return nil, err
		}
	}
	if comp != nil {
		if err := json.Unmarshal(comp, &v.Composition); err != nil {
			return nil, err
		}
	}
	return v, nil
}

func InsertVehicle(ctx context.Context, db Querier, v *Vehicle) error {
	loc, _ := json.Marshal(v.Location)
	comp, _ := json.Marshal(v.Composition)
	return db.QueryRow(ctx, `
		INSERT INTO game.vehicle (player_id, type, name, gauge, location, location_name, composition, home_base)
		VALUES ($1,$2,$3,$4,$5,$6,$7,$8) RETURNING id`,
		v.PlayerID, v.Type, v.Name, v.Gauge, loc, v.LocationName, comp, v.HomeBase).Scan(&v.ID)
}

func GetVehicle(ctx context.Context, db Querier, id int) (*Vehicle, error) {
	return scanVehicle(db.QueryRow(ctx, `SELECT `+vehicleCols+` FROM game.vehicle WHERE id = $1 FOR UPDATE`, id))
}

func ListVehicles(ctx context.Context, db Querier, playerID int) ([]*Vehicle, error) {
	rows, err := db.Query(ctx, `SELECT `+vehicleCols+` FROM game.vehicle WHERE player_id = $1 ORDER BY id`, playerID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []*Vehicle{}
	for rows.Next() {
		v, err := scanVehicle(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, v)
	}
	return out, rows.Err()
}

// VehicleComposition: nur, was den Wert eines Fahrzeugs bestimmt (Typ, Spurweite, Zusammensetzung
// als JSON wie gespeichert) – für die Gebührenfaktoren je Abfahrt ohne die übrigen Spalten.
type VehicleComposition struct {
	Type, Gauge string
	Composition []byte // nil = alte Zeile ohne Zusammensetzung
}

// VehicleCompositions: Zusammensetzungen aller Fahrzeuge eines Spielers.
func VehicleCompositions(ctx context.Context, db Querier, playerID int) ([]VehicleComposition, error) {
	rows, err := db.Query(ctx, `SELECT type, gauge, composition FROM game.vehicle WHERE player_id = $1`, playerID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []VehicleComposition
	for rows.Next() {
		var c VehicleComposition
		if err := rows.Scan(&c.Type, &c.Gauge, &c.Composition); err != nil {
			return nil, err
		}
		out = append(out, c)
	}
	return out, rows.Err()
}

// UpdateComposition baut einen Zug um.
func UpdateComposition(ctx context.Context, db Querier, id int, composition []string, gauge, name string) error {
	comp, _ := json.Marshal(composition)
	_, err := db.Exec(ctx, `UPDATE game.vehicle SET composition = $2, gauge = $3, name = $4 WHERE id = $1`, id, comp, gauge, name)
	return err
}

// TakeVehicleCargo nimmt die mitgeführte Ladung vom Fahrzeug (für die nächste Fahrt) und leert sie.
func TakeVehicleCargo(ctx context.Context, db Querier, id int) ([]freight.Lot, error) {
	var raw []byte
	err := db.QueryRow(ctx, `
		WITH old AS (SELECT cargo FROM game.vehicle WHERE id = $1 FOR UPDATE)
		UPDATE game.vehicle v SET cargo = NULL FROM old WHERE v.id = $1 RETURNING old.cargo`, id).Scan(&raw)
	if errors.Is(err, pgx.ErrNoRows) || raw == nil {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	var lots []freight.Lot
	err = json.Unmarshal(raw, &lots)
	return lots, err
}

// SetVehicleCargo: Ladung, die der Zug am Ende seines Zuglaufs behält (leer = keine).
func SetVehicleCargo(ctx context.Context, db Querier, id int, lots []freight.Lot) error {
	var raw []byte
	if len(lots) > 0 {
		raw, _ = json.Marshal(lots)
	}
	_, err := db.Exec(ctx, `UPDATE game.vehicle SET cargo = $2 WHERE id = $1`, id, raw)
	return err
}

// SetVehicleLocation setzt den Standort; nil = Fahrzeug ist unterwegs.
func SetVehicleLocation(ctx context.Context, db Querier, id int, loc *network.HaltRef, name string) error {
	var raw []byte
	if loc != nil {
		raw, _ = json.Marshal(loc)
	}
	_, err := db.Exec(ctx, `UPDATE game.vehicle SET location = $2, location_name = nullif($3, '') WHERE id = $1`, id, raw, name)
	return err
}

func DeleteVehicle(ctx context.Context, db Querier, id int) error {
	_, err := db.Exec(ctx, `DELETE FROM game.vehicle WHERE id = $1`, id)
	return err
}

// ── Fahrten ──────────────────────────────────────────────────────────────────

type Run struct {
	ID             int             `json:"id"`
	VehicleID      int             `json:"vehicle_id"`
	PlayerID       int             `json:"player_id"`
	PlayerName     string          `json:"player_name"`
	VehicleName    string          `json:"vehicle_name"`
	VehicleType    string          `json:"vehicle_type"`
	Composition    []string        `json:"composition"` // für die Draufsicht auf der Karte
	RouteID        *int            `json:"route_id,omitempty"`
	RouteName      string          `json:"route_name"`
	Route          network.Route   `json:"route"`
	HaltNames      []string        `json:"halt_names"`
	HaltTracks     []string        `json:"halt_tracks,omitempty"` // je Halt bei Gleiswechsel „3|2“ (Gleis 3 statt 2), „|“ bei unbekanntem Gleis, sonst leer
	Profile        json.RawMessage `json:"profile"`
	NetworkVersion string          `json:"-"`
	DepartedAt     time.Time       `json:"departed_at"`
	ArrivesAt      time.Time       `json:"arrives_at"`
	EndStop        network.HaltRef `json:"-"`
	EndName        string          `json:"end_name"`
	// Wirtschaft
	Fee        int64          `json:"fee"`                      // Trassengebühr (Cent)
	Revenue    int64          `json:"revenue"`                  // bisherige Einnahmen (Cent)
	Capacity   int            `json:"capacity"`                 // Plätze
	CargoCap   map[string]int `json:"cargo_capacity,omitempty"` // Güterwagen je Ladegattung
	Wagons     int            `json:"wagons"`                   // beladene Güterwagen im Zug
	HaltKeys   []string       `json:"-"`                        // Stationsschlüssel je Halt (Fahrgastmodell)
	HaltsDone  int            `json:"halts_done"`               // abgerechnete Halte
	OnBoard    float64        `json:"on_board"`                 // Fahrgäste im Zug
	Passengers float64        `json:"passengers"`               // eingestiegen insgesamt
	// Betrieb
	Waits       []game.Wait `json:"-"`                      // Wartehalte der Trassenbuchung
	BreakdownD  *float64    `json:"-"`                      // verdeckt: hier bleibt der Zug liegen
	BrokenSince *time.Time  `json:"broken_since,omitempty"` // liegengeblieben seit
	BrokenAtD   *float64    `json:"-"`                      // Zugmitte des liegengebliebenen Zuges
	FixPrice    int64       `json:"fix_price,omitempty"`    // Entstören (Cent), nur zur Anzeige
	PushStart   bool        `json:"-"`                      // Zug beginnt geschoben (Lok hinten), siehe game/push.go
	Charter     string      `json:"charter,omitempty"`      // Sonderzug-Auftrag: Besteller (geschlossene Gesellschaft)
	// Flügelzug: weitere gekuppelte Fahrzeuge hinter dem führenden (VehicleID); Composition ist dann
	// die des ganzen Zuges. BreakdownVehicle: bei einem Ausfall defekt (nil = das führende).
	Attached         []int `json:"attached,omitempty"`
	BreakdownVehicle *int  `json:"-"`
	// Güter im Umlauf: Ladung beim Losfahren (aus dem vorigen Zuglauf) und Haltekeys der folgenden
	// Zugläufe – so lädt der Zug auch für Ziele hinter dem Ende dieses Zuglaufs.
	StartCargo []freight.Lot `json:"-"`
	CargoAhead []string      `json:"-"`
	// Fahrgäste im Umlauf: je Weiterfahrt desselben Zuges (Flügelzug: je Zugteil) deren Halte – wer
	// dorthin will, steigt schon in dieser Fahrt ein und bleibt sitzen (traffic.HaltInput.Ahead).
	PaxAhead [][]string `json:"-"`
}

func InsertRun(ctx context.Context, db Querier, r *Run) error {
	steps, _ := json.Marshal(r.Route.Steps)
	halts, _ := json.Marshal(r.Route.Halts)
	names, _ := json.Marshal(r.HaltNames)
	var tracks []byte
	if len(r.HaltTracks) > 0 {
		tracks, _ = json.Marshal(r.HaltTracks)
	}
	end, _ := json.Marshal(r.EndStop)
	keys, _ := json.Marshal(r.HaltKeys)
	waits, _ := json.Marshal(nonNil(r.Waits))
	holds, _ := json.Marshal(nonNil(r.Route.Holds))
	ops, _ := json.Marshal(nonNil(r.Route.OpHalts))
	var comp []byte // nur beim Flügelzug gespeichert, sonst gilt die des Fahrzeugs
	if len(r.Attached) > 0 {
		comp, _ = json.Marshal(r.Composition)
	}
	startCargo, _ := json.Marshal(nonNil(r.StartCargo))
	var ahead []byte
	if len(r.CargoAhead) > 0 {
		ahead, _ = json.Marshal(r.CargoAhead)
	}
	var paxAhead []byte
	if len(r.PaxAhead) > 0 {
		paxAhead, _ = json.Marshal(r.PaxAhead)
	}
	return db.QueryRow(ctx, `
		INSERT INTO game.run (vehicle_id, player_id, route_id, route_name, steps, halts, halt_names, profile,
		                      network_version, departed_at, arrives_at, end_stop, end_name, fee, capacity, halt_keys, waits, breakdown_d, cargo_capacity, push_start, holds, op_halts,
		                      attached, composition, breakdown_vehicle, cargo, cargo_ahead, pax_ahead, halt_tracks)
		VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12,$13,$14,$15,$16,$17,$18,$19,$20,$21,$22,$23,$24,$25,$26,$27,$28,$29) RETURNING id`,
		r.VehicleID, r.PlayerID, r.RouteID, r.RouteName, steps, halts, names, []byte(r.Profile),
		r.NetworkVersion, r.DepartedAt, r.ArrivesAt, end, r.EndName, r.Fee, r.Capacity, keys, waits, r.BreakdownD, cargoCap(r.CargoCap), r.PushStart, holds, ops,
		nonNil(r.Attached), comp, r.BreakdownVehicle, startCargo, ahead, paxAhead, tracks).Scan(&r.ID)
}

// ListActiveRuns liefert alle laufenden Fahrten aller Spieler.
func ListActiveRuns(ctx context.Context, db Querier) ([]*Run, error) {
	return listActiveRuns(ctx, db, true, nil)
}

// ListActiveRunsByID liefert die laufenden Fahrten mit den genannten IDs.
func ListActiveRunsByID(ctx context.Context, db Querier, ids []int) ([]*Run, error) {
	if len(ids) == 0 {
		return []*Run{}, nil
	}
	return listActiveRuns(ctx, db, false, ids)
}

// ActiveRunDigests: je laufender Fahrt eine Prüfsumme über alles, was ihre Belegungen bestimmt
// (Netzstand, Abfahrt, Zugbildung, Fahrweg, Fahrkurve) – ändert sie sich nicht, gelten die
// gemerkten Belegungen weiter, ohne die Fahrt ganz zu laden.
func ActiveRunDigests(ctx context.Context, db Querier) (map[int]string, error) {
	rows, err := db.Query(ctx, `
		SELECT r.id, md5(concat_ws('|', r.network_version, r.departed_at::text, v.type,
		                           coalesce(r.composition, v.composition)::text, r.steps::text, r.holds::text, r.profile::text))
		FROM game.run r JOIN game.vehicle v ON v.id = r.vehicle_id
		WHERE r.status = 'running'`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := map[int]string{}
	for rows.Next() {
		var id int
		var d string
		if err := rows.Scan(&id, &d); err != nil {
			return nil, err
		}
		out[id] = d
	}
	return out, rows.Err()
}

func listActiveRuns(ctx context.Context, db Querier, all bool, ids []int) ([]*Run, error) {
	rows, err := db.Query(ctx, `
		SELECT r.id, r.vehicle_id, r.player_id, p.name,
		       v.name || coalesce((SELECT string_agg(' + ' || a.name, '' ORDER BY array_position(r.attached, a.id))
		                           FROM game.vehicle a WHERE a.id = ANY(r.attached)), ''),
		       v.type, coalesce(r.composition, v.composition), r.attached, r.route_id, r.route_name,
		       r.steps, r.halts, r.halt_names, r.profile, r.network_version, r.departed_at, r.arrives_at, r.end_name,
		       r.fee, r.revenue, r.capacity, r.halts_done, r.passengers,
		       r.waits, r.breakdown_d, r.broken_since, r.broken_at_d,
		       coalesce((SELECT sum((g->>'n')::float8) FROM jsonb_array_elements(r.load) g), 0),
		       r.cargo_capacity, coalesce((SELECT sum((g->>'n')::int) FROM jsonb_array_elements(r.cargo) g), 0), r.push_start, r.holds,
		       r.op_halts, r.halt_tracks,
		       coalesce((SELECT c.title FROM game.charter c WHERE c.run_id = r.id AND c.status = 'running' LIMIT 1), '')
		FROM game.run r JOIN game.player p ON p.id = r.player_id JOIN game.vehicle v ON v.id = r.vehicle_id
		WHERE r.status = 'running' AND ($1 OR r.id = ANY($2)) ORDER BY r.id`, all, ids)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []*Run{}
	for rows.Next() {
		r := &Run{}
		// profile als rohe Bytes: in einen json.RawMessage gescannt, prüft pgx das (große) JSON jedes Mal
		var steps, halts, names, comp, waits, cargo, holds, ops, tracks, profile []byte
		if err := rows.Scan(&r.ID, &r.VehicleID, &r.PlayerID, &r.PlayerName, &r.VehicleName, &r.VehicleType, &comp, &r.Attached,
			&r.RouteID, &r.RouteName, &steps, &halts, &names, &profile, &r.NetworkVersion,
			&r.DepartedAt, &r.ArrivesAt, &r.EndName,
			&r.Fee, &r.Revenue, &r.Capacity, &r.HaltsDone, &r.Passengers, &waits, &r.BreakdownD, &r.BrokenSince, &r.BrokenAtD, &r.OnBoard, &cargo, &r.Wagons, &r.PushStart, &holds, &ops, &tracks, &r.Charter); err != nil {
			return nil, err
		}
		if err := unmarshalAll(steps, &r.Route.Steps, halts, &r.Route.Halts, names, &r.HaltNames, waits, &r.Waits, cargo, &r.CargoCap, holds, &r.Route.Holds,
			ops, &r.Route.OpHalts); err != nil {
			return nil, err
		}
		if comp != nil {
			_ = json.Unmarshal(comp, &r.Composition)
		}
		if tracks != nil {
			_ = json.Unmarshal(tracks, &r.HaltTracks)
		}
		r.Profile = profile
		out = append(out, r)
	}
	return out, rows.Err()
}

// SettleRuns schließt angekommene Fahrten ab: Das Fahrzeug steht danach im Inventar
// des Zielbahnhofs. Statt eines Hintergrundjobs passiert das bei jeder Abfrage.
func SettleRuns(ctx context.Context, db Querier) error {
	_, err := db.Exec(ctx, `
		WITH done AS (
		  UPDATE game.run SET status = 'arrived'
		  WHERE status = 'running' AND arrives_at <= now()
		  RETURNING vehicle_id, attached, end_stop, end_name)
		UPDATE game.vehicle v SET location = done.end_stop, location_name = done.end_name
		FROM done WHERE v.id = done.vehicle_id OR v.id = ANY(done.attached)`)
	return err
}

func cargoCap(m map[string]int) []byte {
	if m == nil {
		return []byte("{}")
	}
	raw, _ := json.Marshal(m)
	return raw
}

// LastRunOf liefert die letzte angekommene Fahrt eines Fahrzeugs (Fahrweg, ob sie geschoben begann,
// Importstand) – daraus folgt, an welchem Zugende die Lok jetzt steht. ok = false: keine.
func LastRunOf(ctx context.Context, db Querier, vehicleID int) (r network.Route, pushStart, flipStart bool, version string, ok bool, err error) {
	var steps, halts []byte
	err = db.QueryRow(ctx, `
		SELECT steps, halts, push_start, coalesce((profile->>'flip_start')::boolean, false), network_version FROM game.run
		WHERE vehicle_id = $1 AND status = 'arrived' ORDER BY id DESC LIMIT 1`, vehicleID).Scan(&steps, &halts, &pushStart, &flipStart, &version)
	if errors.Is(err, pgx.ErrNoRows) {
		return r, false, false, "", false, nil
	}
	if err != nil {
		return r, false, false, "", false, err
	}
	if err := unmarshalAll(steps, &r.Steps, halts, &r.Halts); err != nil {
		return r, false, false, "", false, err
	}
	return r, pushStart, flipStart, version, true, nil
}

// TouchPlayer: Besuch merken (höchstens stündlich geschrieben).
func TouchPlayer(ctx context.Context, db Querier, playerID int) error {
	_, err := db.Exec(ctx, `UPDATE game.player SET last_seen_at = now()
		WHERE id = $1 AND last_seen_at < now() - interval '1 hour'`, playerID)
	return err
}

// SeenRelease: zuletzt gesehene Spielversion ("" = noch keine).
func SeenRelease(ctx context.Context, db Querier, playerID int) (string, error) {
	var v string
	err := db.QueryRow(ctx, `SELECT coalesce(seen_release, '') FROM game.player WHERE id = $1`, playerID).Scan(&v)
	return v, err
}

// SetPlayerLang: Spielersprache speichern (Prüfung auf angebotene Sprachen beim Aufrufer).
func SetPlayerLang(ctx context.Context, db Querier, playerID int, lang string) error {
	_, err := db.Exec(ctx, `UPDATE game.player SET lang = $2 WHERE id = $1`, playerID, lang)
	return err
}

func SetSeenRelease(ctx context.Context, db Querier, playerID int, version string) error {
	_, err := db.Exec(ctx, `UPDATE game.player SET seen_release = $2 WHERE id = $1`, playerID, version)
	return err
}
