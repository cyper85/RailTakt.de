package busfeed

import "testing"

// Mehrere Feeds (je Verkehrsbetrieb): Linien und Fahrten zählen zusammen, abgedeckt ist, was ein Feed abdeckt.
func TestMerge(t *testing.T) {
	a := map[int]Result{1: {Lines: 2, FeederLines: 1, Buses: 10, Feeders: 5, Covered: true}}
	b := map[int]Result{1: {Lines: 1, Buses: 4}, 2: {Lines: 3, Feeders: 7, Covered: true}}
	m := Merge(nil, a)
	m = Merge(m, b)
	if r := m[1]; r.Lines != 3 || r.FeederLines != 1 || r.Buses != 14 || r.Feeders != 5 || !r.Covered {
		t.Errorf("Station 1: %+v", r)
	}
	if r := m[2]; r.Lines != 3 || r.Feeders != 7 || !r.Covered {
		t.Errorf("Station 2: %+v", r)
	}
}
