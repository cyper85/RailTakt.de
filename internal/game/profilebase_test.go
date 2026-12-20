package game

import (
	"math/rand/v2"
	"reflect"
	"testing"

	"trainsimulator/internal/network"
)

// profileBase rechnet ab dem ersten geänderten Stopp weiter (wie die Trassenbuchung Wartehalte
// hinzufügt, vorverlegt und streicht). Jedes Ergebnis muss genau dem einer Rechnung von vorn gleichen –
// mit Zwischenhalt, planmäßiger Wartezeit, Wartehalten am Halt und dazwischen, mit und ohne Versatz
// (Straßenbahn).
func TestProfileBaseIncrementalMatchesFresh(t *testing.T) {
	line := lineGraph("contact_line", false)
	lineRoute := network.Route{Steps: []network.Step{{Path: 1, Dir: 1}, {Path: 2, Dir: 1}}, Halts: []int{0, 1, 2},
		Holds: []network.Hold{{K: 1, S: 90}}}
	tramG, tramRoute, _ := singleTrack()
	tramRoute.Halts = []int{0, 2, 3}
	tram, err := NewTrain([]string{"tram"}, "1000")
	if err != nil {
		t.Fatal(err)
	}
	cases := []struct {
		name string
		g    *network.Graph
		r    network.Route
		tr   Train
	}{
		{"Regionalzug", line, lineRoute, train(t, "rb_vt")},
		{"Straßenbahn", tramG, tramRoute, tram},
	}
	rng := rand.New(rand.NewPCG(3, 4))
	for _, c := range cases {
		b := newProfileBase(c.g, c.r, c.tr, nil)
		if c.tr.Mode() == ModeTram && b.off <= 0 {
			t.Fatalf("%s: ohne Versatz – der Fall prüft das Verschieben um off nicht", c.name)
		}
		length := b.bound[len(b.bound)-1]
		var waits []Wait
		for step := range 300 {
			switch op := rng.IntN(6); {
			case op <= 2 || len(waits) == 0: // neuer Wartehalt
				waits = append(waits, Wait{D: rng.Float64() * length, Seconds: float64(1 + rng.IntN(600)), By: rng.IntN(3)})
			case op == 3: // Wartehalt verlängern
				waits[rng.IntN(len(waits))].Seconds += 30
			case op == 4: // Wartehalt streichen
				k := rng.IntN(len(waits))
				waits = append(waits[:k], waits[k+1:]...)
			default: // unverändert (nur die Abfahrt verschiebt sich)
			}
			if rng.IntN(20) == 0 {
				waits = nil
			}
			got := b.compute(waits)
			want := ComputeWithWaits(c.g, c.r, c.tr, nil, waits)
			if !reflect.DeepEqual(got, want) {
				t.Fatalf("%s, Schritt %d: schrittweise %+v\nvon vorn %+v", c.name, step, got, want)
			}
		}
	}
}
