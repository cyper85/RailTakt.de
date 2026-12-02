package main

// Takttrassen (Ausbaustufe B): Der Betrieb reserviert jede Taktfahrt eines Umlaufs, sobald sie
// weniger als reserveAhead entfernt ist – alle Zugläufe nacheinander, gebucht gegen laufende Fahrten
// und ältere Reservierungen. Reservierte Trassen gelten für alle späteren Buchungen als belegt.
// Der Zug fährt zur reservierten Zeit auf genau dieser Trasse ab; ist er mehr als reserveTolerance
// zu spät, verfällt die Reservierung (Gebühr weg). Ändert der Spieler den Umlauf, werden die offenen
// Reservierungen storniert und erstattet.

import (
	"context"
	"encoding/json"
	"fmt"
	"math"
	"slices"
	"sync"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"trainsimulator/internal/game"
	"trainsimulator/internal/network"
	"trainsimulator/internal/store"
)

const (
	reserveAhead     = 2 * 3600.0 // Spielsekunden Vorlauf
	reserveTolerance = 5 * 60.0   // Spielsekunden: so lange wartet eine Reservierung auf ihren Zug
	reservationShare = 0.20       // Reservierungsgebühr: Anteil an der Trassengebühr
)

// reservationOcc: Belegungen einer Reservierung (RunID = −ID, damit die eigene Fahrt sie erkennt).
// Eine Reservierung ändert sich nach dem Anlegen nicht – ihre Belegungen werden einmal gerechnet und
// zwischengespeichert (vorher bei jedem Durchlauf neu, von mehreren Stellen: ein Drittel der Server-CPU).
func reservationOcc(g *network.Graph, r *store.Reservation) []game.Occupation {
	if r.NetworkVersion != g.Version {
		return nil
	}
	key := resOccKey{r.ID, g.Version, r.Dep}
	resOccMu.Lock()
	occ, ok := resOccCache[key]
	resOccMu.Unlock()
	if !ok {
		if len(r.Profile) == 0 {
			return nil // ohne Profil geladen (OpenReservations) – nicht zwischenspeichern
		}
		var prof game.Profile
		if json.Unmarshal(r.Profile, &prof) == nil && len(prof.Points) > 0 {
			occ = game.Occupy(g, r.Route, prof, r.Length, r.Dep, r.Tram, -r.ID)
		}
		resOccMu.Lock()
		if len(resOccCache) > resOccMax { // alte Reservierungen fallen so nach und nach heraus
			clear(resOccCache)
		}
		resOccCache[key] = occ
		resOccMu.Unlock()
	}
	return slices.Clone(occ) // Aufrufer dürfen ihre Liste verändern, ohne den Zwischenspeicher zu treffen
}

type resOccKey struct {
	id      int
	version string
	dep     float64
}

const resOccMax = 5000

var (
	resOccMu    sync.Mutex
	resOccCache = map[resOccKey][]game.Occupation{}
)

// openWithProfiles: offene Takttrassen; Profile nur für die, deren Belegungen noch nicht im
// Zwischenspeicher liegen (meist keine).
func openWithProfiles(ctx context.Context, db store.Querier, g *network.Graph) ([]*store.Reservation, error) {
	list, err := store.OpenReservations(ctx, db, 0)
	if err != nil {
		return nil, err
	}
	var miss []int
	resOccMu.Lock()
	for _, r := range list {
		if _, ok := resOccCache[resOccKey{r.ID, g.Version, r.Dep}]; !ok && r.NetworkVersion == g.Version {
			miss = append(miss, r.ID)
		}
	}
	resOccMu.Unlock()
	profs, err := store.ReservationProfiles(ctx, db, miss)
	if err != nil {
		return nil, err
	}
	for _, r := range list {
		if p, ok := profs[r.ID]; ok {
			r.Profile = p
		}
	}
	return list, nil
}

// reservedOccupations: Belegungen aller offenen Reservierungen.
func reservedOccupations(ctx context.Context, db store.Querier, g *network.Graph) ([]game.Occupation, error) {
	list, err := openWithProfiles(ctx, db, g)
	if err != nil {
		return nil, err
	}
	return occupationsExcept(g, list, nil), nil
}

