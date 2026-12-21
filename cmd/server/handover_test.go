package main

import (
	"testing"

	"trainsimulator/internal/game"
	"trainsimulator/internal/network"
	"trainsimulator/internal/store"
)

// Zweigleisige Strecke ohne Gleiswechsel zwischen A und dem Übergabebahnhof H:
//
//	A1 ──p1 (5 km)── H1
//	A2 ──p2 (5 km)── H2
//
// Hin auf Gleis 1, zurück auf Gleis 2: In H gibt es keine Verbindung zwischen den Gleisen.
func handoverNet(kind string) *network.Graph {
	x := func(i float64) float64 { return 11 + i*0.01 }
	nodes := []*network.Node{
		{ID: 1, Kind: "stop", CanReverse: true, Lon: x(0), Lat: 51},
		{ID: 2, Kind: "stop", CanReverse: true, Lon: x(5), Lat: 51},
		{ID: 3, Kind: "stop", CanReverse: true, Lon: x(0), Lat: 51.0001},
		{ID: 4, Kind: "stop", CanReverse: true, Lon: x(5), Lat: 51.0001},
	}
	path := func(id int, from, to int64) *network.Path {
		a, b := nodes[from-1], nodes[to-1]
		return &network.Path{ID: id, From: from, To: to, Length: 5000, Railway: "rail", Gauge: "1435", Maxspeed: 100,
			NodeIDs: []int64{from, to}, Coords: [][2]float64{{a.Lon, a.Lat}, {b.Lon, b.Lat}}}
	}
	stops := []*network.Stop{
		{ID: 1, Station: 1, Node: 1, OSMType: "node", OSMID: 1, Lon: x(0), Lat: 51, Name: "A"},
		{ID: 2, Station: 2, Node: 2, OSMType: "node", OSMID: 2, Lon: x(5), Lat: 51, Name: "H"},
		{ID: 3, Station: 1, Node: 3, OSMType: "node", OSMID: 3, Lon: x(0), Lat: 51.0001, Name: "A"},
		{ID: 4, Station: 2, Node: 4, OSMType: "node", OSMID: 4, Lon: x(5), Lat: 51.0001, Name: "H"},
	}
	g := network.New("t", nodes, []*network.Path{path(1, 1, 2), path(2, 3, 4)}, nil, stops, nil)
	g.Stations = map[int]*network.Station{1: {ID: 1, Name: "A"}, 2: {ID: 2, Name: "H", Kind: kind, Handover: "all"}}
	return g
}

// Am Übergabebahnhof darf der nächste Zuglauf auf einem anderen Gleis beginnen – nach 60 min
// Auslandsaufenthalt, stets vorwärts (auch der Lokzug, der sonst umsetzen müsste).
func TestHandoverTransition(t *testing.T) {
	hin := network.Route{Steps: []network.Step{{Path: 1, Dir: 1}}, Halts: []int{0, 1}}
	zur := network.Route{Steps: []network.Step{{Path: 2, Dir: -1}}, Halts: []int{0, 1}}
	a, b := record(1, "A-H", hin), record(2, "H-A", zur)
	tr, err := game.NewTrain([]string{"diesellok", "dosto", "dosto"}, "")
	if err != nil {
		t.Fatal(err)
	}
	g := handoverNet("handover")
	for _, endPush := range []bool{false, true} {
		sec, push, err := transitionTime(g, a, b, tr, endPush)
		if err != nil {
			t.Fatalf("Übergabebahnhof abgelehnt: %v", err)
		}
		if sec != handoverSeconds || push {
			t.Errorf("geschoben angekommen %v: %.0f s, geschoben weiter %v – erwartet %.0f s, vorwärts", endPush, sec, push, handoverSeconds)
		}
	}
	if !startsAtHandover(g, zur) || startsAtHandover(g, hin) {
		t.Error("startsAtHandover erkennt den Übergabebahnhof nicht")
	}
	// Umlauf A → H → A: H zählt mit 60 min, am Ende in A die übliche Bereitstellung.
	cycle, err := cycleMinutes(g, []*store.RouteRecord{a, b}, []int{1, 2}, []game.Train{tr}, nil)
	if err != nil {
		t.Fatalf("Umlauf abgelehnt: %v", err)
	}
	if cycle < (handoverSeconds+layoverSeconds)/60 {
		t.Errorf("Umlauf %.1f min – ohne die 60 min am Übergabebahnhof?", cycle)
	}
	// Gewöhnlicher Bahnhof: dort bleibt es beim Fehler (kein Sprung aufs andere Gleis).
	if _, _, err := transitionTime(handoverNet(""), a, b, tr, false); err == nil {
		t.Error("ohne Übergabebahnhof: anderes Gleis ohne Verbindung angenommen")
	}
}

