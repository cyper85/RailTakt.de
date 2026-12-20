package main

import (
	"fmt"
	"math"
	"slices"
	"testing"

	"trainsimulator/internal/game"
	"trainsimulator/internal/network"
	"trainsimulator/internal/store"
)

// Stationen eines Zuglaufs: Haltepunkt, Bahnhofsbereich (zusammengefasst, mit Halt-Nummer), Haltepunkt.
func TestRouteVisits(t *testing.T) {
	g := lineNet(true)
	vs := routeVisits(g, routeWE, nil)
	var names []string
	for _, v := range vs {
		names = append(names, v.Name)
	}
	if want := []string{"Westdorf", "Mitte", "Ostdorf"}; !slices.Equal(names, want) {
		t.Fatalf("Stationen %v, erwartet %v", names, want)
	}
	m := vs[1]
	if m.K != 1 || m.PA != 1 || m.PB != 3 || m.DA != 5000 || m.DB != 5600 || m.Zone == nil || !m.Pass {
		t.Errorf("Mitte: %+v – erwartet Halt 1, Positionen 1–3, 5000–5600 m, Kreuzungshalt", m)
	}
	if vs[0].K != 0 || vs[2].K != 2 || vs[0].Zone != nil {
		t.Errorf("Start/Ziel: %+v / %+v", vs[0], vs[2])
	}
	// mit Fahrtverlauf: Zeiten steigen, der Halt in Mitte dauert mindestens die Haltezeit
	tr := rs1(t)
	revs, _ := tr.Check(g, routeWE)
	prof := game.Compute(g, routeWE, tr, revs)
	vs = routeVisits(g, routeWE, &prof)
	if vs[1].B-vs[1].A < tr.Dwell() || vs[2].A <= vs[1].B || vs[1].A <= vs[0].B {
		t.Errorf("Zeiten nicht plausibel: %+v", vs)
	}
}

// Kreuzungshalt: Bahnhofsbereich mit mindestens zwei Haltepositionen – oder mit einem Überholgleis
// ohne Bahnsteig (zwei Weichen; dort hält der Zug mit einem Betriebshalt).
func TestCanPass(t *testing.T) {
	if g := lineNet(true); !canPass(g, g.ZoneOf(3)) {
		t.Error("zwei Bahnsteiggleise – sollte Kreuzungshalt sein")
	}
	if g := lineNet(false); !canPass(g, g.ZoneOf(3)) {
		t.Error("ein Bahnsteiggleis und ein Überholgleis – sollte Kreuzungsstelle sein")
	}
	if canPass(lineNet(true), nil) {
		t.Error("Haltepunkt ohne Bahnhofsbereich – kein Kreuzungshalt")
	}
}

// Achsenstücke: neue Linie bei Stationen außerhalb der Achse, dieselbe Station fasst zusammen,
// ausgelassene Stationen der Achse unterbrechen nicht.
func TestAxisSegments(t *testing.T) {
	v := func(i int, a, b float64) ttVisit { return ttVisit{I: i, A: a, B: b} }
	visits := []ttVisit{v(0, 0, 10), v(1, 20, 30), v(1, 40, 50), v(3, 60, 70), v(9, 80, 90), v(2, 100, 110)}
	on := []bool{true, true, true, true, false, true}
	segs := axisSegments(visits, on)
	if len(segs) != 2 {
		t.Fatalf("%d Stücke, erwartet 2: %+v", len(segs), segs)
	}
	if got := segs[0]; len(got) != 3 || got[1].A != 20 || got[1].B != 50 || got[2].I != 3 {
		t.Errorf("erstes Stück %+v – erwartet Station 1 zusammengefasst (20–50), Station 3 angehängt", got)
	}
	if got := segs[1]; len(got) != 1 || got[0].I != 2 {
		t.Errorf("zweites Stück %+v", got)
	}
}

