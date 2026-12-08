package network

import "sort"

// Link sucht eine kurze Verbindungsfahrt vom Ende des Schritts from bis zum Beginn des Schritts
// to, höchstens maxLen Meter. Ohne turn geht es nur vorwärts (z. B. durch eine Wendeschleife);
// mit turn darf der Zug einmal wenden, wo der Graph es erlaubt – am Endpunkt selbst (dann ist der
// erste Schritt from rückwärts) oder unterwegs, z. B. am Ende eines Abstellgleises.
// Geliefert werden die Schritte dazwischen (leer: to schließt direkt an bzw. – nur mit turn –
// to ist from rückwärts).
//
// room (Zuglänge, m; 0 = nur an Haltepositionen und Gleisenden wenden): Außerdem darf der Zug am Ende
// eines Kehr- oder Abstellgleises wenden, das an beiden Enden über Weichen angeschlossen ist (Nebengleis:
// service=siding, yard, spur; z. B. das Kehrgleis zwischen den Streckengleisen einer U-Bahn), und an
// jedem Knoten im Bahnhofsbereich – wenn er dabei ganz auf dem Gleisstück davor Platz hat. Auf
// Streckengleisen außerhalb von Bahnhöfen wendet er nie.
func (g *Graph) Link(from, to Step, turn bool, maxLen, room float64) ([]Step, bool) {
	type state struct {
		step   Step
		turned bool
	}
	next := func(s Step, turned bool) []state {
		var out []state
		for _, n := range g.Continuations(s) {
			out = append(out, state{n, turned})
		}
		if turn && !turned && g.canTurnAfter(s, room) {
			out = append(out, state{Step{Path: s.Path, Dir: -s.Dir}, true})
		}
		return out
	}
	dist := map[state]float64{}
	prev := map[state]state{}
	type item struct {
		st   state
		cost float64
	}
	var queue []item
	pop := func() item {
		best := 0
		for i := range queue {
			if queue[i].cost < queue[best].cost {
				best = i
			}
		}
		it := queue[best]
		queue[best] = queue[len(queue)-1]
		queue = queue[:len(queue)-1]
		return it
	}
	path := func(s state) []Step {
		var out []Step
		for {
			out = append(out, s.step)
			p, ok := prev[s]
			if !ok {
				break
			}
			s = p
		}
		for i, j := 0, len(out)-1; i < j; i, j = i+1, j-1 {
			out[i], out[j] = out[j], out[i]
		}
		return out
	}
	for _, f := range next(from, false) {
		if f.step == to {
			return nil, true
		}
		p := g.Paths[f.step.Path]
		if p == nil || p.Length > maxLen {
			continue
		}
		if old, ok := dist[f]; !ok || p.Length < old {
			dist[f] = p.Length
			queue = append(queue, item{f, p.Length})
		}
	}
	for len(queue) > 0 {
		cur := pop()
		if cur.cost > dist[cur.st] {
			continue
		}
		for _, n := range next(cur.st.step, cur.st.turned) {
			if n.step == to {
				return path(cur.st), true
			}
			d := cur.cost + g.Paths[n.step.Path].Length
			if d > maxLen {
				continue
			}
			if old, ok := dist[n]; !ok || d < old {
				dist[n], prev[n] = d, cur.st
				queue = append(queue, item{n, d})
			}
		}
	}
	return nil, false
}

// canTurnAfter: Darf ein Zug der Länge room am Ende des Schritts s die Richtung wechseln (siehe Link)?
func (g *Graph) canTurnAfter(s Step, room float64) bool {
	node := g.Exit(s)
	if g.CanReverse(node) {
		return true
	}
	p := g.Paths[s.Path]
	if room <= 0 || p == nil || p.Length < room {
		return false
	}
	switch p.Service {
	case "siding", "yard", "spur":
		return true
	}
	return g.ZoneOf(node) != nil
}

// NearPlaces: die Orte (PlaceOf), die ein Zug vom Ende des Schritts from aus mit einer kurzen
// Verbindungsfahrt erreicht – höchstens maxLen Meter, höchstens einmal wenden (wie Link; Wenden in
// Kehr- und Abstellgleisen ohne Längenprüfung). Für die Frage „kann hier der nächste Zuglauf
// beginnen?“, wenn Ende und Start zu verschiedenen Haltestellen gehören (z. B. eine Wendeschleife
// zwischen zwei Bahnsteigen). Ob es für einen bestimmten Zug wirklich passt, prüft Link danach.
func (g *Graph) NearPlaces(from Step, maxLen float64) []string {
	type state struct {
		step   Step
		turned bool
	}
	places := map[string]bool{g.PlaceOf(g.Exit(from)): true}
	dist := map[state]float64{}
	queue := []state{{from, false}}
	dist[queue[0]] = 0
	for len(queue) > 0 {
		cur := queue[0]
		queue = queue[1:]
		var next []state
		for _, n := range g.Continuations(cur.step) {
			next = append(next, state{n, cur.turned})
		}
		if !cur.turned && g.canTurnAfter(cur.step, 1) {
			next = append(next, state{Step{Path: cur.step.Path, Dir: -cur.step.Dir}, true})
		}
		for _, n := range next {
			p := g.Paths[n.step.Path]
			if p == nil {
				continue
			}
			d := dist[cur] + p.Length
			if d > maxLen {
				continue
			}
			if old, ok := dist[n]; ok && old <= d {
				continue
			}
			dist[n] = d
			places[g.PlaceOf(g.Exit(n.step))] = true
			queue = append(queue, n)
		}
	}
	out := make([]string, 0, len(places))
	for p := range places {
		out = append(out, p)
	}
	sort.Strings(out)
	return out
}

// NearPlacesAt: wie NearPlaces für einen Zug, der am Knoten node steht – aus welcher Richtung er
// kam, ist unbekannt, also für jede Ankunftsrichtung.
func (g *Graph) NearPlacesAt(node int64, maxLen float64) []string {
	set := map[string]bool{g.PlaceOf(node): true}
	for _, e := range g.nodeEnds[node] {
		dir := 1 // Ende 1 (To) erreicht man vorwärts, Ende 0 (From) rückwärts
		if e.End == 0 {
			dir = -1
		}
		for _, p := range g.NearPlaces(Step{Path: e.Path, Dir: dir}, maxLen) {
			set[p] = true
		}
	}
	out := make([]string, 0, len(set))
	for p := range set {
		out = append(out, p)
	}
	sort.Strings(out)
	return out
}
