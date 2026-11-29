package network

import "testing"

func TestLimitAt(t *testing.T) {
	p := &Path{Maxspeed: 70, Speeds: []SpeedSeg{{From: 0, Fwd: 100, Bwd: 90}, {From: 500, Fwd: 60, Bwd: 0}}}
	cases := []struct {
		at   float64
		dir  int
		want float64
	}{{10, 1, 100}, {10, -1, 90}, {499, 1, 100}, {500, 1, 60}, {800, -1, 0}}
	for _, c := range cases {
		if got := p.LimitAt(c.at, c.dir); got != c.want {
			t.Errorf("LimitAt(%v, %d) = %v, erwartet %v", c.at, c.dir, got, c.want)
		}
	}
	if got := (&Path{Maxspeed: 70}).LimitAt(10, 1); got != 70 {
		t.Errorf("ohne Abschnitte: %v, erwartet maxspeed 70", got)
	}
}
