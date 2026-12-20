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
	"errors"
	"fmt"
	"log"
	"math"
	"slices"
	"sync"
	"time"
	"trainsimulator/internal/msg"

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

// reserveBudget: So lange darf das Reservieren einen Takt höchstens beschäftigen; den Rest erledigen
// die nächsten Takte (Vorlauf reserveAhead). Nach einem Neuimport werden alle Takttrassen neu
// reserviert – ohne Budget hielt das den Takt (und mit bookMu alle Spieleraktionen) über 30 s auf.
// Geprüft wird zwischen Umläufen, Taktfahrten und Zugläufen: Bis Dez. 2026 nur zwischen Umläufen –
// ein Umlauf mit vielen fälligen Taktfahrten (Fernzug nach einem Neustart, volles Netz mit
// Gleiswechsel-Versuchen) hielt den Takt so bis zu 12 Minuten auf.
const reserveBudget = 5 * time.Second

// reserveSchedules reserviert die Taktfahrten aller aktiven Umläufe im Vorlauf (unter bookMu).
func (e *economy) reserveSchedules(ctx context.Context, schedules []*store.Schedule) error {
	start := time.Now()
	now := gameNow()
	if err := store.ExpireReservations(ctx, e.pool, now-reserveTolerance); err != nil {
		return err
	}
	g, err := e.cache.get(ctx)
	if err != nil {
		return err
	}
	// Trassenkonflikte: Umlauf je Takttrasse und je ID, Umläufe mit Konfliktzuschlag
	schedOf := map[int]int{}
	byID := make(map[int]*store.Schedule, len(schedules))
	for _, s := range schedules {
		byID[s.ID] = s
	}
	surcharged, err := store.SurchargedSchedules(ctx, e.pool)
	if err != nil {
		return err
	}
	// Neuer Import: Takttrassen vom alten Stand stornieren (erstattet) und neu reservieren – alle
	// Stornierungen in einer Transaktion
	if open, err := store.OpenReservations(ctx, e.pool, 0); err == nil {
		for _, r := range open {
			schedOf[r.ID] = r.ScheduleID
		}
		var stale []int
		seen := map[int]bool{}
		for _, r := range open {
			if r.NetworkVersion != g.Version && !seen[r.ScheduleID] {
				seen[r.ScheduleID] = true
				stale = append(stale, r.ScheduleID)
			}
		}
		if len(stale) > 0 {
			if err := inTx(ctx, e.pool, func(tx pgx.Tx) error {
				for _, sid := range stale {
					if err := cancelReservationsTx(ctx, tx, sid); err != nil {
						return err
					}
				}
				return nil
			}); err != nil {
				return err
			}
		}
	}
	rs := &reserveState{g: g, now: now, existing: map[resKey]existingRes{}, deadline: start.Add(reserveBudget),
		schedOf: schedOf, byID: byID, surcharged: surcharged}
	// Bestehende Takttrassen der letzten zwei Spieltage und der Zukunft (ältere spielen für die nächsten
	// Takte keine Rolle) – nur Schlüssel, Status und Ankunft, nicht Fahrweg und Profil.
	all, err := store.ReservationSlots(ctx, e.pool, now-2*86400)
	if err != nil {
		return err
	}
	for _, r := range all {
		rs.existing[resKey{r.ScheduleID, r.Slot, r.RouteIdx}] = existingRes{end: r.End, expired: r.Status == "expired"}
	}
	for i, s := range schedules {
		if time.Now().After(rs.deadline) {
			log.Printf("Takttrassen: Zeitbudget %v erreicht, %d von %d Umläufen folgen im nächsten Takt",
				reserveBudget, len(schedules)-i, len(schedules))
			break
		}
		if err := e.reserveSchedule(ctx, rs, s); err != nil {
			return err
		}
	}
	return nil
}

// reserveState: gemeinsamer Stand eines Reservierungsdurchlaufs über alle Umläufe.
type reserveState struct {
	g        *network.Graph
	now      float64
	existing map[resKey]existingRes
	booked   []game.Occupation // laufende Fahrten und offene Reservierungen (erst bei Bedarf geladen)
	loaded   bool
	deadline time.Time // Ende des Zeitbudgets (reserveBudget)
	// Trassenkonflikte (conflicts.go): Umlauf je Takttrasse, Umläufe je ID, mit Konfliktzuschlag
	schedOf    map[int]int
	byID       map[int]*store.Schedule
	surcharged map[int]bool
}

