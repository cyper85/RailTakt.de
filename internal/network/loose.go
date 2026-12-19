package network

import (
	"cmp"
	"container/heap"
	"math"
	"slices"
	"trainsimulator/internal/msg"
)

// Ersatz-Nachbau: Lässt sich ein Plan nicht genau nachbauen (z. B. weil sich die Bahnhofsbereiche
// geändert haben), setzt ResolveLoose den Weg aus den gespeicherten Wegpunkten neu zusammen – Halte,
// gewählte Weichenrichtungen, Ausfahrten, Wendepunkte und Betriebshalte, in Fahrtreihenfolge. Zwischen
// zwei Wegpunkten nimmt er den kürzesten Weg, ohne Rücksicht auf Bahnhofsbereiche. Die Zahl der Halte
// bleibt dieselbe, damit Fahrpläne und Umläufe weiter passen. Halte sind Pflicht; Weichenrichtungen,
// Ausfahrten und Wendepunkte nur Hinweise auf den Weg: Ist einer nicht mehr erreichbar, lässt der
// Nachbau ihn aus, statt aufzugeben. Das Ergebnis ist ein Vorschlag: Der Aufrufer vergleicht die Länge
// mit dem Plan – ein Umweg fällt dort auf.

// looseLegMinCost / looseLegFactor begrenzen die Suche je Abschnitt: höchstens so viel Weg wie
// das Vielfache der Luftlinie plus ein Sockel – sonst durchsucht ein unerreichbares Ziel das ganze Netz.
const (
	looseLegMinCost = 20000.0
	looseLegFactor  = 4.0
	looseLegMaxSeen = 400000

	// looseStopRadius: Ist die gespeicherte Halteposition verschwunden (in OSM ersetzt oder verschoben),
	// kommen die gleichnamigen Haltepositionen im Umkreis in Frage; welche passt, entscheidet der Weg.
	looseStopRadius = 300.0
)

type looseWaypoint struct {
	kind     string  // halt, op, step, reverse, via
	nodes    []int64 // halt/op/reverse: Zielknoten
	ref      PointRef
	anyTrack bool
	label    any // Name oder Meldung (für Fehlermeldungen)

	// via: gespeicherter Weg durch einen Bahnhofsbereich; fallback = dieselben Angaben als einzelne Wegpunkte
	via       []PointRef
	exit      *PointRef
	haltNodes []int64
	opNodes   []int64
	fallback  []looseWaypoint
}

// ResolveLoose baut den Plan über seine Wegpunkte nach (siehe oben).
func (g *Graph) ResolveLoose(plan Plan) (Route, error) {
	if plan.Version != planVersion || len(plan.Items) < 2 || plan.Items[0].Kind != "halt" {
		return Route{}, msg.New("net.badFormat")
	}
	first := plan.Items[0]
	starts, err := g.looseStopNodes(*first.Halt, first.AnyTrack)
	if err != nil {
		return Route{}, msg.New("net.start", "reason", err)
	}
	wps, err := g.looseWaypoints(plan)
	if err != nil {
		return Route{}, err
	}

	// Mehrere Startgleise (Gleis egal): das mit dem kürzesten Gesamtweg.
	var best Route
	bestLen := math.Inf(1)
	var lastErr error
	for _, s := range starts {
		r, err := g.looseFrom(s, plan.Start, wps)
		if err != nil {
			lastErr = err
			continue
		}
		if first.AnyTrack && g.ZoneOf(s) != nil {
			r.AnyTrack = append([]int{0}, r.AnyTrack...)
		}
		if l := g.Length(r); l < bestLen {
			best, bestLen = r, l
		}
	}
	if bestLen == math.Inf(1) {
		return Route{}, lastErr
	}
	if err := g.Validate(best); err != nil {
		return Route{}, err
	}
	return best, nil
}

