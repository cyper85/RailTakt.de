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
	return g.haltVariants(r, pos)
}

// reversesAt: Wendet der Zuglauf an Position pos (Schritt pos fährt denselben Pfad zurück)?
func reversesAt(r Route, pos int) bool {
	return pos > 0 && pos < len(r.Steps) && r.Steps[pos].Path == r.Steps[pos-1].Path && r.Steps[pos].Dir == -r.Steps[pos-1].Dir
}

// haltVariants: der Zuglauf über jedes Bahnsteiggleis derselben Station im Bereich des Halts an
// Position pos – gleiche Einfahrt, gleiche Ausfahrt. Gewendet wird am anderen Gleis nur, wenn der
// Zuglauf auch am geplanten Gleis wendet (ein Gleiswechsel macht aus einer Durchfahrt keine Wende).
func (g *Graph) haltVariants(r Route, pos int) []TrackVariant {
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
		nr := r.remap(append(slices.Clone(head), tail()...), func(h int) int {
			switch {
			case h == pos:
				return haltPos
			case h < pos:
				return h
			}
			return h + delta
		})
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
	turn := reversesAt(r, pos)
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
		arrival := legA[len(legA)-1]
		deps := g.Continuations(arrival)
		if turn {
			deps = nil
			if g.CanReverse(t) {
				deps = []Step{{Path: arrival.Path, Dir: -arrival.Dir}}
			}
		}
		for exit, legB := range g.ZoneExits(z, deps) {
			if exit == r.Steps[exitStep] {
				build(t, append(head, legB...), haltPos)
			}
		}
	}
	return out
}

// SwitchPos: Stelle eines Zuglaufs, an der der Betrieb bei einem Konflikt das Gleis wechseln darf.
type SwitchPos struct {
	Pos   int  // Halt bzw. Einfahrt in den Bereich (Durchfahrt)
	Halt  bool // Halt (sonst Durchfahrt)
	Fixed bool // festes Gleis bzw. fester Weg – Wechsel nur bei deutlichem Gewinn
}

// SwitchPositions: alle Stellen, an denen das Gleis wechseln darf, vom Ziel her (absteigend):
//   - Halte mit „Gleis egal“ (frei) und Durchfahrten mit „Gleis egal“ (frei);
//   - der einzige Halt eines Bereichs mit festem Gleis (kein Betriebshalt);
//   - Durchfahrten ohne Halt auf festem Weg.
//
// Nie der Start (dort fährt der Zug, wo er steht). Feste Stellen nur, wenn der Zug im Bereich nicht
// rangiert (Wende außer am Halt selbst) – ein selbst gewählter Rangierweg bleibt, wie er ist.
func (g *Graph) SwitchPositions(r Route) []SwitchPos {
	var out []SwitchPos
	for _, zp := range g.zonePasses(r) {
		if zp.startHere {
			continue
		}
		end := zp.to
		var halts []int
		for _, h := range r.Halts {
			if h >= zp.from && h <= end {
				halts = append(halts, h)
			}
		}
		shunts := false // Wende im Bereich außer am Halt
		for k := zp.from + 1; k < end; k++ {
			if reversesAt(r, k) && !slices.Contains(halts, k) {
				shunts = true
			}
		}
		if len(halts) == 0 {
			if zp.exitStep < 0 {
				continue
			}
			if slices.Contains(r.AnyPass, zp.from) {
				out = append(out, SwitchPos{Pos: zp.from})
			} else if !shunts {
				out = append(out, SwitchPos{Pos: zp.from, Fixed: true})
			}
			continue
		}
		for _, h := range halts {
			switch {
			case h == 0:
			case slices.Contains(r.AnyTrack, h):
				out = append(out, SwitchPos{Pos: h, Halt: true})
			case len(halts) == 1 && !shunts && !slices.Contains(r.OpHalts, h):
				out = append(out, SwitchPos{Pos: h, Halt: true, Fixed: true})
			}
		}
	}
	slices.SortFunc(out, func(a, b SwitchPos) int { return b.Pos - a.Pos })
	return out
}

// SwitchVariants: die Varianten an einer Stelle aus SwitchPositions, die geplante zuerst.
func (g *Graph) SwitchVariants(r Route, sp SwitchPos) []TrackVariant {
	if len(r.Steps) == 0 {
		return nil
	}
	if sp.Halt {
		return g.haltVariants(r, sp.Pos)
	}
	return g.passVariants(r, sp.Pos)
}

// TrackChanges: An welchen Halten mit festem Gleis fährt der Zuglauf r über ein anderes Gleis als
// geplant (Index in Halts; Abzug „Gleiswechsel“)? Dazu die Zahl der Halte, die zählen (ohne Start und
// Betriebshalte).
func (g *Graph) TrackChanges(planned, r Route) (changed []int, halts int) {
	if len(planned.Halts) != len(r.Halts) || len(planned.Steps) == 0 || len(r.Steps) == 0 {
		return nil, 0
	}
	for i, h := range planned.Halts {
		if i == 0 || slices.Contains(planned.OpHalts, h) {
			continue
		}
		halts++
		if !slices.Contains(planned.AnyTrack, h) && g.NodeAt(planned, h) != g.NodeAt(r, r.Halts[i]) {
			changed = append(changed, i)
		}
	}
	return changed, halts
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
		steps := append(append(slices.Clone(r.Steps[:pos]), alt...), r.Steps[zp.exitStep+1:]...)
		nr := r.remap(steps, func(h int) int {
			if h > pos {
				return h + delta
			}
			return h
		})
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
