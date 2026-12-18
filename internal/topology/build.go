package topology

import (
	"fmt"
	"math"
	"slices"
	"sort"
	"strings"

	"trainsimulator/internal/geo"
	"trainsimulator/internal/network"
	"trainsimulator/internal/osmdata"
)

// Options steuern den Import.
type Options struct {
	// BBox ist das Importgebiet (minLon, minLat, maxLon, maxLat). Gleisenden außerhalb
	// davon gelten als "border" statt als echtes Gleisende.
	BBox [4]float64
	// MinTransitionAngle: Mindestwinkel zwischen zwei Gleisstücken, damit ein Zug von
	// einem ins andere fahren darf. 180° = geradeaus, ~0° = Spitzkehre.
	MinTransitionAngle float64
	// FreightSites: mögliche Güterkunden; ihre Anschlussgleis-Enden werden Ladestellen.
	FreightSites []FreightSite
	// Core: Kerngebiet einer Spielwelt (z. B. Deutschland). Gesetzt, gilt statt des Rechtecks: spielbar
	// nur Bahnhöfe darin, Gleise bis Margin Meter jenseits der Grenze, Übergabebahnhöfe (world.go).
	Core   *geo.Area
	Margin float64
}

func DefaultOptions() Options {
	return Options{
		BBox:               [4]float64{9.59, 50.02, 12.94, 51.83},
		MinTransitionAngle: 110,
	}
}

// trackTypes sind die railway-Werte, die wir als Gleis importieren. Standseilbahnen (funicular) sind
// für Züge nicht befahrbar (keine Übergänge, keine Haltepositionen) – sie erscheinen auf der Karte und
// verbinden ihre Tal- und Bergstation für Fahrgäste und Güter (Oberweißbacher Bergbahn).
// Einschienenbahnen (monorail) nur als hängende Schwebebahn (monorail=hanging: Wuppertal, Dresden,
// H-Bahn Dortmund und Düsseldorf) – keine Gummireifen-, Magnet- oder Freizeitparkbahnen.
var trackTypes = map[string]bool{"rail": true, "light_rail": true, "tram": true, "narrow_gauge": true, "funicular": true, "subway": true, "monorail": true}

// isTrackWay: Way, den wir als Gleis importieren. Bei Standseilbahnen nur öffentliche Bahnen –
// keine privaten Anlagen, Schlittenbahnen oder Schrägaufzüge für Fußgänger.
func isTrackWay(w *osmdata.Way) bool {
	t := w.Tags
	if !trackTypes[t["railway"]] || t["area"] == "yes" || len(w.NodeIDs) < 2 {
		return false
	}
	if t["railway"] == "monorail" && t["monorail"] != "hanging" {
		return false
	}
	if t["railway"] == "funicular" {
		lift := strings.Contains(strings.ToLower(t["description"]+" "+t["name"]), "schrägaufzug")
		if t["access"] == "private" || t["access"] == "no" || t["funicular"] == "sledge" || lift {
			return false
		}
	}
	return true
}

// inactiveTrackTypes: Gleise, die nicht befahren werden, aber in der Örtlichkeit (noch) liegen bzw.
// entstehen. Sie werden nicht importiert, zählen aber an Weichen mit – eine Weiche, deren Abzweig
// stillgelegt ist, ist in OSM richtig erfasst und keine Auffälligkeit.
var inactiveTrackTypes = map[string]bool{"disused": true, "abandoned": true, "construction": true, "preserved": true}

// isInactiveTrackWay: stillgelegtes, abgebautes oder im Bau befindliches Gleis – als railway=disused
// o. Ä. oder mit Lebenszyklus-Präfix (disused:railway=rail).
func isInactiveTrackWay(w *osmdata.Way) bool {
	t := w.Tags
	if t["area"] == "yes" || len(w.NodeIDs) < 2 {
		return false
	}
	if inactiveTrackTypes[t["railway"]] {
		return true
	}
	for _, p := range []string{"disused", "abandoned", "construction"} {
		if trackTypes[t[p+":railway"]] {
			return true
		}
	}
	return false
}

// halfEdge ist ein Gleisabschnitt von einem Knoten aus gesehen.
type halfEdge struct {
	to      int64
	way     *osmdata.Way
	forward bool // Richtung entspricht der Reihenfolge im OSM-Way
}