// reserveSchedule reserviert die fälligen Taktfahrten eines Umlaufs – alle in einer Transaktion,
// jede Takttrasse in einem eigenen Savepoint (fehlt das Geld für die dritte, bleiben die ersten zwei).
// Die Statistik je Stunde und Zuglauf wird zusammengefasst geschrieben (gleiche Summen).
func (e *economy) reserveSchedule(ctx context.Context, rs *reserveState, s *store.Schedule) error {
	if !s.Active || len(s.Vehicles) == 0 || len(s.Routes) == 0 || s.IntervalMin <= 0 {
		return nil
	}
	g, now := rs.g, rs.now
	plan, err := umlaufPlanFor(ctx, e.pool, e.cache, s) // beim Speichern gerechnet, hier nur gelesen
	if err != nil {
		if ctx.Err() == nil {
			resLog(ctx, e.pool, s.ID, msg.New("slog.planInvalid", "reason", err))
		}
		return nil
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
		if !rs.loaded {
			if rs.booked, err = bookedOccupations(ctx, e.pool, g); err != nil {
				return err
			}
			rs.loaded = true
		}
		p = pl
		return nil
	}
	var tx pgx.Tx
	defer func() {
		if tx != nil {
			_ = tx.Rollback(ctx) // nach Commit wirkungslos
		}
	}()
	hour := statHour(time.Now())
	var schedFee int64
	routeFee := map[int]int64{}
	routeName := map[int]string{}
	var added []resKey
	var conflicts []store.Conflict

	interval := float64(s.IntervalMin) * 60
	cycle := chainEnd(chain)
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
			if er, ok := rs.existing[resKey{s.ID, slot, i}]; ok {
				ex[i] = er
			} else if dep := t + it.off; dep > now+30 && dep <= now+reserveAhead {
				need = true
			}
		}
		if !need {
			continue // nichts Neues – ohne Datenbank und Buchung weiter
		}
		if time.Now().After(rs.deadline) {
			break // Zeitbudget aufgebraucht: Bisheriges buchen, den Rest im nächsten Takt
		}
		if err := prepare(); err != nil {
			return err
		}
		plans, failed, err := planSlotUntil(g, chain, t, now, rs.booked, ex, rs.deadline)
		if err != nil {
			resLog(ctx, e.pool, s.ID, msg.New("slog.pathFailed", "time", msg.Clock(t+chain[failed].off), "route", chain[failed].rec.Name, "reason", err))
		}
		for _, pl := range plans {
			i, it, tr, b, dep := pl.idx, chain[pl.idx], pl.train, pl.booking, pl.dep
			key := resKey{s.ID, slot, i}
			fee := scaledFee(game.TrackFee(g, pl.route, tr), factors.Total)
			prof, _ := json.Marshal(b.Profile)
			res := &store.Reservation{ScheduleID: s.ID, PlayerID: p.ID, Slot: slot, RouteIdx: i, RouteID: it.rec.ID,
				RouteName: it.rec.Name, Dep: dep + b.Delay, Route: pl.route, Profile: prof, Length: it.length,
				Tram: tr.Mode() == game.ModeTram, NetworkVersion: g.Version,
				Fee: int64(math.Round(float64(fee.Total) * reservationShare))}
			text := msg.New("lg.reservation", "route", it.rec.Name, "time", msg.Clock(res.Dep))
			var surcharge int64
			if rs.surcharged[s.ID] {
				surcharge = conflictSurcharge * res.Fee
			}
			if tx == nil {
				if tx, err = e.pool.Begin(ctx); err != nil {
					return err
				}
			}
			if err := reserveOne(ctx, tx, res, p.ID, hour, text, surcharge); err != nil {
				resLog(ctx, e.pool, s.ID, msg.New("slog.notReserved", "what", text, "reason", err))
				break slots
			}
			rs.schedOf[res.ID] = s.ID
			conflicts = append(conflicts, observedConflicts(s, b, it.rec.Name, res.Dep, rs.schedOf, rs.byID)...)
			schedFee += res.Fee + surcharge
			routeFee[it.rec.ID] += res.Fee + surcharge
			routeName[it.rec.ID] = it.rec.Name
			added = append(added, key)
			rs.existing[key] = existingRes{end: res.Dep + b.Profile.Duration}
			rs.booked = append(rs.booked, reservationOcc(g, res)...)
		}
	}
	if tx == nil {
		return nil
	}
	err = func() error {
		if err := store.AddScheduleStat(ctx, tx, store.ScheduleStat{ScheduleID: s.ID, PlayerID: p.ID, Hour: hour,
			ScheduleFinance: store.ScheduleFinance{Reservation: schedFee}}); err != nil {
			return err
		}
		for rid, fee := range routeFee {
			if err := store.AddRouteStat(ctx, tx, store.RouteStat{PlayerID: p.ID, RouteID: rid, Hour: hour,
				RouteName: routeName[rid], Fees: fee}); err != nil {
				return err
			}
		}
		return tx.Commit(ctx)
	}()
	if err != nil {
		if ctx.Err() == nil {
			resLog(ctx, e.pool, s.ID, msg.New("slog.pathsNotReserved", "reason", err))
		}
		// Was dieser Umlauf vorgemerkt hat, gilt nicht – der nächste Takt versucht es neu.
		for _, k := range added {
			delete(rs.existing, k)
		}
		rs.loaded = false
		return nil
	}
	for _, c := range conflicts {
		if err := store.ObserveConflict(ctx, e.pool, c); err != nil {
			return err
		}
	}
	return nil
}

