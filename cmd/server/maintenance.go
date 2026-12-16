package main

import (
	"context"
	"errors"
	"fmt"
	"log"
	"math"
	"sync"
	"time"

	"github.com/jackc/pgx/v5"

	"trainsimulator/internal/game"
	"trainsimulator/internal/network"
	"trainsimulator/internal/store"
)

// Automatische Wartung (Freischaltung UnlockAutoRepair), nach Dringlichkeit:
//   - defekt oder dringend (Zustand ≤ 60 %): sofort, sobald der Zug an einer eigenen Basis steht;
//   - fällig (≤ 80 %): nur, wenn es den Umlauf nicht stört – der Zug fährt in keinem aktiven Umlauf,
//     ein Reservezug desselben Umlaufs (desselben Zugteils) steht am Start bereit, oder die Zeit bis
//     zur nächsten Abfahrt reicht für die Wartung. So rutscht die Wartung in Randzeiten und Wenden.
//   - darüber: nichts.
//
// Wird eine fällige Wartung verschoben, steht das einmal im Protokoll des Umlaufs.

// maintNoted: Fahrzeuge, deren verschobene Wartung schon im Protokoll steht.
var (
	maintMu    sync.Mutex
	maintNoted = map[int]bool{}
)

func noteMaint(vid int, on bool) (first bool) {
	maintMu.Lock()
	defer maintMu.Unlock()
	first = on && !maintNoted[vid]
	if on {
		maintNoted[vid] = true
	} else {
		delete(maintNoted, vid)
	}
	return first
}

// umlaufSeat: wo ein Fahrzeug im Umlauf steht.
type umlaufSeat struct {
	s  *store.Schedule
	sv store.ScheduleVehicle
}

func (e *economy) autoRepair(ctx context.Context) error {
	players, err := store.PlayersWith(ctx, e.pool, game.UnlockAutoRepair)
	if err != nil || len(players) == 0 {
		return err
	}
	g, err := e.cache.get(ctx)
	if err != nil {
		return err
	}
	var resOf map[int][]*store.Reservation // erst geladen, wenn eine fällige Wartung zu prüfen ist
	for _, pid := range players {
		bases, err := store.ListBases(ctx, e.pool, pid)
		if err != nil {
			return err
		}
		basePlaces := map[string]bool{}
		for _, b := range bases {
			basePlaces[placeOf(g, b.Stop)+"|"+b.Mode] = true
		}
		vehicles, err := store.ListVehicles(ctx, e.pool, pid)
		if err != nil {
			return err
		}
		vByID := map[int]*store.Vehicle{}
		for _, v := range vehicles {
			vByID[v.ID] = v
		}
		var seats map[int]umlaufSeat // Fahrzeug → Umlauf (nur aktive)
		loadSeats := func() error {
			if seats != nil {
				return nil
			}
			seats = map[int]umlaufSeat{}
			list, err := store.ListSchedules(ctx, e.pool, pid)
			if err != nil {
				return err
			}
			for _, s := range list {
				if !s.Active || s.Suspended != "" {
					continue
				}
				for _, sv := range s.Vehicles {
					seats[sv.VehicleID] = umlaufSeat{s, sv}
				}
			}
			return nil
		}

		inRepair := map[int]bool{}
		repair := func(v *store.Vehicle, train game.Train) {
			err := inTx(ctx, e.pool, func(tx pgx.Tx) error {
				if err := store.Repair(ctx, tx, v.ID, time.Now().Add(game.RepairDuration(train, v.Condition, v.Broken))); err != nil {
					return err
				}
				return charge(ctx, tx, pid, game.RepairPrice(train, v.Condition, v.Broken), "repair", "Automatische Wartung "+v.Name, nil)
			})
			var ue userError
			if err != nil && !errors.As(err, &ue) { // Geldmangel: beim nächsten Mal wieder versuchen
				log.Printf("Automatische Wartung %s: %v", v.Name, err)
			}
			if err == nil {
				inRepair[v.ID] = true
				noteMaint(v.ID, false)
			}
		}

		// Kandidaten: an einer eigenen Basis, nicht schon in der Werkstatt, Wartung fällig
		type candidate struct {
			v     *store.Vehicle
			train game.Train
		}
		var due []candidate
		for _, v := range vehicles {
			if v.Location == nil || (v.RepairUntil != nil && v.RepairUntil.After(time.Now())) {
				continue
			}
			u := game.MaintenanceUrgency(v.Condition, v.Broken)
			if u == game.MaintNone {
				noteMaint(v.ID, false)
				continue
			}
			train, err := trainOf(v)
			if err != nil || !basePlaces[placeOf(g, *v.Location)+"|"+train.Mode()] {
				continue
			}
			if u == game.MaintUrgent {
				repair(v, train) // defekt oder dringend: sofort
				continue
			}
			due = append(due, candidate{v, train})
		}
		if len(due) == 0 {
			continue
		}
		if err := loadSeats(); err != nil {
			return err
		}
		if resOf == nil {
			open, err := store.OpenReservations(ctx, e.pool, 0)
			if err != nil {
				return err
			}
			resOf = map[int][]*store.Reservation{}
			for _, r := range open {
				resOf[r.ScheduleID] = append(resOf[r.ScheduleID], r)
			}
		}
		nowGame := gameNow()
		for _, c := range due {
			seat, ok := seats[c.v.ID]
			if !ok {
				repair(c.v, c.train) // fährt in keinem aktiven Umlauf
				continue
			}
			ready := func(v *store.Vehicle) bool {
				return v != nil && v.Location != nil && !v.Broken && !inRepair[v.ID] &&
					(v.RepairUntil == nil || v.RepairUntil.Before(time.Now()))
			}
			need := game.RepairDuration(c.train, c.v.Condition, false).Seconds() * game.GameSpeed // Spielsekunden
			ok, why := e.maintFits(ctx, g, seat, c.v, vByID, ready, resOf[seat.s.ID], nowGame, need)
			if ok {
				repair(c.v, c.train)
				continue
			}
			if noteMaint(c.v.ID, true) {
				_ = store.LogSchedule(ctx, e.pool, seat.s.ID, fmt.Sprintf("%s: Wartung fällig (Zustand %.0f %%) – verschoben, %s",
					c.v.Name, c.v.Condition*100, why), false)
			}
		}
	}
	return nil
}