// builder hält den Zustand während des Imports. Die Methoden unten sind die
// einzelnen Schritte, Build ruft sie der Reihe nach auf.
type builder struct {
	data          *osmdata.Data
	opts          Options
	proj          geo.Projection
	net           *Network
	tracks        []*osmdata.Way
	onTrack       map[int64]bool   // Node liegt auf einem Gleis
	onTram        map[int64]bool   // Node liegt auf einem Straßenbahngleis
	onSubway      map[int64]bool   // Node liegt auf einem U-Bahn-Gleis (mit Stromschiene)
	onMonorail    map[int64]bool   // Node liegt auf einer Schwebebahn
	onFunicular   map[int64]bool   // Node liegt auf einer Standseilbahn …
	onTrain       map[int64]bool   // … bzw. auf einem Gleis für Züge
	trackDegree   map[int64]int    // Anzahl Gleisstücke am Node (vor dem Einfügen von Haltepositionen)
	inactiveDeg   map[int64]int    // stillgelegte/abgebaute/im Bau befindliche Gleisstücke am Node (nicht importiert)
	trackType     map[int64]string // Gleisart (railway=…) am Node
	adj           map[int64][]halfEdge
	stopNodes     map[int64]bool
	freightNodes  map[int64]bool      // Ladestellen der Güterkunden (zählen nicht als Bahnsteig)
	ends          map[int64][]PathEnd // Pfad-Enden je Knoten
	nextGenID     int64
	issueCount    map[string]int
	signalsByPath map[int][]*Signal
}

// Build erzeugt das Netz aus den OSM-Daten.
func Build(data *osmdata.Data, opts Options) (*Network, error) {
	b := &builder{
		data: data,
		opts: opts,
		proj: geo.NewProjection((opts.BBox[0]+opts.BBox[2])/2, (opts.BBox[1]+opts.BBox[3])/2),
		net: &Network{
			Nodes: make(map[int64]*Node),
			Stats: make(map[string]int),
		},
		onTrack:      make(map[int64]bool),
		onTram:       make(map[int64]bool),
		onSubway:     make(map[int64]bool),
		onMonorail:   make(map[int64]bool),
		onFunicular:  make(map[int64]bool),
		onTrain:      make(map[int64]bool),
		trackDegree:  make(map[int64]int),
		inactiveDeg:  make(map[int64]int),
		trackType:    make(map[int64]string),
		adj:          make(map[int64][]halfEdge),
		stopNodes:    make(map[int64]bool),
		freightNodes: make(map[int64]bool),
		ends:         make(map[int64][]PathEnd),
		nextGenID:    -1,
		issueCount:   make(map[string]int),
	}

	b.activateConstruction() // Baustellengleise befahrbar machen (vor der Gleisauswahl)
	b.selectTracks()
	if len(b.tracks) == 0 {
		return nil, fmt.Errorf("keine Gleise in den Daten gefunden")
	}
	b.resolveStations()
	b.resolveFreight()
	b.buildAdjacency()
	b.applyWorld()
	b.classifyNodes()
	b.buildPaths()
	b.propagateProfiles()
	b.checkFreightIsolated()
	b.measureYards() // Rangiergleise je Bahnhof (Umschlagplätze)
	b.buildTransitions()
	b.buildSignals()
	b.buildZones()
	b.computeStats()
	return b.net, nil
}

// issueRailwayGauge: OSM-Gleis als Eisenbahn getaggt, aber nur mit Meter-/Schmalspurweite
// (siehe network.EffectiveRailway) – im Netz-Inspektor als Auffälligkeit sichtbar.
const issueRailwayGauge = "railway_gauge"

func (b *builder) issue(kind, msg, osmType string, osmID int64, p geo.Point) {
	if !b.inBBox(p) {
		// Außerhalb des Importgebiets fehlen Nachbargleise, weil der Ausschnitt sie
		// abschneidet. Auffälligkeiten dort sind meist Artefakte – nicht melden.
		return
	}
	b.net.Issues = append(b.net.Issues, Issue{Kind: kind, Message: msg, OSMType: osmType, OSMID: osmID, Point: p})
	b.issueCount[kind]++
}

func (b *builder) point(nodeID int64) geo.Point { return b.data.Nodes[nodeID].Point }