// PlanStart: Halteposition, an der der Plan beginnt, im aktuellen Netz – damit ein Zuglauf, den kein
// Nachbau mehr findet, im Planer von dort neu angelegt werden kann.
func (g *Graph) PlanStart(plan Plan) (int64, bool) {
	if plan.Version != planVersion || len(plan.Items) == 0 || plan.Items[0].Kind != "halt" || plan.Items[0].Halt == nil {
		return 0, false
	}
	nodes, err := g.looseStopNodes(*plan.Items[0].Halt, true)
	if err != nil {
		return 0, false
	}
	return nodes[0], true
}

// looseWaypoints zerlegt den Plan (ohne Start) in Wegpunkte.
func (g *Graph) looseWaypoints(plan Plan) ([]looseWaypoint, error) {
	var out []looseWaypoint
	for _, it := range plan.Items[1:] {
		switch it.Kind {
		case "halt":
			nodes, err := g.looseStopNodes(*it.Halt, it.AnyTrack)
			if err != nil {
				return nil, err
			}
			out = append(out, looseWaypoint{kind: "halt", nodes: nodes, anyTrack: it.AnyTrack, label: it.Halt.Name})
		case "switch":
			if it.Next == nil {
				return nil, msg.New("net.switchNoDir")
			}
			out = append(out, looseWaypoint{kind: "step", ref: *it.Next, label: msg.New("net.wp.switch")})
		case "reverse":
			if it.Node == nil {
				return nil, msg.New("net.reverseNoNode")
			}
			out = append(out, looseWaypoint{kind: "reverse", nodes: g.nodesNear(*it.Node), label: msg.New("net.wp.reverse")})
		case "zone":
			var wps []looseWaypoint
			label := msg.New("net.wp.exit")
			if it.Zone != "" {
				label = msg.New("net.wp.exitZone", "zone", it.Zone)
			}
			via := looseWaypoint{kind: "via", via: it.Via, exit: it.Exit, anyTrack: it.AnyTrack, label: label}
			if it.OpHalt != nil {
				via.opNodes = g.nodesNear(*it.OpHalt)
				wps = append(wps, looseWaypoint{kind: "op", nodes: via.opNodes, label: msg.New("net.wp.opHalt", "name", OpHaltName(it.Zone))})
			}
			if it.Halt != nil {
				nodes, err := g.looseStopNodes(*it.Halt, it.AnyTrack)
				if err != nil {
					return nil, err
				}
				via.haltNodes = nodes
				wps = append(wps, looseWaypoint{kind: "halt", nodes: nodes, anyTrack: it.AnyTrack, label: it.Halt.Name})
			}
			if it.Exit != nil {
				wps = append(wps, looseWaypoint{kind: "step", ref: *it.Exit, label: label})
			}
			if len(it.Via) > 0 {
				via.fallback = wps
				wps = []looseWaypoint{via}
			}
			out = append(out, wps...)
		default:
			return nil, msg.New("net.unknownItem", "kind", it.Kind)
		}
	}
	if len(out) == 0 {
		return nil, msg.New("net.noEnd")
	}
	if l := out[len(out)-1]; l.kind != "halt" && (l.kind != "via" || l.haltNodes == nil || l.exit != nil) {
		return nil, msg.New("net.endNotHalt")
	}
	return out, nil
}

// looseStopNodes: Haltepositionen zu einem Halt – bei „Gleis egal“ alle gleichnamigen in der Nähe, ebenso,
// wenn die gespeicherte nicht mehr da ist (looseStopRadius).
func (g *Graph) looseStopNodes(h HaltRef, anyTrack bool) ([]int64, error) {
	var out []int64
	node, found := g.findStop(h)
	if found {
		out = append(out, node)
	}
	if !found && h.Name != "" {
		for _, s := range g.Stops {
			if s.Name == h.Name && dist(s.Lon, s.Lat, h.Lon, h.Lat) <= looseStopRadius {
				out = append(out, s.Node)
			}
		}
	}
	if anyTrack {
		station := g.haltStation(h)
		for _, s := range g.Stops {
			if (s.Name == h.Name && h.Name != "" || station != 0 && s.Station == station) &&
				!slices.Contains(out, s.Node) && dist(s.Lon, s.Lat, h.Lon, h.Lat) <= 1000 {
				out = append(out, s.Node)
			}
		}
	}
	if len(out) == 0 {
		return nil, msg.New("net.haltTrackGone", "name", h.Name, "track", h.TrackRef)
	}
	return out, nil
}

