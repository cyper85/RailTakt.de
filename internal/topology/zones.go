package topology

import (
	"cmp"
	"fmt"
	"regexp"
	"slices"
	"strings"

	"trainsimulator/internal/geo"

	"trainsimulator/internal/uf"
)

// Zone ist ein Vorfeld bzw. Bahnhofsbereich: eine Gruppe dicht beieinanderliegender
// Weichen samt der Bahnsteiggleise dazwischen. Innerhalb einer Zone wählt der Spieler
// nur Einfahrt, Bahnsteiggleis und Ausfahrt – den Weg durch die Weichen bestimmt
// später der Betrieb.
type Zone struct {
	ID       int
	Name     string
	Nodes    []int64   // Knoten in der Zone (Weichen, Haltepositionen dazwischen …)
	Paths    []int     // Pfade innerhalb der Zone
	Ports    []PathEnd // Pfad-Enden an Zonenknoten, deren Pfad aus der Zone hinausführt
	Switches int
	Stops    int
	TrackM   float64
}

// Schwellwerte für die Zonenbildung (Meter).
type zoneLimits struct {
	throat   float64 // Weiche–Weiche ohne Halteposition dazwischen (Weichenstraße)
	platform float64 // Weiche–Weiche bzw. Weiche–Prellbock über eine Halteposition (Bahnsteiggleis)
}

var zoneLimitsByRailway = map[string]zoneLimits{
	"rail":         {throat: 300, platform: 1500},
	"light_rail":   {throat: 300, platform: 1500},
	"narrow_gauge": {throat: 300, platform: 1500},
	"tram":         {throat: 60, platform: 0}, // Haltestellen verbinden keine Straßenbahn-Knoten
	"subway":       {throat: 200, platform: 600},
	"monorail":     {throat: 200, platform: 600},
}

const zoneLargeTrackM = 30000 // Zonen mit mehr Gleis werden als Auffälligkeit gemeldet

// chain ist eine Folge von Pfaden zwischen zwei Knoten ohne Weiche dazwischen.
type chain struct {
	from, to PathEnd // erstes/letztes Pfad-Ende (from an der Startweiche)
	toNode   int64
	paths    []int
	inner    []int64 // Knoten zwischen den Pfaden (Haltepositionen, Attributwechsel)
	length   float64
	hasStop  bool
	mergeOK  bool // nur Strecken-, Bahnhofs- und Verbindungsgleise (keine Abstell-/Rangiergleise)
	railway  string
}

// isZoneBreakingService: Rangier- und Anschlussgleise trennen Zonen. "siding" nicht – in OSM
// sind auch viele Bahnhofs- und Verbindungsgleise so getaggt (z. B. Jena-Göschwitz).
func isZoneBreakingService(service string) bool {
	switch service {
	case "", "crossover", "siding":
		return false
	}
	return true
}