// reserveOne legt eine Takttrasse in einem Savepoint an und bucht die Gebühr (Konto und
// Infrastrukturkasse), bei einem ungelösten Trassenkonflikt dazu den Konfliktzuschlag. Schlägt etwas
// fehl, ist nur diese Trasse zurückgerollt.
func reserveOne(ctx context.Context, tx pgx.Tx, res *store.Reservation, playerID int, hour int64, text *msg.Msg, surcharge int64) error {
	sp, err := tx.Begin(ctx) // Savepoint
	if err != nil {
		return err
	}
	defer sp.Rollback(ctx) // nach Commit wirkungslos
	if err := store.InsertReservation(ctx, sp, res); err != nil {
		return err
	}
	if err := charge(ctx, sp, playerID, res.Fee, "reservation", text, nil); err != nil {
		return err
	}
	if err := store.InfraBook(ctx, sp, hour, res.Fee, "fees", &playerID, msg.JSON(text)); err != nil {
		return err
	}
	if surcharge > 0 {
		st := msg.New("lg.conflictSurcharge", "route", res.RouteName, "time", msg.Clock(res.Dep))
		if err := charge(ctx, sp, playerID, surcharge, "reservation", st, nil); err != nil {
			return err
		}
		if err := store.InfraBook(ctx, sp, hour, surcharge, "fees", &playerID, msg.JSON(st)); err != nil {
			return err
		}
	}
	return sp.Commit(ctx)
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
	route   network.Route // gefahrener Weg (bei Konflikten ggf. über ein anderes Gleis als im Umlaufplan)
}

// planSlot bucht die noch offenen Zugläufe einer Taktfahrt (Taktabfahrt t) im Vorlauf – in
// Reihenfolge, jeder gegen booked und die vorigen. Muss ein Zuglauf warten, verschiebt sich der
// nächste so, dass der Übergang gleich lang bleibt. Bei einem Fehler endet die Taktfahrt dort
// (failed = Index). Ohne Datenbank – testbar.
func planSlot(g *network.Graph, chain []chainItem, t, now float64, booked []game.Occupation,
	existing map[int]existingRes) (plans []slotPlan, failed int, err error) {
	return planSlotUntil(g, chain, t, now, booked, existing, time.Time{})
}

// planSlotUntil: wie planSlot, hört aber nach deadline (Nullwert: nie) vor dem nächsten Zuglauf auf.
// Die bis dahin gebuchten werden reserviert; die übrigen holt ein späterer Takt nach (er findet die
// ersten unter den bestehenden Reservierungen und schließt an sie an).
func planSlotUntil(g *network.Graph, chain []chainItem, t, now float64, booked []game.Occupation,
	existing map[int]existingRes, deadline time.Time) (plans []slotPlan, failed int, err error) {
	return planSlotWith(g, chain, t, now, booked, existing, deadline, slotOpts{})
}

// slotOpts: Prüfrechnung statt Reservieren (Startminute ohne Konflikt suchen, conflicts.go).
type slotOpts struct {
	noSwitch bool    // kein Gleiswechsel: der Weg aus dem Umlaufplan (viel schneller, etwas strenger)
	maxWait  float64 // > 0: abbrechen (errWaitTooLong), sobald ein Zuglauf so lange wartet
}

