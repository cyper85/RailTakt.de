package main

// Umlaufplan: Was ein Umlauf zum Fahren braucht – Zug (der langsamste, Belegung mit der größten Länge), Gleiswahl an „Gleis egal“-Halten,
// Fahrtverläufe mit Wartezeiten, Übergänge (Wenden, Verbindungsfahrten) und die Abfahrten relativ zur
// Taktabfahrt. Gerechnet wird beim Speichern des Umlaufs (und nach einem Import bzw. Neustart einmal),
// nicht im Takt des Servers: Reservierung, Weiterfahrt und Bildfahrplan lesen nur noch den Plan.

import (
	"context"
	"fmt"
	"slices"
	"sync"
	"trainsimulator/internal/msg"

	"github.com/jackc/pgx/v5/pgxpool"

	"trainsimulator/internal/game"
	"trainsimulator/internal/network"
	"trainsimulator/internal/store"
)

type umlaufPlan struct {
	key   string
	items []chainItem
	err   error // Umlauf passt so nicht (Meldung fürs Protokoll)
}

var planCache = struct {
	sync.Mutex
	m map[int]*umlaufPlan
}{m: map[int]*umlaufPlan{}}

// planKey: Ändert sich etwas davon, wird neu gerechnet (Fahrzeugumbauten: invalidatePlans).
func planKey(g *network.Graph, s *store.Schedule) string {
	ids := make([][2]int, len(s.Vehicles))
	for i, v := range s.Vehicles {
		ids[i] = [2]int{v.VehicleID, v.Part}
	}
	return fmt.Sprint(g.Version, s.Routes, s.Holds, ids, s.Parts, s.IntervalMin) // Takt: Vereinigen über Taktfahrten
}

// invalidatePlans verwirft gespeicherte Umlaufpläne (id 0 = alle).
func invalidatePlans(id int) {
	planCache.Lock()
	defer planCache.Unlock()
	if id == 0 {
		planCache.m = map[int]*umlaufPlan{}
	} else {
		delete(planCache.m, id)
	}
}

// umlaufPlanFor liefert den Plan eines Umlaufs – aus dem Speicher oder neu gerechnet.
func umlaufPlanFor(ctx context.Context, pool *pgxpool.Pool, cache *graphCache, s *store.Schedule) (*umlaufPlan, error) {
	g, err := cache.get(ctx)
	if err != nil {
		return nil, err
	}
	key := planKey(g, s)
	planCache.Lock()
	p := planCache.m[s.ID]
	planCache.Unlock()
	if p != nil && p.key == key {
		return p, p.err
	}
	p = &umlaufPlan{key: key}
	p.items, p.err = computeUmlaufPlan(ctx, pool, cache, g, s)
	if ctx.Err() != nil {
		return nil, ctx.Err() // abgebrochen – nicht als Ergebnis merken
	}
	planCache.Lock()
	planCache.m[s.ID] = p
	planCache.Unlock()
	return p, p.err
}

func computeUmlaufPlan(ctx context.Context, pool *pgxpool.Pool, cache *graphCache, g *network.Graph, s *store.Schedule) ([]chainItem, error) {
	if len(s.Routes) == 0 || len(s.Vehicles) == 0 {
		return nil, msg.New("err.scheduleEmpty")
	}
	_, routes, err := loadRoutes(ctx, pool, cache, s.PlayerID)
	if err != nil {
		return nil, err
	}
	byID := byRouteID(routes)
	recs := make([]*store.RouteRecord, len(s.Routes))
	for i, id := range s.Routes {
		if recs[i] = byID[id]; recs[i] == nil || recs[i].Status != "ok" {
			return nil, msg.New("err.routeMissingOrReview")
		}
	}
	var trains []game.Train
	byPart := make([][]game.Train, s.NumParts())
	for _, sv := range s.Vehicles {
		if v, err := store.GetVehicle(ctx, pool, sv.VehicleID); err == nil {
			if t, err := trainOf(v); err == nil {
				trains = append(trains, t)
				if sv.Part < len(byPart) {
					byPart[sv.Part] = append(byPart[sv.Part], t)
				}
			}
		}
	}
	if s.Fluegel() {
		if err := validateParts(s); err != nil {
			return nil, err
		}
		return planFluegel(g, recs, s, byPart)
	}
	return planForTrains(g, recs, s, trains)
}

