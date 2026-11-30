package network

import "slices"

// „Beliebiges Gleis“ im Betrieb: Für einen Halt mit freier Gleiswahl liefert TrackVariants den
// Zuglauf über jedes Bahnsteiggleis derselben Station im selben Bahnhofsbereich. Einfahrt und
// Ausfahrt bleiben wie geplant, der Weg dazwischen ist der kürzeste. Welche Variante fährt,
// entscheidet die Abfahrt (Start: wo der Zug steht; sonst: wo die Trasse am freiesten ist).

// TrackVariant ist der Zuglauf über ein bestimmtes Gleis.
type TrackVariant struct {
	Node  int64 // Halteposition (Knoten), die diese Variante anfährt
	Route Route
}

// TrackVariants: alle Varianten für den Halt an Position pos (muss in r.AnyTrack stehen).
// Die geplante Variante ist immer die erste.
func (g *Graph) TrackVariants(r Route, pos int) []TrackVariant {
	if len(r.Steps) > 0 && slices.Contains(r.AnyPass, pos) {
		return g.passVariants(r, pos)
	}
	if len(r.Steps) == 0 || !slices.Contains(r.AnyTrack, pos) {
		return nil
	}
	own := g.NodeAt(r, pos)
	out := []TrackVariant{{Node: own, Route: r}}
	stop := g.StopAt(own)
	if stop == nil {
		return out
	}
	var zp *zonePass
	for _, p := range g.zonePasses(r) {
		if p.from <= pos && pos <= p.to {
			zp = &p
			break
		}
	}
	if zp == nil {
		return out
	}
	z := zp.zone
	var targets []int64
	for _, s := range g.Stops {
		if s.Node != own && z.Nodes[s.Node] && s.Name == stop.Name {
			targets = append(targets, s.Node)
		}
	}
	slices.Sort(targets)
	seen := map[int64]bool{}

	// keep: Teil des Zuglaufs ab dem Schritt nach der Ausfahrt (nil, wenn er in der Zone endet).
	exitStep := zp.exitStep
	tail := func() []Step {
		if exitStep < 0 {
			return nil
		}
		return r.Steps[exitStep+1:]
	}
	// build setzt den neuen Zuglauf zusammen: head (bis einschließlich Ausfahrt bzw. Ende) + Rest.
	// Halte und „beliebiges Gleis“ dahinter verschieben sich um die Längendifferenz.
	build := func(node int64, head []Step, haltPos int) {
		if seen[node] {
			return
		}
		oldHead := len(r.Steps)
		if exitStep >= 0 {
			oldHead = exitStep + 1
		}
		delta := len(head) - oldHead
		shift := func(list []int) []int {
			var res []int
			for _, h := range list {
				switch {
				case h == pos:
					res = append(res, haltPos)
				case h < pos:
					res = append(res, h)
				default:
					res = append(res, h+delta)
				}
			}
			return res
		}
		nr := Route{Steps: append(slices.Clone(head), tail()...), Halts: shift(r.Halts), AnyTrack: shift(r.AnyTrack), AnyPass: shift(r.AnyPass),
			OpHalts: shift(r.OpHalts), Holds: r.Holds}
		if g.Validate(nr) == nil {
			seen[node] = true
			out = append(out, TrackVariant{Node: node, Route: nr})
		}
	}

	if pos == 0 {
		// Start im Bahnhofsbereich: vom anderen Gleis zur selben Ausfahrt.
		if !zp.startHere || exitStep < 0 {
			return out
		}
		for _, t := range targets {
			for exit, path := range g.ZoneExits(z, g.Departures(t)) {
				if exit == r.Steps[exitStep] {
					build(t, path, 0)
				}
			}
		}
		return out
	}

	// Halt nach der Einfahrt: über das andere Gleis, dann zur selben Ausfahrt (oder Ende).
	if zp.from == 0 {
		return out // Start und Halt im selben Bereich – kommt nur bei Pendelfahrten vor
	}
	prefix := r.Steps[:zp.from]
	toHalt := g.ZoneHalts(z, g.Continuations(r.Steps[zp.from-1]))
	for _, t := range targets {
		legA, ok := toHalt[t]
		if !ok {
			continue
		}
		head := append(slices.Clone(prefix), legA...)
		haltPos := len(head)
		if exitStep < 0 {
			build(t, head, haltPos)
			continue
		}
		for exit, legB := range g.ZoneExits(z, g.DeparturesAfterHalt(legA[len(legA)-1])) {
			if exit == r.Steps[exitStep] {
				build(t, append(head, legB...), haltPos)
			}
		}
	}
	return out
}

