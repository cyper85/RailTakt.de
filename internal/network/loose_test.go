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
