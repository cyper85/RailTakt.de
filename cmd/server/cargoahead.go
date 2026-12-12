package main

import (
	"context"
	"slices"

	"github.com/jackc/pgx/v5"

	"trainsimulator/internal/freight"
	"trainsimulator/internal/network"
	"trainsimulator/internal/store"
)

// Güter über Zuglaufgrenzen im Umlauf (nur Güter, Fahrgäste steigen am Ende jedes Zuglaufs aus):
// Beim Losschicken bekommt die Fahrt die Halte der folgenden Zugläufe als Vorausschau (cargoAhead) –
// das Gütermodell lädt dann auch für Ziele dahinter, sogar am Endhalt. Was am Endhalt noch geladen ist,
// geht ans Fahrzeug (economy.process) und fährt im nächsten Zuglauf weiter (carriedCargo).
// Flügelzüge nehmen nicht teil.

// cargoAhead: Haltekeys der folgenden Zugläufe ab idx+1, einmal rund um den Umlauf (der eigene Zuglauf
// zuletzt noch einmal). Gleiche Keys hintereinander (Ende eines Zuglaufs = Anfang des nächsten) stehen
// nur einmal da – sonst bräche die Vorausschau des Gütermodells an der Wiederkehr der Ladestelle ab.
func cargoAhead(g *network.Graph, items []chainItem, idx int) []string {
	n := len(items)
	if n == 0 || idx < 0 || idx >= n {
		return nil
	}
	lists := make([][]string, n+1)
	for k := 0; k <= n; k++ {
		lists[k] = haltKeys(g, items[(idx+k)%n].route)
	}
	return joinAhead(lists)
}

// joinAhead: die Halte der folgenden Zugläufe (lists[1:]) hintereinander, ohne direkt wiederholte Keys
// (auch nicht den letzten Halt des eigenen Zuglaufs lists[0]).
func joinAhead(lists [][]string) []string {
	last := ""
	if len(lists) > 0 && len(lists[0]) > 0 {
		last = lists[0][len(lists[0])-1]
	}
	var out []string
	for _, l := range lists[1:] {
		for _, key := range l {
			if key == last {
				continue
			}
			out = append(out, key)
			last = key
		}
	}
	return out
}

// carriedCargo nimmt die Ladung der Fahrzeuge für die neue Fahrt: Sie fährt weiter, wenn ihr Ziel (oder
// ihr Umschlagplatz) noch auf dem Weg liegt und die Wagen dafür da sind; sonst verfällt sie (lost =
// Wagenladungen). Beim Flügelzug verfällt alles (nimmt nicht teil).
func carriedCargo(ctx context.Context, tx pgx.Tx, vs []*store.Vehicle, keys, ahead []string, capacity map[string]int, fluegel bool) ([]freight.Lot, int, error) {
	var all []freight.Lot
	for _, v := range vs {
		if len(v.Cargo) == 0 {
			continue
		}
		lots, err := store.TakeVehicleCargo(ctx, tx, v.ID)
		if err != nil {
			return nil, 0, err
		}
		all = append(all, lots...)
	}
	return keepCargo(all, keys, ahead, capacity, fluegel)
}

// keepCargo: der reine Teil von carriedCargo.
func keepCargo(all []freight.Lot, keys, ahead []string, capacity map[string]int, fluegel bool) ([]freight.Lot, int, error) {
	reach := map[string]bool{}
	if len(keys) > 1 {
		for _, k := range keys[1:] {
			reach[k] = true
		}
	}
	for _, k := range ahead {
		reach[k] = true
	}
	free := map[string]int{}
	for c, n := range capacity {
		free[c] = n
	}
	var keep []freight.Lot
	lost := 0
	for _, l := range all {
		g := freight.GoodByID(l.Good)
		if fluegel || g == nil || !(reach[l.To] || (l.Via != "" && reach[l.Via])) {
			lost += l.N
			continue
		}
		n := min(l.N, free[string(g.Cargo)])
		if n <= 0 {
			lost += l.N
			continue
		}
		free[string(g.Cargo)] -= n
		lost += l.N - n
		l.N = n
		keep = append(keep, l)
	}
	return slices.Clip(keep), lost, nil
}
