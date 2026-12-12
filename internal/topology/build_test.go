package topology

import (
	"math"
	"testing"

	"trainsimulator/internal/geo"
	"trainsimulator/internal/osmdata"
)

// Tests in Go: Dateien mit Endung _test.go, Funktionen TestXxx(t *testing.T).
// Ausführen mit:  docker compose run --rm go go test ./...

// testData baut kleine künstliche OSM-Datensätze.
type testData struct{ d *osmdata.Data }

func newTestData() *testData {
	return &testData{d: &osmdata.Data{
		Nodes: map[int64]*osmdata.Node{}, Ways: map[int64]*osmdata.Way{}, Relations: map[int64]*osmdata.Relation{},
	}}
}

func (td *testData) node(id int64, lon, lat float64, tags ...string) {
	td.d.Nodes[id] = &osmdata.Node{ID: id, Point: geo.Point{Lon: lon, Lat: lat}, Tags: kv(tags)}
}

func (td *testData) way(id int64, nodes []int64, tags ...string) {
	td.d.Ways[id] = &osmdata.Way{ID: id, NodeIDs: nodes, Tags: kv(tags)}
}

func kv(tags []string) map[string]string {
	m := map[string]string{}
	for i := 0; i+1 < len(tags); i += 2 {
		m[tags[i]] = tags[i+1]
	}
	return m
}

func build(t *testing.T, td *testData) *Network {
	t.Helper()
	net, err := Build(td.d, DefaultOptions())
	if err != nil {
		t.Fatal(err)
	}
	return net
}

// Eine einfache Weiche: Spitze im Westen, gerader Strang nach Osten, abzweigender
// Strang leicht nach Nordosten. Erlaubt: Spitze↔gerade, Spitze↔abzweigend.
func TestSwitchTransitions(t *testing.T) {
	td := newTestData()
	td.node(1, 10.99, 51.0)
	td.node(2, 11.00, 51.0, "railway", "switch")
	td.node(3, 11.01, 51.0)
	td.node(4, 11.01, 51.0012)
	td.way(10, []int64{1, 2, 3}, "railway", "rail")
	td.way(11, []int64{2, 4}, "railway", "rail")

	net := build(t, td)

	if got := net.Nodes[2].Kind; got != KindSwitch {
		t.Fatalf("Knoten 2: Art %q, erwartet switch", got)
	}
	if len(net.Paths) != 3 {
		t.Fatalf("%d Pfade, erwartet 3", len(net.Paths))
	}
	if len(net.Transitions) != 2 {
		t.Fatalf("%d Übergänge, erwartet 2: %+v", len(net.Transitions), net.Transitions)
	}
	// Die Spitze (Pfad zu Knoten 1) muss an beiden Übergängen beteiligt sein.
	toe := pathTo(net, 2, 1)
	for _, tr := range net.Transitions {
		if tr.A.Path != toe && tr.B.Path != toe {
			t.Errorf("Übergang ohne Spitze: %+v (Spitze = Pfad %d)", tr, toe)
		}
	}
}

// Kreuzung im rechten Winkel: nur geradeaus, kein Abbiegen.
func TestCrossingOnlyStraight(t *testing.T) {
	td := newTestData()
	td.node(1, 10.99, 51.0)
	td.node(2, 11.00, 51.0, "railway", "railway_crossing")
	td.node(3, 11.01, 51.0)
	td.node(4, 11.00, 50.99)
	td.node(5, 11.00, 51.01)
	td.way(10, []int64{1, 2, 3}, "railway", "rail")
	td.way(11, []int64{4, 2, 5}, "railway", "rail")

	net := build(t, td)
	if len(net.Transitions) != 2 {
		t.Fatalf("%d Übergänge, erwartet 2", len(net.Transitions))
	}
	for _, tr := range net.Transitions {
		if tr.Angle < 170 {
			t.Errorf("Übergang mit %.0f° – an einer Kreuzung nur geradeaus erlaubt", tr.Angle)
		}
	}
}

