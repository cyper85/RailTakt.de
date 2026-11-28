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
		nr := Route{Steps: append(slices.Clone(head), tail()...), Halts: shift(r.Halts), AnyTrack: shift(r.AnyTrack), Holds: r.Holds}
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