// occupationsExcept: Belegungen der Reservierungen ohne die einer Taktfahrt (own = nil: alle) –
// ein Zug wartet nie auf die Takttrassen seiner eigenen weiteren Zugläufe.
func occupationsExcept(g *network.Graph, list []*store.Reservation, own *slotRef) []game.Occupation {
	var out []game.Occupation
	for _, r := range list {
		if own == nil || r.ScheduleID != own.sched || r.Slot != own.slot {
			out = append(out, reservationOcc(g, r)...)
		}
	}
	return out
}

// slotRef: Taktfahrt eines Umlaufs.
type slotRef struct {
	sched int
	slot  int64
}

// ownSlotIDs: Reservierungs-IDs einer Taktfahrt.
func ownSlotIDs(ctx context.Context, db store.Querier, own slotRef) map[int]bool {
	ids := map[int]bool{}
	list, _ := store.OpenReservations(ctx, db, own.sched)
	for _, r := range list {
		if r.Slot == own.slot {
			ids[r.ID] = true
		}
	}
	return ids
}

// withoutReservations: Belegungen ohne die der genannten Reservierungen.
func withoutReservations(occ []game.Occupation, ids map[int]bool) []game.Occupation {
	out := make([]game.Occupation, 0, len(occ))
	for _, o := range occ {
		if o.RunID >= 0 || !ids[-o.RunID] {
			out = append(out, o)
		}
	}
	return out
}

type resKey struct {
	sched int
	slot  int64
	idx   int
}

