package main

// Flügelzug im Umlauf (Stufe 2): Ein Umlauf hat Zeilen (Zugläufe) und Spalten (Zugteile). Ein Häkchen
// heißt: Dieser Zugteil fährt diesen Zuglauf. Fahren mehrere Teile eine Zeile, fahren sie gekuppelt
// (eine Fahrt, siehe dispatchRun mit attach). Daraus folgen
//   - Flügeln: Die Teile einer Zeile fahren danach verschiedene Zeilen (splitSeconds),
//   - Vereinigen: Teile aus verschiedenen Zeilen fahren gemeinsam weiter (joinSeconds),
//   - Dauerhalt: Ein Teil fährt einige Zeilen nicht mit und wartet, bis er wieder dran ist.
//
// Regeln: Alle Teile fahren die erste Zeile (die Taktabfahrt). Die Zeilen eines Teils schließen
// aneinander an und führen zum Start zurück. Jeder Teil hat seinen eigenen Pool an Zügen. Kommt ein
// Teil zum Vereinigen zu spät, wartet der pünktliche höchstens fluegelWait und fährt dann allein.

import (
	"context"
	"fmt"
	"math"
	"slices"
	"strings"
	"time"

	"trainsimulator/internal/game"
	"trainsimulator/internal/network"
	"trainsimulator/internal/store"
)

const (
	maxParts     = 4
	splitSeconds = 3 * 60.0  // Flügeln (Trennen) – Spielsekunden
	joinSeconds  = 7 * 60.0  // Vereinigen (Kuppeln, Bremsprobe)
	fluegelWait  = 10 * 60.0 // so lange wartet ein pünktlicher Teil beim Vereinigen höchstens
	joinLate     = 5 * 60.0  // so viel später darf ein Teil eintreffen und trotzdem zur geplanten Zeit vereinigt abfahren
)

// partName: Anzeige eines Zugteils („Teil A“).
func partName(j int) string { return "Teil " + string(rune('A'+j)) }

// partRows: Zeilen, die Teil j fährt (aufsteigend).
func partRows(s *store.Schedule, j int) []int {
	var out []int
	for i := range s.Routes {
		if slices.Contains(s.RowParts(i), j) {
			out = append(out, i)
		}
	}
	return out
}

// prevRow: die Zeile, die Teil j vor Zeile i fährt (bei i = 0: seine letzte – der Umlauf ist ein Kreis).
func prevRow(s *store.Schedule, j, i int) int {
	rows := partRows(s, j)
	k := slices.Index(rows, i)
	if k < 0 || len(rows) == 0 {
		return -1
	}
	return rows[(k-1+len(rows))%len(rows)]
}

// nextRow: die Zeile, die Teil j nach Zeile i fährt (nach seiner letzten: wieder die erste, 0).
func nextRow(s *store.Schedule, j, i int) int {
	rows := partRows(s, j)
	k := slices.Index(rows, i)
	if k < 0 || len(rows) == 0 {
		return 0
	}
	return rows[(k+1)%len(rows)]
}

// predRows: Zeilen, aus denen die Teile von Zeile i kommen (verschieden, aufsteigend).
func predRows(s *store.Schedule, i int) []int {
	var out []int
	for _, j := range s.RowParts(i) {
		if p := prevRow(s, j, i); p >= 0 && !slices.Contains(out, p) {
			out = append(out, p)
		}
	}
	slices.Sort(out)
	return out
}

// couplingTime: Flügeln bzw. Vereinigen vor Zeile i (Spielsekunden).
func couplingTime(s *store.Schedule, i int) float64 {
	preds := predRows(s, i)
	switch {
	case len(preds) > 1:
		return joinSeconds
	case len(preds) == 1 && len(s.RowParts(preds[0])) != len(s.RowParts(i)):
		return splitSeconds
	}
	return 0
}

