package network

import (
	"slices"
	"sync"
)

// Güternetze: zusammenhängende Gleisnetze einer Spurklasse, auf denen ein Zug durchfahren kann –
// Eisenbahn-, Stadtbahn- und Schmalspurgleise, verbunden über erlaubte Übergänge. Straßenbahn- und
// Feldbahngleise gehören nicht dazu. Ein Dreischienengleis („1000;1435“, z. B. in Nordhausen) gehört
// zu zwei Netzen – sonst verschmölzen HSB und DB-Netz zu einem. So weiß der Güterverkehr, welche
// Kunden erreichbar sind; zwischen Netzen verschiedener Spurweite geht es nur über Umladestellen.

type freightNets struct {
	once   sync.Once
	ofPath map[int][]int  // Gleisstück → Netze (je Spurklasse eins)
	byKey  map[netKey]int // (Gleisstück, Spurklasse) → Netz
	class  map[int]string // Netz → Spurklasse
	stops  map[int]int    // Netz → Fahrgast-Haltepositionen
}

type netKey struct {
	path  int
	class string
}

// pathClasses: Spurklassen eines Gleisstücks im Güterverkehr. unknown: Schmalspur ohne
// Spurweitenangabe – dann bestimmen die Nachbarn.
func pathClasses(p *Path) (classes []string, unknown bool) {
	switch p.Railway {
	case "rail", "light_rail", "narrow_gauge":
	default:
		return nil, false
	}
	all := gaugeClasses(p.Gauge)
	for _, c := range all {
		if c != GaugeField && !slices.Contains(classes, c) {
			classes = append(classes, c)
		}
	}
	if len(classes) > 0 || len(all) > 0 { // bekannt (oder nur Feldbahn: kein Güternetz)
		return classes, false
	}
	if p.Railway != "narrow_gauge" {
		return []string{GaugeStandard}, false // Eisenbahn ohne Angabe: Regelspur
	}
	return nil, true
}

func lessKey(a, b netKey) bool { return a.path < b.path || (a.path == b.path && a.class < b.class) }

func (g *Graph) buildFreightNets() {
	f := &g.fnets
	classes := map[int][]string{}
	var unknown []int
	for id, p := range g.Paths {
		cs, unk := pathClasses(p)
		if unk {
			unknown = append(unknown, id)
		} else if len(cs) > 0 {
			classes[id] = cs
		}
	}
	// Schmalspur ohne Angabe übernimmt die Klassen der Nachbarn (mehrere Runden für Ketten).
	slices.Sort(unknown)
	for round := 0; round < 20 && len(unknown) > 0; round++ {
		var rest []int
		for _, id := range unknown {
			var got []string
			for _, end := range []End{{id, 0}, {id, 1}} {
				for _, o := range g.trans[end] {
					for _, c := range classes[o.Path] {
						if !slices.Contains(got, c) {
							got = append(got, c)
						}
					}
				}
			}
			if len(got) > 0 {
				classes[id] = got
			} else {
				rest = append(rest, id)
			}
		}
		if len(rest) == len(unknown) {
			break
		}
		unknown = rest
	}

	parent := map[netKey]netKey{}
	var find func(netKey) netKey
	find = func(x netKey) netKey {
		for parent[x] != x {
			parent[x] = parent[parent[x]]
			x = parent[x]
		}
		return x
	}
	for id, cs := range classes {
		for _, c := range cs {
			k := netKey{id, c}
			parent[k] = k
		}
	}
	for a, bs := range g.trans {
		for _, b := range bs {
			for _, c := range classes[a.Path] {
				if !slices.Contains(classes[b.Path], c) {
					continue
				}
				ra, rb := find(netKey{a.Path, c}), find(netKey{b.Path, c})
				if ra == rb {
					continue
				}
				if lessKey(ra, rb) {
					parent[rb] = ra
				} else {
					parent[ra] = rb
				}
			}
		}
	}
	keys := make([]netKey, 0, len(parent))
	for k := range parent {
		keys = append(keys, k)
	}
	slices.SortFunc(keys, func(a, b netKey) int {
		switch {
		case lessKey(a, b):
			return -1
		case lessKey(b, a):
			return 1
		}
		return 0
	})
	f.ofPath, f.byKey, f.class, f.stops = map[int][]int{}, map[netKey]int{}, map[int]string{}, map[int]int{}
	ids := map[netKey]int{} // Wurzel → fortlaufende Netznummer (stabil: nach kleinstem Gleisstück)
	for _, k := range keys {
		root := find(k)
		n, ok := ids[root]
		if !ok {
			n = len(ids) + 1
			ids[root] = n
			f.class[n] = k.class
		}
		f.byKey[k] = n
		f.ofPath[k.path] = append(f.ofPath[k.path], n)
	}
	for _, s := range g.Stops {
		if st := g.Stations[s.Station]; st != nil && st.Freight() {
			continue
		}
		for _, n := range g.netsAt(f, s.Node) {
			f.stops[n]++
		}
	}
}

func (g *Graph) freightNetsReady() *freightNets {
	g.fnets.once.Do(g.buildFreightNets)
	return &g.fnets
}

// FreightNets liefert die Güternetze eines Gleisstücks (meist eins, bei Dreischienengleisen zwei).
func (g *Graph) FreightNets(path int) []int { return g.freightNetsReady().ofPath[path] }

// FreightNet liefert das Güternetz, in dem ein Zug der Spurklasse class auf diesem Gleisstück fährt
// (class leer oder unpassend: das erste Netz des Gleisstücks; 0 = keins).
func (g *Graph) FreightNet(path int, class string) int {
	f := g.freightNetsReady()
	if n, ok := f.byKey[netKey{path, class}]; ok {
		return n
	}
	if nets := f.ofPath[path]; len(nets) > 0 {
		return nets[0]
	}
	return 0
}

// NetsAt liefert die Güternetze der Gleisstücke an einem Knoten (an einem Bahnhof mit Gleisen zweier
// Spurweiten auch mehrere).
func (g *Graph) NetsAt(node int64) []int { return g.netsAt(g.freightNetsReady(), node) }

func (g *Graph) netsAt(f *freightNets, node int64) []int {
	var out []int
	for _, e := range g.nodeEnds[node] {
		for _, n := range f.ofPath[e.Path] {
			if !slices.Contains(out, n) {
				out = append(out, n)
			}
		}
	}
	slices.Sort(out)
	return out
}

// StationNets liefert die Güternetze aller Haltepositionen einer Station.
func (g *Graph) StationNets(station int) []int {
	var out []int
	for _, s := range g.Stops {
		if s.Station != station {
			continue
		}
		for _, n := range g.NetsAt(s.Node) {
			if !slices.Contains(out, n) {
				out = append(out, n)
			}
		}
	}
	slices.Sort(out)
	return out
}

// NetClass liefert die Spurklasse eines Güternetzes.
func (g *Graph) NetClass(net int) string { return g.freightNetsReady().class[net] }

// NetStops: Fahrgast-Haltepositionen im Güternetz (Maß für ein „richtiges“ Netz statt eines
// einzeln erfassten Anschluss- oder Werksgleises).
func (g *Graph) NetStops(net int) int { return g.freightNetsReady().stops[net] }