// reserveSchedules reserviert die Taktfahrten aller aktiven Umläufe im Vorlauf (unter bookMu).
func (e *economy) reserveSchedules(ctx context.Context, schedules []*store.Schedule) error {
	now := gameNow()
	if err := store.ExpireReservations(ctx, e.pool, now-reserveTolerance); err != nil {
		return err
	}
	g, err := e.cache.get(ctx)
	if err != nil {
		return err
	}
	// Neuer Import: Takttrassen vom alten Stand stornieren (erstattet) und neu reservieren
	if open, err := store.OpenReservations(ctx, e.pool, 0); err == nil {
		stale := map[int]bool{}
		for _, r := range open {
			if r.NetworkVersion != g.Version {
				stale[r.ScheduleID] = true
			}
		}
		for sid := range stale {
			if err := cancelReservations(ctx, e.pool, sid); err != nil {
				return err
			}
		}
	}
	var booked []game.Occupation // laufende Fahrten und offene Reservierungen (erst bei Bedarf geladen)
	// Bestehende Takttrassen der letzten zwei Spieltage und der Zukunft (ältere spielen für die nächsten
	// Takte keine Rolle) – nur Schlüssel, Status und Ankunft, nicht Fahrweg und Profil.
	all, err := store.ReservationSlots(ctx, e.pool, now-2*86400)
	if err != nil {
		return err
	}
	existing := map[resKey]existingRes{}
	for _, r := range all {
		existing[resKey{r.ScheduleID, r.Slot, r.RouteIdx}] = existingRes{end: r.End, expired: r.Status == "expired"}
	}
	for _, s := range schedules {
		if !s.Active || len(s.Vehicles) == 0 || len(s.Routes) == 0 || s.IntervalMin <= 0 {
			continue
		}
		plan, err := umlaufPlanFor(ctx, e.pool, e.cache, s) // beim Speichern gerechnet, hier nur gelesen
		if err != nil {
			if ctx.Err() == nil {
				resLog(ctx, e.pool, s.ID, "Umlauf passt so nicht: "+err.Error())
			}
			continue
		}
		chain := plan.items
		// Spieler, Gebührenfaktoren und Belegungen erst, wenn wirklich etwas zu reservieren ist
		var p *store.Player
		var factors feeFactors
		prepare := func() error {
			if p != nil {
				return nil
			}
			pl, err := store.GetPlayer(ctx, e.pool, s.PlayerID)
			if err != nil {
				return err
			}
			if factors, err = playerFeeFactors(ctx, e.pool, pl); err != nil {
				return err
			}
			if booked == nil {
				if booked, err = bookedOccupations(ctx, e.pool, g); err != nil {
					return err
				}
			}
			p = pl
			return nil
		}
		interval := float64(s.IntervalMin) * 60
		last := chain[len(chain)-1]
		cycle := last.off + last.prof.Duration
		offset := float64(s.OffsetMin) * 60
	slots:
		for slot := int64(math.Floor((now - cycle - offset) / interval)); float64(slot)*interval+offset <= now+reserveAhead; slot++ {
			t := float64(slot)*interval + offset
			if !game.Operates(s.HourFrom, s.HourTo, s.Days, t) {
				continue
			}
			ex := map[int]existingRes{}
			need := false
			for i, it := range chain {
				if er, ok := existing[resKey{s.ID, slot, i}]; ok {
					ex[i] = er
				} else if dep := t + it.off; dep > now+30 && dep <= now+reserveAhead {
					need = true
				}
			}
			if !need {
				continue // nichts Neues – ohne Datenbank und Buchung weiter
			}
			if err := prepare(); err != nil {
				return err
			}
			plans, failed, err := planSlot(g, chain, t, now, booked, ex)
			if err != nil {
				resLog(ctx, e.pool, s.ID, fmt.Sprintf("Takttrasse %s „%s“: %v", gameClock(t+chain[failed].off), chain[failed].rec.Name, err))
			}
			for _, pl := range plans {
				i, it, tr, b, dep := pl.idx, chain[pl.idx], pl.train, pl.booking, pl.dep
				key := resKey{s.ID, slot, i}
				fee := scaledFee(game.TrackFee(g, it.route, tr), factors.Total)
				prof, _ := json.Marshal(b.Profile)
				res := &store.Reservation{ScheduleID: s.ID, PlayerID: p.ID, Slot: slot, RouteIdx: i, RouteID: it.rec.ID,
					RouteName: it.rec.Name, Dep: dep + b.Delay, Route: it.route, Profile: prof, Length: it.length,
					Tram: tr.Mode() == game.ModeTram, NetworkVersion: g.Version,
					Fee: int64(math.Round(float64(fee.Total) * reservationShare))}
				text := fmt.Sprintf("Takttrasse „%s“ %s", it.rec.Name, gameClock(res.Dep))
				err = inTx(ctx, e.pool, func(tx pgx.Tx) error {
					if err := store.InsertReservation(ctx, tx, res); err != nil {
						return err
					}
					if err := charge(ctx, tx, p.ID, res.Fee, "reservation", text, nil); err != nil {
						return err
					}
					if err := store.AddScheduleStat(ctx, tx, store.ScheduleStat{ScheduleID: s.ID, PlayerID: p.ID, Hour: statHour(time.Now()),
						ScheduleFinance: store.ScheduleFinance{Reservation: res.Fee}}); err != nil {
						return err
					}
					if err := store.AddRouteStat(ctx, tx, store.RouteStat{PlayerID: p.ID, RouteID: it.rec.ID, Hour: statHour(time.Now()),
						RouteName: it.rec.Name, Fees: res.Fee}); err != nil {
						return err
					}
					return store.InfraBook(ctx, tx, statHour(time.Now()), res.Fee, "fees", &p.ID, text)
				})
				if err != nil {
					resLog(ctx, e.pool, s.ID, fmt.Sprintf("%s nicht reserviert: %v", text, err))
					break slots
				}
				existing[key] = existingRes{end: res.Dep + b.Profile.Duration}
				booked = append(booked, reservationOcc(g, res)...)
			}
		}
	}
	return nil
}

// existingRes: schon vorhandene Reservierung eines Zuglaufs der Taktfahrt.
type existingRes struct {
	end     float64 // reservierte Ankunft (Spielsekunden)
	expired bool
}

// slotPlan: ein Zuglauf der Taktfahrt, gebucht und bereit zum Reservieren.
type slotPlan struct {
	idx     int
	dep     float64 // gewünschte Abfahrt (die Buchung kann sie um booking.Delay verschieben)
	booking game.Booking
	train   game.Train
}