// validateParts prüft die Zugteile je Zeile (ohne Netz).
func validateParts(s *store.Schedule) error {
	if !s.Fluegel() {
		return nil
	}
	if len(s.Parts) != len(s.Routes) {
		return userErr("Zugteile: für jeden Zuglauf eine Zeile")
	}
	n := s.NumParts()
	if n < 2 {
		return userErr("Ein Flügelzug braucht mindestens zwei Zugteile")
	}
	if n > maxParts {
		return userErr("Höchstens %d Zugteile", maxParts)
	}
	for i, row := range s.Parts {
		if len(row) == 0 {
			return userErr("Zeile %d: kein Zugteil fährt diesen Zuglauf", i+1)
		}
		seen := map[int]bool{}
		for _, j := range row {
			if j < 0 || j >= maxParts || seen[j] {
				return userErr("Zeile %d: ungültiger Zugteil", i+1)
			}
			seen[j] = true
		}
	}
	if len(s.Parts[0]) != n {
		return userErr("Alle Zugteile fahren die erste Zeile (Taktabfahrt) gemeinsam")
	}
	return nil
}

// checkParts: Die Zeilen jedes Teils schließen aneinander an und führen zum Start zurück.
func checkParts(g *network.Graph, routes []*store.RouteRecord, s *store.Schedule) error {
	if err := validateParts(s); err != nil {
		return err
	}
	if !s.Fluegel() {
		return checkCycle(g, routes, s.Routes)
	}
	for j := range s.NumParts() {
		var ids []int
		for _, i := range partRows(s, j) {
			ids = append(ids, s.Routes[i])
		}
		if err := checkCycle(g, routes, ids); err != nil {
			return userErr("%s: %v", partName(j), err)
		}
	}
	return nil
}

// rowTrain: der Zug einer Zeile – die Züge der Teile gekuppelt.
func rowTrain(s *store.Schedule, i int, rep []game.Train) (game.Train, error) {
	ps := s.RowParts(i)
	var ids []string
	for _, j := range ps {
		ids = append(ids, rep[j].IDs()...)
	}
	t, err := game.NewTrain(ids, rep[ps[0]].Gauge)
	t.ETCS = rep[ps[0]].ETCS
	if err != nil && len(ps) > 1 {
		return t, userErr("Zeile %d: Die Zugteile lassen sich nicht kuppeln: %v", i+1, err)
	}
	return t, err
}

// joinLags: Vereinigen über Taktfahrten. ready: je Vorgängerzeile, wann ihre Teile bereit sind (relativ zur
// eigenen Taktabfahrt). Der zuletzt bereite Teil gibt die Taktfahrt vor; ein früherer vereinigt mit einer
// früheren Taktfahrt, so viele Takte, dass er weniger als einen Takt wartet (lag, ohne Takt: 0). Ergebnis:
// je Vorgängerzeile der Versatz und die Abfahrt (relativ zur Taktabfahrt der vorgebenden Taktfahrt).
func joinLags(ready map[int]float64, interval float64) (map[int]int, float64) {
	latest := math.Inf(-1)
	for _, r := range ready {
		latest = math.Max(latest, r)
	}
	lags := map[int]int{}
	off := 0.0
	for p, r := range ready {
		m := 0
		if interval > 0 {
			m = int(math.Floor((latest-r)/interval + 1e-6))
		}
		lags[p] = m
		off = math.Max(off, r+float64(m)*interval)
	}
	return lags, off
}

