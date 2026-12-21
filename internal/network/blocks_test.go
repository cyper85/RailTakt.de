package network

import (
	"fmt"
	"testing"
)

// Unterblöcke an Halten: U-Bahn zwischen zwei Weichen mit zwei Halten (wie Münchner Freiheit –
// Giselastraße – Universität – Odeonsplatz) wird vor und hinter jedem Bahnsteig geteilt. Ohne Halt
// bleibt ein kurzer Block ganz, ein langer wird nach Bremsweg geteilt.
func TestSubBlockCuts(t *testing.T) {
	ubahn := BlockInfo{Length: 1849, Railway: "subway", SpeedSum: 80 * 1849, SpeedLength: 1849}
	if got := fmt.Sprint(subBlockCuts(ubahn, []float64{445, 1167})); got != "[345 545 1067 1267]" {
		t.Errorf("U-Bahn: Grenzen %s", got)
	}
	if got := subBlockCuts(ubahn, nil); len(got) != 0 {
		t.Errorf("ohne Halt geteilt: %v", got)
	}
	// Halt nah an der Weiche: keine Grenze außerhalb des Blocks oder dicht an seinem Ende
	if got := fmt.Sprint(subBlockCuts(ubahn, []float64{30})); got != "[130]" {
		t.Errorf("Halt am Blockanfang: Grenzen %s", got)
	}
	// Eisenbahn: 200 m Bahnsteigbereich, langes Stück dahinter nach Bremsweg (100 km/h: 1 km) geteilt
	rail := BlockInfo{Length: 5000, Railway: "rail"}
	if got := fmt.Sprint(subBlockCuts(rail, []float64{500})); got != "[300 700 1775 2850 3925]" {
		t.Errorf("Eisenbahn: Grenzen %s", got)
	}
}

// Halte im Block landen in BlockInfo.Cuts (Lage in Blockrichtung, auch gegen die Digitalisierung).
func TestBlockCutsFromStops(t *testing.T) {
	nodes := []*Node{{ID: 1, Kind: "switch"}, {ID: 2, Kind: "stop"}, {ID: 3, Kind: "stop"}, {ID: 4, Kind: "switch"}}
	paths := []*Path{
		{ID: 1, From: 1, To: 2, Length: 445, Railway: "subway", Maxspeed: 80},
		{ID: 2, From: 3, To: 2, Length: 722, Railway: "subway", Maxspeed: 80}, // andersherum digitalisiert
		{ID: 3, From: 3, To: 4, Length: 682, Railway: "subway", Maxspeed: 80},
	}
	g := New("t", nodes, paths, nil, nil, nil)
	info := g.Block(g.BlockOf(1).Block)
	if g.BlockOf(3).Block != g.BlockOf(1).Block || info.Length != 1849 {
		t.Fatalf("ein Block erwartet, %+v", info)
	}
	want := "[345 545 1067 1267]"
	if g.BlockOf(1).Sign < 0 {
		want = "[582 782 1304 1504]"
	}
	if got := fmt.Sprint(info.Cuts); got != want {
		t.Errorf("Grenzen %s, erwartet %s", got, want)
	}
}
