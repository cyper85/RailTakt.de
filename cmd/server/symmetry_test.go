package main

import (
	"math"
	"testing"

	"trainsimulator/internal/store"
)

func TestWrapHalf(t *testing.T) {
	for _, c := range []struct{ x, m, want float64 }{
		{0, 60, 0}, {31, 60, -29}, {30, 60, 30}, {-30, 60, 30}, {-31, 60, 29}, {125, 60, 5}, {-125, 60, -5},
	} {
		if got := wrapHalf(c.x, c.m); got != c.want {
			t.Errorf("wrapHalf(%v, %v) = %v, erwartet %v", c.x, c.m, got, c.want)
		}
	}
}

// Hin- und Rückfahrt Westdorf–Ostdorf im 2-h-Takt: Nach dem Ausrichten liegt der Umlauf symmetrisch.
func TestSymmetryAlign(t *testing.T) {
	g := lineNet(true)
	recs := []*store.RouteRecord{record(1, "West-Ost", routeWE), record(2, "Ost-West", routeEW)}
	s := &store.Schedule{Routes: []int{1, 2}, IntervalMin: 120}
	chain, err := planChain(g, recs, s, rs1(t))
	if err != nil {
		t.Fatal(err)
	}
	axisOf := map[string]int{}
	for _, v := range routeVisits(g, routeWE, nil) {
		if _, ok := axisOf[v.Place]; !ok {
			axisOf[v.Place] = len(axisOf)
		}
	}
	iv := 120 * 60.0
	for _, sym := range []int{0, 17, 58} {
		devs := symmetryDeviations(chain, axisOf, 0, float64(sym)*60, iv)
		if len(devs) < 2 {
			t.Fatalf("Symmetrie :%02d: Abweichung nur an %d Stationen", sym, len(devs))
		}
		off, ok := alignOffset(0, 120, devs)
		if !ok {
			t.Fatal("kein Vorschlag")
		}
		after := symmetryDeviations(chain, axisOf, float64(off)*60, float64(sym)*60, iv)
		for i, d := range after {
			// alle Stationen gleich weit verschoben, Rest nur durch ganze Minuten
			if math.Abs(d) > 31 {
				t.Errorf("Symmetrie :%02d, Startminute %d: Station %d weicht noch %.0f s ab", sym, off, i, d)
			}
		}
	}
}
