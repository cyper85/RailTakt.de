package network

import (
	"container/heap"
	"slices"
)

// Wegsuche innerhalb einer Zone (Dijkstra über Schritte = Pfad + Richtung).
//
// Ein Zustand ist ein Schritt; von ihm aus geht es über die erlaubten Übergänge
// weiter. Richtungswechsel gibt es in der Suche nicht – gewendet wird nur am Halt,
// und den behandelt der Aufrufer, indem er die gewendete Richtung als Start übergibt.

// serviceFactor: Abstell-/Rangiergleise nur nutzen, wenn es nicht anders geht.
func (g *Graph) cost(s Step) float64 {
	p := g.Paths[s.Path]
	switch p.Service {
	case "", "crossover":
		return p.Length
	}
	return p.Length * 3
}

// Internal: Liegt der Pfad des Schritts innerhalb der Zone?
func (z *Zone) Internal(s Step) bool { return z.Paths[s.Path] }

// IsExit: Verlässt dieser Schritt die Zone (Pfad außerhalb, Start an einem Zonenknoten)?
func (g *Graph) IsExit(z *Zone, s Step) bool { return !z.Paths[s.Path] && z.Nodes[g.Entry(s)] }

// ZoneExits liefert für jede erreichbare Ausfahrt den kürzesten Weg (inklusive des
// Ausfahrtsschritts selbst) ab den Startschritten.
func (g *Graph) ZoneExits(z *Zone, starts []Step) map[Step][]Step {
	return g.zoneSearch(z, starts, func(s Step) (goal, expand bool) {
		if g.IsExit(z, s) {
			return true, false
		}
		return false, z.Internal(s)
	})
}

// ZoneHalts liefert für jede erreichbare Halteposition in der Zone den kürzesten Weg
// dorthin (Schlüssel: Knoten der Halteposition, Wert: Schritte bis einschließlich Ankunft).
func (g *Graph) ZoneHalts(z *Zone, starts []Step) map[int64][]Step {
	byStep := g.zoneSearch(z, starts, func(s Step) (goal, expand bool) {
		if !z.Internal(s) {
			return false, false
		}
		// Weiterlaufen, auch wenn wir an einer Halteposition sind – dahinter kann eine
		// weitere liegen (zwei Haltepositionen am selben Bahnsteiggleis).
		return g.StopAt(g.Exit(s)) != nil, true
	})
	out := make(map[int64][]Step)
	for s, path := range byStep {
		node := g.Exit(s)
		if old, ok := out[node]; !ok || g.pathCost(path) < g.pathCost(old) {
			out[node] = path
		}
	}
	return out
}

// DeparturesAfterHalt: Wie kann ein Zug nach dem Halt weiterfahren? Geradeaus oder
// – falls dort erlaubt – gewendet.
func (g *Graph) DeparturesAfterHalt(arrival Step) []Step {
	starts := g.Continuations(arrival)
	if g.CanReverse(g.Exit(arrival)) {
		starts = append(starts, Step{Path: arrival.Path, Dir: -arrival.Dir})
	}
	return starts
}

func (g *Graph) pathCost(steps []Step) float64 {
	total := 0.0
	for _, s := range steps {
		total += g.cost(s)
	}
	return total
}

// zoneSearch ist der eigentliche Dijkstra. classify sagt je Schritt, ob er ein Ziel ist
// und ob von ihm aus weitergesucht wird. Ergebnis: kürzester Weg zu jedem Ziel.
func (g *Graph) zoneSearch(z *Zone, starts []Step, classify func(Step) (goal, expand bool)) map[Step][]Step {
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

	results := make(map[Step][]Step)
	done := make(map[Step]bool)
	for pq.Len() > 0 {
		q := heap.Pop(pq).(queued)
		if done[q.step] {
			continue
		}
		done[q.step] = true
		goal, expand := classify(q.step)
		if goal {
			results[q.step] = backtrack(q.step, prev, isStart)
		}
		if !expand {
			continue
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
	return results
}

func backtrack(s Step, prev map[Step]Step, isStart map[Step]bool) []Step {
	path := []Step{s}
	for !isStart[s] {
		p, ok := prev[s]
		if !ok {
			break
		}
		s = p
		path = append(path, s)
	}
	slices.Reverse(path)
	return path
}

// stepQueue ist eine Prioritätswarteschlange für container/heap.
// Go hat keinen fertigen Heap-Typ, sondern ein Interface (Len/Less/Swap/Push/Pop),
// das man für einen eigenen Slice-Typ implementiert.
type queued struct {
	step Step
	cost float64
}
type stepQueue []queued

func (q stepQueue) Len() int           { return len(q) }
func (q stepQueue) Less(i, j int) bool { return q[i].cost < q[j].cost }
func (q stepQueue) Swap(i, j int)      { q[i], q[j] = q[j], q[i] }
func (q *stepQueue) Push(x any)        { *q = append(*q, x.(queued)) }
func (q *stepQueue) Pop() any {
	old := *q
	x := old[len(old)-1]
	*q = old[:len(old)-1]
	return x
}
