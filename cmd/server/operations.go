package main

import (
	"context"
	"log"
	"math"
	"sort"
	"time"

	"trainsimulator/internal/game"
	"trainsimulator/internal/network"
	"trainsimulator/internal/store"
)

// Betrieb zur Laufzeit: Störungen auslösen, liegengebliebene Züge abschleppen und die übrigen
// Fahrten neu planen, wenn ein Zug unerwartet länger einen Abschnitt belegt (oder früher frei gibt).
// Läuft im Takt des Fahrgastmodells; Buchungen sind dabei gesperrt (bookMu).

// breakdownWait: so lange (Spielsekunden) steht ein liegengebliebener Zug höchstens – danach
// wird er abgeschleppt. Für die Planung der anderen Züge gilt er so lange als im Weg.
var breakdownWait = game.BreakdownDuration.Seconds() * game.GameSpeed

// activeRun ist eine laufende Fahrt mit allem, was zur Neuplanung nötig ist.
type activeRun struct {
	run    *store.Run
	train  game.Train
	revs   []game.Reversal
	prof   game.Profile
	start  float64 // Abfahrt, absolute Spielzeit
	dirty  bool
	waited float64 // Wartezeit laut Datenbank – Änderungen zählen als Verspätung (Statistik)
}

func loadActive(g *network.Graph, runs []*store.Run) []*activeRun {
	var out []*activeRun
	for _, r := range runs {
		if r.NetworkVersion != g.Version {
			continue
		}
		comp := r.Composition
		if len(comp) == 0 {
			comp = game.LegacyComposition(r.VehicleType)
		}
		train, err := game.NewTrain(comp, "")
		if err != nil {
			continue
		}
		train.PushStart = r.PushStart
		revs, err := train.Check(g, r.Route)
		if err != nil {
			continue
		}
		a := &activeRun{run: r, train: train, revs: revs, start: game.GameTime(r.DepartedAt), waited: waitTotal(r.Waits)}
		a.prof = game.ComputeWithWaits(g, r.Route, train, revs, r.Waits)
		out = append(out, a)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].run.ID < out[j].run.ID })
	return out
}

func (a *activeRun) occupy(g *network.Graph) []game.Occupation {
	return game.Occupy(g, a.run.Route, a.prof, a.train.Length(), a.start, a.train.Mode() == game.ModeTram, a.run.ID)
}

// operations: ein Durchlauf (im Takt).
func (e *economy) operations(ctx context.Context) error {
	bookMu.Lock()
	defer bookMu.Unlock()
	g, err := e.cache.get(ctx)
	if err != nil {
		return err
	}
	if err := store.SettleRuns(ctx, e.pool); err != nil {
		return err
	}
	runs, err := store.ListActiveRuns(ctx, e.pool)
	if err != nil {
		return err
	}
	now := time.Now()
	replan, towed := false, false
	var kept []*store.Run
	for _, r := range runs {
		// Abschleppen: zu lange liegengeblieben
		if r.BrokenSince != nil && now.Sub(*r.BrokenSince) >= game.BreakdownDuration {
			if err := store.FailRun(ctx, e.pool, r.ID); err != nil {
				return err
			}
			log.Printf("Fahrt %d (%s): abgeschleppt", r.ID, r.VehicleName)
			towed = true
			continue
		}
		kept = append(kept, r)
	}
	active := loadActive(g, kept)
	for _, a := range active {
		r := a.run
		if r.BreakdownD == nil || r.BrokenSince != nil {
			continue
		}
		t := now.Sub(r.DepartedAt).Seconds() * game.GameSpeed
		if a.prof.EnterTime(*r.BreakdownD) > t {
			continue
		}
		// Störung: Der Zug bremst und bleibt stehen.
		d, v := a.prof.Position(t)
		stop := d + v*v/(2*a.train.Decel()) + 1
		r.Waits = append(r.Waits, game.Wait{D: stop, Seconds: breakdownWait})
		a.prof = game.ComputeWithWaits(g, r.Route, a.train, a.revs, r.Waits)
		a.dirty = true
		if err := store.MarkBroken(ctx, e.pool, r.ID, now, stop); err != nil {
			return err
		}
		if err := store.AddRouteStat(ctx, e.pool, store.RouteStat{PlayerID: r.PlayerID, RouteID: routeIDOf(r), Hour: statHour(now),
			RouteName: r.RouteName, Breakdowns: 1}); err != nil {
			return err
		}
		log.Printf("Fahrt %d (%s): Störung bei %.0f m", r.ID, r.VehicleName, stop)
		replan = true
	}
	if towed {
		// Die Strecke ist frei: Wartezeiten der anderen, die nur wegen des liegengebliebenen Zuges
		// nötig waren, zurücknehmen (die Neuplanung setzt sie wieder, wo noch etwas im Weg ist).
		relaxWaits(g, active, now)
		replan = true
	}
	if replan {
		e.replanAll(g, active, now)
	}
	return e.saveDirty(ctx, active)
}