// Korridor „Skandinavien“: hängt sich an den Übergabebahnhof bei Padborg – dort Übergabepunkt mit
// der Obergrenze des Korridors und Transit, dazu Fernreisende. Ein Übergabebahnhof nur für Fahrgäste
// bekommt nichts davon.
func TestCorridorAtHandover(t *testing.T) {
	for _, cargo := range []string{"all", "passengers"} {
		g := corridorNet(cargo)
		cs := corridorsAt(g)
		gws := handoverGateways(g, cs)
		if cargo == "passengers" {
			if len(cs) != 0 || len(gws) != 0 {
				t.Errorf("nur Fahrgäste: Korridore %v, Übergabepunkte %d", cs, len(gws))
			}
			continue
		}
		if len(cs[3]) != 1 || cs[3][0].Name != "Skandinavien" {
			t.Fatalf("Korridor an Padborg: %+v", cs)
		}
		if len(gws) != 1 || gws[0].Max != cs[3][0].Freight || !gws[0].Transit || gws[0].OutsideKm != cs[3][0].OutsideKm {
			t.Errorf("Übergabepunkt: %+v", gws)
		}
		if tc := trafficCorridors(cs[3]); len(tc) != 1 || tc[0].Daily != cs[3][0].Passengers {
			t.Errorf("Fernreisende: %+v", tc)
		}
	}
}

// corridorNet: Strecke Flensburg – Harrislee – Padborg (Übergabebahnhof), drei Halte – ein richtiges
// Güternetz.
func corridorNet(cargo string) *network.Graph {
	lats := []float64{54.774, 54.80, 54.8237}
	var nodes []*network.Node
	var stops []*network.Stop
	for i, lat := range lats {
		id := int64(i + 1)
		nodes = append(nodes, &network.Node{ID: id, Kind: "stop", CanReverse: true, Lon: 9.3592, Lat: lat})
		stops = append(stops, &network.Stop{ID: i + 1, Station: i + 1, Node: id, OSMType: "node", OSMID: id, Lon: 9.3592, Lat: lat})
	}
	path := func(id int, from, to int64) *network.Path {
		a, b := nodes[from-1], nodes[to-1]
		return &network.Path{ID: id, From: from, To: to, Length: 3000, Railway: "rail", Gauge: "1435", Maxspeed: 100,
			NodeIDs: []int64{from, to}, Coords: [][2]float64{{a.Lon, a.Lat}, {b.Lon, b.Lat}}}
	}
	e := func(p, end int) network.End { return network.End{Path: p, End: end} }
	g := network.New("t", nodes, []*network.Path{path(1, 1, 2), path(2, 2, 3)},
		[]network.Transition{{Node: 2, A: e(1, 1), B: e(2, 0)}}, stops, nil)
	g.Region = "germany"
	g.Stations = map[int]*network.Station{
		1: {ID: 1, Key: "flensburg", Name: "Flensburg", Mode: "rail", Lon: 9.3592, Lat: lats[0]},
		2: {ID: 2, Key: "harrislee", Name: "Harrislee", Mode: "rail", Lon: 9.3592, Lat: lats[1]},
		3: {ID: 3, Key: "padborg", Name: "Padborg", Mode: "rail", Lon: 9.3592, Lat: lats[2], Kind: "handover", Handover: cargo},
	}
	return g
}