// planFluegelFor rechnet den Umlaufplan eines Flügelzugs mit je einem Zug je Teil (rep[j]).
// Zeile i fährt ab, wenn alle ihre Teile angekommen sind und gewendet, geflügelt bzw. vereinigt haben –
// beim Vereinigen ein früher bereiter Teil ggf. mit dem späteren einer früheren Taktfahrt (joinLags).
// Die Zeilen sind dabei schon in der richtigen Reihenfolge: Die Vorgänger einer Zeile stehen weiter oben.
func planFluegelFor(g *network.Graph, recs []*store.RouteRecord, s *store.Schedule, rep []game.Train) ([]chainItem, error) {
	items := make([]chainItem, len(recs))
	interval := float64(s.IntervalMin) * 60
	for i, rec := range recs {
		t, err := rowTrain(s, i, rep)
		if err != nil {
			return nil, err
		}
		ps := s.RowParts(i)
		start, holds := s.HoldsFor(i)
		wait := map[int]float64{}
		lag, shift := map[int]int{}, map[int]int{}
		var predLag map[int]int
		off := 0.0
		if i > 0 {
			extra := couplingTime(s, i)
			ready := map[int]float64{}
			for _, j := range ps {
				p := prevRow(s, j, i)
				turn, _, err := transitionTime(g, recs[p], rec, t, false)
				if err != nil {
					return nil, userErr("%s: %v", partName(j), err)
				}
				wait[j] = turn + extra
				r := items[p].off + items[p].prof.Duration + wait[j]
				if old, ok := ready[p]; !ok || r > old {
					ready[p] = r
				}
			}
			predLag, off = joinLags(ready, interval)
			for _, j := range ps {
				p := prevRow(s, j, i)
				lag[j] = predLag[p]
				shift[j] = items[p].shift[j] + lag[j]
			}
			off += start
		}
		r := rec.Route
		r.Holds = holds
		revs, err := t.Check(g, r)
		if err != nil {
			return nil, userErr("„%s“: %v", rec.Name, err)
		}
		prof := game.Compute(g, r, t, revs)
		items[i] = chainItem{idx: i, rec: rec, route: r, visits: routeVisits(g, r, &prof), off: off, prof: prof,
			length: t.Length(), tram: t.Mode() == game.ModeTram, train: t, parts: ps, wait: wait, preds: predRows(s, i),
			lag: lag, shift: shift, predLag: predLag}
	}
	// Zurück zur Taktabfahrt: jeder Teil von seiner letzten Zeile (passt der Übergang nicht direkt: über
	// die Abstellung); kommen die Teile aus verschiedenen Zeilen, vereinigen sie dort.
	extra := couplingTime(s, 0)
	for _, j := range s.RowParts(0) {
		p := prevRow(s, j, 0)
		turn, _, err := transitionTime(g, recs[p], recs[0], items[0].train, false)
		if err != nil {
			turn = layoverSeconds
		}
		items[0].wait[j] = turn + extra
	}
	return items, nil
}

// partCycles: Wie lange ist jeder Teil eine Runde unterwegs (Spielsekunden, bis er wieder zur
// Taktabfahrt bereitsteht)? Daraus folgt, wie viele Züge er für den Takt braucht. Hat der Teil mit
// einer früheren Taktfahrt vereinigt (shift), ist er entsprechend früher zurück.
func partCycles(s *store.Schedule, items []chainItem) []float64 {
	out := make([]float64, s.NumParts())
	interval := float64(s.IntervalMin) * 60
	for j := range out {
		p := prevRow(s, j, 0)
		if p < 0 {
			continue
		}
		out[j] = items[p].off + items[p].prof.Duration + items[0].wait[j] - float64(items[p].shift[j])*interval
	}
	return out
}

// rowSlot: Taktfahrt, zu der Zeile i für Teil part gehört, wenn sein Zug zuletzt in Taktfahrt slot fuhr
// (beim Vereinigen mit einer früheren Taktfahrt: entsprechend früher; gewöhnlicher Umlauf: slot).
func rowSlot(items []chainItem, i, part int, slot int64) int64 {
	if i <= 0 || i >= len(items) {
		return slot
	}
	return slot - int64(items[i].lag[part])
}

// chainEnd: Ende der letzten Fahrt einer Taktfahrt (relativ zur Taktabfahrt).
func chainEnd(items []chainItem) float64 {
	end := 0.0
	for _, it := range items {
		end = math.Max(end, it.off+it.prof.Duration)
	}
	return end
}

// chainPreds: Zeilen, nach deren Ankunft Zeile i abfährt (gewöhnlicher Umlauf: die vorige).
func chainPreds(items []chainItem, i int) []int {
	if items[i].parts != nil {
		if i == 0 {
			return nil
		}
		return items[i].preds
	}
	if i == 0 {
		return nil
	}
	return []int{i - 1}
}

