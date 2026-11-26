package network

// Link sucht eine kurze Verbindungsfahrt vom Ende des Schritts from bis zum Beginn des Schritts
// to, höchstens maxLen Meter. Ohne turn geht es nur vorwärts (z. B. durch eine Wendeschleife);
// mit turn darf der Zug einmal wenden, wo der Graph es erlaubt – am Endpunkt selbst (dann ist der
// erste Schritt from rückwärts) oder unterwegs, z. B. am Ende eines Abstellgleises.
// Geliefert werden die Schritte dazwischen (leer: to schließt direkt an bzw. – nur mit turn –
// to ist from rückwärts).
func (g *Graph) Link(from, to Step, turn bool, maxLen float64) ([]Step, bool) {
	type state struct {
		step   Step
		turned bool
	}
	next := func(s Step, turned bool) []state {
		var out []state
		for _, n := range g.Continuations(s) {
			out = append(out, state{n, turned})
		}
		if turn && !turned && g.CanReverse(g.Exit(s)) {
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
