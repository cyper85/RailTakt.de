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

// SwitchKmh: Geschwindigkeit im abzweigenden Strang einer Weiche, wenn das Gleis dort keine eigene
// Angabe hat (siehe Graph.SwitchKmh).
const SwitchKmh = 40.0

// Diverging: Führt der Übergang vom Pfad-Ende a zum Pfad-Ende b durch den abzweigenden Strang einer
// Weiche? Zwei Regeln, eine genügt:
//   - Winkel: krummer als der geradeste Übergang am selben Gleisende (20 m hinter der Weiche gemessen;
//     unbekannte Winkel – Tests, ältere Daten – gelten als gerade).
//   - Gleisart: Am selben Gleisende gibt es eine „bessere“ Fortsetzung (LayoutRank) – so fallen auch
//     schlanke Schnellfahrweichen auf, die 20 m hinter der Weiche kaum 1° abbiegen (Gleiswechsel der
//     Neubaustrecken). Geprüft von beiden Seiten, also auch stumpf befahren.
func (g *Graph) Diverging(a, b End) bool {
	return g.divergingAngle(a, b) || g.layoutWorse(a, b) || g.layoutWorse(b, a)
}

func (g *Graph) divergingAngle(a, b End) bool {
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
	return ang > 0 && (ang < straightest(a)-divergeTolerance || ang < straightest(b)-divergeTolerance)
}

// LayoutRank: je kleiner, desto eher ist to die durchgehende Fortsetzung von from – erst die Gleisart
// (Streckengleis vor Gleiswechsel/Überholgleis vor Rangier-, Abstell- und Anschlussgleis), dann dieselbe
// Strecke (Name) wie from.
func LayoutRank(from, to *Path) [2]int {
	if to == nil {
		return [2]int{9, 9}
	}
	svc := 2
	switch to.Service {
	case "":
		svc = 0
	case "crossover", "siding":
		svc = 1
	}
	other := 1
	if from != nil && from.Name != "" && from.Name == to.Name {
		other = 0
	}
	return [2]int{svc, other}
}

// layoutWorse: Gibt es vom Gleisende from aus eine bessere Fortsetzung als to?
func (g *Graph) layoutWorse(from, to End) bool {
	less := func(x, y [2]int) bool { return x[0] < y[0] || x[0] == y[0] && x[1] < y[1] }
	r := LayoutRank(g.Paths[from.Path], g.Paths[to.Path])
	for _, o := range g.trans[from] {
		if o != to && less(LayoutRank(g.Paths[from.Path], g.Paths[o.Path]), r) {
			return true
		}
	}
	return false
}

// SwitchKmh: Höchstgeschwindigkeit im Weichenbereich des Übergangs a → b (0 = nicht abzweigend). Ist der
// Abzweig ein Nebengleis (Gleiswechsel, Überholgleis …) mit eigener Angabe, gilt die – so fährt man über
// den Gleiswechsel einer Neubaustrecke mit 130 statt 40 km/h. Sonst SwitchKmh (auch zwischen zwei
// Streckengleisen: deren Angabe gilt für die Strecke, nicht für die Weiche).
func (g *Graph) SwitchKmh(a, b End) float64 {
	if !g.Diverging(a, b) {
		return 0
	}
	lim := 0.0
	for _, e := range []End{a, b} {
		p := g.Paths[e.Path]
		if p == nil || p.Service == "" {
			continue
		}
		at := 0.0
		if e.End == 1 {
			at = p.Length
		}
		v := max(p.LimitAt(at, 1), p.LimitAt(at, -1))
		if v > 0 && (lim == 0 || v < lim) {
			lim = v
		}
	}
	if lim == 0 {
		return SwitchKmh
	}
	return lim
}