// passVariants: Durchfahrt mit beliebigem Gleis (Einfahrt an Position pos, in r.AnyPass) – der
// Zuglauf über jedes Gleis des Bereichs zur selben Ausfahrt (Überholgleis, Bahnsteiggleise).
// Die geplante Variante ist die erste.
func (g *Graph) passVariants(r Route, pos int) []TrackVariant {
	out := []TrackVariant{{Route: r}}
	var zp *zonePass
	for _, p := range g.zonePasses(r) {
		if p.from == pos {
			zp = &p
			break
		}
	}
	if zp == nil || zp.exitStep < 0 || pos == 0 {
		return out
	}
	for _, h := range r.OpHalts {
		if h > pos && h <= zp.exitStep {
			return out // Betriebshalt im Bereich: der Weg bleibt der geplante
		}
	}
	planned := r.Steps[pos : zp.exitStep+1]
	maxCost := g.pathCost(planned)*1.6 + 400
	for _, alt := range g.ZoneRoutesTo(zp.zone, g.Continuations(r.Steps[pos-1]), r.Steps[zp.exitStep], maxCost, 6) {
		if slices.Equal(alt, planned) {
			continue
		}
		delta := len(alt) - len(planned)
		shift := func(list []int) []int {
			var res []int
			for _, h := range list {
				if h > pos {
					h += delta
				}
				res = append(res, h)
			}
			return res
		}
		steps := append(append(slices.Clone(r.Steps[:pos]), alt...), r.Steps[zp.exitStep+1:]...)
		nr := Route{Steps: steps, Halts: shift(r.Halts), AnyTrack: shift(r.AnyTrack), AnyPass: shift(r.AnyPass), OpHalts: shift(r.OpHalts), Holds: r.Holds}
		if g.Validate(nr) == nil {
			out = append(out, TrackVariant{Route: nr})
		}
	}
	return out
}

// ZoneRoutesTo: alle sinnvollen Wege durch den Bereich zur Ausfahrt exit (inklusive Ausfahrtsschritt),
// höchstens maxCost lang, jedes Gleis höchstens einmal, ohne bloße Umwege über die Gleise eines
// kürzeren Weges; höchstens limit Wege, der kürzeste zuerst (wie zoneRoutesTo im Frontend).
func (g *Graph) ZoneRoutesTo(z *Zone, starts []Step, exit Step, maxCost float64, limit int) [][]Step {
	var found [][]Step
	var path []Step
	seen := map[Step]bool{}
	budget := 20000
	var dfs func(s Step, cost float64)
	dfs = func(s Step, cost float64) {
		budget--
		if len(found) > limit*3 || budget < 0 || cost > maxCost || seen[s] {
			return
		}
		path = append(path, s)
		seen[s] = true
		if s == exit {
			found = append(found, slices.Clone(path))
		} else if z.Paths[s.Path] {
			for _, n := range g.Continuations(s) {
				dfs(n, cost+g.cost(n))
			}
		}
		path = path[:len(path)-1]
		delete(seen, s)
	}
	for _, s := range starts {
		dfs(s, g.cost(s))
	}
	slices.SortStableFunc(found, func(a, b []Step) int {
		ca, cb := g.pathCost(a), g.pathCost(b)
		switch {
		case ca < cb:
			return -1
		case ca > cb:
			return 1
		}
		return 0
	})
	var out [][]Step
	for _, p := range found {
		ids := map[int]bool{}
		for _, s := range p {
			ids[s.Path] = true
		}
		detour := false
		for _, q := range out {
			all := true
			for _, s := range q {
				if !ids[s.Path] {
					all = false
					break
				}
			}
			if all {
				detour = true
				break
			}
		}
		if !detour {
			out = append(out, p)
			if len(out) == limit {
				break
			}
		}
	}
	return out
}
