package main

// Durchgehende Fahrgäste im Umlauf (auch Flügelzug): Fährt derselbe Zug nach dem Ende eines Zuglaufs
// gleich weiter (höchstens throughLayover Standzeit), entstehen durchgehende Verbindungen – wer von
// Erfurt nach Saalfeld will, steigt in Erfurt ein und bleibt in Arnstadt sitzen. Das Fahrgastmodell
// bekommt diese Verbindungen für die Nachfrage (throughLists) und jede Fahrt die Halte ihrer
// Weiterfahrt (paxAhead, traffic.HaltInput.Ahead). Am Endhalt werden die Durchfahrenden ohne
// Umsteigeverlust an die Weiterfahrt übergeben – beim Flügelzug landen sie so im richtigen Zugteil.
// Ziele, die der Zug seit dem Einsteigen schon angefahren hat, zählen nicht (traffic.destinations):
// Nach einer Wende geht es so nicht erst in die Gegenrichtung.

import (
	"context"
	"math"
	"slices"
	"strings"

	"trainsimulator/internal/network"
	"trainsimulator/internal/store"
)

const (
	throughLayover  = 15 * 60.0 // Spielsekunden: länger steht der Zug, endet die durchgehende Verbindung
	throughMaxHalts = 150       // Sicherheitsnetz: so viele Halte hat eine Weiterfahrt höchstens
)

// rowNext: die Zeile, die Teil part nach Zeile i fährt (gewöhnlicher Umlauf: die nächste).
func rowNext(s *store.Schedule, part, i int) int {
	if s.Fluegel() {
		return nextRow(s, part, i)
	}
	return (i + 1) % len(s.Routes)
}

// rowGap: Standzeit laut Umlaufplan zwischen der Ankunft von Zeile i und der Abfahrt von Zeile n
// (Teil part). Zurück zur ersten Zeile: Übergang plus Warten auf die nächste Taktfahrt des Zuges.
func rowGap(s *store.Schedule, items []chainItem, part, i, n int) float64 {
	end := items[i].off + items[i].prof.Duration
	if n > i {
		// Vereinigen mit einer früheren Taktfahrt: deren Abfahrt liegt lag Takte früher
		return items[n].off - end - float64(items[n].lag[part])*float64(s.IntervalMin)*60
	}
	turn := items[i].turn
	if s.Fluegel() {
		turn = items[0].wait[part]
	}
	cycle := end + turn
	if iv := float64(s.IntervalMin) * 60; iv > 0 {
		return turn + math.Ceil(cycle/iv-1e-9)*iv - cycle
	}
	return turn
}

// paxChain: Halte, die Teil part nach Zeile i ohne lange Standzeit weiterfährt (ohne den Endhalt von i).
func paxChain(g *network.Graph, s *store.Schedule, items []chainItem, part, i int) []string {
	lists := [][]string{haltKeys(g, items[i].route)}
	count, cur := 0, i
	for range len(items) {
		n := rowNext(s, part, cur)
		if n < 0 || n >= len(items) || rowGap(s, items, part, cur, n) > throughLayover {
			break
		}
		keys := haltKeys(g, items[n].route)
		lists = append(lists, keys)
		if count += len(keys); count >= throughMaxHalts {
			break
		}
		cur = n
	}
	out := joinAhead(lists)
	if len(out) > throughMaxHalts {
		out = out[:throughMaxHalts]
	}
	return out
}

// paxAhead: die Weiterfahrten einer Fahrt von Zeile i mit den Zugteilen parts (gewöhnlicher Umlauf: nil),
// gleiche nur einmal.
func paxAhead(g *network.Graph, s *store.Schedule, items []chainItem, i int, parts []int) [][]string {
	if len(parts) == 0 {
		parts = []int{0}
	}
	var out [][]string
	seen := map[string]bool{}
	for _, j := range parts {
		c := paxChain(g, s, items, j, i)
		if k := strings.Join(c, "\x00"); len(c) > 0 && !seen[k] {
			seen[k] = true
			out = append(out, c)
		}
	}
	return out
}

// throughLists: für das Fahrgastmodell je Zeile und Zugteil die Halte samt Weiterfahrt – nur aktive
// Umläufe mit gültigem Plan. Liegt der Plan noch nicht vor, wird er gerechnet (wie beim Fahren).
func throughLists(ctx context.Context, e *economy, g *network.Graph) [][]string {
	schedules, err := store.ListSchedules(ctx, e.pool, 0)
	if err != nil {
		return nil
	}
	var out [][]string
	for _, s := range schedules {
		if !s.Active || s.Suspended != "" || len(s.Routes) == 0 {
			continue
		}
		plan, err := umlaufPlanFor(ctx, e.pool, e.cache, s)
		if err != nil || len(plan.items) != len(s.Routes) {
			continue
		}
		for i := range plan.items {
			parts := []int{0}
			if s.Fluegel() {
				parts = s.RowParts(i)
			}
			for _, c := range paxAhead(g, s, plan.items, i, parts) {
				out = append(out, append(slices.Clip(haltKeys(g, plan.items[i].route)), c...))
			}
		}
	}
	return out
}