// planFluegel wählt je Teil den Zug, mit dem der Umlauf am längsten dauert (wie planForTrains: der
// Plan muss für jeden Zug des Pools passen). trains[j]: die Züge des Teils j.
func planFluegel(g *network.Graph, recs []*store.RouteRecord, s *store.Schedule, trains [][]game.Train) ([]chainItem, error) {
	n := s.NumParts()
	if len(trains) < n {
		trains = append(trains, make([][]game.Train, n-len(trains))...)
	}
	rep := make([]game.Train, n)
	maxLen := make([]float64, n)
	for j := range n {
		if len(trains[j]) == 0 {
			return nil, userErr("%s hat keinen Zug", partName(j))
		}
		rep[j] = trains[j][0]
		for _, t := range trains[j] {
			maxLen[j] = math.Max(maxLen[j], t.Length())
		}
	}
	// Gleise an „Gleis egal“-Halten: mit dem ersten Teil, vor- und nachher entlang seiner Zeilen
	first := s.RowParts(0)[0]
	recs = chooseTracksAlong(g, recs, rep[first], func(i int) int { return prevRow(s, s.RowParts(i)[0], i) },
		func(i int) int { return nextRow(s, s.RowParts(i)[0], i) })
	best, err := planFluegelFor(g, recs, s, rep)
	if err != nil {
		return nil, err
	}
	for j := range n {
		seen := map[string]bool{fmt.Sprint(rep[j].IDs()): true}
		for _, t := range trains[j] {
			key := fmt.Sprint(t.IDs())
			if seen[key] {
				continue
			}
			seen[key] = true
			try := slices.Clone(rep)
			try[j] = t
			items, err := planFluegelFor(g, recs, s, try)
			if err != nil {
				return nil, fmt.Errorf("%s, %s: %w", partName(j), strings.Join(t.IDs(), "+"), err)
			}
			if partCycles(s, items)[j] > partCycles(s, best)[j] {
				best, rep = items, try
			}
		}
	}
	// Belegung mit der größten Länge je Teil
	for i := range best {
		l := 0.0
		for _, j := range best[i].parts {
			l += maxLen[j]
		}
		best[i].length = l
	}
	return best, nil
}

// joinWaits: Wartet eine Zeile (Spielzeit now, geplante Abfahrt planned) noch? latest: ab wann die
// anwesenden Teile ohne Abkürzung bereit sind – ein Teil, der bis joinLate zu spät kam, kuppelt schneller,
// aber nur, um die geplante Abfahrt zu halten. Fehlt ein Teil (missing), warten die anderen fluegelWait ab
// der geplanten Abfahrt bzw., ist die ganze Taktfahrt verspätet, ab ihrer eigenen Bereitschaft – außer
// der fehlende ist schon ohne sie weg (gone).
func joinWaits(now, planned, latest float64, missing, gone bool) bool {
	if !missing {
		return now < latest && now < planned
	}
	return !gone && now < math.Max(planned, latest)+fluegelWait
}

