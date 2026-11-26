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
		got, ok := g.Link(c.from, c.to, c.reverse, c.maxLen)
		if ok != c.ok || !slices.Equal(got, c.want) {
			t.Errorf("%s: got %v %v, want %v %v", c.name, got, ok, c.want, c.ok)
		}
	}
}
