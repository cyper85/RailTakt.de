// Package network hält das importierte Gleisnetz als befahrbaren Graphen im Speicher
// und stellt die Logik für Zugläufe bereit: Fortsetzungen, Prüfung und die stabile
// Verankerung eines Zuglaufs an OSM-Objekten (damit er einen Neuimport überlebt).
package network

import (
	"context"
	"encoding/json"
	"fmt"
	"sync"

	"github.com/jackc/pgx/v5/pgxpool"
)

type Node struct {
	ID         int64
	Kind       string
	CanReverse bool
	Lon, Lat   float64
}

type Path struct {
	ID          int
	From, To    int64
	Length      float64
	Service     string
	Railway     string     // rail, light_rail, tram, narrow_gauge, subway, monorail (Schwebebahn)
	Gauge       string     // z. B. "1435", "1000" oder "1435;1000"
	Maxspeed    float64    // km/h aus OSM, 0 = unbekannt
	Speeds      []SpeedSeg // Höchstgeschwindigkeit je Abschnitt und Richtung (siehe LimitAt)
	Electrified string     // OSM electrified: contact_line, rail, no, … (leer = unbekannt)
	RailContact string     // Stromschiene von oben (top), seitlich (side) oder unten (bottom); leer = unbekannt
	Profile     string     // U-Bahn-Lichtraumprofil bzw. Schwebebahn-System (siehe profile.go); leer = unbekannt
	Voltage     string     // OSM voltage in Volt, ggf. mehrere ("15000;750"; leer = unbekannt)
	Usage       string     // OSM usage: main, branch, industrial, tourism, … (leer = unbekannt)
	Name        string     // Streckenname aus OSM (für Meldungen)
	// Construction: Baustellengleis – befahrbar mit Langsamfahrstelle (steckt schon in Speeds)
	Construction bool
	// Signals: Zugsicherung laut OSM (SigPZB, SigLZB, SigETCS; 0 = nichts getaggt). Siehe signals.go.
	Signals uint8
	NodeIDs []int64
	Coords  [][2]float64 // [lon, lat] je Node
}

// Zone ist ein Vorfeld/Bahnhofsbereich. Darin wählt der Spieler nur Halt und Ausfahrt,
// den Weg durch die Weichen bestimmt die Wegsuche.
type Zone struct {
	ID    int
	Name  string
	Nodes map[int64]bool
	Paths map[int]bool
}

// End bezeichnet ein Pfad-Ende: End 0 = Anfang (From), 1 = Ende (To).
type End struct {
	Path int
	End  int
}

type Stop struct {
	ID       int
	Station  int
	Node     int64
	OSMType  string // Herkunft der Halteposition (Node, Bahnsteig oder Station)
	OSMID    int64
	Lon, Lat float64
	Name     string
	TrackRef string
}

// Transition ist ein erlaubter Übergang zwischen zwei Pfad-Enden.
type Transition struct {
	Node  int64
	A, B  End
	Angle float64 // Winkel zwischen den beiden Gleisen am Knoten (180° = gerade durch; 0 = unbekannt)
}

// Graph ist das Netz einer bestimmten Importversion.
type Graph struct {
	Version     string
	Region      string // Importgebiet (net.import_meta region): germany, benelux, thueringen
	Nodes       map[int64]*Node
	Paths       map[int]*Path
	Stops       []*Stop
	Zones       map[int]*Zone
	Stations    map[int]*Station   // nur aus Load; in Tests ggf. leer
	trans       map[End][]End      // von einem Pfad-Ende erreichbare Pfad-Enden
	angle       map[[2]End]float64 // Winkel je Übergang (beide Richtungen)
	nodeEnds    map[int64][]End    // Pfad-Enden je Knoten
	stopsByNode map[int64]*Stop
	stopMemo    sync.Map // HaltRef → stopHit: Ergebnisse von findStop (das Netz ändert sich nicht)
	zoneOfNode  map[int64]*Zone
	fnets       freightNets // Güternetze (freightnet.go), beim ersten Gebrauch berechnet
	blocksOnce  sync.Once
	blocks      map[int]BlockRef
	blockInfo   map[int]BlockInfo
}