// replanAll plant alle Fahrten gegeneinander nach, bis keine Konflikte mehr bleiben. Wartehalte
// kommen nur hinzu – was schon gefahren ist, ändert sich nicht.
func (e *economy) replanAll(g *network.Graph, active []*activeRun, now time.Time) {
	nowGame := game.GameTime(now)
	occ := make(map[int][]game.Occupation, len(active))
	for _, a := range active {
		occ[a.run.ID] = a.occupy(g)
	}
	for pass := 0; pass < 6; pass++ {
		changed := false
		for _, a := range active {
			var others []game.Occupation
			for _, b := range active {
				if b != a {
					others = append(others, occ[b.run.ID]...)
				}
			}
			b, added, err := game.Replan(g, a.run.Route, a.train, a.revs, a.run.Waits, a.start, nowGame, others, a.run.ID)
			if err != nil || !added {
				continue
			}
			a.run.Waits, a.prof, a.dirty = b.Waits, b.Profile, true
			occ[a.run.ID] = b.Occupied
			changed = true
		}
		if !changed {
			return
		}
	}
	log.Print("Neuplanung: nach 6 Durchläufen noch nicht ganz konfliktfrei")
}

func (e *economy) saveDirty(ctx context.Context, active []*activeRun) error {
	for _, a := range active {
		if !a.dirty {
			continue
		}
		arrives := a.run.DepartedAt.Add(time.Duration(math.Ceil(a.prof.Duration/game.GameSpeed)) * time.Second)
		if err := store.UpdateRunPlan(ctx, e.pool, a.run.ID, a.prof, a.run.Waits, arrives); err != nil {
			return err
		}
		if delta := waitTotal(a.run.Waits) - a.waited; math.Abs(delta) > 0.5 {
			if err := store.AddRouteStat(ctx, e.pool, store.RouteStat{PlayerID: a.run.PlayerID, RouteID: routeIDOf(a.run),
				Hour: statHour(time.Now()), RouteName: a.run.RouteName, DelayS: delta}); err != nil {
				return err
			}
			a.waited += delta
		}
	}
	return nil
}

// fixRun entstört einen liegengebliebenen Zug: Er fährt sofort weiter; die übrigen Fahrten werden
// nachgeplant (der Zug selbst wartet, falls inzwischen andere in seinem Weg gebucht sind).
func (e *economy) fixRun(ctx context.Context, runID int) error {
	g, err := e.cache.get(ctx)
	if err != nil {
		return err
	}
	runs, err := store.ListActiveRuns(ctx, e.pool)
	if err != nil {
		return err
	}
	now := time.Now()
	active := loadActive(g, runs)
	for _, a := range active {
		r := a.run
		if r.ID != runID || r.BrokenSince == nil || r.BrokenAtD == nil {
			continue
		}
		elapsed := now.Sub(*r.BrokenSince).Seconds() * game.GameSpeed
		for i := range r.Waits {
			if r.Waits[i].D == *r.BrokenAtD && r.Waits[i].Seconds >= breakdownWait {
				r.Waits[i].Seconds = math.Max(1, r.Waits[i].Seconds-breakdownWait+elapsed)
				break
			}
		}
		a.prof = game.ComputeWithWaits(g, r.Route, a.train, a.revs, r.Waits)
		a.dirty = true
		if err := store.MarkFixed(ctx, e.pool, r.ID); err != nil {
			return err
		}
	}
	relaxWaits(g, active, now)
	e.replanAll(g, active, now)
	return e.saveDirty(ctx, active)
}

// relaxWaits nimmt Wartehalte zurück, die noch vor dem Zug liegen oder gerade laufen – nach dem
// Abschleppen oder Entstören eines Zuges ist ihr Grund oft weg. Was schon gefahren ist, bleibt;
// eine laufende Wartezeit endet jetzt. Liegengebliebene Züge bleiben unberührt. Danach muss
// replanAll laufen: Sie setzt Wartehalte wieder, wo noch ein Konflikt besteht.
func relaxWaits(g *network.Graph, active []*activeRun, now time.Time) {
	nowGame := game.GameTime(now)
	for _, a := range active {
		r := a.run
		if r.BrokenSince != nil || len(r.Waits) == 0 {
			continue
		}
		t := nowGame - a.start
		var keep []game.Wait
		changed := false
		for _, w := range r.Waits {
			// Ankunft am Wartehalt aus dem Profil (dort auf die Zellgrenze gerundet)
			arr, found := 0.0, false
			for _, pw := range a.prof.Waits {
				if math.Abs(pw.D-w.D) <= 15 {
					arr, found = pw.Arr, true
					break
				}
			}
			switch {
			case !found || arr+w.Seconds <= t: // schon vorbei
				keep = append(keep, w)
			case arr > t: // noch nicht erreicht: weglassen
				changed = true
			default: // läuft gerade: endet jetzt
				keep = append(keep, game.Wait{D: w.D, Seconds: math.Max(1, t-arr), By: w.By})
				changed = true
			}
		}
		if !changed {
			continue
		}
		r.Waits = keep
		a.prof = game.ComputeWithWaits(g, r.Route, a.train, a.revs, r.Waits)
		a.dirty = true
	}
}

// relaxAndReplan: alle laufenden Fahrten neu planen (Wartezeiten zurücknehmen, Konflikte neu lösen).
func (e *economy) relaxAndReplan(ctx context.Context) error {
	bookMu.Lock()
	defer bookMu.Unlock()
	g, err := e.cache.get(ctx)
	if err != nil {
		return err
	}
	runs, err := store.ListActiveRuns(ctx, e.pool)
	if err != nil {
		return err
	}
	now := time.Now()
	active := loadActive(g, runs)
	relaxWaits(g, active, now)
	e.replanAll(g, active, now)
	return e.saveDirty(ctx, active)
}

func waitTotal(ws []game.Wait) float64 {
	s := 0.0
	for _, w := range ws {
		s += w.Seconds
	}
	return s
}

func routeIDOf(r *store.Run) int {
	if r.RouteID == nil {
		return 0
	}
	return *r.RouteID
}
