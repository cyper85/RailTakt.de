package topology

import (
	"math"

	"trainsimulator/internal/geo"
	"trainsimulator/internal/osmdata"
)

// segRef verweist auf den Abschnitt seg (Knoten seg → seg+1) eines Ways.
type segRef struct {
	way *osmdata.Way
	seg int
}

// segIndex ist ein einfaches Raster-Index über Gleisabschnitte, um schnell die
// Gleise in der Nähe eines Punktes zu finden.
type segIndex struct {
	proj  geo.Projection
	nodes map[int64]*osmdata.Node
	cell  float64
	cells map[[2]int32][]segRef
}

func newSegIndex(proj geo.Projection, nodes map[int64]*osmdata.Node, ways []*osmdata.Way) *segIndex {
	idx := &segIndex{proj: proj, nodes: nodes, cell: 100, cells: make(map[[2]int32][]segRef)}
	for _, w := range ways {
		for i := 0; i+1 < len(w.NodeIDs); i++ {
			ax, ay := idx.xy(w.NodeIDs[i])
			bx, by := idx.xy(w.NodeIDs[i+1])
			for cx := idx.c(math.Min(ax, bx)); cx <= idx.c(math.Max(ax, bx)); cx++ {
				for cy := idx.c(math.Min(ay, by)); cy <= idx.c(math.Max(ay, by)); cy++ {
					k := [2]int32{cx, cy}
					idx.cells[k] = append(idx.cells[k], segRef{w, i})
				}
			}
		}
	}
	return idx
}

func (idx *segIndex) xy(nodeID int64) (float64, float64) {
	return idx.proj.ToXY(idx.nodes[nodeID].Point)
}

func (idx *segIndex) c(v float64) int32 { return int32(math.Floor(v / idx.cell)) }

// hit ist das Ergebnis einer Projektion eines Punktes auf einen Way.
type hit struct {
	way  *osmdata.Way
	seg  int
	t    float64
	dist float64
	x, y float64 // projizierter Punkt
}

// nearestPerWay liefert für jeden Way, der näher als radius an (x,y) liegt,
// den nächstgelegenen Punkt auf diesem Way.
func (idx *segIndex) nearestPerWay(x, y, radius float64) map[int64]hit {
	best := make(map[int64]hit)
	for cx := idx.c(x - radius); cx <= idx.c(x+radius); cx++ {
		for cy := idx.c(y - radius); cy <= idx.c(y+radius); cy++ {
			for _, ref := range idx.cells[[2]int32{cx, cy}] {
				h := idx.project(ref, x, y)
				if h.dist > radius {
					continue
				}
				if old, ok := best[ref.way.ID]; !ok || h.dist < old.dist {
					best[ref.way.ID] = h
				}
			}
		}
	}
	return best
}

func (idx *segIndex) project(ref segRef, x, y float64) hit {
	ax, ay := idx.xy(ref.way.NodeIDs[ref.seg])
	bx, by := idx.xy(ref.way.NodeIDs[ref.seg+1])
	t, d := geo.ProjectOnSegment(x, y, ax, ay, bx, by)
	return hit{way: ref.way, seg: ref.seg, t: t, dist: d, x: ax + t*(bx-ax), y: ay + t*(by-ay)}
}

// nearestOnWay projiziert (x,y) auf den gesamten Way.
func (idx *segIndex) nearestOnWay(w *osmdata.Way, x, y float64) hit {
	best := hit{dist: math.Inf(1)}
	for i := 0; i+1 < len(w.NodeIDs); i++ {
		if h := idx.project(segRef{w, i}, x, y); h.dist < best.dist {
			best = h
		}
	}
	return best
}