// selectTracks wählt alle Ways, die befahrbare Gleise sind.
func (b *builder) selectTracks() {
	ids := make([]int64, 0, len(b.data.Ways))
	for id := range b.data.Ways {
		ids = append(ids, id)
	}
	slices.Sort(ids) // Maps haben in Go keine feste Reihenfolge – wir wollen reproduzierbare Ergebnisse.

	for _, id := range ids {
		w := b.data.Ways[id]
		if !isTrackWay(w) {
			if isInactiveTrackWay(w) {
				for i, n := range w.NodeIDs {
					if i == 0 || i == len(w.NodeIDs)-1 {
						b.inactiveDeg[n]++
					} else {
						b.inactiveDeg[n] += 2
					}
				}
			}
			continue
		}
		complete := true
		for _, n := range w.NodeIDs {
			if _, ok := b.data.Nodes[n]; !ok {
				complete = false
				break
			}
		}
		if !complete {
			b.issueCount["way_incomplete"]++
			continue
		}
		b.tracks = append(b.tracks, w)
		if r := network.EffectiveRailway(w.Tags["railway"], w.Tags["gauge"]); r != w.Tags["railway"] {
			b.issue(issueRailwayGauge, fmt.Sprintf("railway=%s, aber gauge=%s – als Schmalspurgleis gewertet",
				w.Tags["railway"], w.Tags["gauge"]), "way", w.ID, b.point(w.NodeIDs[len(w.NodeIDs)/2]))
		}
		for i, n := range w.NodeIDs {
			// Gleisgrad: Endpunkte eines Ways zählen 1, Zwischenpunkte 2.
			if i == 0 || i == len(w.NodeIDs)-1 {
				b.trackDegree[n]++
			} else {
				b.trackDegree[n] += 2
			}
			b.onTrack[n] = true
			if w.Tags["railway"] == "funicular" {
				b.onFunicular[n] = true
			} else {
				b.onTrain[n] = true
			}
			if w.Tags["railway"] == "funicular" && b.trackType[n] != "" {
				continue // Knoten auch an einem Zuggleis: dessen Art zählt
			}
			b.trackType[n] = wayRailway(w.Tags)
			switch b.trackType[n] {
			case "tram":
				b.onTram[n] = true
			case "subway":
				b.onSubway[n] = true
			case "monorail":
				b.onMonorail[n] = true
			}
		}
	}
}

// buildAdjacency verknüpft benachbarte Knoten aller Gleise.
func (b *builder) buildAdjacency() {
	seen := make(map[[2]int64]bool)
	for _, w := range b.tracks {
		for i := 0; i+1 < len(w.NodeIDs); i++ {
			a, c := w.NodeIDs[i], w.NodeIDs[i+1]
			if a == c {
				continue
			}
			key := [2]int64{min(a, c), max(a, c)}
			if seen[key] {
				b.issueCount["overlapping_ways"]++
				continue
			}
			seen[key] = true
			b.adj[a] = append(b.adj[a], halfEdge{to: c, way: w, forward: true})
			b.adj[c] = append(b.adj[c], halfEdge{to: a, way: w, forward: false})
		}
	}
}

// inBBox: im Importgebiet – bei einer Spielwelt im Kerngebiet.
func (b *builder) inBBox(p geo.Point) bool {
	if b.opts.Core != nil {
		return b.opts.Core.Contains(p)
	}
	bb := b.opts.BBox
	return p.Lon >= bb[0] && p.Lat >= bb[1] && p.Lon <= bb[2] && p.Lat <= bb[3]
}

