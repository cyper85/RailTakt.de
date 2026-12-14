package main

// Netz-Topologie für den Browser als kompakter Binärblock (GET /api/graph): Knoten, Gleisstücke und
// Übergänge als typisierte Arrays statt JSON mit Hunderttausenden Einzelobjekten – im Browser entfällt
// JSON.parse, der Graph liegt in flachen Arrays (frontend/src/graph.ts, decodeChunk). Derselbe Block
// beschreibt später auch eine Netz-Kachel; „vollständig“ heißt dann: Anschlüsse und Übergänge dieses
// Knotens stehen in diesem Block.
//
// Aufbau (little endian, jedes Array beginnt auf einer durch 8 teilbaren Position):
//
//	"RTG3" | u32 Länge der Metadaten | Metadaten (JSON) | Auffüllen
//	Knoten:      f64 id, f64 lon, f64 lat, i32 Kachel, u16 Art, u8 Wenden, u8 vollständig
//	Gleisstücke: i32 id, i32 von, i32 nach (Index in den Knoten dieses Blocks), f64 Länge, u32 Name,
//	             u16 Art, u16 Nebengleis, u16 Fahrdraht, u8 Baustelle,
//	             u16 km/h in Pfadrichtung, u16 km/h dagegen (mittlere Höchstgeschwindigkeit, game.TrackSpeed)
//	Übergänge:   i32 a, i32 b (Gleisende als id·2 + Ende; je Paar einmal), u16 km/h im abzweigenden Strang
//	             einer Weiche (network.Graph.SwitchKmh; 0 = gerade)
//
// Metadaten: {"v": Netzstand, "maxPath": größte id, "strings": [...], "n": [Knoten, Gleisstücke, Übergänge],
// "zones": [[id, Name, [Knoten-ids], [Gleisstück-ids], [Kacheln]], ...],
// "stops": [[id, Knoten, Station, Gleis|null, Quelle, lon, lat], ...]}. Art, Name usw. sind Indizes in "strings".

import (
	"bytes"
	"context"
	"encoding/binary"
	"encoding/json"
	"math"

	"github.com/jackc/pgx/v5/pgxpool"

	"trainsimulator/internal/game"
	"trainsimulator/internal/network"
)

type binNode struct {
	ID       int64
	Lon, Lat float64
	Kind     string
	Rev      bool
	Tile     int32
	Full     bool
}

type binPath struct {
	ID                            int32
	From, To                      int64
	Length                        float64
	Railway, Service, Name, Power string
	Construction                  bool
	VFwd, VBwd                    uint16        // mittlere Höchstgeschwindigkeit je Richtung (km/h)
	net                           *network.Path // für die Weichengeschwindigkeit (nicht im Block)
}

type binZone struct {
	ID    int32
	Name  string
	Nodes []int64
	Paths []int32
	Tiles []int32 // Kacheln, über die sich der Bereich erstreckt
}

// binTrans: Übergang am Knoten Node zwischen den Gleisenden A und B (id·2 + Ende); Kmh: Geschwindigkeit
// im abzweigenden Strang einer Weiche (0 = gerade), wie in der Fahrzeitrechnung.
type binTrans struct {
	Node int64
	A, B int32
	Kmh  uint16
}

// binStop: Halteposition (wie /api/layer/stops).
type binStop struct {
	ID       int64
	Node     int64
	Station  string
	Track    *string
	Source   string
	Lon, Lat float64
}

// binNet: das ganze Netz, aus dem Blöcke (ganzes Netz oder Kacheln) geschrieben werden.
type binNet struct {
	Version string
	MaxPath int32
	Nodes   []binNode
	Paths   []binPath
	Trans   []binTrans
	Zones   []binZone
	Stops   []binStop
}