// Spitze Kreuzung zweier gekrümmter Straßenbahngleise (Nachbau Erfurt, node/1506220259):
// Gleis A kommt aus 270° und geht nach 80°, Gleis B kommt aus 260° und geht nach 90°.
// Rein nach Winkel wären A-West ↔ B-Ost und B-West ↔ A-Ost exakt gerade (180°) –
// das wäre aber ein Gleiswechsel. Richtig ist: jeder Way fährt durch.
func TestCrossingFollowsWays(t *testing.T) {
	td := newTestData()
	at := func(id int64, bearing float64) { // Punkt 8 m vom Kreuzungspunkt in Richtung bearing
		rad := bearing * math.Pi / 180
		td.node(id, 11.0+8*math.Sin(rad)/(111195*math.Cos(51*math.Pi/180)), 51.0+8*math.Cos(rad)/111195)
	}
	td.node(1, 11.0, 51.0, "railway", "railway_crossing")
	at(2, 270)
	at(3, 80)
	at(4, 260)
	at(5, 90)
	td.way(10, []int64{2, 1, 3}, "railway", "tram")
	td.way(11, []int64{4, 1, 5}, "railway", "tram")

	net := build(t, td)
	if len(net.Transitions) != 2 {
		t.Fatalf("%d Übergänge, erwartet 2", len(net.Transitions))
	}
	for _, tr := range net.Transitions {
		pa, pb := net.Paths[tr.A.Path-1], net.Paths[tr.B.Path-1]
		if pa.WayIDs[0] != pb.WayIDs[0] {
			t.Errorf("Übergang zwischen Way %d und Way %d – an einer Kreuzung muss der Way durchlaufen",
				pa.WayIDs[0], pb.WayIDs[0])
		}
	}
	for _, is := range net.Issues {
		if is.Kind == "dead_branch" {
			t.Errorf("unerwartete Meldung: %s", is.Message)
		}
	}
}

// Spitze Kreuzung direkt hinter einer Weiche, alle vier Ways enden am Kreuzungspunkt
// (Nachbau Nürnberg Allersberger Straße/Wodanstraße, node/1696880262): Der Bogen von der Weiche
// (307°) gehört zum Gleis nach Osten (107°), das Gegengleis fährt gerade durch (141° ↔ 320°).
// Der Bogen wirkt mit dem Gegengleis-Süd (166°) gerader als mit seinem Partner (160°) – das darf
// ihn nicht abhängen, egal in welcher Reihenfolge die Enden geprüft werden.
func TestCrossingAllWaysEnd(t *testing.T) {
	bearings := []float64{307, 107, 141, 320} // Bogen, Ost, Süd, Nord
	pairOf := map[float64]float64{307: 107, 107: 307, 141: 320, 320: 141}
	perms := [][]int{{0, 1, 2, 3}, {3, 2, 1, 0}, {1, 0, 3, 2}, {2, 3, 0, 1}, {0, 2, 1, 3}, {3, 1, 2, 0}}
	for _, perm := range perms {
		td := newTestData()
		td.node(1, 11.0, 49.0, "railway", "railway_crossing")
		wayBearing := map[int64]float64{}
		for k, idx := range perm {
			rad := bearings[idx] * math.Pi / 180
			id := int64(2 + k)
			td.node(id, 11.0+8*math.Sin(rad)/(111195*math.Cos(49*math.Pi/180)), 49.0+8*math.Cos(rad)/111195)
			td.way(int64(10+k), []int64{1, id}, "railway", "tram")
			wayBearing[int64(10+k)] = bearings[idx]
		}
		net := build(t, td)
		if len(net.Transitions) != 2 {
			t.Fatalf("Reihenfolge %v: %d Übergänge, erwartet 2", perm, len(net.Transitions))
		}
		for _, tr := range net.Transitions {
			a, b := wayBearing[net.Paths[tr.A.Path-1].WayIDs[0]], wayBearing[net.Paths[tr.B.Path-1].WayIDs[0]]
			if pairOf[a] != b {
				t.Errorf("Reihenfolge %v: Übergang %.0f° ↔ %.0f°", perm, a, b)
			}
		}
	}
}