// classifyNodes bestimmt, welche Knoten Pfade begrenzen und von welcher Art sie sind.
func (b *builder) classifyNodes() {
	for _, id := range sortedKeys(b.adj) {
		edges := b.adj[id]
		deg := len(edges)
		tags := b.data.Nodes[id].Tags
		p := b.point(id)
		var kind NodeKind
		tagged := false

		switch {
		case tags["railway"] == "railway_crossing":
			kind, tagged = KindCrossing, true
			if deg != 4 {
				b.issue("crossing_degree", fmt.Sprintf("Kreuzung mit %d statt 4 Gleisstücken", deg), "node", id, p)
			}
		case tags["railway:switch"] == "double_slip" || tags["railway:switch"] == "single_slip":
			kind, tagged = KindSlip, true
		case deg >= 3:
			kind = KindSwitch
			tagged = tags["railway"] == "switch"
			if deg > 3 && !tagged {
				b.issue("junction_untagged", fmt.Sprintf("%d Gleisstücke treffen sich ohne Weichen-/Kreuzungs-Tag", deg), "node", id, p)
			}
		case tags["railway"] == "buffer_stop":
			// Oft steht der Prellbock ein Stück vor dem Ende des Ways (Grad 2).
			// Er bleibt trotzdem ein Gleisende: Durchfahren ist nicht möglich.
			kind, tagged = KindEnd, true
		case deg == 1:
			if !b.inBBox(p) {
				kind = KindBorder
			} else {
				kind = KindEnd
			}
		case b.stopNodes[id]:
			kind = KindStop
		case deg == 2 && edges[0].way != edges[1].way &&
			attrsFromTags(edges[0].way.Tags).topoKey() != attrsFromTags(edges[1].way.Tags).topoKey():
			kind = KindJoint
		}

		if tags["railway"] == "switch" && deg+b.inactiveDeg[id] < 3 {
			b.issue("switch_degree", fmt.Sprintf(
				"Weiche mit nur %d befahrbarem Gleisstück – abzweigendes Gleis vermutlich stillgelegt/abgebaut", deg),
				"node", id, p)
		}
		if tags["railway"] == "buffer_stop" && deg > 2 {
			b.issue("buffer_stop_degree", fmt.Sprintf("Prellbock mit %d Gleisstücken", deg), "node", id, p)
		}

		if kind == "" {
			continue // normaler Zwischenpunkt eines Pfades
		}
		b.net.Nodes[id] = &Node{
			ID:         id,
			Kind:       kind,
			Point:      p,
			Degree:     deg,
			CanReverse: kind == KindEnd || b.stopNodes[id],
			Tagged:     tagged,
		}
	}
	// Haltepositionen auf Weichen o. Ä. behalten ihre Art, erlauben aber Richtungswechsel.
	for id := range b.stopNodes {
		if n, ok := b.net.Nodes[id]; ok {
			n.CanReverse = true
		}
	}
}

// buildPaths läuft von jedem Knoten aus die Gleise entlang bis zum nächsten Knoten.
func (b *builder) buildPaths() {
	visited := make(map[[2]int64]bool)
	segKey := func(a, c int64) [2]int64 { return [2]int64{min(a, c), max(a, c)} }

	walk := func(start int64, first halfEdge) {
		p := &Path{ID: len(b.net.Paths) + 1, From: start, NodeIDs: []int64{start}}
		prev, cur := start, first
		for {
			visited[segKey(prev, cur.to)] = true
			p.NodeIDs = append(p.NodeIDs, cur.to)
			p.segWays = append(p.segWays, cur.way)
			p.segForward = append(p.segForward, cur.forward)
			if _, isNode := b.net.Nodes[cur.to]; isNode {
				break
			}
			// Zwischenpunkt mit Grad 2: das andere Gleisstück nehmen.
			var next halfEdge
			for _, e := range b.adj[cur.to] {
				if e.to != prev {
					next = e
				}
			}
			prev, cur = cur.to, next
		}
		p.To = p.NodeIDs[len(p.NodeIDs)-1]
		b.finishPath(p)
	}

	for _, id := range sortedKeys(b.net.Nodes) {
		for _, e := range b.adj[id] {
			if !visited[segKey(id, e.to)] {
				walk(id, e)
			}
		}
	}
	// Übrig bleiben geschlossene Ringe ohne jeden Knoten (z. B. eine Wendeschleife,
	// deren Weiche fehlt). Dort setzen wir einen künstlichen Knoten.
	for _, id := range sortedKeys(b.adj) {
		for _, e := range b.adj[id] {
			if visited[segKey(id, e.to)] {
				continue
			}
			b.net.Nodes[id] = &Node{ID: id, Kind: KindJoint, Point: b.point(id), Degree: len(b.adj[id])}
			b.issue("ring_without_switch", "Geschlossener Gleisring ohne Weiche", "node", id, b.point(id))
			walk(id, e)
		}
	}
}

