package network

import (
	"slices"
	"testing"
)

// Nach einem Neuimport ist der Bahnhofsbereich weg (z. B. weil er verschiedene Stationen zusammengefasst
// hatte): Der genaue Nachbau scheitert, der Ersatz-Nachbau findet über die Wegpunkte denselben Weg.
func TestResolveLooseWithoutZone(t *testing.T) {
	route := Route{Steps: []Step{{1, 1}, {4, 1}, {5, 1}, {6, 1}}, Halts: []int{0, 2, 4}} // Halt an Gleis 2
	plan, err := stationGraph(0).PlanFor(route)
	if err != nil {
		t.Fatal(err)
	}
	g := stationGraph(100)
	g.zoneOfNode = map[int64]*Zone{} // Bereich beim Neuimport entfallen
	if _, err := g.Resolve(plan); err == nil {
		t.Fatal("genauer Nachbau sollte ohne Bahnhofsbereich scheitern")
	}
	got, err := g.ResolveLoose(plan)
	if err != nil {
		t.Fatalf("Ersatz-Nachbau: %v", err)
	}
	want := Route{Steps: []Step{{101, 1}, {104, 1}, {105, 1}, {106, 1}}, Halts: []int{0, 2, 4}}
	if !slices.Equal(got.Steps, want.Steps) || !slices.Equal(got.Halts, want.Halts) {
		t.Errorf("nachgebaut %+v, erwartet %+v", got, want)
	}
}

// Freie Strecke mit Weiche und Wenden am Prellbock: der Ersatz-Nachbau folgt Weiche und Wendepunkt.
func TestResolveLooseReverse(t *testing.T) {
	plan, err := testGraph(0, true).PlanFor(testRoute())
	if err != nil {
		t.Fatal(err)
	}
	got, err := testGraph(100, true).ResolveLoose(plan)
	if err != nil {
		t.Fatal(err)
	}
	want := Route{Steps: []Step{{101, +1}, {102, +1}, {104, +1}, {104, -1}}, Halts: []int{0, 4}}
	if !slices.Equal(got.Steps, want.Steps) || !slices.Equal(got.Halts, want.Halts) {
		t.Errorf("nachgebaut %+v, erwartet %+v", got, want)
	}
}

// Ohne das gewählte Gleis gibt es keinen Ersatz – kein stiller anderer Weg.
func TestResolveLooseFailsWhenTrackRemoved(t *testing.T) {
	plan, err := testGraph(0, true).PlanFor(testRoute())
	if err != nil {
		t.Fatal(err)
	}
	if _, err := testGraph(100, false).ResolveLoose(plan); err == nil {
		t.Error("Ersatz-Nachbau trotz fehlendem Gleis erfolgreich")
	}
}

// Scheitern beide Nachbauten, liefert PlanStart den Starthalt im neuen Netz – zum Neuanlegen im Planer.
func TestPlanStart(t *testing.T) {
	old := testGraph(0, true)
	route := testRoute()
	plan, err := old.PlanFor(route)
	if err != nil {
		t.Fatal(err)
	}
	g := testGraph(100, false)
	if _, err := g.ResolveLoose(plan); err == nil {
		t.Fatal("Nachbau sollte scheitern")
	}
	node, ok := g.PlanStart(plan)
	if !ok || g.StopAt(node) == nil {
		t.Fatalf("Starthalt: %d, %v", node, ok)
	}
	if want := g.NodeAt(Route{Steps: []Step{{101, +1}}}, 0); node != want {
		t.Errorf("Starthalt %d, erwartet %d", node, want)
	}
}