// Mittelbahnsteig zwischen zwei parallelen Gleisen (ca. 4,5 m Abstand), keine
// OSM-Halteposition. Erwartet: je Gleis eine aus dem Bahnsteig erzeugte Halteposition.
func TestPlatformBetweenParallelTracks(t *testing.T) {
	const dLat = 0.0000405 // ≈ 4,5 m
	td := newTestData()
	td.node(1, 10.99, 51.0)
	td.node(2, 11.01, 51.0)
	td.node(3, 10.99, 51.0+dLat)
	td.node(4, 11.01, 51.0+dLat)
	td.way(10, []int64{1, 2}, "railway", "rail")
	td.way(11, []int64{3, 4}, "railway", "rail")
	// Bahnsteig als Linie genau in der Mitte, 200 m lang.
	td.node(20, 10.9986, 51.0+dLat/2)
	td.node(21, 11.0014, 51.0+dLat/2)
	td.way(30, []int64{20, 21}, "railway", "platform", "name", "Teststadt")
	td.node(40, 11.0, 51.0003, "railway", "station", "name", "Teststadt")

	net := build(t, td)
	if len(net.Stops) != 2 {
		t.Fatalf("%d Haltepositionen, erwartet 2: %+v", len(net.Stops), net.Stops)
	}
	for _, s := range net.Stops {
		if s.Source != SourcePlatform {
			t.Errorf("Quelle %q, erwartet platform", s.Source)
		}
	}
	// Jede Halteposition teilt ihr Gleis: 2 Gleise × 2 Pfade.
	if len(net.Paths) != 4 {
		t.Errorf("%d Pfade, erwartet 4", len(net.Paths))
	}
}

// Nur ein Bahnhofspunkt neben einem Streckengleis und einem Abstellgleis:
// Die erzeugte Halteposition darf nur auf dem Streckengleis landen.
func TestStationFallbackSkipsSidings(t *testing.T) {
	td := newTestData()
	td.node(1, 10.99, 51.0)
	td.node(2, 11.01, 51.0)
	td.node(3, 10.99, 51.0001)
	td.node(4, 11.01, 51.0001)
	td.way(10, []int64{1, 2}, "railway", "rail")
	td.way(11, []int64{3, 4}, "railway", "rail", "service", "siding")
	td.node(40, 11.0, 51.0005, "railway", "halt", "name", "Testdorf")

	net := build(t, td)
	if len(net.Stops) != 1 {
		t.Fatalf("%d Haltepositionen, erwartet 1", len(net.Stops))
	}
	if s := net.Stops[0]; s.Source != SourceGenerated || s.Point.Lat != 51.0 {
		t.Errorf("Halteposition %+v – erwartet generiert auf dem Streckengleis", s)
	}
}

// Nachbau Ilmenau-Roda: stop_area mit OSM-Halteposition, daneben ein Haltepunkt-Node
// gleichen Namens (anders geschrieben), der nicht Mitglied der Relation ist. Das Gleis
// ist ~140 m weiter in einen Brücken-Way geteilt.
// Erwartet: eine Station, nur die OSM-Halteposition, keine erzeugten Positionen.
func TestStationNodeOutsideStopArea(t *testing.T) {
	td := newTestData()
	td.node(1, 10.990, 51.0)
	td.node(2, 11.000, 51.0, "public_transport", "stop_position", "train", "yes", "name", "Ilmenau-Roda")
	td.node(3, 11.002, 51.0) // Beginn der Brücke, ~140 m von der Halteposition
	td.node(4, 11.010, 51.0)
	td.way(10, []int64{1, 2, 3}, "railway", "rail")
	td.way(11, []int64{3, 4}, "railway", "rail", "bridge", "yes")
	td.node(40, 11.000, 51.00001, "railway", "halt", "public_transport", "station", "train", "yes", "name", "Ilmenau Roda")
	td.d.Relations[50] = &osmdata.Relation{ID: 50,
		Tags:    map[string]string{"public_transport": "stop_area", "name": "Ilmenau-Roda"},
		Members: []osmdata.Member{{Type: "node", Ref: 2, Role: "stop"}},
	}

	net := build(t, td)
	if len(net.Stations) != 1 {
		t.Errorf("%d Stationen, erwartet 1", len(net.Stations))
	}
	if len(net.Stops) != 1 || net.Stops[0].Source != SourceOSM {
		t.Errorf("Haltepositionen %+v – erwartet genau eine aus OSM", net.Stops)
	}
	if len(net.Paths) != 2 { // 1 → Halteposition 2 → 4; Brücke ohne eigenen Knoten
		t.Errorf("%d Pfade, erwartet 2", len(net.Paths))
	}
}