// powerSQL: Fahrdraht wie im JSON-Graphen: ” unbekannt, 'n' keiner, sonst Stromsysteme 'dc' (Straßenbahn), 'dc_1500', 'dc_3000', 'ac' und
// 'rail' für Stromschienen (vereinfacht network.PowerSystems – Lage und Spannung prüft der Server).
const powerSQL = `CASE WHEN coalesce(electrified, '') = '' THEN ''
	WHEN electrified IN ('no', 'proposed', 'abandoned') THEN 'n'
	ELSE coalesce((SELECT string_agg(DISTINCT CASE WHEN v::int >= 5000 THEN 'ac' WHEN electrified LIKE '%rail%' THEN 'rail' WHEN v::int >= 2200 THEN 'dc_3000' WHEN v::int >= 1000 THEN 'dc_1500' ELSE 'dc' END, ';')
	               FROM unnest(string_to_array(voltage, ';')) v WHERE v ~ '^\s*[0-9]+\s*$' AND v::int > 0), '') END`

func loadBinNet(ctx context.Context, pool *pgxpool.Pool) (*binNet, error) {
	n := &binNet{}
	if err := pool.QueryRow(ctx, `SELECT coalesce((SELECT value::text FROM net.import_meta WHERE key = 'imported_at'), '')`).Scan(&n.Version); err != nil {
		return nil, err
	}
	rows, err := pool.Query(ctx, `SELECT id, kind, can_reverse, ST_X(geom), ST_Y(geom) FROM net.node ORDER BY id`)
	if err != nil {
		return nil, err
	}
	for rows.Next() {
		var x binNode
		if err := rows.Scan(&x.ID, &x.Kind, &x.Rev, &x.Lon, &x.Lat); err != nil {
			return nil, err
		}
		x.Tile, x.Full = -1, true
		n.Nodes = append(n.Nodes, x)
	}
	if rows.Err() != nil {
		return nil, rows.Err()
	}
	n.Paths, err = loadBinPaths(ctx, pool, "ORDER BY id")
	if err != nil {
		return nil, err
	}
	for _, x := range n.Paths {
		n.MaxPath = max(n.MaxPath, x.ID)
	}
	rows, err = pool.Query(ctx, `SELECT node_id, path_a, end_a, path_b, end_b, coalesce(angle, 0) FROM net.transition`)
	if err != nil {
		return nil, err
	}
	var angles []float64
	for rows.Next() {
		var node int64
		var pa, ea, pb, eb int32
		var ang float64
		if err := rows.Scan(&node, &pa, &ea, &pb, &eb, &ang); err != nil {
			return nil, err
		}
		n.Trans = append(n.Trans, binTrans{Node: node, A: pa*2 + ea, B: pb*2 + eb})
		angles = append(angles, ang)
	}
	if rows.Err() != nil {
		return nil, rows.Err()
	}
	markSwitches(n.Paths, n.Trans, angles)
	rows, err = pool.Query(ctx, `SELECT p.id, p.node_id, coalesce(s.name, '(ohne Namen)'), nullif(p.track_ref, ''), coalesce(p.source, ''),
		ST_X(p.geom), ST_Y(p.geom)
		FROM net.stop_position p JOIN net.station s ON s.id = p.station_id ORDER BY p.id`)
	if err != nil {
		return nil, err
	}
	for rows.Next() {
		var x binStop
		if err := rows.Scan(&x.ID, &x.Node, &x.Station, &x.Track, &x.Source, &x.Lon, &x.Lat); err != nil {
			return nil, err
		}
		n.Stops = append(n.Stops, x)
	}
	if rows.Err() != nil {
		return nil, rows.Err()
	}
	rows, err = pool.Query(ctx, `SELECT z.id, z.name,
		coalesce((SELECT array_agg(node_id ORDER BY node_id) FROM net.zone_node WHERE zone_id = z.id), '{}'),
		coalesce((SELECT array_agg(path_id ORDER BY path_id) FROM net.zone_path WHERE zone_id = z.id), '{}')
		FROM net.zone z ORDER BY z.id`)
	if err != nil {
		return nil, err
	}
	for rows.Next() {
		var z binZone
		if err := rows.Scan(&z.ID, &z.Name, &z.Nodes, &z.Paths); err != nil {
			return nil, err
		}
		n.Zones = append(n.Zones, z)
	}
	return n, rows.Err()
}

