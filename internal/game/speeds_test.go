package game

import (
	"math"
	"testing"

	"trainsimulator/internal/network"
)

// Gerade Strecke A ─ 3 km ─ B, davon 400 m mit 40 km/h ab Kilometer 1.
func slowGraph() *network.Graph {
	nodes := []*network.Node{{ID: 1, Kind: "stop", CanReverse: true}, {ID: 2, Kind: "stop", CanReverse: true}}
	paths := []*network.Path{{ID: 1, From: 1, To: 2, Length: 3000, Railway: "rail", Gauge: "1435", Maxspeed: 120,
		Electrified: "contact_line", NodeIDs: []int64{1, 2}, Coords: [][2]float64{{11, 51}, {11.04, 51}},
		Speeds: []network.SpeedSeg{{From: 0, Fwd: 120, Bwd: 120}, {From: 1000, Fwd: 40, Bwd: 40}, {From: 1400, Fwd: 120, Bwd: 120}}}}
	stops := []*network.Stop{{ID: 1, Node: 1, Name: "A"}, {ID: 2, Node: 2, Name: "B"}}
	return network.New("t", nodes, paths, nil, stops, nil)
}

// Ein langer Zug darf erst beschleunigen, wenn sein Ende die Langsamfahrstelle verlassen hat (und muss
// schon langsam sein, wenn die Spitze sie erreicht) – er braucht dafür länger als ein kurzer.
func TestSlowSectionWholeTrain(t *testing.T) {
	g := slowGraph()
	r := network.Route{Steps: []network.Step{{Path: 1, Dir: 1}}, Halts: []int{0, 1}}
	short, long := train(t, "rb_et"), intercity(t)
	if long.Length() < 3*short.Length() {
		t.Fatalf("Testaufbau: Zuglängen %.0f / %.0f m", short.Length(), long.Length())
	}
	// gleich schnelle Züge vergleichen: Zeit im Langsamfahrabschnitt ist der Unterschied
	at40 := func(tr Train) float64 {
		p := Compute(g, r, tr, nil)
		return p.EnterTime(1400+tr.Length()/2) - p.EnterTime(1000-tr.Length()/2)
	}
	for _, tr := range []Train{short, long} {
		p := Compute(g, r, tr, nil)
		// Mitte so, dass die Spitze gerade in der Langsamfahrstelle ist: höchstens 40 km/h
		_, v := p.Position(p.EnterTime(1000 - tr.Length()/2 + 25))
		if v*3.6 > 41 {
			t.Errorf("Zug %.0f m: Spitze in der Langsamfahrstelle mit %.0f km/h", tr.Length(), v*3.6)
		}
		_, v = p.Position(p.EnterTime(1400 + tr.Length()/2 - 25))
		if v*3.6 > 41 {
			t.Errorf("Zug %.0f m: Ende noch in der Langsamfahrstelle mit %.0f km/h", tr.Length(), v*3.6)
		}
	}
	if at40(long) <= at40(short) {
		t.Errorf("langer Zug nicht länger langsam: %.0f s / %.0f s", at40(long), at40(short))
	}
}

// Weiche: abzweigender Strang (Winkel 170° statt 180°) mit 40 km/h – dieselbe Strecke über den
// geraden Strang ist schneller.
func TestDivergingSwitch(t *testing.T) {
	nodes := []*network.Node{{ID: 1, Kind: "stop", CanReverse: true}, {ID: 2, Kind: "switch"},
		{ID: 3, Kind: "stop", CanReverse: true}, {ID: 4, Kind: "stop", CanReverse: true}}
	path := func(id int, from, to int64) *network.Path {
		return &network.Path{ID: id, From: from, To: to, Length: 1500, Railway: "rail", Gauge: "1435", Maxspeed: 120,
			Electrified: "contact_line", NodeIDs: []int64{from, to}, Coords: [][2]float64{{11, 51}, {11.02, 51}}}
	}
	paths := []*network.Path{path(1, 1, 2), path(2, 2, 3), path(3, 2, 4)}
	trans := []network.Transition{
		{Node: 2, A: network.End{Path: 1, End: 1}, B: network.End{Path: 2, End: 0}, Angle: 180},
		{Node: 2, A: network.End{Path: 1, End: 1}, B: network.End{Path: 3, End: 0}, Angle: 170},
	}
	stops := []*network.Stop{{ID: 1, Node: 1, Name: "A"}, {ID: 2, Node: 3, Name: "B"}, {ID: 3, Node: 4, Name: "C"}}
	g := network.New("t", nodes, paths, trans, stops, nil)
	if !g.Diverging(network.End{Path: 1, End: 1}, network.End{Path: 3, End: 0}) ||
		g.Diverging(network.End{Path: 1, End: 1}, network.End{Path: 2, End: 0}) {
		t.Fatal("abzweigender Strang nicht erkannt")
	}
	tr := train(t, "rb_et")
	straight := Compute(g, network.Route{Steps: []network.Step{{Path: 1, Dir: 1}, {Path: 2, Dir: 1}}, Halts: []int{0, 2}}, tr, nil)
	turnout := Compute(g, network.Route{Steps: []network.Step{{Path: 1, Dir: 1}, {Path: 3, Dir: 1}}, Halts: []int{0, 2}}, tr, nil)
	if turnout.Duration <= straight.Duration+5 {
		t.Errorf("abzweigend %.0f s, gerade %.0f s – erwartet deutlich langsamer", turnout.Duration, straight.Duration)
	}
	_, v := turnout.Position(turnout.EnterTime(1500))
	if v*3.6 > 41 {
		t.Errorf("über die Weiche mit %.0f km/h", v*3.6)
	}
}

