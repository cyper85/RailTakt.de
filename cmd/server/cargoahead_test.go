package main

import (
	"slices"
	"testing"

	"trainsimulator/internal/freight"
)

func TestJoinAhead(t *testing.T) {
	// Hin A→B→C, zurück C→B→A: Vorausschau ab der Hinfahrt
	got := joinAhead([][]string{{"A", "B", "C"}, {"C", "B", "A"}, {"A", "B", "C"}})
	if want := []string{"B", "A", "B", "C"}; !slices.Equal(got, want) {
		t.Fatalf("Vorausschau %v, erwartet %v", got, want)
	}
}

func TestKeepCargo(t *testing.T) {
	var good *freight.Good
	for i := range freight.Goods {
		good = &freight.Goods[i]
		break
	}
	cargo := string(good.Cargo)
	lots := []freight.Lot{
		{From: "X", To: "C", Good: good.ID, N: 3},           // Ziel im nächsten Zuglauf
		{From: "X", To: "Z", Good: good.ID, N: 2},           // nicht mehr auf dem Weg: verfällt
		{From: "X", To: "Q", Good: good.ID, N: 4, Via: "B"}, // über Umschlagplatz B
	}
	keep, lost, _ := keepCargo(lots, []string{"A", "B"}, []string{"C"}, map[string]int{cargo: 5}, false)
	if lost != 2+2 { // Z verfällt, von Q passen nur noch 2 Wagen
		t.Fatalf("verfallen %d, erwartet 4", lost)
	}
	if len(keep) != 2 || keep[0].N != 3 || keep[1].N != 2 {
		t.Fatalf("behalten %+v", keep)
	}
	// Flügelzug: alles verfällt
	if keep, lost, _ := keepCargo(lots, []string{"A", "B"}, []string{"C"}, map[string]int{cargo: 9}, true); len(keep) != 0 || lost != 9 {
		t.Fatalf("Flügelzug: %+v, %d", keep, lost)
	}
}