// passesPoint: Fährt der Schritt über den Gleispunkt (nicht an seinem Anfang)?
func (g *Graph) passesPoint(s Step, ref PointRef) bool {
	p := g.Paths[s.Path]
	if p == nil || len(p.NodeIDs) < 2 {
		return false
	}
	from, to := 1, len(p.NodeIDs) // ohne den Anfang in Fahrtrichtung
	if s.Dir < 0 {
		from, to = 0, len(p.NodeIDs)-1
	}
	for i := from; i < to; i++ {
		if ref.ID != 0 && p.NodeIDs[i] > 0 {
			if p.NodeIDs[i] == ref.ID {
				return true
			}
			continue
		}
		if dist(p.Coords[i][0], p.Coords[i][1], ref.Lon, ref.Lat) <= pointMatchRadius {
			return true
		}
	}
	return false
}

// nodesNear: Knoten zu einer Referenz (über die OSM-ID, sonst in der Nähe der Koordinate).
func (g *Graph) nodesNear(ref PointRef) []int64 {
	if ref.ID != 0 {
		if _, ok := g.Nodes[ref.ID]; ok {
			return []int64{ref.ID}
		}
	}
	var out []int64
	for id, n := range g.Nodes {
		if math.Abs(n.Lat-ref.Lat) > stopBoxDeg || math.Abs(n.Lon-ref.Lon) > stopBoxDeg {
			continue
		}
		if dist(n.Lon, n.Lat, ref.Lon, ref.Lat) <= nodeMatchRadius {
			out = append(out, id)
		}
	}
	return out
}

// looseState: der bisher gebaute Weg und wie es weitergeht.
type looseState struct {
	r        Route
	opts     []Step // mögliche nächste Schritte
	last     Step
	prevStep bool // letzter Wegpunkt war ein Schritt (Weiche, Ausfahrt)
	here     *Node
}

func (st *looseState) clone() looseState {
	c := *st
	c.r = Route{Steps: slices.Clone(st.r.Steps), Halts: slices.Clone(st.r.Halts),
		AnyTrack: slices.Clone(st.r.AnyTrack), OpHalts: slices.Clone(st.r.OpHalts)}
	return c
}

func (g *Graph) looseFrom(start int64, dir *PointRef, wps []looseWaypoint) (Route, error) {
	st := &looseState{r: Route{Halts: []int{0}}, opts: g.Departures(start), here: g.Nodes[start]}
	if dir != nil {
		if s, ok := g.matchStep(st.opts, *dir); ok {
			st.opts = []Step{s} // Abfahrtsrichtung wie geplant, sofern noch vorhanden
		}
	}
	if err := g.looseSeq(st, wps); err != nil {
		return Route{}, err
	}
	return st.r, nil
}

// looseSeq hängt die Wege zu allen Wegpunkten an. Bei mehreren möglichen Haltepositionen (Gleis egal)
// entscheidet auch der Weg zum nächsten Wegpunkt: Vom nächstgelegenen Bahnsteig ist die Ausfahrt
// womöglich gar nicht erreichbar.
func (g *Graph) looseSeq(st *looseState, wps []looseWaypoint) error {
	for i, wp := range wps {
		if wp.kind != "halt" || len(wp.nodes) < 2 || i+1 == len(wps) {
			if err := g.looseHint(st, wp); err != nil {
				return err
			}
			continue
		}
		// Bahnsteige, von denen der nächste Wegpunkt erreichbar ist, zuerst; ist er ein Hinweis und von
		// keinem erreichbar, der mit dem kürzesten Weg bis hier (looseHint lässt ihn dann aus).
		var best, bestNoHint *looseState
		bestLen, bestNoHintLen := math.Inf(1), math.Inf(1)
		var firstErr error
		for _, n := range wp.nodes {
			one := wp
			one.nodes = []int64{n}
			cand := st.clone()
			if err := g.looseNext(&cand, one); err != nil {
				firstErr = cmp.Or(firstErr, err)
				continue
			}
			ahead := cand.clone()
			if err := g.looseNext(&ahead, wps[i+1]); err != nil {
				firstErr = cmp.Or(firstErr, err)
				if l := g.Length(cand.r); wps[i+1].hint() && l < bestNoHintLen {
					bestNoHint, bestNoHintLen = &cand, l
				}
				continue
			}
			if l := g.Length(ahead.r); l < bestLen {
				best, bestLen = &cand, l
			}
		}
		best = cmp.Or(best, bestNoHint)
		if best == nil {
			return firstErr
		}
		*st = *best
	}
	return nil
}