// Achse: Ein Bahnhof, den der Zug über eine Weiche gleich wieder erreicht (zweiter Halt am Bahnsteig
// dahinter), ist eine Station – die Achse läuft weiter bis zum Ziel. Erst eine echte Wiederholung beendet sie.
func TestAxisStationsRevisit(t *testing.T) {
	v := func(place, name string, da, db float64, k int) stationVisit {
		return stationVisit{Place: place, Name: name, DA: da, DB: db, K: k}
	}
	visits := []stationVisit{
		v("station:1", "Sendlinger Tor", 0, 0, 0),
		v("zone:9", "Weichenbereich bei Sendlinger Tor", 20, 63, -1),
		v("station:1", "Sendlinger Tor", 91, 91, 1),
		v("station:2", "Odeonsplatz", 900, 900, 2),
		v("zone:8", "Weichenbereich bei Petuelring", 5600, 5630, -1),
		v("station:3", "Petuelring", 5747, 5747, 3),
		v("zone:8", "Weichenbereich bei Petuelring", 5850, 5870, -1), // Wende: zurück
		v("station:2", "Odeonsplatz", 10500, 10500, 4),
	}
	stations, axisVisits, axisOf := axisStations(visits, func(stationVisit) bool { return false })
	var names []string
	for _, s := range stations {
		names = append(names, s.Name)
	}
	want := []string{"Sendlinger Tor", "Odeonsplatz", "Weichenbereich bei Petuelring", "Petuelring"}
	if fmt.Sprint(names) != fmt.Sprint(want) {
		t.Fatalf("Achse %v, erwartet %v", names, want)
	}
	if len(axisVisits) != len(stations) {
		t.Errorf("%d Besuche für %d Stationen", len(axisVisits), len(stations))
	}
	if axisOf["zone:9"] != 0 || axisOf["station:1"] != 0 || axisOf["station:2"] != 1 {
		t.Errorf("Zuordnung %v", axisOf)
	}
	if stations[0].D != 46 {
		t.Errorf("Sendlinger Tor bei %v m, erwartet Mitte 46", stations[0].D)
	}
}

// Zieht der Zug nach dem Start über eine Weiche an denselben Bahnhof, bleibt der Start-Anfasser erhalten.
func TestAxisSegmentsKeepsStartHold(t *testing.T) {
	visits := []ttVisit{
		{I: 0, A: 0, B: 0, H: &ttHold{R: 0, K: 0, S: 120}},
		{I: 0, A: 20, B: 30},
		{I: 0, A: 40, B: 60, H: &ttHold{R: 0, K: 1}},
		{I: 1, A: 100, B: 110},
	}
	segs := axisSegments(visits, []bool{true, true, true, true})
	if len(segs) != 1 || len(segs[0]) != 2 {
		t.Fatalf("Stücke %+v", segs)
	}
	if h := segs[0][0].H; h == nil || h.K != 0 || segs[0][0].B != 60 {
		t.Errorf("erste Station %+v – erwartet Start-Anfasser, Abfahrt 60", segs[0][0])
	}
}

