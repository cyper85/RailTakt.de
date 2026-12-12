package network

// Blöcke für die Trassenbuchung: Ein Block ist ein Gleisstück zwischen zwei Weichen,
// Kreuzungen oder Gleisenden – Haltepositionen, Spurwechsel o. Ä. unterbrechen ihn nicht.
// Ein Bahnsteiggleis von Weiche zu Weiche ist also ein Block, eine eingleisige Strecke zwischen
// zwei Kreuzungsbahnhöfen ebenso. Weichen und Kreuzungen selbst sind eigene Ressourcen
// (Konfliktpunkte), damit sich dort keine Fahrwege kreuzen.

// BlockRef ordnet einen Pfad seinem Block zu. Sign gibt an, ob die Pfadrichtung der
// Blockrichtung entspricht (+1) oder ihr entgegenläuft (−1).
type BlockRef struct {
	Block  int
	Sign   int
	Offset float64 // Lage des Pfadanfangs (in Blockrichtung) ab Blockanfang, m
}

// IsConflictPoint: Knoten, an dem sich Fahrwege treffen (Weiche, Kreuzung, Kreuzungsweiche).
func IsConflictPoint(kind string) bool {
	return kind == "switch" || kind == "slip" || kind == "crossing"
}

// blockBoundary: An diesen Knoten endet ein Block.
func blockBoundary(kind string) bool {
	return IsConflictPoint(kind) || kind == "end"
}

// BlockOf liefert den Block eines Pfades.
func (g *Graph) BlockOf(path int) BlockRef {
	g.blocksOnce.Do(g.buildBlocks)
	return g.blocks[path]
}

// IsConflictNode: Ist der Knoten ein Konfliktpunkt?
func (g *Graph) IsConflictNode(node int64) bool {
	n := g.Nodes[node]
	return n != nil && IsConflictPoint(n.Kind)
}

func (g *Graph) buildBlocks() {
	g.blocks = make(map[int]BlockRef, len(g.Paths))
	g.blockInfo = make(map[int]BlockInfo)
	members := map[int][]int{}
	defer func() {
		for id, ps := range members {
			g.layoutBlock(id, ps)
		}
	}()
	// Nachbar über einen Knoten, der den Block nicht unterbricht (genau zwei Pfad-Enden)
	next := func(node int64, from End) (End, bool) {
		n := g.Nodes[node]
		if n == nil || blockBoundary(n.Kind) {
			return End{}, false
		}
		ends := g.nodeEnds[node]
		if len(ends) != 2 {
			return End{}, false
		}
		if ends[0] == from {
			return ends[1], true
		}
		return ends[0], true
	}
	id := 0
	for pid := range g.Paths {
		if _, done := g.blocks[pid]; done {
			continue
		}
		id++
		g.blocks[pid] = BlockRef{Block: id, Sign: 1}
		members[id] = append(members[id], pid)
		queue := []int{pid}
		for len(queue) > 0 {
			p := g.Paths[queue[0]]
			queue = queue[1:]
			sign := g.blocks[p.ID].Sign
			for end, node := range [2]int64{p.From, p.To} {
				other, ok := next(node, End{p.ID, end})
				if !ok || other.Path == p.ID {
					continue
				}
				if _, done := g.blocks[other.Path]; done {
					continue
				}
				// Fährt man p vorwärts, verlässt man es am Ende (1) und betritt den Nachbarn an
				// seinem Anfang (0): gleiche Richtung, wenn die Enden verschieden sind.
				s := sign
				if end == other.End {
					s = -sign
				}
				g.blocks[other.Path] = BlockRef{Block: id, Sign: s}
				members[id] = append(members[id], other.Path)
				queue = append(queue, other.Path)
			}
		}
	}
}

// BlockInfo beschreibt einen Block.
type BlockInfo struct {
	Length float64 // m
	// Längengewichtete Summe der bekannten Höchstgeschwindigkeiten und die Länge, für die sie
	// bekannt ist – daraus ergibt sich die mittlere erlaubte Geschwindigkeit.
	SpeedSum, SpeedLength float64
	Railway               string // Gleisart des ersten Pfades
}

// Block liefert die Angaben zu einem Block.
func (g *Graph) Block(id int) BlockInfo {
	g.blocksOnce.Do(g.buildBlocks)
	return g.blockInfo[id]
}

// ordnet die Pfade eines Blocks hintereinander (in Blockrichtung) und setzt ihre Lage im Block.
func (g *Graph) layoutBlock(id int, paths []int) {
	start := func(p int) int64 { // Knoten, an dem der Pfad in Blockrichtung beginnt
		if g.blocks[p].Sign > 0 {
			return g.Paths[p].From
		}
		return g.Paths[p].To
	}
	end := func(p int) int64 {
		if g.blocks[p].Sign > 0 {
			return g.Paths[p].To
		}
		return g.Paths[p].From
	}
	byStart := make(map[int64]int, len(paths))
	ends := make(map[int64]bool, len(paths))
	for _, p := range paths {
		byStart[start(p)] = p
		ends[end(p)] = true
	}
	first := paths[0]
	for _, p := range paths {
		if !ends[start(p)] {
			first = p
			break
		}
	}
	info := BlockInfo{Railway: g.Paths[first].Railway}
	seen := map[int]bool{}
	for p, ok := first, true; ok && !seen[p]; p, ok = byStart[end(p)] {
		seen[p] = true
		ref := g.blocks[p]
		ref.Offset = info.Length
		g.blocks[p] = ref
		path := g.Paths[p]
		info.Length += path.Length
		if path.Maxspeed > 0 {
			info.SpeedSum += path.Maxspeed * path.Length
			info.SpeedLength += path.Length
		}
	}
	g.blockInfo[id] = info
}

// divergeTolerance: Ein Übergang gilt als abzweigend, wenn er um mehr als so viele Grad krummer ist
// als der geradeste Übergang derselben Weiche (gemessen von beiden Seiten).
const divergeTolerance = 3.0

// Diverging: Führt der Übergang vom Pfad-Ende a zum Pfad-Ende b durch den abzweigenden Strang einer
// Weiche? Unbekannte Winkel (Tests, ältere Daten) gelten als gerade.
func (g *Graph) Diverging(a, b End) bool {
	ang, ok := g.angle[[2]End{a, b}]
	if !ok {
		return false
	}
	straightest := func(from End) float64 {
		best := 0.0
		for _, to := range g.trans[from] {
			best = max(best, g.angle[[2]End{from, to}])
		}
		return best
	}
	return DivergingAngle(ang, straightest(a), straightest(b))
}

// DivergingAngle: Ist ein Übergang mit Winkel ang abzweigend, wenn der geradeste Übergang an den beiden
// Gleisenden straightA bzw. straightB misst? (Auch für die Netz-Kacheln des Planers, cmd/server/graphbin.go.)
func DivergingAngle(ang, straightA, straightB float64) bool {
	return ang > 0 && (ang < straightA-divergeTolerance || ang < straightB-divergeTolerance)
}