// New baut einen Graphen aus seinen Bestandteilen (auch für Tests).
func New(version string, nodes []*Node, paths []*Path, transitions []Transition, stops []*Stop, zones []*Zone) *Graph {
	g := &Graph{
		Version:     version,
		Nodes:       make(map[int64]*Node, len(nodes)),
		Paths:       make(map[int]*Path, len(paths)),
		Stops:       stops,
		Zones:       make(map[int]*Zone, len(zones)),
		Stations:    make(map[int]*Station),
		trans:       make(map[End][]End),
		angle:       make(map[[2]End]float64),
		nodeEnds:    make(map[int64][]End),
		stopsByNode: make(map[int64]*Stop, len(stops)),
		zoneOfNode:  make(map[int64]*Zone),
	}
	for _, z := range zones {
		g.Zones[z.ID] = z
		for n := range z.Nodes {
			g.zoneOfNode[n] = z
		}
	}
	for _, n := range nodes {
		g.Nodes[n.ID] = n
	}
	for _, p := range paths {
		g.Paths[p.ID] = p
		g.nodeEnds[p.From] = append(g.nodeEnds[p.From], End{p.ID, 0})
		g.nodeEnds[p.To] = append(g.nodeEnds[p.To], End{p.ID, 1})
	}
	for _, t := range transitions {
		g.trans[t.A] = append(g.trans[t.A], t.B)
		g.trans[t.B] = append(g.trans[t.B], t.A)
		if t.Angle > 0 {
			g.angle[[2]End{t.A, t.B}], g.angle[[2]End{t.B, t.A}] = t.Angle, t.Angle
		}
	}
	for _, s := range stops {
		g.stopsByNode[s.Node] = s
	}
	return g
}

// LoadRegion: Importgebiet des Netzes. Importe vor Dez. 2026 tragen es nicht – sie stammen alle aus
// der Spielwelt Deutschland bzw. Thüringen (gleiche gepflegte Listen).
func LoadRegion(ctx context.Context, pool *pgxpool.Pool) (string, error) {
	var region string
	err := pool.QueryRow(ctx, `SELECT coalesce((SELECT value #>> '{}' FROM net.import_meta WHERE key = 'region'), '')`).Scan(&region)
	if err != nil {
		return "", fmt.Errorf("Importgebiet: %w", err)
	}
	if region == "" {
		region = "germany"
	}
	return region, nil
}