func (b *builder) finishPath(p *Path) {
	p.Points = make([]geo.Point, len(p.NodeIDs))
	p.Cum = make([]float64, len(p.NodeIDs))
	for i, id := range p.NodeIDs {
		p.Points[i] = b.point(id)
		if i > 0 {
			p.Cum[i] = p.Cum[i-1] + geo.Distance(p.Points[i-1], p.Points[i])
		}
	}
	p.Length = p.Cum[len(p.Cum)-1]
	p.Attrs = attrsFromTags(p.segWays[0].Tags)
	p.Speeds = pathSpeeds(p)
	for _, w := range p.segWays {
		if len(p.WayIDs) == 0 || p.WayIDs[len(p.WayIDs)-1] != w.ID {
			p.WayIDs = append(p.WayIDs, w.ID)
		}
	}
	b.net.Paths = append(b.net.Paths, p)
	b.ends[p.From] = append(b.ends[p.From], PathEnd{Path: p.ID, End: 0})
	b.ends[p.To] = append(b.ends[p.To], PathEnd{Path: p.ID, End: 1})
}

func (b *builder) path(id int) *Path { return b.net.Paths[id-1] }

// endBearing liefert die Richtung, in die ein Pfad von seinem Ende aus wegführt.
// Wir messen nicht am ersten Abschnitt, sondern an einem Punkt etwas entfernt,
// damit kleine Mapping-Ungenauigkeiten direkt an der Weiche nicht stören.
func (b *builder) endBearing(pe PathEnd) float64 {
	p := b.path(pe.Path)
	sample := 20.0
	if p.Attrs.Railway == "tram" {
		sample = 8
	}
	sample = min(sample, p.Length)
	line := p.Points
	if pe.End == 1 {
		line = geo.Reverse(line)
	}
	return geo.Bearing(line[0], geo.PointAlong(line, sample))
}

// buildTransitions legt fest, zwischen welchen Pfad-Enden ein Zug durchfahren darf.
func (b *builder) buildTransitions() {
	for _, id := range sortedKeys(b.ends) {
		node := b.net.Nodes[id]
		if node.Kind == KindEnd {
			continue // Prellbock/Gleisende: kein Durchfahren
		}
		// Standseilbahnen: keine Übergänge – Züge fahren dort nicht (siehe trackTypes)
		ends := slices.DeleteFunc(slices.Clone(b.ends[id]), func(pe PathEnd) bool { return b.path(pe.Path).Attrs.Railway == "funicular" })
		if len(ends) == 0 {
			continue // nur Standseilbahn
		}
		bearings := make([]float64, len(ends))
		for i, pe := range ends {
			bearings[i] = b.endBearing(pe)
		}
		angle := func(i, j int) float64 { return geo.AngleBetween(bearings[i], bearings[j]) }

		var found []Transition
		if node.Kind == KindCrossing {
			found = b.crossingTransitions(id, ends, angle)
		} else {
			for i := range ends {
				for j := i + 1; j < len(ends); j++ {
					a := angle(i, j)
					if a >= b.opts.MinTransitionAngle &&
						gaugesCompatible(b.path(ends[i].Path).Attrs.Gauge, b.path(ends[j].Path).Attrs.Gauge) {
						found = append(found, Transition{Node: id, A: ends[i], B: ends[j], Angle: a})
					}
				}
			}
		}
		b.net.Transitions = append(b.net.Transitions, found...)
		b.checkTransitions(node, ends, found)
	}
}