// planForTrains: Der Plan muss für jeden Zug des Umlaufs passen (die Züge wechseln sich ab). Gerechnet
// wird mit dem langsamsten Zug (längste Umlaufzeit) und für die Belegung mit der größten Zuglänge –
// sonst käme ein langsamerer Zug hinter seiner Takttrasse her und liefe in die nächste.
func planForTrains(g *network.Graph, recs []*store.RouteRecord, s *store.Schedule, trains []game.Train) ([]chainItem, error) {
	var best []chainItem
	bestCycle, maxLen := -1.0, 0.0
	var firstErr error
	seen := map[string]bool{}
	for _, t := range trains {
		maxLen = max(maxLen, t.Length())
		key := fmt.Sprint(t.IDs())
		if seen[key] {
			continue
		}
		seen[key] = true
		chain, err := planChain(g, chooseTracks(g, recs, t), s, t)
		if err != nil {
			if firstErr == nil {
				firstErr = err
			}
			continue
		}
		last := chain[len(chain)-1]
		if cycle := last.off + last.prof.Duration + last.turn; cycle > bestCycle {
			best, bestCycle = chain, cycle
		}
	}
	if best == nil {
		if firstErr != nil {
			return nil, firstErr
		}
		return nil, msg.New("err.scheduleNoTrain")
	}
	for i := range best {
		best[i].length = maxLen
	}
	return best, nil
}

// chooseTracks legt die Gleise an „Gleis egal“-Halten fest (network.TrackVariants), einmal beim Planen:
//   - unterwegs und am Ziel: die schnellste Variante; am Ziel bevorzugt das Gleis, auf dem der nächste
//     Zuglauf fest beginnt (dort wendet der Zug direkt, preferEndBonus);
//   - am Start: das Gleis, auf dem der vorige Zuglauf ankommt.
func chooseTracks(g *network.Graph, recs []*store.RouteRecord, t game.Train) []*store.RouteRecord {
	n := len(recs)
	return chooseTracksAlong(g, recs, t, func(i int) int { return (i - 1 + n) % n }, func(i int) int { return (i + 1) % n })
}

// chooseTracksAlong: wie chooseTracks, Vorgänger und Nachfolger einer Zeile vorgegeben (Flügelzug: entlang
// der Zeilen eines Zugteils).
func chooseTracksAlong(g *network.Graph, recs []*store.RouteRecord, t game.Train, prevOf, nextOf func(int) int) []*store.RouteRecord {
	n := len(recs)
	out := make([]*store.RouteRecord, n)
	for i, rec := range recs {
		c := *rec
		out[i] = &c
	}
	duration := func(r network.Route) (float64, bool) {
		revs, err := t.Check(g, r)
		if err != nil {
			return 0, false
		}
		return game.Compute(g, r, t, revs).Duration, true
	}
	for i, rec := range out {
		r := rec.Route
		if len(r.Halts) == 0 {
			continue
		}
		var preferEnd int64
		if next := recs[nextOf(i)].Route; len(next.Steps) > 0 && !slices.Contains(next.AnyTrack, 0) {
			preferEnd = g.NodeAt(next, 0)
		}
		last := r.Halts[len(r.Halts)-1]
		positions := append(slices.Clone(r.AnyTrack), r.AnyPass...) // Halte und Durchfahrten mit beliebigem Gleis
		slices.Sort(positions)
		slices.Reverse(positions) // vom Ziel her, damit die früheren Positionen gelten
		for _, pos := range positions {
			if pos == 0 {
				continue
			}
			best, bestScore := r, 0.0
			for k, tv := range g.TrackVariants(r, pos) {
				d, ok := duration(tv.Route)
				if !ok {
					continue
				}
				if pos == last && preferEnd != 0 && tv.Node == preferEnd {
					d -= preferEndBonus
				}
				if k == 0 || d < bestScore-0.5 {
					best, bestScore = tv.Route, d
				}
			}
			r = best
		}
		rec.Route = r
	}
	for i, rec := range out {
		r := rec.Route
		if !slices.Contains(r.AnyTrack, 0) {
			continue
		}
		prev := out[prevOf(i)].Route
		if len(prev.Halts) == 0 {
			continue
		}
		arrive := g.NodeAt(prev, prev.Halts[len(prev.Halts)-1])
		for _, tv := range g.TrackVariants(r, 0) {
			if tv.Node == arrive {
				rec.Route = tv.Route
			}
		}
	}
	return out
}

// warmPlan rechnet den Plan eines Umlaufs gleich beim Speichern (statt beim nächsten Takt).
func warmPlan(ctx context.Context, pool *pgxpool.Pool, cache *graphCache, playerID, id int) {
	invalidatePlans(id)
	list, err := store.ListSchedules(ctx, pool, playerID)
	if err != nil {
		return
	}
	for _, s := range list {
		if s.ID == id {
			_, _ = umlaufPlanFor(ctx, pool, cache, s)
		}
	}
}