// Load liest das Netz aus der Datenbank.
func Load(ctx context.Context, pool *pgxpool.Pool) (*Graph, error) {
	var version string
	if err := pool.QueryRow(ctx, `SELECT value::text FROM net.import_meta WHERE key = 'imported_at'`).Scan(&version); err != nil {
		return nil, fmt.Errorf("Importversion: %w", err)
	}

	var nodes []*Node
	rows, err := pool.Query(ctx, `SELECT id, kind, can_reverse, ST_X(geom), ST_Y(geom) FROM net.node`)
	if err != nil {
		return nil, err
	}
	for rows.Next() {
		n := &Node{}
		if err := rows.Scan(&n.ID, &n.Kind, &n.CanReverse, &n.Lon, &n.Lat); err != nil {
			return nil, err
		}
		nodes = append(nodes, n)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}

	var paths []*Path
	// Geschwindigkeitsabschnitte gibt es erst seit Nov. 2026 (ältere Importe: nur maxspeed)
	// Spalten, die ältere Importe noch nicht haben
	optional := func(col, expr, fallback string) string {
		var has bool
		if err := pool.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM information_schema.columns
			WHERE table_schema = 'net' AND table_name = 'path' AND column_name = $1)`, col).Scan(&has); err == nil && has {
			return expr
		}
		return fallback
	}
	speedsCol := optional("speeds", "coalesce(speeds, '[]'::jsonb)", "'[]'::jsonb")
	contactCol := optional("rail_contact", "coalesce(rail_contact, '')", "''")
	profileCol := optional("profile", "coalesce(profile, '')", "''")
	protectionCol := optional("protection", "coalesce(protection, '')", "''")
	rows, err = pool.Query(ctx, `
		SELECT id, from_node, to_node, length_m, coalesce(service, ''), railway, coalesce(gauge, ''), coalesce(maxspeed, ''), coalesce(electrified, ''), coalesce(voltage, ''), coalesce(name, ''), coalesce(usage, ''),
		       construction, node_ids, ST_AsGeoJSON(geom)::json -> 'coordinates',
		       `+speedsCol+`, `+contactCol+`, `+profileCol+`, `+protectionCol+`
		FROM net.path`)
	if err != nil {
		return nil, err
	}
	for rows.Next() {
		p := &Path{}
		var coords, speeds []byte
		var maxspeed, protection string
		if err := rows.Scan(&p.ID, &p.From, &p.To, &p.Length, &p.Service, &p.Railway, &p.Gauge, &maxspeed, &p.Electrified, &p.Voltage, &p.Name, &p.Usage, &p.Construction, &p.NodeIDs, &coords, &speeds, &p.RailContact, &p.Profile, &protection); err != nil {
			return nil, err
		}
		p.Signals = ParseSignals(protection)
		if err := json.Unmarshal(coords, &p.Coords); err != nil {
			return nil, err
		}
		p.Maxspeed = ParseMaxspeed(maxspeed)
		p.Railway = EffectiveRailway(p.Railway, p.Gauge)
		if string(speeds) != "null" {
			_ = json.Unmarshal(speeds, &p.Speeds)
		}
		paths = append(paths, p)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}

	var transitions []Transition
	rows, err = pool.Query(ctx, `SELECT node_id, path_a, end_a, path_b, end_b, angle FROM net.transition`)
	if err != nil {
		return nil, err
	}
	for rows.Next() {
		var t Transition
		if err := rows.Scan(&t.Node, &t.A.Path, &t.A.End, &t.B.Path, &t.B.End, &t.Angle); err != nil {
			return nil, err
		}
		transitions = append(transitions, t)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}

	var stops []*Stop
	rows, err = pool.Query(ctx, `
		SELECT p.id, p.station_id, p.node_id, coalesce(p.osm_type, ''), coalesce(p.osm_id, 0),
		       ST_X(p.geom), ST_Y(p.geom), coalesce(s.name, ''), coalesce(p.track_ref, '')
		FROM net.stop_position p JOIN net.station s ON s.id = p.station_id`)
	if err != nil {
		return nil, err
	}
	for rows.Next() {
		s := &Stop{}
		if err := rows.Scan(&s.ID, &s.Station, &s.Node, &s.OSMType, &s.OSMID, &s.Lon, &s.Lat, &s.Name, &s.TrackRef); err != nil {
			return nil, err
		}
		stops = append(stops, s)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}

	zones := make(map[int]*Zone)
	rows, err = pool.Query(ctx, `
		SELECT z.id, z.name,
		       (SELECT array_agg(node_id) FROM net.zone_node WHERE zone_id = z.id),
		       (SELECT array_agg(path_id) FROM net.zone_path WHERE zone_id = z.id)
		FROM net.zone z`)
	if err != nil {
		return nil, err
	}
	for rows.Next() {
		z := &Zone{Nodes: map[int64]bool{}, Paths: map[int]bool{}}
		var nodeIDs []int64
		var pathIDs []int32
		if err := rows.Scan(&z.ID, &z.Name, &nodeIDs, &pathIDs); err != nil {
			return nil, err
		}
		for _, n := range nodeIDs {
			z.Nodes[n] = true
		}
		for _, p := range pathIDs {
			z.Paths[int(p)] = true
		}
		zones[z.ID] = z
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	zoneList := make([]*Zone, 0, len(zones))
	for _, z := range zones {
		zoneList = append(zoneList, z)
	}

	region, err := LoadRegion(ctx, pool)
	if err != nil {
		return nil, err
	}
	stations, err := loadStations(ctx, pool, region)
	if err != nil {
		return nil, fmt.Errorf("Stationen: %w", err)
	}
	g := New(version, nodes, paths, transitions, stops, zoneList)
	g.Region = region
	g.Stations = stations
	g.markIsolated()
	return g, nil
}

// ZoneOf liefert die Zone, zu der ein Knoten gehört (oder nil).
func (g *Graph) ZoneOf(node int64) *Zone { return g.zoneOfNode[node] }

// StopAt liefert die Halteposition an einem Knoten (oder nil).
func (g *Graph) StopAt(node int64) *Stop { return g.stopsByNode[node] }

// PathsAt: Gleise, die an einem Knoten beginnen oder enden.
func (g *Graph) PathsAt(node int64) []*Path {
	var out []*Path
	for _, e := range g.nodeEnds[node] {
		out = append(out, g.Paths[e.Path])
	}
	return out
}