var errWaitTooLong = errors.New("Zuglauf wartet zu lange")

func planSlotWith(g *network.Graph, chain []chainItem, t, now float64, booked []game.Occupation,
	existing map[int]existingRes, deadline time.Time, opts slotOpts) (plans []slotPlan, failed int, err error) {
	booked = slices.Clone(booked)
	ends := map[int]float64{} // reserviertes Ende der Zuglaufs dieser Taktfahrt
	for i, it := range chain {
		dep := t + it.off
		for _, p := range chainPreds(chain, i) { // musste der vorige Zuglauf warten – der Übergang bleibt gleich lang
			if it.predLag[p] > 0 {
				continue // Teil aus einer späteren Taktfahrt (Vereinigen): wartet ohnehin bis zu einem Takt
			}
			if end, ok := ends[p]; ok {
				prev := chain[p]
				dep = math.Max(dep, end+it.off-(prev.off+prev.prof.Duration))
			}
		}
		if ex, ok := existing[i]; ok {
			if !ex.expired {
				ends[i] = ex.end
			}
			continue
		}
		if dep <= now+30 || dep > now+reserveAhead {
			continue
		}
		if !deadline.IsZero() && len(plans) > 0 && time.Now().After(deadline) {
			return plans, 0, nil // Zeitbudget: Rest im nächsten Takt
		}
		tr := it.train
		tr.PushStart = it.push
		// Bei Konflikten auf ein anderes Gleis ausweichen – nur unterwegs: Start und Ziel bleiben, wie der
		// Umlaufplan sie gewählt hat (daran hängen Wende, Umsetzen und der nächste Zuglauf).
		var last int
		if len(it.route.Halts) > 0 {
			last = it.route.Halts[len(it.route.Halts)-1]
		}
		try := func(r network.Route) (game.Booking, float64, float64, error) {
			revs, err := tr.Check(g, r)
			if err != nil {
				return game.Booking{}, 0, 0, err
			}
			b, err := game.Book(g, r, tr, revs, dep, booked)
			return b, b.Delay + b.Profile.Duration, b.TotalWait(), err
		}
		var route network.Route
		var b game.Booking
		if opts.noSwitch {
			route = it.route
			b, _, _, err = try(route)
		} else {
			route, b, err = pickTracks(g, it.route, switchOpts{skip: func(sp network.SwitchPos) bool { return sp.Halt && sp.Pos == last }}, try)
		}
		if err != nil {
			return plans, i, err
		}
		if opts.maxWait > 0 && b.TotalWait() >= opts.maxWait {
			return plans, i, errWaitTooLong
		}
		plans = append(plans, slotPlan{idx: i, dep: dep, booking: b, train: tr, route: route})
		booked = append(booked, game.Occupy(g, route, b.Profile, it.length, dep+b.Delay, tr.Mode() == game.ModeTram, 0)...)
		ends[i] = dep + b.Delay + b.Profile.Duration
	}
	return plans, 0, nil
}

// cancelReservations storniert die offenen Reservierungen eines Umlaufs und erstattet die Gebühr
// (der Spieler hat den Umlauf geändert – das soll nicht bestraft werden). Beim nächsten Takt
// reserviert der Betrieb neu.
func cancelReservations(ctx context.Context, pool *pgxpool.Pool, scheduleID int) error {
	return inTx(ctx, pool, func(tx pgx.Tx) error { return cancelReservationsTx(ctx, tx, scheduleID) })
}

// cancelReservationsTx: wie cancelReservations, in einer bestehenden Transaktion (nach einem
// Neuimport alle Umläufe in einer).
func cancelReservationsTx(ctx context.Context, tx pgx.Tx, scheduleID int) error {
	{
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
		text := msg.New("lg.refund", "n", len(list))
		if err := charge(ctx, tx, playerID, -sum, "reservation", text, nil); err != nil {
			return err
		}
		return store.InfraBook(ctx, tx, statHour(time.Now()), -sum, "fees", &playerID, msg.JSON(text))
	}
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

func resLog(ctx context.Context, pool *pgxpool.Pool, sid int, m *msg.Msg) {
	key := fmt.Sprintf("%d|%s", sid, msg.JSON(m))
	resLogMu.Lock()
	seen := resLogged[key]
	resLogged[key] = true
	resLogMu.Unlock()
	if !seen {
		_ = store.LogSchedule(ctx, pool, sid, m, false)
	}
}
