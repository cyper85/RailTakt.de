package game

import (
	"math"
	"testing"

	"trainsimulator/internal/network"
)

// Gerade Strecke A ── 10 km ── B ── 10 km ── C mit maxspeed 100 km/h (bzw. 60 km/h hinter B).
func lineGraph() *network.Graph {
	nodes := []*network.Node{{ID: 1, Kind: "stop"}, {ID: 2, Kind: "stop"}, {ID: 3, Kind: "stop"}}
	paths := []*network.Path{
		{ID: 1, From: 1, To: 2, Length: 10000, Railway: "rail", Gauge: "1435", Maxspeed: 100, NodeIDs: []int64{1, 2}, Coords: [][2]float64{{11, 51}, {11.14, 51}}},
		{ID: 2, From: 2, To: 3, Length: 10000, Railway: "rail", Gauge: "1435", Maxspeed: 60, NodeIDs: []int64{2, 3}, Coords: [][2]float64{{11.14, 51}, {11.28, 51}}},
	}
	trans := []network.Transition{{Node: 2, A: network.End{Path: 1, End: 1}, B: network.End{Path: 2, End: 0}}}
	stops := []*network.Stop{{ID: 1, Node: 1}, {ID: 2, Node: 2}, {ID: 3, Node: 3}}
	return network.New("t", nodes, paths, trans, stops, nil)
}

func near(t *testing.T, what string, got, want, tol float64) {
	t.Helper()
	if math.Abs(got-want) > tol {
		t.Errorf("%s = %.1f, erwartet %.1f (±%.1f)", what, got, want, tol)
	}
}

// Regionaltriebwagen (a = 1,0; b = 0,9), begrenzt auf 100 km/h = 27,78 m/s:
//
//	Anfahren: 27,78 s über 385,8 m;  Bremsen: 30,86 s über 428,7 m
//	Rest 9185,5 m mit 27,78 m/s = 330,7 s  →  gesamt ≈ 389,3 s
func TestComputeSingleRun(t *testing.T) {
	g := lineGraph()
	regio, _ := TypeByID("regio")
	prof := Compute(g, network.Route{Steps: []network.Step{{Path: 1, Dir: 1}}, Halts: []int{0, 1}}, regio)
	near(t, "Länge", prof.Length, 10000, 0.5)
	near(t, "Fahrzeit", prof.Duration, 389.3, 2)
}

// Mit Zwischenhalt in B: zweiter Abschnitt mit 60 km/h, dazwischen 40 s Haltezeit.
func TestComputeWithIntermediateHalt(t *testing.T) {
	g := lineGraph()
	regio, _ := TypeByID("regio")
	prof := Compute(g, network.Route{
		Steps: []network.Step{{Path: 1, Dir: 1}, {Path: 2, Dir: 1}},
		Halts: []int{0, 1, 2},
	}, regio)
	if len(prof.Halts) != 3 {
		t.Fatalf("%d Halte, erwartet 3", len(prof.Halts))
	}
	b := prof.Halts[1]
	near(t, "Ankunft B", b.Arr, 389.3, 2)
	near(t, "Abfahrt B", b.Dep, b.Arr+40, 0.2)
	// 16,67 m/s: Anfahren 16,7 s / 138,9 m, Bremsen 18,5 s / 154,3 m, Rest 9706,8 m → 582,4 s; Summe 617,6 s
	near(t, "Fahrzeit B→C", prof.Duration-b.Dep, 617.6, 2)
	// Zeit muss entlang der Stützpunkte monoton steigen.
	for i := 1; i < len(prof.Points); i++ {
		if prof.Points[i].T < prof.Points[i-1].T || prof.Points[i].D < prof.Points[i-1].D {
			t.Fatalf("Stützpunkt %d nicht monoton: %+v nach %+v", i, prof.Points[i], prof.Points[i-1])
		}
	}
}

func TestCheckRoute(t *testing.T) {
	g := lineGraph()
	r := network.Route{Steps: []network.Step{{Path: 1, Dir: 1}}, Halts: []int{0, 1}}
	regio, _ := TypeByID("regio")
	tram, _ := TypeByID("tram")
	if err := CheckRoute(g, r, regio, "1435"); err != nil {
		t.Errorf("Regionalzug auf Eisenbahngleis abgelehnt: %v", err)
	}
	if err := CheckRoute(g, r, tram, "1000"); err == nil {
		t.Error("Straßenbahn auf Eisenbahngleis erlaubt")
	}
}
