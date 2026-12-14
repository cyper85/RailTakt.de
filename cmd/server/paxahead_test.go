package main

import (
	"slices"
	"testing"

	"trainsimulator/internal/game"
	"trainsimulator/internal/network"
	"trainsimulator/internal/store"
)

// Standzeiten laut Umlaufplan: Weiterfahrt kurz nach der Ankunft zählt, zurück zur Taktabfahrt mit dem
// Warten auf die nächste Taktfahrt.
func TestRowGap(t *testing.T) {
	s := &store.Schedule{Routes: []int{1, 2}, IntervalMin: 60}
	items := []chainItem{
		{off: 0, prof: game.Profile{Duration: 1800}, turn: 300},
		{off: 2100, prof: game.Profile{Duration: 1800}, turn: 300},
	}
	if gap := rowGap(s, items, 0, 0, 1); gap != 300 {
		t.Errorf("Zeile 1 → 2: %.0f s, erwartet 300", gap)
	}
	// Runde: 2100 + 1800 + 300 = 4200 s → nächste Taktfahrt bei 7200 s: 300 + 3000
	if gap := rowGap(s, items, 0, 1, 0); gap != 3300 {
		t.Errorf("Zeile 2 → 1: %.0f s, erwartet 3300", gap)
	}
}

// Flügelzug im Testnetz: Die gekuppelte erste Zeile hat zwei Weiterfahrten (Teil A nach Ostdorf, Teil B
// wartet in Mitte und fährt vereinigt zurück – zu lange Standzeit, also keine).
func TestPaxAheadFluegel(t *testing.T) {
	g := lineNet(true)
	g.Stations = map[int]*network.Station{1: {ID: 1, Key: "west"}, 2: {ID: 2, Key: "mitte"}, 3: {ID: 3, Key: "ost"}}
	s, recs := fluegelSchedule()
	tr := rs1(t)
	items, err := planFluegel(g, recs, s, [][]game.Train{{tr}, {tr}})
	if err != nil {
		t.Fatal(err)
	}
	ahead := paxAhead(g, s, items, 0, []int{0, 1})
	t.Logf("Weiterfahrten von Zeile 1: %q", ahead)
	if len(ahead) == 0 {
		t.Fatal("keine Weiterfahrt für Teil A")
	}
	if wantA := []string{"ost"}; !slices.ContainsFunc(ahead, func(c []string) bool { return slices.Equal(c[:1], wantA) }) {
		t.Errorf("Weiterfahrt von Teil A nach Ostdorf fehlt: %q", ahead)
	}
	if gap := rowGap(s, items, 1, 0, 3); gap <= throughLayover {
		t.Logf("Teil B steht nur %.0f s", gap)
	} else if c := paxChain(g, s, items, 1, 0); len(c) != 0 {
		t.Errorf("Teil B steht %.0f s, trotzdem Weiterfahrt %q", gap, c)
	}
}