// planSlot bucht die noch offenen Zugläufe einer Taktfahrt (Taktabfahrt t) im Vorlauf – in
// Reihenfolge, jeder gegen booked und die vorigen. Muss ein Zuglauf warten, verschiebt sich der
// nächste so, dass der Übergang gleich lang bleibt. Bei einem Fehler endet die Taktfahrt dort
// (failed = Index). Ohne Datenbank – testbar.
func planSlot(g *network.Graph, chain []chainItem, t, now float64, booked []game.Occupation,
	existing map[int]existingRes) (plans []slotPlan, failed int, err error) {
	booked = slices.Clone(booked)
	prevEnd := -1.0 // reserviertes Ende des vorigen Zuglaufs dieser Taktfahrt
	for i, it := range chain {
		dep := t + it.off
		if prevEnd >= 0 { // der vorige Zuglauf musste warten – der Übergang bleibt gleich lang
			prev := chain[i-1]
			dep = math.Max(dep, prevEnd+it.off-(prev.off+prev.prof.Duration))
		}
		prevEnd = -1
		if ex, ok := existing[i]; ok {
			if !ex.expired {
				prevEnd = ex.end
			}
			continue
		}
		if dep <= now+30 || dep > now+reserveAhead {
			continue
		}
		tr := it.train
		tr.PushStart = it.push
		revs, err := tr.Check(g, it.route)
		if err != nil {
			return plans, i, err
		}
		b, err := game.Book(g, it.route, tr, revs, dep, booked)
		if err != nil {
			return plans, i, err
		}
		plans = append(plans, slotPlan{idx: i, dep: dep, booking: b, train: tr})
		booked = append(booked, game.Occupy(g, it.route, b.Profile, it.length, dep+b.Delay, tr.Mode() == game.ModeTram, 0)...)
		prevEnd = dep + b.Delay + b.Profile.Duration
	}
	return plans, 0, nil
}

// cancelReservations storniert die offenen Reservierungen eines Umlaufs und erstattet die Gebühr
// (der Spieler hat den Umlauf geändert – das soll nicht bestraft werden). Beim nächsten Takt
// reserviert der Betrieb neu.
func cancelReservations(ctx context.Context, pool *pgxpool.Pool, scheduleID int) error {
	return inTx(ctx, pool, func(tx pgx.Tx) error {
		list, err := store.DeleteReservations(ctx, tx, scheduleID)
		if err != nil {
			return err
		}
		var sum int64
		playerID := 0
		for _, r := range list {
			sum += r.Fee
			playerID = r.PlayerID
			if err := store.AddRouteStat(ctx, tx, store.RouteStat{PlayerID: r.PlayerID, RouteID: r.RouteID, Hour: statHour(time.Now()),
				RouteName: r.RouteName, Fees: -r.Fee}); err != nil {
				return err
			}
			if err := store.AddScheduleStat(ctx, tx, store.ScheduleStat{ScheduleID: r.ScheduleID, PlayerID: r.PlayerID, Hour: statHour(time.Now()),
				ScheduleFinance: store.ScheduleFinance{Reservation: -r.Fee}}); err != nil {
				return err
			}
		}
		if sum == 0 {
			return nil
		}
		text := fmt.Sprintf("Erstattung: %d Takttrassen storniert (Umlauf geändert bzw. neuer Netzstand)", len(list))
		if err := charge(ctx, tx, playerID, -sum, "reservation", text, nil); err != nil {
			return err
		}
		return store.InfraBook(ctx, tx, statHour(time.Now()), -sum, "fees", &playerID, text)
	})
}

// reservationFor: offene Reservierung einer Taktfahrt und eines Zuglaufs (nil = keine).
func reservationFor(list []*store.Reservation, slot *int64, idx int) *store.Reservation {
	if slot == nil {
		return nil
	}
	for _, r := range list {
		if r.Slot == *slot && r.RouteIdx == idx && r.Status == "reserved" {
			return r
		}
	}
	return nil
}

// resLog schreibt eine Meldung zu Takttrassen nur einmal je Umlauf ins Protokoll (der Betrieb
// versucht es bei jedem Takt erneut).
var (
	resLogMu  sync.Mutex
	resLogged = map[string]bool{}
)

func resLog(ctx context.Context, pool *pgxpool.Pool, sid int, msg string) {
	key := fmt.Sprintf("%d|%s", sid, msg)
	resLogMu.Lock()
	seen := resLogged[key]
	resLogged[key] = true
	resLogMu.Unlock()
	if !seen {
		_ = store.LogSchedule(ctx, pool, sid, msg, false)
	}
}
