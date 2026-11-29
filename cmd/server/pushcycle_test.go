package main

import (
	"testing"

	"trainsimulator/internal/game"
	"trainsimulator/internal/network"
	"trainsimulator/internal/store"
)

// Zwei Kopfbahnhöfe mit Bahnhofsbereich, dazwischen 5 km Strecke (wie Nordhausen Nord – Brocken):
//
//	A ──p1 (200 m, Zone A)── X ──p2 (5 km)── Y ──p3 (200 m, Zone B)── B
func stubNet() *network.Graph {
	x := func(i float64) float64 { return 11 + i*0.01 }
	nodes := []*network.Node{
		{ID: 1, Kind: "stop", CanReverse: true, Lon: x(0), Lat: 51},
		{ID: 2, Kind: "joint", Lon: x(0.2), Lat: 51},
		{ID: 3, Kind: "joint", Lon: x(5.2), Lat: 51},
		{ID: 4, Kind: "stop", CanReverse: true, Lon: x(5.4), Lat: 51},
	}
	path := func(id int, from, to int64, length float64) *network.Path {
		return &network.Path{ID: id, From: from, To: to, Length: length, Railway: "rail", Gauge: "1435", Maxspeed: 80,
			NodeIDs: []int64{from, to}, Coords: [][2]float64{{nodes[from-1].Lon, 51}, {nodes[to-1].Lon, 51}}}
	}
	paths := []*network.Path{path(1, 1, 2, 200), path(2, 2, 3, 5000), path(3, 3, 4, 200)}
	e := func(p, end int) network.End { return network.End{Path: p, End: end} }
	trans := []network.Transition{{Node: 2, A: e(1, 1), B: e(2, 0)}, {Node: 3, A: e(2, 1), B: e(3, 0)}}
	stops := []*network.Stop{
		{ID: 1, Station: 1, Node: 1, OSMType: "node", OSMID: 1, Lon: x(0), Lat: 51, Name: "A"},
		{ID: 2, Station: 2, Node: 4, OSMType: "node", OSMID: 4, Lon: x(5.4), Lat: 51, Name: "B"},
	}
	zones := []*network.Zone{
		{ID: 1, Name: "A", Nodes: map[int64]bool{1: true, 2: true}, Paths: map[int]bool{1: true}},
		{ID: 2, Name: "B", Nodes: map[int64]bool{3: true, 4: true}, Paths: map[int]bool{3: true}},
	}
	return network.New("t", nodes, paths, trans, stops, zones)
}

// Lokzug zwischen zwei Kopfbahnhöfen: Am Ziel schiebt er im Bahnhof und setzt erst vor der Ausfahrt um –
// nach einer Runde steht die Lok hinten. Der Umlauf ist trotzdem gültig (er beginnt dann auch so).
func TestLocoCycleBetweenTerminals(t *testing.T) {
	g := stubNet()
	hin := network.Route{Steps: []network.Step{{Path: 1, Dir: 1}, {Path: 2, Dir: 1}, {Path: 3, Dir: 1}}, Halts: []int{0, 3}}
	zur := network.Route{Steps: []network.Step{{Path: 3, Dir: -1}, {Path: 2, Dir: -1}, {Path: 1, Dir: -1}}, Halts: []int{0, 3}}
	recs := []*store.RouteRecord{record(1, "A-B", hin), record(2, "B-A", zur)}
	tr, err := game.NewTrain([]string{"diesellok", "dosto", "dosto"}, "")
	if err != nil {
		t.Fatal(err)
	}
	cycle, err := cycleMinutes(g, recs, []int{1, 2}, []game.Train{tr}, nil)
	if err != nil {
		t.Fatalf("Umlauf abgelehnt: %v", err)
	}
	chain, err := planChain(g, recs, &store.Schedule{Routes: []int{1, 2}}, tr)
	if err != nil {
		t.Fatal(err)
	}
	total := 0.0
	for _, it := range chain {
		total += it.prof.Duration + it.turn
	}
	if d := total/60 - cycle; d > 0.01 || d < -0.01 {
		t.Errorf("Umlaufplan %.1f min, Umlaufprüfung %.1f min – sollten gleich sein", total/60, cycle)
	}
}