// hint: Wegpunkt, der nur den Weg beschreibt (Weichenrichtung, Ausfahrt, Wendepunkt) – kein Halt.
func (wp looseWaypoint) hint() bool { return wp.kind == "step" || wp.kind == "reverse" }

// looseHint: wie looseNext, lässt aber einen unerreichbaren Hinweis aus (Bahnhofsbereiche und Gleise
// ändern sich beim Neuimport; der Weg zum nächsten Halt findet sich dann ohne ihn).
func (g *Graph) looseHint(st *looseState, wp looseWaypoint) error {
	if !wp.hint() {
		return g.looseNext(st, wp)
	}
	saved := st.clone()
	if err := g.looseNext(st, wp); err != nil {
		*st = saved
	}
	return nil
}

// looseNext hängt den Weg bis zum Wegpunkt wp an.
func (g *Graph) looseNext(st *looseState, wp looseWaypoint) error {
	if wp.kind == "via" {
		saved := st.clone()
		if g.looseVia(st, wp) {
			return nil
		}
		*st = saved // gespeicherter Weg durch den Bereich geht nicht mehr: einzeln über Halt und Ausfahrt
		return g.looseSeq(st, wp.fallback)
	}

	var goal func(Step) bool
	var tLon, tLat float64
	switch wp.kind {
	case "step":
		// Der Punkt muss nicht mehr am Anfang eines Gleisstücks liegen: Verschieben sich beim Neuimport
		// Bereichsgrenzen, endet dort womöglich kein Gleisstück mehr (Norddeich, Dez. 2026).
		goal = func(s Step) bool { return g.pointMatches(wp.ref, g.firstPoint(s)) || g.passesPoint(s, wp.ref) }
		tLon, tLat = wp.ref.Lon, wp.ref.Lat
	default:
		goal = func(s Step) bool { return slices.Contains(wp.nodes, g.Exit(s)) }
		if len(wp.nodes) == 0 {
			return msg.New("net.wpGone", "wp", wp.label)
		}
		n := g.Nodes[wp.nodes[0]]
		tLon, tLat = n.Lon, n.Lat
	}
	// Schon erreicht (z. B. Halt direkt am Ende des Ausfahrtsschritts)? Dann kein neuer Abschnitt.
	if !(st.prevStep && goal(st.last)) {
		limit := max(looseLegMinCost, looseLegFactor*dist(st.here.Lon, st.here.Lat, tLon, tLat))
		leg := g.looseSearch(st.opts, goal, limit)
		if leg == nil {
			return msg.New("net.wpNoWay", "wp", wp.label)
		}
		st.r.Steps = append(st.r.Steps, leg...)
		st.last = leg[len(leg)-1]
	}
	st.prevStep = wp.kind == "step"
	pos := len(st.r.Steps)
	node := g.Exit(st.last)
	st.here = g.Nodes[node]
	switch wp.kind {
	case "halt":
		st.r.Halts = append(st.r.Halts, pos)
		if wp.anyTrack && g.ZoneOf(node) != nil {
			st.r.AnyTrack = append(st.r.AnyTrack, pos)
		}
		st.opts = g.DeparturesAfterHalt(st.last)
	case "op":
		st.r.Halts = append(st.r.Halts, pos)
		st.r.OpHalts = append(st.r.OpHalts, pos)
		st.opts = g.Continuations(st.last)
	case "reverse":
		if !g.CanShunt(node) {
			return msg.New("net.wpNoReverse", "wp", wp.label)
		}
		st.opts = []Step{{Path: st.last.Path, Dir: -st.last.Dir}}
	default:
		st.opts = g.Continuations(st.last)
	}
	return nil
}