// markSwitches: Weichengeschwindigkeit je Übergang – dieselbe Rechnung wie die Fahrzeit
// (network.Graph.SwitchKmh), an einem Graphen nur aus Gleisstücken und Übergängen.
func markSwitches(paths []binPath, trans []binTrans, angles []float64) {
	ps := make([]*network.Path, 0, len(paths))
	for i := range paths {
		if p := paths[i].net; p != nil {
			ps = append(ps, p)
		}
	}
	ts := make([]network.Transition, len(trans))
	end := func(e int32) network.End { return network.End{Path: int(e >> 1), End: int(e & 1)} }
	for i, t := range trans {
		ts[i] = network.Transition{Node: t.Node, A: end(t.A), B: end(t.B), Angle: angles[i]}
	}
	g := network.New("", nil, ps, ts, nil, nil)
	for i := range trans {
		trans[i].Kmh = uint16(math.Round(g.SwitchKmh(ts[i].A, ts[i].B)))
	}
}

// loadBinPaths: Gleisstücke samt mittlerer Höchstgeschwindigkeit je Richtung (where: Rest der Abfrage).
func loadBinPaths(ctx context.Context, pool *pgxpool.Pool, where string, args ...any) ([]binPath, error) {
	var hasSpeeds bool // Geschwindigkeitsabschnitte gibt es erst seit Nov. 2026
	if err := pool.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM information_schema.columns
		WHERE table_schema = 'net' AND table_name = 'path' AND column_name = 'speeds')`).Scan(&hasSpeeds); err != nil {
		return nil, err
	}
	speedsCol := "'[]'::jsonb"
	if hasSpeeds {
		speedsCol = "coalesce(speeds, '[]'::jsonb)"
	}
	rows, err := pool.Query(ctx, `SELECT id, from_node, to_node, round(length_m::numeric, 1)::float8, `+network.RailwaySQL+`,
		coalesce(service, ''), coalesce(name, ''), `+powerSQL+`, construction,
		length_m, coalesce(maxspeed, ''), coalesce(usage, ''), `+speedsCol+` FROM net.path `+where, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []binPath
	for rows.Next() {
		var x binPath
		var p network.Path
		var maxspeed string
		var speeds []byte
		if err := rows.Scan(&x.ID, &x.From, &x.To, &x.Length, &x.Railway, &x.Service, &x.Name, &x.Power, &x.Construction,
			&p.Length, &maxspeed, &p.Usage, &speeds); err != nil {
			return nil, err
		}
		p.Railway, p.Service, p.Maxspeed = x.Railway, x.Service, network.ParseMaxspeed(maxspeed)
		if string(speeds) != "null" {
			_ = json.Unmarshal(speeds, &p.Speeds)
		}
		p.ID, p.From, p.To, p.Name = int(x.ID), x.From, x.To, x.Name
		x.VFwd = uint16(math.Round(game.TrackSpeed(&p, 1)))
		x.VBwd = uint16(math.Round(game.TrackSpeed(&p, -1)))
		x.net = &p
		out = append(out, x)
	}
	return out, rows.Err()
}

// encodeChunk schreibt einen Block. Jedes Gleisstück braucht seine beiden Knoten im Block.
func encodeChunk(version string, maxPath int32, nodes []binNode, paths []binPath, trans []binTrans, zones []binZone, stops []binStop) []byte {
	strs := []string{""}
	strIdx := map[string]int{"": 0}
	str := func(s string) int {
		i, ok := strIdx[s]
		if !ok {
			i = len(strs)
			strs = append(strs, s)
			strIdx[s] = i
		}
		return i
	}
	nodeIdx := make(map[int64]int32, len(nodes))
	for i, x := range nodes {
		nodeIdx[x.ID] = int32(i)
	}
	// Zeichenketten zuerst sammeln (Metadaten stehen vor den Arrays)
	nk := make([]uint16, len(nodes))
	for i, x := range nodes {
		nk[i] = uint16(str(x.Kind))
	}
	type pstr struct {
		name           uint32
		rail, svc, pow uint16
	}
	ps := make([]pstr, len(paths))
	for i, x := range paths {
		ps[i] = pstr{uint32(str(x.Name)), uint16(str(x.Railway)), uint16(str(x.Service)), uint16(str(x.Power))}
	}
	zs := make([][]any, len(zones))
	for i, z := range zones {
		zs[i] = []any{z.ID, z.Name, z.Nodes, z.Paths, z.Tiles}
	}
	ss := make([][]any, len(stops))
	for i, x := range stops {
		ss[i] = []any{x.ID, x.Node, x.Station, x.Track, x.Source, x.Lon, x.Lat}
	}
	meta, _ := json.Marshal(map[string]any{
		"v": version, "maxPath": maxPath, "strings": strs, "n": []int{len(nodes), len(paths), len(trans)}, "zones": zs,
		"stops": ss,
	})

	var b bytes.Buffer
	le := binary.LittleEndian
	var tmp [8]byte
	u16 := func(v uint16) { le.PutUint16(tmp[:], v); b.Write(tmp[:2]) }
	u32 := func(v uint32) { le.PutUint32(tmp[:], v); b.Write(tmp[:4]) }
	f64 := func(v float64) { le.PutUint64(tmp[:], math.Float64bits(v)); b.Write(tmp[:8]) }
	pad := func() {
		for b.Len()%8 != 0 {
			b.WriteByte(0)
		}
	}
	b.WriteString("RTG3")
	u32(uint32(len(meta)))
	b.Write(meta)
	pad()
	col := func(n int, f func(i int)) {
		for i := 0; i < n; i++ {
			f(i)
		}
		pad()
	}
	col(len(nodes), func(i int) { f64(float64(nodes[i].ID)) })
	col(len(nodes), func(i int) { f64(nodes[i].Lon) })
	col(len(nodes), func(i int) { f64(nodes[i].Lat) })
	col(len(nodes), func(i int) { u32(uint32(nodes[i].Tile)) })
	col(len(nodes), func(i int) { u16(nk[i]) })
	col(len(nodes), func(i int) { b.WriteByte(boolByte(nodes[i].Rev)) })
	col(len(nodes), func(i int) { b.WriteByte(boolByte(nodes[i].Full)) })
	col(len(paths), func(i int) { u32(uint32(paths[i].ID)) })
	col(len(paths), func(i int) { u32(uint32(nodeIdx[paths[i].From])) })
	col(len(paths), func(i int) { u32(uint32(nodeIdx[paths[i].To])) })
	col(len(paths), func(i int) { f64(paths[i].Length) })
	col(len(paths), func(i int) { u32(ps[i].name) })
	col(len(paths), func(i int) { u16(ps[i].rail) })
	col(len(paths), func(i int) { u16(ps[i].svc) })
	col(len(paths), func(i int) { u16(ps[i].pow) })
	col(len(paths), func(i int) { b.WriteByte(boolByte(paths[i].Construction)) })
	col(len(paths), func(i int) { u16(paths[i].VFwd) })
	col(len(paths), func(i int) { u16(paths[i].VBwd) })
	col(len(trans), func(i int) { u32(uint32(trans[i].A)) })
	col(len(trans), func(i int) { u32(uint32(trans[i].B)) })
	col(len(trans), func(i int) { u16(trans[i].Kmh) })
	return b.Bytes()
}

func boolByte(v bool) byte {
	if v {
		return 1
	}
	return 0
}

// graphBin: das ganze Netz als ein Block.
func graphBin(ctx context.Context, pool *pgxpool.Pool) ([]byte, error) {
	n, err := loadBinNet(ctx, pool)
	if err != nil {
		return nil, err
	}
	return encodeChunk(n.Version, n.MaxPath, n.Nodes, n.Paths, n.Trans, n.Zones, n.Stops), nil
}