// crossingTransitions verbindet an einer Kreuzung nur die gegenüberliegenden Enden.
//
// Erste Wahl ist die OSM-Struktur: Läuft ein Way durch den Kreuzungspunkt hindurch,
// gehören seine beiden Enden zusammen. Das ist zuverlässiger als Winkel – bei spitz
// kreuzenden, gekrümmten Straßenbahngleisen kann das "falsche" Paar geradliniger wirken.
// Nur Enden, die so nicht zuzuordnen sind (Ways enden an der Kreuzung), werden über
// den Winkel gepaart.
func (b *builder) crossingTransitions(nodeID int64, ends []PathEnd, angle func(i, j int) float64) []Transition {
	var found []Transition
	paired := make([]bool, len(ends))

	perWay := make(map[int64][]int) // Way-ID → Indizes der Enden
	for i, pe := range ends {
		perWay[b.endWay(pe).ID] = append(perWay[b.endWay(pe).ID], i)
	}
	for _, wayID := range sortedKeys(perWay) {
		if idx := perWay[wayID]; len(idx) == 2 {
			i, j := idx[0], idx[1]
			found = append(found, Transition{Node: nodeID, A: ends[i], B: ends[j], Angle: angle(i, j)})
			paired[i], paired[j] = true, true
		}
	}

	// Rückfall: übrige Enden paarweise über den Winkel – das geradeste Paar zuerst, dann das
	// geradeste der übrigen. (Früher suchte jedes Ende nacheinander seinen geradesten Partner;
	// an spitzen Kreuzungen hinter einer Weiche, etwa Nürnberg Allersberger Straße/Wodanstraße,
	// node/1696880262, blieb der Bogen dann unverbunden, wenn sein Wunschpartner schon vergeben war.)
	type cand struct {
		i, j int
		a    float64
	}
	var cands []cand
	for i := range ends {
		for j := i + 1; j < len(ends); j++ {
			if !paired[i] && !paired[j] && angle(i, j) >= 150 &&
				gaugesCompatible(b.path(ends[i].Path).Attrs.Gauge, b.path(ends[j].Path).Attrs.Gauge) {
				cands = append(cands, cand{i, j, angle(i, j)})
			}
		}
	}
	sort.SliceStable(cands, func(x, y int) bool { return cands[x].a > cands[y].a })
	for _, c := range cands {
		if !paired[c.i] && !paired[c.j] {
			found = append(found, Transition{Node: nodeID, A: ends[c.i], B: ends[c.j], Angle: c.a})
			paired[c.i], paired[c.j] = true, true
		}
	}
	return found
}

// endWay liefert den OSM-Way, auf dem ein Pfad an diesem Ende liegt.
func (b *builder) endWay(pe PathEnd) *osmdata.Way {
	p := b.path(pe.Path)
	if pe.End == 0 {
		return p.segWays[0]
	}
	return p.segWays[len(p.segWays)-1]
}

// checkTransitions meldet Knoten, deren Geometrie nicht zum erwarteten Muster passt.
func (b *builder) checkTransitions(node *Node, ends []PathEnd, found []Transition) {
	connected := make(map[PathEnd]int)
	for _, t := range found {
		connected[t.A]++
		connected[t.B]++
	}
	switch {
	case node.Kind == KindSwitch && len(ends) == 3:
		// Erwartet: eine Spitze, die mit beiden Strängen verbunden ist.
		if len(found) != 2 {
			b.issue("switch_geometry",
				fmt.Sprintf("Weiche mit %d statt 2 möglichen Fahrwegen – Winkel prüfen", len(found)),
				"node", node.ID, node.Point)
		}
	case len(ends) == 2 && len(found) == 0:
		b.issue("sharp_kink", "Spitzer Knick zwischen zwei Gleisstücken – nicht befahrbar", "node", node.ID, node.Point)
	}
	if len(ends) >= 2 {
		for _, pe := range ends {
			if connected[pe] == 0 && !(len(ends) == 2 && len(found) == 0) {
				b.issue("dead_branch", fmt.Sprintf("Pfad %d hat an diesem Knoten keinen befahrbaren Übergang", pe.Path),
					"node", node.ID, node.Point)
			}
		}
	}
}

func sortedKeys[V any](m map[int64]V) []int64 {
	keys := make([]int64, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	slices.Sort(keys)
	return keys
}

// pathSpeeds: Höchstgeschwindigkeit entlang des Pfades aus jedem OSM-Way (ein Pfad kann über
// mehrere Ways mit verschiedener maxspeed laufen – vorher galt die des ersten für den ganzen Pfad).
// maxspeed:forward/backward gelten in bzw. gegen die Richtung des Ways und werden auf die
// Pfadrichtung umgerechnet.
func pathSpeeds(p *Path) []network.SpeedSeg {
	var out []network.SpeedSeg
	for i, w := range p.segWays {
		all := network.ParseMaxspeed(w.Tags["maxspeed"])
		fwd, bwd := all, all
		if v := network.ParseMaxspeed(w.Tags["maxspeed:forward"]); v > 0 {
			fwd = v
		}
		if v := network.ParseMaxspeed(w.Tags["maxspeed:backward"]); v > 0 {
			bwd = v
		}
		if !p.segForward[i] { // Abschnitt läuft gegen den Way
			fwd, bwd = bwd, fwd
		}
		if n := len(out); n > 0 && out[n-1].Fwd == fwd && out[n-1].Bwd == bwd {
			continue
		}
		out = append(out, network.SpeedSeg{From: math.Round(p.Cum[i]*10) / 10, Fwd: fwd, Bwd: bwd})
	}
	return out
}
