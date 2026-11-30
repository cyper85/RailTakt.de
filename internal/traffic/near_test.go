package traffic

import (
	"math"
	"math/rand/v2"
	"testing"
)

// forEachNear findet dieselben Paare wie der Vergleich jede mit jeder (nur schneller).
func TestForEachNearSamePairs(t *testing.T) {
	rng := rand.New(rand.NewPCG(1, 2))
	var list []*node
	for i := range 600 {
		mode := "rail"
		if i%3 == 0 {
			mode = "tram"
		}
		s := &Station{Key: string(rune('a'+i%26)) + string(rune(i)), Mode: mode,
			Lon: 6 + rng.Float64()*9, Lat: 47.3 + rng.Float64()*7.7}
		list = append(list, &node{Station: s})
	}
	want := map[[2]*node]float64{}
	for _, a := range list {
		for _, d := range list {
			if a != d && a.Mode == d.Mode {
				if km := Kilometers(a.Station, d.Station); km <= maxDistKm[a.Mode] {
					want[[2]*node{a, d}] = km
				}
			}
		}
	}
	got := map[[2]*node]float64{}
	forEachNear(list, func(a, d *node, km float64) {
		if _, dup := got[[2]*node{a, d}]; dup {
			t.Fatalf("Paar doppelt")
		}
		got[[2]*node{a, d}] = km
	})
	if len(got) != len(want) {
		t.Fatalf("%d Paare, erwartet %d", len(got), len(want))
	}
	for k, km := range want {
		if g, ok := got[k]; !ok || math.Abs(g-km) > 1e-9 {
			t.Fatalf("Paar fehlt oder anders: %v / %v", g, km)
		}
	}
}

// Standseilbahn: verbundene Stationen bilden einen Umsteigeknoten, auch weit auseinander.
func TestLinkedStationsShareTransferNode(t *testing.T) {
	stations := []Station{
		{Key: "tal", Mode: "rail", Lon: 11.0, Lat: 50.60, Linked: []string{"berg"}},
		{Key: "berg", Mode: "rail", Lon: 11.02, Lat: 50.61},
		{Key: "fern", Mode: "rail", Lon: 11.2, Lat: 50.7},
	}
	nodes, _ := buildNodes(stations)
	if nodes["tal"].cluster != nodes["berg"].cluster {
		t.Error("Tal- und Bergstation sind kein gemeinsamer Umsteigeknoten")
	}
	if nodes["tal"].cluster == nodes["fern"].cluster {
		t.Error("unverbundene Station im selben Umsteigeknoten")
	}
}
