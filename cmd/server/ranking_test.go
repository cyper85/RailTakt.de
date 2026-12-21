package main

import (
	"testing"

	"trainsimulator/internal/store"
)

func TestRankingView(t *testing.T) {
	var rows []store.RankRow
	for i := 1; i <= 15; i++ {
		rows = append(rows, store.RankRow{PlayerID: i, Name: string(rune('a' + i))})
	}
	if v := rankingView(rows, 0); len(v) != rankingTop || v[0].Rank != 1 || v[0].Me {
		t.Errorf("Zuschauer: %+v", v)
	}
	if v := rankingView(rows, 3); len(v) != rankingTop || !v[2].Me {
		t.Errorf("Spieler unter den ersten: %+v", v)
	}
	v := rankingView(rows, 14)
	if len(v) != rankingTop+1 || v[rankingTop].Rank != 14 || !v[rankingTop].Me {
		t.Errorf("Spieler weiter hinten: %+v", v)
	}
}

// Fremde Einnahmen fallen aus dem Stand, eigene bleiben.
func TestOwnStatus(t *testing.T) {
	list := []runStatus{{}, {}}
	list[0].PlayerID, list[0].Revenue = 1, 500
	list[1].PlayerID, list[1].Revenue = 2, 700
	out := ownStatus(list, 1)
	if out[0].Revenue != 500 || out[1].Revenue != 0 {
		t.Errorf("Spieler 1: %+v", out)
	}
	if out := ownStatus(out, 0); out[0].Revenue != 0 {
		t.Errorf("Zuschauer: %+v", out)
	}
}
