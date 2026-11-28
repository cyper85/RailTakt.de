package main

import (
	"encoding/json"
	"math"
	"testing"

	"trainsimulator/internal/game"
	"trainsimulator/internal/network"
	"trainsimulator/internal/store"
)

// testChain: Umlauf West → Ost → West im Testnetz.
func testChain(t *testing.T) (*network.Graph, []chainItem) {
	t.Helper()
	g := lineNet(true)
	recs := []*store.RouteRecord{record(1, "West-Ost", routeWE), record(2, "Ost-West", routeEW)}
	chain, err := planChain(g, recs, &store.Schedule{Routes: []int{1, 2}}, rs1(t))
	if err != nil {
		t.Fatal(err)
	}
	return g, chain
}

// gap: Übergang zwischen Ankunft des ersten und Abfahrt des zweiten Zuglaufs laut Plan.
func gap(chain []chainItem) float64 { return chain[1].off - (chain[0].off + chain[0].prof.Duration) }

func TestPlanSlotFree(t *testing.T) {
	g, chain := testChain(t)
	const slot = 1000.0
	plans, _, err := planSlot(g, chain, slot, 0, nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	if len(plans) != 2 {
		t.Fatalf("%d Zugläufe reserviert, erwartet 2", len(plans))
	}
	for i, p := range plans {
		if p.idx != i || math.Abs(p.dep-(slot+chain[i].off)) > 0.5 || p.booking.TotalWait() != 0 {
			t.Errorf("Zuglauf %d: Abfahrt %.1f (erwartet %.1f), Wartezeit %.0f s", i, p.dep, slot+chain[i].off, p.booking.TotalWait())
		}
	}
}

// Muss der erste Zuglauf warten, verschiebt sich der zweite – der Übergang bleibt gleich lang.
func TestPlanSlotShiftsAfterWait(t *testing.T) {
	g, chain := testChain(t)
	const slot = 1000.0
	// Gegenzug ab Ostdorf kurz nach der Taktabfahrt: belegt die eingleisige Strecke Mitte–Ostdorf
	tr := rs1(t)
	revs, _ := tr.Check(g, routeEW)
	other := game.Occupy(g, routeEW, game.Compute(g, routeEW, tr, revs), tr.Length(), slot+120, false, 77)
	plans, _, err := planSlot(g, chain, slot, 0, other, nil)
	if err != nil {
		t.Fatal(err)
	}
	if len(plans) != 2 {
		t.Fatalf("%d Zugläufe reserviert, erwartet 2", len(plans))
	}
	first := plans[0]
	waited := first.booking.TotalWait()
	if waited <= 0 {
		t.Fatalf("erster Zuglauf ohne Wartezeit – Testaufbau erzeugt keinen Konflikt")
	}
	end := first.dep + first.booking.Delay + first.booking.Profile.Duration
	if got := plans[1].dep - end; math.Abs(got-gap(chain)) > 0.5 {
		t.Errorf("Übergang %.1f s, erwartet %.1f s wie geplant", got, gap(chain))
	}
	if plans[1].dep <= slot+chain[1].off {
		t.Errorf("zweiter Zuglauf nicht verschoben (%.1f ≤ %.1f)", plans[1].dep, slot+chain[1].off)
	}
}

// Schon reserviert: der Zuglauf wird übersprungen, der nächste richtet sich nach dessen Ende;
// verfallen: der nächste fährt nach Plan. Zu kurzfristig bzw. zu weit voraus: nicht reservieren.
func TestPlanSlotExistingAndWindow(t *testing.T) {
	g, chain := testChain(t)
	const slot = 1000.0
	plans, _, _ := planSlot(g, chain, slot, 0, nil, map[int]existingRes{0: {end: slot + 5000}})
	if len(plans) != 1 || plans[0].idx != 1 || math.Abs(plans[0].dep-(slot+5000+gap(chain))) > 0.5 {
		t.Errorf("nach vorhandener Reservierung: %+v", plans)
	}
	plans, _, _ = planSlot(g, chain, slot, 0, nil, map[int]existingRes{0: {expired: true}})
	if len(plans) != 1 || math.Abs(plans[0].dep-(slot+chain[1].off)) > 0.5 {
		t.Errorf("nach verfallener Reservierung: %+v", plans)
	}
	plans, _, _ = planSlot(g, chain, slot, slot-10, nil, nil) // erste Abfahrt in 10 s – zu kurzfristig
	if len(plans) != 1 || plans[0].idx != 1 {
		t.Errorf("zu kurzfristig: %+v", plans)
	}
	plans, _, _ = planSlot(g, chain, slot, slot-reserveAhead+1, nil, nil) // zweiter Zuglauf jenseits des Vorlaufs
	if len(plans) != 1 || plans[0].idx != 0 {
		t.Errorf("Vorlauf: %+v", plans)
	}
}

func testReservation(t *testing.T, g *network.Graph, id, sched int, slot int64) *store.Reservation {
	t.Helper()
	tr := rs1(t)
	revs, _ := tr.Check(g, routeWE)
	prof, _ := json.Marshal(game.Compute(g, routeWE, tr, revs))
	return &store.Reservation{ID: id, ScheduleID: sched, Slot: slot, Dep: 1000, Route: routeWE, Profile: prof,
		Length: tr.Length(), NetworkVersion: g.Version, Status: "reserved"}
}

// Die Takttrassen der eigenen Taktfahrt sind kein Hindernis; fremde und andere Taktfahrten schon.
func TestOccupationsExcept(t *testing.T) {
	g := lineNet(true)
	old := testReservation(t, g, 10, 1, 5)
	old.NetworkVersion = "alt" // anderer Importstand: zählt nicht
	list := []*store.Reservation{testReservation(t, g, 7, 1, 5), testReservation(t, g, 8, 1, 6), testReservation(t, g, 9, 2, 5), old}
	ids := map[int]bool{}
	for _, o := range occupationsExcept(g, list, &slotRef{sched: 1, slot: 5}) {
		ids[o.RunID] = true
	}
	if len(ids) != 2 || !ids[-8] || !ids[-9] {
		t.Errorf("Belegungen von %v, erwartet −8 und −9", ids)
	}
	if n := len(occupationsExcept(g, list, nil)); n == 0 {
		t.Error("ohne eigene Taktfahrt: keine Belegungen")
	}
	occ := []game.Occupation{{RunID: 3}, {RunID: -7}, {RunID: -8}}
	got := withoutReservations(occ, map[int]bool{7: true})
	if len(got) != 2 || got[0].RunID != 3 || got[1].RunID != -8 {
		t.Errorf("withoutReservations: %+v", got)
	}
}