// Zwei Bahnhofsbereiche, dazwischen ein oder zwei Gleise.
//
//	1 ─p1─ 2 ───── p2 (3 km) ───── 3 ─p3─ 4      Zone A = {1, 2, 5}, Zone B = {3, 4, 6}
//	        └p4─ 5 ─ p5 (3 km) ─ 6 ─p6┘          (nur zweigleisig)
func doubleNet(double bool) *network.Graph {
	nodes := []*network.Node{{ID: 1, Kind: "stop", CanReverse: true}, {ID: 2, Kind: "switch"}, {ID: 3, Kind: "switch"}, {ID: 4, Kind: "stop", CanReverse: true}}
	path := func(id int, from, to int64, length float64) *network.Path {
		return &network.Path{ID: id, From: from, To: to, Length: length, Railway: "rail", Gauge: "1435", Maxspeed: 100,
			NodeIDs: []int64{from, to}, Coords: [][2]float64{{11, 51}, {11.01, 51}}}
	}
	paths := []*network.Path{path(1, 1, 2, 100), path(2, 2, 3, 3000), path(3, 3, 4, 100)}
	e := func(p, end int) network.End { return network.End{Path: p, End: end} }
	trans := []network.Transition{{Node: 2, A: e(1, 1), B: e(2, 0)}, {Node: 3, A: e(2, 1), B: e(3, 0)}}
	za := &network.Zone{ID: 1, Name: "A", Nodes: map[int64]bool{1: true, 2: true}, Paths: map[int]bool{1: true}}
	zb := &network.Zone{ID: 2, Name: "B", Nodes: map[int64]bool{3: true, 4: true}, Paths: map[int]bool{3: true}}
	if double {
		nodes = append(nodes, &network.Node{ID: 5, Kind: "switch"}, &network.Node{ID: 6, Kind: "switch"})
		paths = append(paths, path(4, 2, 5, 100), path(5, 5, 6, 3000), path(6, 6, 3, 100))
		trans = append(trans, network.Transition{Node: 2, A: e(1, 1), B: e(4, 0)}, network.Transition{Node: 5, A: e(4, 1), B: e(5, 0)},
			network.Transition{Node: 6, A: e(5, 1), B: e(6, 0)}, network.Transition{Node: 3, A: e(6, 1), B: e(3, 0)})
		za.Nodes[5], za.Paths[4] = true, true
		zb.Nodes[6], zb.Paths[6] = true, true
	}
	stops := []*network.Stop{{ID: 1, Station: 1, Node: 1, Name: "A"}, {ID: 2, Station: 2, Node: 4, Name: "B"}}
	return network.New("d", nodes, paths, trans, stops, []*network.Zone{za, zb})
}

func TestDoubleTrack(t *testing.T) {
	r := network.Route{Steps: []network.Step{{Path: 1, Dir: 1}, {Path: 2, Dir: 1}, {Path: 3, Dir: 1}}, Halts: []int{0, 3}}
	for _, double := range []bool{true, false} {
		g := doubleNet(double)
		if got := doubleTrack(g, r, 1, 2, g.ZoneOf(1), g.ZoneOf(4)); got != double {
			t.Errorf("zweigleisig = %v, erwartet %v", got, double)
		}
	}
}

// Umlaufkette: Wartezeiten unterwegs verlängern die Fahrt, am Übergang verschieben sie die Abfahrt.
func TestPlanChainHolds(t *testing.T) {
	g := lineNet(true)
	tr := rs1(t)
	recs := []*store.RouteRecord{record(1, "West-Ost", routeWE), record(2, "Ost-West", routeEW)}
	plain, err := planChain(g, recs, &store.Schedule{Routes: []int{1, 2}}, tr)
	if err != nil {
		t.Fatal(err)
	}
	s := &store.Schedule{Routes: []int{1, 2}, Holds: []store.ScheduleHold{
		{R: 0, Route: 1, K: 1, S: 120},  // 2 min länger in Mitte
		{R: 1, Route: 2, K: 0, S: 300},  // 5 min längerer Übergang in Ostdorf
		{R: 1, Route: 99, K: 1, S: 600}, // gehört zu einem anderen Zuglauf – zählt nicht
	}}
	chain, err := planChain(g, recs, s, tr)
	if err != nil {
		t.Fatal(err)
	}
	if d := chain[0].prof.Duration - plain[0].prof.Duration; math.Abs(d-120) > 0.5 {
		t.Errorf("Wartezeit unterwegs: Fahrt %.1f s länger, erwartet 120", d)
	}
	if chain[0].turn <= 0 || chain[1].turn <= 0 {
		t.Errorf("Wenden in Ostdorf/Westdorf ohne Zeit: %.0f / %.0f", chain[0].turn, chain[1].turn)
	}
	if want := chain[0].prof.Duration + chain[0].turn + 300; math.Abs(chain[1].off-want) > 0.5 {
		t.Errorf("Abfahrt des 2. Zuglaufs %.1f s, erwartet %.1f", chain[1].off, want)
	}
	if d := chain[1].prof.Duration - plain[1].prof.Duration; math.Abs(d) > 0.5 {
		t.Errorf("fremde Wartezeit gezählt: %.1f s", d)
	}
}