// Ohne stop_area: Der Bahnhofspunkt liegt nahe der Grenze zwischen zwei Ways desselben
// Gleises. Erwartet: genau eine erzeugte Halteposition, nicht eine pro Way.
func TestStationFallbackAcrossWaySplit(t *testing.T) {
	td := newTestData()
	td.node(1, 10.990, 51.0)
	td.node(2, 11.000, 51.0)
	td.node(3, 11.010, 51.0)
	td.way(10, []int64{1, 2}, "railway", "rail")
	td.way(11, []int64{2, 3}, "railway", "rail", "bridge", "yes")
	td.node(40, 10.9995, 51.0003, "railway", "halt", "name", "Testdorf")

	net := build(t, td)
	if len(net.Stops) != 1 {
		t.Fatalf("%d Haltepositionen, erwartet 1: %+v", len(net.Stops), net.Stops)
	}
}

// Nachbau Zella-Mehlis: Bus-stop_area "…, Bahnhof" vor dem Bahnhof, deren Bussteig
// fälschlich railway=platform trägt (mit bus=yes, train=no). Erwartet: keine
// Haltepositionen für die Bus-Relation.
func TestBusPlatformTaggedAsRailway(t *testing.T) {
	td := newTestData()
	td.node(1, 10.990, 51.0)
	td.node(2, 11.000, 51.0, "public_transport", "stop_position", "train", "yes", "name", "Zella-Mehlis")
	td.node(3, 11.010, 51.0)
	td.way(10, []int64{1, 2, 3}, "railway", "rail")
	td.node(40, 11.0, 51.0001, "railway", "station", "name", "Zella-Mehlis")
	td.node(60, 11.0005, 51.0006, "railway", "platform", "public_transport", "platform", "bus", "yes", "train", "no")
	td.d.Relations[50] = &osmdata.Relation{ID: 50,
		Tags:    map[string]string{"public_transport": "stop_area", "name": "Zella-Mehlis, Bahnhof"},
		Members: []osmdata.Member{{Type: "node", Ref: 60, Role: "platform"}},
	}

	net := build(t, td)
	for _, s := range net.Stops {
		if s.Source != SourceOSM {
			t.Errorf("unerwartete Halteposition %+v", s)
		}
	}
}

// pathTo liefert die ID des Pfades zwischen den Knoten a und b.
func pathTo(net *Network, a, b int64) int {
	for _, p := range net.Paths {
		if (p.From == a && p.To == b) || (p.From == b && p.To == a) {
			return p.ID
		}
	}
	return -1
}

// Weiche, deren Abzweig stillgelegt ist: das Gleis wird nicht importiert, die Weiche ist aber richtig
// erfasst – keine Auffälligkeit. Fehlt der Abzweig ganz, bleibt die Meldung.
func TestSwitchWithDisusedBranch(t *testing.T) {
	switchIssues := func(branch ...string) int {
		td := newTestData()
		td.node(1, 10.99, 51.0)
		td.node(2, 11.00, 51.0, "railway", "switch")
		td.node(3, 11.01, 51.0)
		td.node(4, 11.01, 51.0012)
		td.way(10, []int64{1, 2, 3}, "railway", "rail")
		if len(branch) > 0 {
			td.way(11, []int64{2, 4}, branch...)
		}
		n := 0
		for _, is := range build(t, td).Issues {
			if is.Kind == "switch_degree" {
				n++
			}
		}
		return n
	}
	for _, tags := range [][]string{{"railway", "disused"}, {"disused:railway", "rail"}, {"railway", "abandoned"}, {"railway", "construction"}} {
		if got := switchIssues(tags...); got != 0 {
			t.Errorf("Abzweig %v: %d Meldungen „Weiche mit nur … Gleisstück“, erwartet keine", tags, got)
		}
	}
	if got := switchIssues(); got != 1 {
		t.Errorf("ohne Abzweig: %d Meldungen, erwartet 1", got)
	}
	if got := switchIssues("highway", "track"); got != 1 {
		t.Errorf("Feldweg statt Gleis: %d Meldungen, erwartet 1", got)
	}
}