// buildZones erkennt die Vorfeld-Zonen.
func (b *builder) buildZones() {
	// Union-Find über Weichenknoten: Weichen einer Zone bilden eine Gruppe.
	sets := uf.New[int64]()
	find, union := sets.Find, sets.Union

	switchNodes := []int64{}
	for _, id := range sortedKeys(b.net.Nodes) {
		if isSwitchLike(b.net.Nodes[id].Kind) {
			sets.Add(id)
			switchNodes = append(switchNodes, id)
		}
	}

	// Verbindungen bewerten: welche Ketten verbinden Weichen zu einer Zone?
	type link struct {
		s     int64 // Startweiche
		c     chain
		once  bool     // diese Richtung kommt in die Zone (jede Kette nur einmal)
		names []string // Stationen der Haltepositionen auf der Kette
	}
	stationNames := b.stopStationNames()
	var throats, platforms, heads []link
	for _, s := range switchNodes {
		for _, pe := range b.ends[s] {
			c := b.walkChain(s, pe)
			// Bahnsteiggleise sind in OSM oft als service=siding getaggt – mit Halteposition
			// verbinden sie trotzdem. Abstell-/Rangiergleise ohne Halt trennen Zonen.
			if !c.mergeOK && !c.hasStop {
				continue
			}
			lim := zoneLimitsByRailway[c.railway]
			toKind := b.net.Nodes[c.toNode].Kind
			l := link{s: s, c: c, once: s < c.toNode || (s == c.toNode && pe.Path <= c.to.Path)}
			for _, n := range append(slices.Clone(c.inner), c.toNode) {
				l.names = append(l.names, stationNames[n]...)
			}
			switch {
			case isSwitchLike(toKind):
				if len(l.names) == 0 && c.length <= lim.throat {
					throats = append(throats, l)
				} else if c.length <= lim.throat || (c.hasStop && c.length <= lim.platform) {
					platforms = append(platforms, l)
				}
			case toKind == KindEnd && c.hasStop && c.length <= lim.platform:
				l.once = true
				heads = append(heads, l) // Kopfbahnhofsgleis
			}
		}
	}
	// Weichenstraßen verbinden immer; Bahnsteiggleise (kürzeste zuerst) nur, wenn dabei nicht zwei
	// verschiedene Stationen in einen Bereich fallen. Sonst wurde z. B. ein 566 m langes U-Bahn-Gleis
	// von Hasenbuck bis zu den Weichen von Frankenstraße (Nürnberg) Bahnsteiggleis – beide Stationen
	// waren ein Bereich, und ein Zuglauf durfte nur an einer davon halten.
	var merged []chain
	names := map[int64][]string{} // Wurzel → Stationsnamen der Gruppe
	join := func(a, c int64) {
		ra, rc := find(a), find(c)
		if ra == rc {
			return
		}
		all := append(names[ra], names[rc]...)
		delete(names, ra)
		delete(names, rc)
		union(a, c)
		names[find(a)] = all
	}
	for _, l := range throats {
		if l.once {
			merged = append(merged, l.c)
		}
		join(l.s, l.c.toNode)
	}
	for _, l := range heads {
		r := find(l.s)
		names[r] = append(names[r], l.names...)
		merged = append(merged, l.c)
	}
	slices.SortStableFunc(platforms, func(a, c link) int { return cmp.Compare(a.c.length, c.c.length) })
	for _, l := range platforms {
		ra, rc := find(l.s), find(l.c.toNode)
		if ra != rc && !sameStation(slices.Concat(names[ra], names[rc], l.names)) {
			continue
		}
		if l.once {
			merged = append(merged, l.c)
		}
		join(l.s, l.c.toNode)
		r := find(l.s)
		names[r] = append(names[r], l.names...)
	}

	// Gruppen einsammeln.
	type group struct {
		switches []int64
		chains   []chain
	}
	groups := make(map[int64]*group)
	get := func(root int64) *group {
		if groups[root] == nil {
			groups[root] = &group{}
		}
		return groups[root]
	}
	for _, s := range switchNodes {
		g := get(find(s))
		g.switches = append(g.switches, s)
	}
	for _, c := range merged {
		g := get(find(b.path(c.from.Path).nodeAt(c.from.End)))
		g.chains = append(g.chains, c)
	}

	for _, root := range sortedKeys(groups) {
		g := groups[root]
		hasStop := slices.ContainsFunc(g.chains, func(c chain) bool { return c.hasStop })
		if len(g.chains) == 0 || (len(g.switches) < 2 && !hasStop) {
			continue // einzelne Weiche auf freier Strecke: keine Zone
		}
		z := &Zone{ID: len(b.net.Zones) + 1, Switches: len(g.switches)}
		nodes := make(map[int64]bool)
		paths := make(map[int]bool)
		for _, s := range g.switches {
			nodes[s] = true
		}
		for _, c := range g.chains {
			for _, p := range c.paths {
				paths[p] = true
			}
			for _, n := range c.inner {
				nodes[n] = true
			}
			if b.net.Nodes[c.toNode].Kind == KindEnd {
				nodes[c.toNode] = true
			}
		}
		for n := range nodes {
			z.Nodes = append(z.Nodes, n)
			if b.passengerStop(n) {
				z.Stops++
			}
		}
		for p := range paths {
			z.Paths = append(z.Paths, p)
			z.TrackM += b.path(p).Length
		}
		slices.Sort(z.Nodes)
		slices.Sort(z.Paths)
		for _, n := range z.Nodes {
			for _, pe := range b.ends[n] {
				if !paths[pe.Path] {
					z.Ports = append(z.Ports, pe)
				}
			}
		}
		slices.SortFunc(z.Ports, func(a, c PathEnd) int { return cmp.Or(cmp.Compare(a.Path, c.Path), cmp.Compare(a.End, c.End)) })
		z.Name = b.zoneName(z)
		b.net.Zones = append(b.net.Zones, z)
		if z.TrackM > zoneLargeTrackM {
			n := b.net.Nodes[z.Nodes[0]]
			b.issue("zone_large", fmt.Sprintf("Zone %q ist sehr groß (%.0f km Gleis)", z.Name, z.TrackM/1000), "node", n.ID, n.Point)
		}
	}
}

