package main

import (
	"testing"

	"trainsimulator/internal/game"
	"trainsimulator/internal/network"
	"trainsimulator/internal/store"
)

// Testnetz: eingleisige Strecke mit Kreuzungsbahnhof in der Mitte.
//
//	Westdorf ──p1 (5 km)── A ──p2── S1 ──p3── B ──p6 (5 km)── Ostdorf
//	 (Halt)               (W) Gleis 1     (W)                 (Halt)
//	                       └──p4── S2 ──p5──┘
//	                            Gleis 2
//
// Zone „Mitte“ = {A, S1, S2, B} mit p2–p5. secondStop = false: S2 ist keine Halteposition
// (dann gibt es dort nur ein Bahnsteiggleis – kein Kreuzungshalt).
func lineNet(secondStop bool) *network.Graph {
	x := func(i float64) float64 { return 11 + i*0.01 }
	nodes := []*network.Node{
		{ID: 1, Kind: "stop", CanReverse: true, Lon: x(0), Lat: 51},
		{ID: 2, Kind: "switch", Lon: x(5), Lat: 51},
		{ID: 3, Kind: "stop", CanReverse: true, Lon: x(5.3), Lat: 51},
		{ID: 4, Kind: "stop", CanReverse: true, Lon: x(5.3), Lat: 51.001},
		{ID: 5, Kind: "switch", Lon: x(5.6), Lat: 51},
		{ID: 6, Kind: "stop", CanReverse: true, Lon: x(10.6), Lat: 51},
	}
	coord := map[int64][2]float64{}
	for _, n := range nodes {
		coord[n.ID] = [2]float64{n.Lon, n.Lat}
	}
	path := func(id int, from, to int64, length float64) *network.Path {
		return &network.Path{ID: id, From: from, To: to, Length: length, Railway: "rail", Gauge: "1435", Maxspeed: 100,
			NodeIDs: []int64{from, to}, Coords: [][2]float64{coord[from], coord[to]}}
	}
	paths := []*network.Path{
		path(1, 1, 2, 5000), path(2, 2, 3, 300), path(3, 3, 5, 300),
		path(4, 2, 4, 300), path(5, 4, 5, 300), path(6, 5, 6, 5000),
	}
	e := func(p, end int) network.End { return network.End{Path: p, End: end} }
	transitions := []network.Transition{
		{Node: 2, A: e(1, 1), B: e(2, 0)}, {Node: 2, A: e(1, 1), B: e(4, 0)},
		{Node: 3, A: e(2, 1), B: e(3, 0)}, {Node: 4, A: e(4, 1), B: e(5, 0)},
		{Node: 5, A: e(3, 1), B: e(6, 0)}, {Node: 5, A: e(5, 1), B: e(6, 0)},
	}
	stops := []*network.Stop{
		{ID: 1, Station: 1, Node: 1, OSMType: "node", OSMID: 1, Lon: x(0), Lat: 51, Name: "Westdorf"},
		{ID: 2, Station: 2, Node: 3, OSMType: "node", OSMID: 3, Lon: x(5.3), Lat: 51, Name: "Mitte", TrackRef: "1"},
		{ID: 4, Station: 3, Node: 6, OSMType: "node", OSMID: 6, Lon: x(10.6), Lat: 51, Name: "Ostdorf"},
	}
	if secondStop {
		stops = append(stops, &network.Stop{ID: 3, Station: 2, Node: 4, OSMType: "node", OSMID: 4, Lon: x(5.3), Lat: 51.001,
			Name: "Mitte", TrackRef: "2"})
	}
	zone := &network.Zone{ID: 1, Name: "Mitte",
		Nodes: map[int64]bool{2: true, 3: true, 4: true, 5: true},
		Paths: map[int]bool{2: true, 3: true, 4: true, 5: true}}
	return network.New("t1", nodes, paths, transitions, stops, []*network.Zone{zone})
}

// Zugläufe im Testnetz: West → Ost und Ost → West, je mit Halt in Mitte.
var (
	routeWE  = network.Route{Steps: []network.Step{{Path: 1, Dir: 1}, {Path: 2, Dir: 1}, {Path: 3, Dir: 1}, {Path: 6, Dir: 1}}, Halts: []int{0, 2, 4}}
	routeEW  = network.Route{Steps: []network.Step{{Path: 6, Dir: -1}, {Path: 5, Dir: -1}, {Path: 4, Dir: -1}, {Path: 1, Dir: -1}}, Halts: []int{0, 2, 4}}
	routeEW1 = network.Route{Steps: []network.Step{{Path: 6, Dir: -1}, {Path: 3, Dir: -1}, {Path: 2, Dir: -1}, {Path: 1, Dir: -1}}, Halts: []int{0, 2, 4}} // über Gleis 1
)

func record(id int, name string, r network.Route) *store.RouteRecord {
	halts := make([]network.HaltRef, len(r.Halts))
	for i := range halts {
		halts[i] = network.HaltRef{Name: name}
	}
	return &store.RouteRecord{ID: id, Name: name, Route: r, Halts: halts, Status: "ok"}
}

func rs1(t *testing.T) game.Train {
	t.Helper()
	tr, err := game.NewTrain([]string{"rs1"}, "")
	if err != nil {
		t.Fatal(err)
	}
	return tr
}
