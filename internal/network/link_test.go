package network

import (
	"slices"
	"testing"
)

func TestLink(t *testing.T) {
	g := testGraph(0, true)
	cases := []struct {
		name     string
		from, to Step
		reverse  bool
		maxLen   float64
		want     []Step
		ok       bool
	}{
		{"schließt direkt an", Step{1, +1}, Step{2, +1}, false, 1000, nil, true},
		{"Verbindungsfahrt vorwärts", Step{1, +1}, Step{4, +1}, false, 1000, []Step{{2, +1}}, true},
		{"vorwärts zu weit", Step{1, +1}, Step{4, +1}, false, 50, nil, false},
		{"Gegenrichtung ohne Wenden", Step{4, +1}, Step{4, -1}, false, 1000, nil, false},
		{"Wenden am selben Punkt", Step{4, +1}, Step{4, -1}, true, 1000, nil, true},
		{"Wenden und weiterfahren", Step{4, +1}, Step{1, -1}, true, 1000, []Step{{4, -1}, {2, -1}}, true},
		{"Wenden, aber zu weit", Step{4, +1}, Step{1, -1}, true, 100, nil, false},
		{"Wenden unterwegs (am Halt Bstadt)", Step{1, +1}, Step{2, -1}, true, 1000, []Step{{2, +1}}, true},
		{"Wenden unterwegs nicht erlaubt", Step{1, +1}, Step{2, -1}, false, 1000, nil, false},
	}
	for _, c := range cases {
		got, ok := g.Link(c.from, c.to, c.reverse, c.maxLen, 0)
		if ok != c.ok || !slices.Equal(got, c.want) {
			t.Errorf("%s: got %v %v, want %v %v", c.name, got, ok, c.want, c.ok)
		}
	}
}

// Kehrgleis zwischen zwei Weichen (beidseitig angeschlossen, kein Gleisende): Der Zug fährt hinein,
// wendet an der hinteren Weiche und fährt zurück – wenn er ganz hineinpasst. Auf dem Streckengleis
// daneben wendet er nicht.
func TestLinkTurnbackSiding(t *testing.T) {
	x := func(i float64) float64 { return 11 + i*0.001 }
	nodes := []*Node{
		{ID: 1, Kind: "stop", CanReverse: true, Lon: x(0), Lat: 51},
		{ID: 2, Kind: "switch", Lon: x(1), Lat: 51},
		{ID: 3, Kind: "switch", Lon: x(3), Lat: 51},
		{ID: 4, Kind: "end", CanReverse: true, Lon: x(60), Lat: 51},
	}
	path := func(id int, from, to int64, length float64, service string) *Path {
		return &Path{ID: id, From: from, To: to, Length: length, Service: service, NodeIDs: []int64{from, to},
			Coords: [][2]float64{{nodes[from-1].Lon, 51}, {nodes[to-1].Lon, 51}}}
	}
	paths := []*Path{
		path(1, 1, 2, 100, ""),       // Bahnsteig → Weiche
		path(2, 2, 3, 200, ""),       // Streckengleis
		path(3, 2, 3, 200, "siding"), // Kehrgleis daneben
		path(4, 3, 4, 5000, ""),      // weiter bis zum fernen Gleisende
	}
	transitions := []Transition{
		{Node: 2, A: End{1, 1}, B: End{2, 0}}, {Node: 2, A: End{1, 1}, B: End{3, 0}},
		{Node: 3, A: End{2, 1}, B: End{4, 0}}, {Node: 3, A: End{3, 1}, B: End{4, 0}},
	}
	g := New("v1", nodes, paths, transitions, []*Stop{{ID: 1, Node: 1, Name: "Westend"}}, nil)
	if got, ok := g.Link(Step{1, +1}, Step{1, -1}, true, 1000, 115); !ok || !slices.Equal(got, []Step{{3, +1}, {3, -1}}) {
		t.Errorf("Wenden im Kehrgleis: %v %v", got, ok)
	}
	if got, ok := g.Link(Step{1, +1}, Step{1, -1}, true, 1000, 0); ok {
		t.Errorf("ohne Zuglänge nur an Haltepositionen und Gleisenden – gefunden: %v", got)
	}
	if got, ok := g.Link(Step{1, +1}, Step{1, -1}, true, 1000, 250); ok {
		t.Errorf("Zug (250 m) passt nicht ins Kehrgleis (200 m) – gefunden: %v", got)
	}
}