// Nach dem Neuimport endet am gespeicherten Ausfahrtpunkt kein Gleisstück mehr (die Bereichsgrenze
// hat sich verschoben, der Punkt liegt mitten im Gleis): Der Ersatz-Nachbau fährt trotzdem darüber.
func TestResolveLooseExitMidPath(t *testing.T) {
	route := Route{Steps: []Step{{1, 1}, {4, 1}, {5, 1}, {6, 1}}, Halts: []int{0, 2, 4}}
	old := stationGraph(0)
	plan, err := old.PlanFor(route)
	if err != nil {
		t.Fatal(err)
	}
	g := stationGraph(100)
	// Ausfahrt Richtung Ostdorf: im Plan Punkt 7, im neuen Netz liegt davor noch Punkt 8.
	p := g.Paths[106]
	a, b := p.Coords[0], p.Coords[1]
	mid := func(f float64) [2]float64 { return [2]float64{a[0] + f*(b[0]-a[0]), a[1] + f*(b[1]-a[1])} }
	p.NodeIDs = []int64{5, 8, 7, 6}
	p.Coords = [][2]float64{a, mid(0.2), mid(0.5), b}
	for i := range plan.Items {
		if plan.Items[i].Kind == "zone" {
			c := mid(0.5)
			plan.Items[i].Exit = &PointRef{ID: 7, Lon: c[0], Lat: c[1]}
			plan.Items[i].Via = nil
		}
	}
	if _, err := g.Resolve(plan); err == nil {
		t.Fatal("genauer Nachbau sollte an der Ausfahrt scheitern")
	}
	got, err := g.ResolveLoose(plan)
	if err != nil {
		t.Fatalf("Ersatz-Nachbau: %v", err)
	}
	want := []Step{{101, 1}, {104, 1}, {105, 1}, {106, 1}}
	if !slices.Equal(got.Steps, want) {
		t.Errorf("nachgebaut %v, erwartet %v", got.Steps, want)
	}
}

// Eine Ausfahrt, die es im neuen Netz nicht mehr gibt, ist nur ein Hinweis: Der Ersatz-Nachbau lässt
// sie aus und fährt zum nächsten Halt, statt den Zuglauf aufzugeben.
func TestResolveLooseSkipsLostHint(t *testing.T) {
	route := Route{Steps: []Step{{1, 1}, {4, 1}, {5, 1}, {6, 1}}, Halts: []int{0, 2, 4}}
	plan, err := stationGraph(0).PlanFor(route)
	if err != nil {
		t.Fatal(err)
	}
	for i := range plan.Items {
		if plan.Items[i].Kind == "zone" {
			plan.Items[i].Exit = &PointRef{ID: 999, Lon: 12, Lat: 52} // Gleis beim Neuimport entfallen
			plan.Items[i].Via = nil
		}
	}
	got, err := stationGraph(100).ResolveLoose(plan)
	if err != nil {
		t.Fatalf("Ersatz-Nachbau: %v", err)
	}
	want := Route{Steps: []Step{{101, 1}, {104, 1}, {105, 1}, {106, 1}}, Halts: []int{0, 2, 4}}
	if !slices.Equal(got.Steps, want.Steps) || !slices.Equal(got.Halts, want.Halts) {
		t.Errorf("nachgebaut %+v, erwartet %+v", got, want)
	}
}

// Die gespeicherte Halteposition wurde in OSM ersetzt (neue ID, 20 m daneben): Der Ersatz-Nachbau nimmt
// die gleichnamige in der Nähe.
func TestResolveLooseStopReplaced(t *testing.T) {
	route := Route{Steps: []Step{{1, 1}, {4, 1}, {5, 1}, {6, 1}}, Halts: []int{0, 2, 4}}
	plan, err := stationGraph(0).PlanFor(route)
	if err != nil {
		t.Fatal(err)
	}
	g := stationGraph(100)
	for _, s := range g.Stops {
		if s.Name == "Ostdorf" {
			s.OSMID, s.Lon = 66, s.Lon+0.0003
		}
	}
	if _, err := g.Resolve(plan); err == nil {
		t.Fatal("genauer Nachbau sollte am Halt scheitern")
	}
	got, err := g.ResolveLoose(plan)
	if err != nil {
		t.Fatalf("Ersatz-Nachbau: %v", err)
	}
	if want := []int{0, 2, 4}; !slices.Equal(got.Halts, want) || g.Exit(got.Steps[3]) != 6 {
		t.Errorf("nachgebaut %+v", got)
	}
}