// looseVia folgt dem gespeicherten Weg durch einen Bahnhofsbereich (Item.Via) – samt Rangierwenden wie
// zoneByVia – bis zur Ausfahrt; Halt und Betriebshalt müssen auf diesem Weg liegen. false: geht nicht mehr.
func (g *Graph) looseVia(st *looseState, wp looseWaypoint) bool {
	if err := g.looseNext(st, looseWaypoint{kind: "step", ref: wp.via[0], label: wp.label}); err != nil {
		return false
	}
	from := len(st.r.Steps) - 1 // Index des ersten Schritts im Bereich
	refs := slices.Clone(wp.via[1:])
	if wp.exit != nil {
		refs = append(refs, *wp.exit)
	}
	for _, ref := range refs {
		opts := g.Continuations(st.last)
		if g.CanShunt(g.Exit(st.last)) {
			opts = append(opts, Step{Path: st.last.Path, Dir: -st.last.Dir})
		}
		s, ok := g.matchStep(opts, ref)
		if !ok {
			return false
		}
		st.r.Steps = append(st.r.Steps, s)
		st.last = s
	}
	steps := st.r.Steps[from:]
	find := func(nodes []int64, n int) int {
		for i, s := range steps[:n] {
			if slices.Contains(nodes, g.Exit(s)) {
				return from + i + 1
			}
		}
		return -1
	}
	var halts []int
	haltPos := -1
	if wp.haltNodes != nil {
		if haltPos = find(wp.haltNodes, len(steps)); haltPos < 0 {
			return false
		}
		halts = append(halts, haltPos)
	}
	if wp.opNodes != nil {
		opPos := find(wp.opNodes, len(steps)-1) // nicht am Ausfahrtsschritt
		if opPos < 0 || opPos == haltPos {
			return false
		}
		halts = append(halts, opPos)
		st.r.OpHalts = append(st.r.OpHalts, opPos)
	}
	slices.Sort(halts)
	st.r.Halts = append(st.r.Halts, halts...)
	if haltPos >= 0 && wp.anyTrack && g.ZoneOf(g.Exit(st.r.Steps[haltPos-1])) != nil {
		st.r.AnyTrack = append(st.r.AnyTrack, haltPos)
	}
	st.prevStep = wp.exit != nil
	st.here = g.Nodes[g.Exit(st.last)]
	st.opts = g.Continuations(st.last)
	return true
}

// looseSearch: kürzester Weg (Dijkstra über Schritte) von den Startschritten bis zum ersten Schritt,
// der goal erfüllt – einschließlich der Startschritte selbst. nil, wenn innerhalb von limit keiner.
func (g *Graph) looseSearch(starts []Step, goal func(Step) bool, limit float64) []Step {
	dist := make(map[Step]float64)
	prev := make(map[Step]Step)
	isStart := make(map[Step]bool)
	pq := &stepQueue{}
	for _, s := range starts {
		c := g.cost(s)
		if old, ok := dist[s]; !ok || c < old {
			dist[s] = c
			isStart[s] = true
			heap.Push(pq, queued{s, c})
		}
	}
	done := make(map[Step]bool)
	for pq.Len() > 0 && len(done) < looseLegMaxSeen {
		q := heap.Pop(pq).(queued)
		if done[q.step] {
			continue
		}
		done[q.step] = true
		if goal(q.step) {
			return backtrack(q.step, prev, isStart)
		}
		if q.cost > limit {
			return nil
		}
		for _, next := range g.Continuations(q.step) {
			c := q.cost + g.cost(next)
			if old, ok := dist[next]; !ok || c < old {
				dist[next] = c
				prev[next] = q.step
				delete(isStart, next)
				heap.Push(pq, queued{next, c})
			}
		}
	}
	return nil
}