// maintFits: Passt eine fällige Wartung (need Spielsekunden) jetzt, ohne den Umlauf zu stören?
// why: warum nicht (für das Protokoll).
func (e *economy) maintFits(ctx context.Context, g *network.Graph, seat umlaufSeat, v *store.Vehicle, vByID map[int]*store.Vehicle,
	ready func(*store.Vehicle) bool, res []*store.Reservation, nowGame, need float64) (bool, string) {
	s, sv := seat.s, seat.sv
	plan, err := umlaufPlanFor(ctx, e.pool, e.cache, s)
	if err != nil || len(plan.items) == 0 {
		return true, "" // Umlauf fährt so ohnehin nicht
	}
	items := plan.items
	idx := sv.NextIndex
	if idx >= len(items) {
		idx = 0
	}
	if idx != 0 {
		// mitten im Umlauf: bis zur Takttrasse bzw. bis Wenden und planmäßige Wartezeit vorbei sind
		dep := math.Inf(-1)
		slot := sv.Slot
		if slot != nil && s.Fluegel() {
			rs := rowSlot(items, idx, sv.Part, *slot) // Vereinigen mit einer früheren Taktfahrt
			slot = &rs
		}
		if r := reservationFor(res, slot, idx); r != nil {
			dep = r.Dep
		} else if at, ok, err := store.LastArrival(ctx, e.pool, v.ID); err == nil && ok {
			sec := items[idx-1].turn
			if s.Fluegel() {
				sec = items[idx].wait[sv.Part]
			}
			start, _ := s.HoldsFor(idx)
			arrGame := nowGame - time.Since(at).Seconds()*game.GameSpeed
			dep = arrGame + sec + start
		}
		if dep-nowGame >= need {
			return true, ""
		}
		return false, fmt.Sprintf("die Zeit bis zur Weiterfahrt reicht nicht (Wartung %.0f min)", need/60)
	}
	// am Start des ersten Zuglaufs: Reservezug desselben Umlaufs (desselben Zugteils) da?
	startPlace := g.PlaceOf(g.NodeAt(items[0].route, 0))
	for _, o := range s.Vehicles {
		w := vByID[o.VehicleID]
		if o.VehicleID == v.ID || o.Part != sv.Part || o.NextIndex != 0 || !ready(w) || !atPlace(g, *w.Location, startPlace) {
			continue
		}
		return true, "" // Reservezug steht bereit (ist er selbst fällig, kommt er danach dran)
	}
	// sonst: bis zur nächsten Taktabfahrt (Betriebsruhe eingerechnet)
	if nextTaktDeparture(s, nowGame)-nowGame >= need {
		return true, ""
	}
	return false, fmt.Sprintf("kein Reservezug des Umlaufs am Start und die Zeit bis zur nächsten Abfahrt reicht nicht (Wartung %.0f min)", need/60)
}

// nextTaktDeparture: Spielzeit der nächsten Taktabfahrt, die noch nicht gefahren ist und in der Betriebszeit
// liegt (+Inf: keine innerhalb einer Woche, der Umlauf ruht).
func nextTaktDeparture(s *store.Schedule, nowGame float64) float64 {
	if s.IntervalMin <= 0 {
		return math.Inf(1)
	}
	slot := currentSlot(s, nowGame)
	if s.LastSlot != nil && slot <= *s.LastSlot {
		slot = *s.LastSlot + 1
	}
	for n := 0; n < 7*24*60/s.IntervalMin+1; n, slot = n+1, slot+1 {
		t := float64(slot*int64(s.IntervalMin)+int64(s.OffsetMin)) * 60
		if game.Operates(s.HourFrom, s.HourTo, s.Days, t) {
			return t
		}
	}
	return math.Inf(1)
}