// stopStationNames: Stationsnamen der Fahrgast-Haltepositionen je Knoten.
func (b *builder) stopStationNames() map[int64][]string {
	byID := make(map[int]string, len(b.net.Stations))
	for _, s := range b.net.Stations {
		byID[s.ID] = s.Name
	}
	out := map[int64][]string{}
	for _, sp := range b.net.Stops {
		if name := byID[sp.Station]; name != "" && b.passengerStop(sp.Node) {
			out[sp.Node] = append(out[sp.Node], name)
		}
	}
	return out
}

// sameStation: Gehören die Namen zu einer Station? Gleich, oder der längere ist der kürzere mit einem
// Zusatz für Gleise oder Ebene („München Hbf Gl. 27-36“, „Berlin Hauptbahnhof (tief)“, „Herne
// Bahnhof“); Groß-/Kleinschreibung egal. Ein anderer Zusatz ist eine eigene Station: „Norddeich Mole“
// ist nicht „Norddeich“, „Bad Nauheim Nord“ nicht „Bad Nauheim“.
func sameStation(names []string) bool {
	for i := range names {
		for j := i + 1; j < len(names); j++ {
			a, c := strings.ToLower(names[i]), strings.ToLower(names[j])
			if len(a) < len(c) {
				a, c = c, a
			}
			if a != c && !(strings.HasPrefix(a, c) && stationSuffix.MatchString(a[len(c):])) {
				return false
			}
		}
	}
	return true
}

// stationSuffix: Namenszusätze, die keine eigene Station bezeichnen (kleingeschrieben).
var stationSuffix = regexp.MustCompile(`^\s*(\([^()]*\)|(bahnhof|bf|hbf)(\s*\([^()]*\))?|(gl\.|gleis|gleise|bahnsteig)(\s.*)?)$`)

// walkChain läuft von Weiche s über Pfad-Ende pe, bis eine Weiche oder ein Gleisende kommt.
func (b *builder) walkChain(s int64, pe PathEnd) chain {
	c := chain{from: pe, mergeOK: true}
	cur := pe
	for guard := 0; guard < 1000; guard++ {
		p := b.path(cur.Path)
		c.paths = append(c.paths, p.ID)
		c.length += p.Length
		if c.railway == "" {
			c.railway = p.Attrs.Railway
		}
		if isZoneBreakingService(p.Attrs.Service) {
			c.mergeOK = false
		}
		other := p.nodeAt(1 - cur.End)
		c.to, c.toNode = PathEnd{p.ID, 1 - cur.End}, other
		node := b.net.Nodes[other]
		if b.passengerStop(other) {
			c.hasStop = true
		}
		if isSwitchLike(node.Kind) || node.Kind == KindEnd || node.Kind == KindBorder || other == s {
			return c
		}
		// Zwischenknoten mit genau einem weiteren Pfad-Ende: weiterlaufen.
		var next *PathEnd
		for _, e := range b.ends[other] {
			if e != c.to {
				e := e
				next = &e
			}
		}
		if next == nil || len(b.ends[other]) != 2 {
			return c
		}
		c.inner = append(c.inner, other)
		cur = *next
	}
	return c
}

func (p *Path) nodeAt(end int) int64 {
	if end == 0 {
		return p.From
	}
	return p.To
}

// zoneName: häufigster Stationsname der Haltepositionen in der Zone, sonst die
// nächstgelegene Station.
func (b *builder) zoneName(z *Zone) string {
	count := make(map[string]int)
	stationName := make(map[int]string, len(b.net.Stations))
	for _, s := range b.net.Stations {
		stationName[s.ID] = s.Name
	}
	inZone := make(map[int64]bool, len(z.Nodes))
	for _, n := range z.Nodes {
		inZone[n] = true
	}
	for _, sp := range b.net.Stops {
		if inZone[sp.Node] && stationName[sp.Station] != "" {
			count[stationName[sp.Station]]++
		}
	}
	best, bestN := "", 0
	for _, name := range sortedStringKeys(count) {
		if count[name] > bestN {
			best, bestN = name, count[name]
		}
	}
	if best != "" {
		return best
	}
	// Ohne eigene Haltepositionen: nächste Station (bis 3 km).
	c := b.net.Nodes[z.Nodes[0]].Point
	bestDist := 3000.0
	for _, s := range b.net.Stations {
		if d := geo.Distance(c, s.Point); d < bestDist && s.Name != "" {
			best, bestDist = s.Name, d
		}
	}
	if best != "" {
		return "Weichenbereich bei " + best
	}
	return fmt.Sprintf("Weichenbereich %d", z.ID)
}