// runFluegel: Taktabfahrt und Weiterfahrt eines Flügelzug-Umlaufs (im Takt des Servers, unter bookMu).
func (e *economy) runFluegel(ctx context.Context, g *network.Graph, p *store.Player, s *store.Schedule, items []chainItem,
	resOf []*store.Reservation, vByID map[int]*store.Vehicle, nowGame float64) error {
	ready := func(v *store.Vehicle) bool {
		return v != nil && v.Location != nil && !v.Broken && (v.RepairUntil == nil || v.RepairUntil.Before(time.Now()))
	}
	startPlace := func(i int) string { return g.PlaceOf(g.NodeAt(items[i].route, 0)) }
	// readyAt: Spielzeit, ab der der Teil nach seiner Ankunft für Zeile i gewendet, geflügelt bzw. vereinigt
	// hat (unbekannte Ankunft: sofort).
	readyAt := func(v *store.Vehicle, part, i int) float64 {
		start, _ := s.HoldsFor(i)
		sec := items[i].wait[part] + start
		if i == 0 {
			sec = items[0].wait[part]
		}
		if sec <= 0 {
			return math.Inf(-1)
		}
		at, ok, err := store.LastArrival(ctx, e.pool, v.ID)
		if err != nil || !ok {
			return math.Inf(-1)
		}
		return nowGame - time.Since(at).Seconds()*game.GameSpeed + sec
	}
	turned := func(v *store.Vehicle, part, i int) bool { return readyAt(v, part, i) <= nowGame }
	// send: die Teile (svs) fahren Zeile i gekuppelt; slot: bei der Taktabfahrt die neue Taktfahrt.
	send := func(svs []store.ScheduleVehicle, i int, label string, res *store.Reservation, slot *int64) bool {
		lead := vByID[svs[0].VehicleID]
		var attach []int
		names := []string{lead.Name}
		for _, sv := range svs[1:] {
			attach = append(attach, sv.VehicleID)
			names = append(names, vByID[sv.VehicleID].Name)
		}
		if slot == nil {
			slot = svs[0].Slot
		}
		var own *slotRef
		if slot != nil {
			own = &slotRef{s.ID, *slot}
		}
		fixed := items[i].route
		var parts []int // Zugteile dieser Fahrt: Fahrgäste nur für deren Weiterfahrten
		for _, sv := range svs {
			parts = append(parts, sv.Part)
		}
		run, err := dispatchRun(ctx, e.pool, e.cache, p, lead.ID, items[i].rec.ID, attach, 0, &fixed, res, own, nil,
			paxAhead(g, s, items, i, parts))
		if err != nil {
			logOnce(ctx, e.pool, s.ID, lead.ID, fmt.Sprintf("%s: %s – %v", label, strings.Join(names, " + "), err))
			return false
		}
		for _, sv := range svs {
			clearErr(s.ID, sv.VehicleID)
			_ = store.SetNextIndex(ctx, e.pool, s.ID, sv.VehicleID, nextRow(s, sv.Part, i))
			if slot != nil {
				_ = store.SetVehicleSlot(ctx, e.pool, s.ID, sv.VehicleID, slot)
			}
		}
		_ = store.LogSchedule(ctx, e.pool, s.ID, fmt.Sprintf("%s: %s fährt „%s“ (Gebühr %s)", label, strings.Join(names, " + "),
			items[i].rec.Name, money(run.Fee)), true)
		return true
	}

	// 1. Weiterfahrt (Zeilen ab der zweiten): je Zeile und Taktfahrt die Teile sammeln, die bereitstehen.
	// Steht ein Zug nicht am Start seiner nächsten Zeile (Umlauf geändert, Zug umgesetzt), nimmt er die
	// Zeile seines Teils, die dort beginnt.
	type groupKey struct {
		row  int
		slot int64
	}
	groups := map[groupKey][]store.ScheduleVehicle{}
	readyOf := map[int]float64{} // je Zug: ab wann er mit vollem Wenden/Vereinigen bereit ist
	for k, sv := range s.Vehicles {
		v := vByID[sv.VehicleID]
		if !ready(v) {
			continue
		}
		here := placeOf(g, *v.Location)
		rows := partRows(s, sv.Part)
		next := sv.NextIndex
		if !slices.Contains(rows, next) || !atPlace(g, *v.Location, startPlace(next)) {
			found := -1
			for _, i := range rows { // Zuglauf genau hier vor einem über kurze Verbindungsfahrt
				if found < 0 && startPlace(i) == here {
					found = i
				}
			}
			for _, i := range rows {
				if found < 0 && atPlace(g, *v.Location, startPlace(i)) {
					found = i
				}
			}
			if found < 0 {
				logOnce(ctx, e.pool, s.ID, sv.VehicleID, fmt.Sprintf("%s (%s) steht in %s – dort beginnt kein Zuglauf dieses Teils",
					v.Name, partName(sv.Part), v.LocationName))
				continue
			}
			if found != next {
				_ = store.SetNextIndex(ctx, e.pool, s.ID, v.ID, found)
				s.Vehicles[k].NextIndex = found
				next = found
			}
		}
		if next == 0 || sv.Slot == nil {
			continue
		}
		// Vereinigen: Ein verspäteter Teil kuppelt bis zu joinLate schneller (mindestens joinSeconds-joinLate)
		at := readyAt(v, sv.Part, next)
		slack := 0.0
		if couplingTime(s, next) == joinSeconds {
			slack = joinLate
		}
		if at-slack > nowGame {
			continue
		}
		readyOf[sv.VehicleID] = at
		// Taktfahrt der Zeile: beim Vereinigen über Taktfahrten die frühere, mit der der Teil weiterfährt
		key := groupKey{next, rowSlot(items, next, sv.Part, *sv.Slot)}
		groups[key] = append(groups[key], s.Vehicles[k])
	}
	keys := make([]groupKey, 0, len(groups))
	for k := range groups {
		keys = append(keys, k)
	}
	slices.SortFunc(keys, func(a, b groupKey) int {
		if a.slot != b.slot {
			return int(a.slot - b.slot)
		}
		return a.row - b.row
	})
	for _, key := range keys {
		i := key.row
		var svs []store.ScheduleVehicle
		var missing []string
		for _, j := range s.RowParts(i) {
			k := slices.IndexFunc(groups[key], func(sv store.ScheduleVehicle) bool { return sv.Part == j })
			if k < 0 {
				missing = append(missing, partName(j))
				continue
			}
			svs = append(svs, groups[key][k])
		}
		if len(svs) == 0 {
			continue
		}
		slot := key.slot
		res := reservationFor(resOf, &slot, i)
		planned := float64(slot*int64(s.IntervalMin)+int64(s.OffsetMin))*60 + items[i].off
		if res != nil {
			if nowGame < res.Dep {
				continue // Takttrasse beginnt später
			}
			planned = res.Dep
		}
		// Bereit ab: alle da, ohne Abkürzung beim Kuppeln
		latest := math.Inf(-1)
		for _, sv := range svs {
			latest = math.Max(latest, readyOf[sv.VehicleID])
		}
		gone := true // fehlende Teile dieser Taktfahrt schon abgefahren
		if len(missing) > 0 {
			for _, j := range s.RowParts(i) {
				if slices.ContainsFunc(svs, func(sv store.ScheduleVehicle) bool { return sv.Part == j }) {
					continue
				}
				if !slices.ContainsFunc(s.Vehicles, func(sv store.ScheduleVehicle) bool {
					return sv.Part == j && sv.Slot != nil && *sv.Slot == slot && sv.NextIndex != i
				}) {
					gone = false
				}
			}
		}
		if joinWaits(nowGame, planned, latest, len(missing) > 0, gone) {
			continue
		}
		if res != nil && nowGame > res.Dep+reserveTolerance {
			_ = store.SetReservationStatus(ctx, e.pool, res.ID, "expired", nil)
			_ = store.LogSchedule(ctx, e.pool, s.ID, fmt.Sprintf("Takttrasse „%s“ verfallen – Zug zu spät", res.RouteName), false)
			res = nil
		}
		label := "Weiterfahrt"
		if len(missing) > 0 && gone {
			label = fmt.Sprintf("Weiterfahrt ohne %s (nicht vereinigt – schon allein abgefahren)", strings.Join(missing, ", "))
		} else if len(missing) > 0 {
			label = fmt.Sprintf("Weiterfahrt ohne %s (nicht vereinigt – länger als %.0f min Wartezeit)", strings.Join(missing, ", "), fluegelWait/60)
		}
		send(svs, i, label, res, &slot) // alle Teile gehören jetzt zu dieser Taktfahrt
	}

	// 2. Taktabfahrt: alle Teile gekuppelt auf der ersten Zeile – fehlt einer, fahren die anderen allein.
	slot := currentSlot(s, nowGame)
	if s.LastSlot != nil && slot <= *s.LastSlot {
		return nil
	}
	res := reservationFor(resOf, &slot, 0)
	if res != nil && nowGame < res.Dep {
		return nil
	}
	if err := store.SetScheduleSlot(ctx, e.pool, s.ID, slot); err != nil {
		return err
	}
	t := float64(slot*int64(s.IntervalMin)+int64(s.OffsetMin)) * 60
	label := gameClock(t)
	if !game.Operates(s.HourFrom, s.HourTo, s.Days, t) {
		return nil
	}
	var svs []store.ScheduleVehicle
	var missing []string
	for _, j := range s.RowParts(0) {
		k := slices.IndexFunc(s.Vehicles, func(sv store.ScheduleVehicle) bool {
			v := vByID[sv.VehicleID]
			return sv.Part == j && sv.NextIndex == 0 && ready(v) && atPlace(g, *v.Location, startPlace(0)) && turned(v, j, 0)
		})
		if k < 0 {
			missing = append(missing, partName(j))
			continue
		}
		svs = append(svs, s.Vehicles[k])
	}
	if len(missing) > 0 && len(svs) > 0 {
		label += fmt.Sprintf(" ohne %s (kein Zug bereit)", strings.Join(missing, ", "))
	}
	if len(svs) == 0 || !send(svs, 0, label, res, &slot) {
		_ = store.ExpireSlot(ctx, e.pool, s.ID, slot)
		_ = store.LogSchedule(ctx, e.pool, s.ID, label+": ausgefallen – kein Zug bereit in "+items[0].rec.Halts[0].Name, false)
	}
	return nil
}