// Gleiswahl beim Planen: Ziel auf „Gleis egal“ nimmt das Gleis, auf dem der nächste Zuglauf beginnt;
// Start auf „Gleis egal“ nimmt das Ankunftsgleis.
func TestChooseTracks(t *testing.T) {
	g := lineNet(true)
	tr := rs1(t)
	toMitte1 := network.Route{Steps: []network.Step{{Path: 1, Dir: 1}, {Path: 2, Dir: 1}}, Halts: []int{0, 2}}
	toMitte2 := network.Route{Steps: []network.Step{{Path: 1, Dir: 1}, {Path: 4, Dir: 1}}, Halts: []int{0, 2}}
	from1 := network.Route{Steps: []network.Step{{Path: 2, Dir: -1}, {Path: 1, Dir: -1}}, Halts: []int{0, 2}}
	from2 := network.Route{Steps: []network.Step{{Path: 4, Dir: -1}, {Path: 1, Dir: -1}}, Halts: []int{0, 2}}

	// Ziel egal (geplant Gleis 1), nächster beginnt fest auf Gleis 2
	end := toMitte1
	end.AnyTrack = []int{2}
	got := chooseTracks(g, []*store.RouteRecord{record(1, "hin", end), record(2, "zurück", from2)}, tr)
	if g.NodeAt(got[0].Route, 2) != 4 {
		t.Errorf("Ziel auf Gleis %d, erwartet Gleis 2 (Knoten 4)", g.NodeAt(got[0].Route, 2))
	}
	if !slices.Equal(end.Steps, toMitte1.Steps) {
		t.Error("Eingabe verändert")
	}

	// Start egal (geplant Gleis 1), voriger kommt fest auf Gleis 2 an
	start := from1
	start.AnyTrack = []int{0}
	got = chooseTracks(g, []*store.RouteRecord{record(1, "hin", toMitte2), record(2, "zurück", start)}, tr)
	if n := g.NodeAt(got[1].Route, 0); n != 4 {
		t.Errorf("Start auf Knoten %d, erwartet 4 (Ankunftsgleis)", n)
	}
}

func TestEuros(t *testing.T) {
	for c, want := range map[game.Cents]string{2000000: "20.000", 99: "0", 123456789: "1.234.567", 100000: "1.000"} {
		if got := euros(c); got != want {
			t.Errorf("euros(%d) = %q, erwartet %q", c, got, want)
		}
	}
}

// Gemischte Flotte: Der Plan rechnet mit dem langsamsten Zug (Ferkeltaxi, 90 km/h) und für die
// Belegung mit der größten Länge (RS1 in Doppeltraktion) – so passt jeder Zug in seine Takttrasse.
func TestPlanForTrainsSlowestLongest(t *testing.T) {
	g := lineNet(true)
	recs := []*store.RouteRecord{record(1, "West-Ost", routeWE), record(2, "Ost-West", routeEW)}
	s := &store.Schedule{Routes: []int{1, 2}}
	fast, err := game.NewTrain([]string{"rs1", "rs1"}, "")
	if err != nil {
		t.Fatal(err)
	}
	slow, err := game.NewTrain([]string{"ferkeltaxi"}, "")
	if err != nil {
		t.Fatal(err)
	}
	fastChain, err := planChain(g, recs, s, fast)
	if err != nil {
		t.Fatal(err)
	}
	chain, err := planForTrains(g, recs, s, []game.Train{fast, slow, fast})
	if err != nil {
		t.Fatal(err)
	}
	if chain[0].prof.Duration <= fastChain[0].prof.Duration {
		t.Errorf("gerechnet mit dem schnellen Zug (%.0f s ≤ %.0f s)", chain[0].prof.Duration, fastChain[0].prof.Duration)
	}
	for _, it := range chain {
		if it.length != fast.Length() {
			t.Errorf("Belegungslänge %.1f m, erwartet die größte (%.1f m)", it.length, fast.Length())
		}
	}
}
