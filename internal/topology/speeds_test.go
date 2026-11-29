package topology

import (
	"testing"

	"trainsimulator/internal/network"
	"trainsimulator/internal/osmdata"
)

// Ein Pfad über drei Ways: Geschwindigkeit je Way (nicht nur die des ersten), maxspeed:forward/backward
// auf die Pfadrichtung umgerechnet, gleiche Nachbarn zusammengefasst.
func TestPathSpeeds(t *testing.T) {
	w1 := &osmdata.Way{ID: 1, Tags: map[string]string{"maxspeed": "100"}}
	w2 := &osmdata.Way{ID: 2, Tags: map[string]string{"maxspeed": "80", "maxspeed:forward": "60"}}
	w3 := &osmdata.Way{ID: 3, Tags: map[string]string{}}
	p := &Path{
		Cum:        []float64{0, 100, 200, 300, 400},
		segWays:    []*osmdata.Way{w1, w1, w2, w3},
		segForward: []bool{true, true, false, true}, // w2 läuft gegen den Pfad
	}
	got := pathSpeeds(p)
	want := []network.SpeedSeg{
		{From: 0, Fwd: 100, Bwd: 100},
		{From: 200, Fwd: 80, Bwd: 60}, // forward des Ways = gegen den Pfad
		{From: 300, Fwd: 0, Bwd: 0},
	}
	if len(got) != len(want) {
		t.Fatalf("%+v, erwartet %+v", got, want)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Errorf("Abschnitt %d: %+v, erwartet %+v", i, got[i], want[i])
		}
	}
}