// Standardgeschwindigkeit ohne maxspeed nach Streckenart.
func TestDefaultMaxspeedByUsage(t *testing.T) {
	for usage, want := range map[string]float64{"main": 120, "branch": 80, "tourism": 50, "industrial": 40, "": 100} {
		if got := defaultMaxspeed(&network.Path{Railway: "rail", Usage: usage}); got != want {
			t.Errorf("usage %q: %v km/h, erwartet %v", usage, got, want)
		}
	}
}

// Mittlere Höchstgeschwindigkeit für den Planer: Fahrzeit-gewichtet, unbekannte Abschnitte nach Streckenart.
func TestTrackSpeed(t *testing.T) {
	p := slowGraph().Paths[1]
	// 2600 m mit 120, 400 m mit 40: 3000 / (2600/120 + 400/40) ≈ 94,7
	if v := TrackSpeed(p, 1); v < 94 || v > 95.5 {
		t.Errorf("TrackSpeed = %.1f, erwartet ≈ 94,7", v)
	}
	q := &network.Path{Length: 500, Railway: "rail", Usage: "main", Speeds: []network.SpeedSeg{{From: 0, Fwd: 160}}}
	if v := TrackSpeed(q, -1); math.Abs(v-120) > 1e-9 { // gegen die Richtung unbekannt: Hauptbahn 120
		t.Errorf("TrackSpeed gegen = %.1f, erwartet 120", v)
	}
	if v := TrackSpeed(&network.Path{Length: 100, Railway: "rail", Service: "siding"}, 1); math.Abs(v-25) > 1e-9 {
		t.Errorf("Nebengleis ohne Angabe = %.1f, erwartet 25", v)
	}
}

// Schlanke Weiche in einen Gleiswechsel mit eigener Angabe (80 km/h): kaum Winkel, trotzdem abzweigend –
// über die Weiche mit 80, nicht mit 40 km/h und nicht mit der Streckengeschwindigkeit.
func TestCrossoverSwitchSpeed(t *testing.T) {
	nodes := []*network.Node{{ID: 1, Kind: "stop", CanReverse: true}, {ID: 2, Kind: "switch"},
		{ID: 3, Kind: "stop", CanReverse: true}, {ID: 4, Kind: "stop", CanReverse: true}}
	path := func(id int, from, to int64, service string, v float64) *network.Path {
		return &network.Path{ID: id, From: from, To: to, Length: 3000, Railway: "rail", Gauge: "1435", Maxspeed: v, Service: service,
			Electrified: "contact_line", NodeIDs: []int64{from, to}, Coords: [][2]float64{{11, 51}, {11.04, 51}}}
	}
	paths := []*network.Path{path(1, 1, 2, "", 200), path(2, 2, 3, "", 200), path(3, 2, 4, "crossover", 80)}
	trans := []network.Transition{
		{Node: 2, A: network.End{Path: 1, End: 1}, B: network.End{Path: 2, End: 0}, Angle: 179.8},
		{Node: 2, A: network.End{Path: 1, End: 1}, B: network.End{Path: 3, End: 0}, Angle: 179.2},
	}
	stops := []*network.Stop{{ID: 1, Node: 1, Name: "A"}, {ID: 2, Node: 3, Name: "B"}, {ID: 3, Node: 4, Name: "C"}}
	g := network.New("t", nodes, paths, trans, stops, nil)
	if v := g.SwitchKmh(network.End{Path: 1, End: 1}, network.End{Path: 3, End: 0}); v != 80 {
		t.Fatalf("Weichengeschwindigkeit %v, erwartet 80", v)
	}
	if v := g.SwitchKmh(network.End{Path: 1, End: 1}, network.End{Path: 2, End: 0}); v != 0 {
		t.Fatalf("gerader Strang: %v, erwartet 0", v)
	}
	p := Compute(g, network.Route{Steps: []network.Step{{Path: 1, Dir: 1}, {Path: 3, Dir: 1}}, Halts: []int{0, 2}}, train(t, "rb_et"), nil)
	_, v := p.Position(p.EnterTime(3000))
	if v*3.6 > 81 || v*3.6 < 60 {
		t.Errorf("über die Weiche mit %.0f km/h, erwartet um 80", v*3.6)
	}
}
