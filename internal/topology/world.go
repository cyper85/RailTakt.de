package topology

// Spielwelt mit Kerngebiet und Rand (docs/spielkonzept.md, Abschnitt 11a-2):
//
//   - Spielbar sind nur Bahnhöfe im Kerngebiet (z. B. Deutschland).
//   - Gleise bleiben bis Options.Margin (15 km) jenseits der Grenze, damit Strecken, die die Grenze
//     mehrfach kreuzen, ganz bleiben. Weiter draußen wird abgeschnitten.
//   - Übergabebahnhöfe: Von jedem Grenzübergang aus (Gleis vom Kerngebiet nach draußen) ist der erste
//     Bahnhof jenseits der Grenze ein Übergabebahnhof. Reine Haltepunkte (railway=halt) zählen nur,
//     wenn bis zum Rand kein richtiger Bahnhof mehr kommt (Salzburg Hbf statt Liefering). Liegt bis
//     zum Rand gar keiner, entsteht an der Grenze ein künstlicher („Grenze bei …“). Alle anderen Bahnhöfe draußen entfallen, ihre Gleise bleiben
//     (nur Durchfahrt).
//   - Gleise draußen, die nirgends hinführen (Stummel ohne Übergabebahnhof), und Teilnetze ohne
//     Verbindung ins Kerngebiet fallen weg.

import (
	"fmt"
	"log"
	"math"
	"slices"
	"time"

	"trainsimulator/internal/geo"
)

// Übergabebahnhof: was er der Welt „draußen“ abnimmt bzw. liefert.
const (
	HandoverPassengers = "passengers" // nur Fahrgäste (Nebenstrecken, Straßen- und Stadtbahnen)
	HandoverAll        = "all"        // auch Güter und Fernverkehr (Hauptstrecken, usage=main)
)

// stationWall: So nah an einer Halteposition eines Bahnhofs draußen gilt ein Gleis als „am Bahnhof“ –
// auch Gleise ohne Bahnsteig (Durchfahr- und Gütergleise) führen nicht an ihm vorbei.
const stationWall = 200.0

// applyWorld wirkt nur mit Kerngebiet (Options.Core); sonst bleibt alles wie beim Rechteck.
func (b *builder) applyWorld() {
	core := b.opts.Core
	if core == nil {
		return
	}
	t0 := time.Now()
	step := func(what string) { log.Printf("Spielwelt: %s (%s)", what, time.Since(t0).Round(time.Millisecond)) }
	inCore := make(map[int64]bool, len(b.adj))
	for id := range b.adj {
		inCore[id] = core.Contains(b.point(id))
	}

	// 1. Gleise jenseits des Rands abschneiden; die letzten Knoten davor merken (Strecke führt weiter)
	far := make(map[int64]bool)
	for id := range b.adj {
		if !inCore[id] && !core.Within(b.point(id), b.opts.Margin) {
			far[id] = true
		}
	}
	cut := make(map[int64]bool)
	for id := range far {
		for _, e := range b.adj[id] {
			if !far[e.to] {
				cut[e.to] = true
			}
		}
	}
	b.removeNodes(far)
	b.net.Stats["world.cut_nodes"] = len(far)
	step(fmt.Sprintf("%d Knoten jenseits des Rands entfernt", len(far)))

	// 2. Bahnhöfe draußen und ihre „Mauer“ (Knoten nahe ihrer Haltepositionen)
	stationByID := make(map[int]*Station, len(b.net.Stations))
	outside := make(map[int]bool)
	for _, st := range b.net.Stations {
		stationByID[st.ID] = st
		if !core.Contains(st.Point) {
			outside[st.ID] = true
		}
	}
	type cell struct{ x, y int }
	cellOf := func(p geo.Point) cell { return cell{int(math.Floor(p.Lon / 0.005)), int(math.Floor(p.Lat / 0.005))} }
	grid := make(map[cell][]*StopPosition)
	for _, sp := range b.net.Stops {
		if outside[sp.Station] && !b.freightNodes[sp.Node] {
			c := cellOf(sp.Point)
			grid[c] = append(grid[c], sp)
		}
	}
	// Nur Bahnhöfe der eigenen Verkehrsart halten ein Gleis auf (die Tram-Haltestelle neben der
	// Eisenbahnbrücke Kehl – Straßburg nicht die Eisenbahn).
	wallOf := func(id int64, tram bool) int {
		p := b.point(id)
		c := cellOf(p)
		best, bestD := 0, stationWall
		for dx := -1; dx <= 1; dx++ {
			for dy := -1; dy <= 1; dy++ {
				for _, sp := range grid[cell{c.x + dx, c.y + dy}] {
					if (stationByID[sp.Station].Mode == "tram") != tram {
						continue
					}
					if d := geo.Distance(p, sp.Point); d < bestD {
						best, bestD = sp.Station, d
					}
				}
			}
		}
		return best
	}

	// 3. Von jedem Grenzübergang nach draußen laufen, bis ein Bahnhof erreicht ist – über reine
	//    Haltepunkte hinweg (Ersatz, falls bis zum Rand kein richtiger Bahnhof kommt). Übergänge, deren
	//    Bereiche sich berühren, bilden eine Gruppe (z. B. die beiden Gleise einer Strecke).
	type crossing struct {
		inner, outer int64
		main, tram   bool
	}
	var crossings []crossing
	for _, id := range sortedKeys(b.adj) {
		if !inCore[id] {
			continue
		}
		for _, e := range b.adj[id] {
			if !inCore[e.to] {
				crossings = append(crossings, crossing{inner: id, outer: e.to,
					main: e.way.Tags["usage"] == "main", tram: isTramWay(e)})
			}
		}
	}
	parent := make([]int, len(crossings))
	for i := range parent {
		parent[i] = i
	}
	var find func(int) int
	find = func(i int) int {
		for parent[i] != i {
			parent[i] = parent[parent[i]]
			i = parent[i]
		}
		return i
	}
	owner := make(map[int64]int) // Knoten draußen → Übergang, der ihn zuerst erreicht hat
	reached := make(map[int][]int)
	halts := make(map[int][]int) // überfahrene Haltepunkte je Übergang (Ersatz)
	leaves := make(map[int]bool)
	for i, c := range crossings {
		if j, ok := owner[c.outer]; ok {
			parent[find(i)] = find(j)
			continue
		}
		owner[c.outer] = i
		type item struct {
			n    int64
			tram bool
		}
		queue := []item{{c.outer, c.tram}}
		for len(queue) > 0 {
			n, tram := queue[0].n, queue[0].tram
			queue = queue[1:]
			if st := wallOf(n, tram); st != 0 {
				if !stationByID[st].Halt {
					reached[i] = append(reached[i], st)
					continue
				}
				if !slices.Contains(halts[i], st) {
					halts[i] = append(halts[i], st)
				}
			}
			adj := b.adj[n]
			if cut[n] || (len(adj) == 1 && b.data.Nodes[n].Tags["railway"] != "buffer_stop") {
				leaves[i] = true // Strecke führt aus dem Rand hinaus (oder die Daten enden)
			}
			for _, e := range adj {
				if inCore[e.to] {
					continue
				}
				if j, ok := owner[e.to]; ok {
					if find(j) != find(i) {
						parent[find(i)] = find(j)
					}
					continue
				}
				owner[e.to] = i
				queue = append(queue, item{e.to, isTramWay(e)})
			}
		}
	}
	for i := range crossings {
		if len(reached[i]) == 0 {
			reached[i] = halts[i]
		}
	}
	step(fmt.Sprintf("%d Grenzübergänge abgesucht", len(crossings)))
	groupStations := make(map[int][]int)
	groupLeaves := make(map[int]bool)
	groupCrossings := make(map[int][]int)
	for i := range crossings {
		g := find(i)
		groupStations[g] = append(groupStations[g], reached[i]...)
		groupLeaves[g] = groupLeaves[g] || leaves[i]
		groupCrossings[g] = append(groupCrossings[g], i)
	}

	// 4. Übergabebahnhöfe kennzeichnen
	handover := make(map[int]bool)
	for _, g := range sortedIntKeys(groupStations) {
		for _, id := range groupStations[g] {
			st := stationByID[id]
			if st.Kind == "freight" || handover[id] {
				continue
			}
			handover[id] = true
			st.Kind = "handover"
			st.Handover = HandoverPassengers
		}
	}
	for _, sp := range b.net.Stops {
		if handover[sp.Station] {
			for _, e := range b.adj[sp.Node] {
				if e.way.Tags["usage"] == "main" && stationByID[sp.Station].Mode == "rail" {
					stationByID[sp.Station].Handover = HandoverAll
				}
			}
		}
	}
	// … und künstliche an der Grenze, wo bis zum Rand kein Bahnhof kommt
	var named []*Station
	for _, st := range b.net.Stations {
		if !outside[st.ID] && st.Kind == "" && st.Name != "" {
			named = append(named, st)
		}
	}
	artificial := 0
	var made []*Station
	for _, g := range sortedIntKeys(groupCrossings) {
		if len(groupStations[g]) > 0 || !groupLeaves[g] {
			continue
		}
		cs := groupCrossings[g]
		first := crossings[cs[0]]
		p := b.point(first.outer)
		mode := "rail"
		if first.tram {
			mode = "tram"
		}
		// Echter Übergabebahnhof derselben Art in der Nähe (anderes Gleis derselben Strecke)? Dann keiner.
		// Ein künstlicher in der Nähe (zweites Gleis)? Dann dessen Halteposition dazu.
		var join *Station
		skip := false
		for _, st := range b.net.Stations {
			if st.Kind != "handover" || st.Mode != mode {
				continue
			}
			d := geo.Distance(p, st.Point)
			if slices.Contains(made, st) && d < 2000 {
				join = st
			} else if !slices.Contains(made, st) && d < 5000 {
				skip = true
			}
		}
		if skip {
			continue
		}
		if join != nil {
			for _, i := range cs {
				if n := crossings[i].outer; !b.stopNodes[n] {
					b.addStop(join, n, SourceGenerated, "", join.Name, "", 0)
				}
			}
			continue
		}
		near := "der Grenze"
		bestD := math.Inf(1)
		for _, st := range named {
			if d := geo.Distance(p, st.Point); d < bestD {
				bestD, near = d, st.Name
			}
		}
		cargo := HandoverPassengers
		for _, i := range cs {
			if crossings[i].main && !crossings[i].tram {
				cargo = HandoverAll
			}
		}
		st := &Station{ID: len(b.net.Stations) + 1, Name: "Grenze bei " + near, Mode: mode, Point: p, Kind: "handover", Handover: cargo}
		b.net.Stations = append(b.net.Stations, st)
		stationByID[st.ID] = st
		handover[st.ID] = true
		made = append(made, st)
		for _, i := range cs {
			n := crossings[i].outer
			if !b.stopNodes[n] {
				b.addStop(st, n, SourceGenerated, "", st.Name, "", 0)
			}
		}
		artificial++
	}

	// 5. Alle anderen Bahnhöfe draußen entfallen (ihre Gleise bleiben)
	drop := make(map[int]bool)
	for id := range outside {
		if !handover[id] {
			drop[id] = true
		}
	}
	b.dropStations(drop)

	// 6. Stummel draußen ohne Übergabebahnhof abbauen, dann Teilnetze ohne Verbindung ins Kerngebiet
	keep := func(id int64) bool { return inCore[id] || b.stopNodes[id] }
	var queue []int64
	for _, id := range sortedKeys(b.adj) {
		if !keep(id) && len(b.adj[id]) <= 1 {
			queue = append(queue, id)
		}
	}
	pruned := 0
	for len(queue) > 0 {
		id := queue[0]
		queue = queue[1:]
		edges, ok := b.adj[id]
		if !ok || len(edges) > 1 {
			continue
		}
		b.removeNodes(map[int64]bool{id: true})
		pruned++
		for _, e := range edges {
			if !keep(e.to) && len(b.adj[e.to]) <= 1 {
				queue = append(queue, e.to)
			}
		}
	}
	linked := make(map[int64]bool)
	var stack []int64
	for id := range b.adj {
		if inCore[id] {
			linked[id] = true
			stack = append(stack, id)
		}
	}
	for len(stack) > 0 {
		id := stack[len(stack)-1]
		stack = stack[:len(stack)-1]
		for _, e := range b.adj[id] {
			if !linked[e.to] {
				linked[e.to] = true
				stack = append(stack, e.to)
			}
		}
	}
	islands := make(map[int64]bool)
	for id := range b.adj {
		if !linked[id] {
			islands[id] = true
		}
	}
	b.removeNodes(islands)
	lost, stopsLost := b.dropDetachedStops()

	n := 0
	for _, st := range b.net.Stations {
		if st.Kind == "handover" {
			n++
		}
	}
	step("Stummel und Inseln abgebaut")
	b.net.Stats["world.crossings"] = len(crossings)
	b.net.Stats["world.handover"] = n
	b.net.Stats["world.handover_artificial"] = artificial
	b.net.Stats["world.stations_dropped"] = len(drop) + len(lost)
	b.net.Stats["world.stops_detached"] = stopsLost
	b.net.Stats["world.stub_nodes_pruned"] = pruned
	b.net.Stats["world.island_nodes_removed"] = len(islands)
}

func isTramWay(e halfEdge) bool {
	return e.way.Tags["railway"] == "tram" || e.way.Tags["railway"] == "light_rail"
}

// removeNodes entfernt Knoten samt ihrer Gleisabschnitte aus dem Gleisnetz.
func (b *builder) removeNodes(set map[int64]bool) {
	for id := range set {
		for _, e := range b.adj[id] {
			if set[e.to] {
				continue
			}
			b.adj[e.to] = slices.DeleteFunc(b.adj[e.to], func(x halfEdge) bool { return x.to == id })
			if len(b.adj[e.to]) == 0 {
				delete(b.adj, e.to)
			}
		}
	}
	for id := range set {
		delete(b.adj, id)
		delete(b.stopNodes, id)
		delete(b.freightNodes, id)
	}
}

// dropDetachedStops entfernt Haltepositionen, deren Knoten beim Zuschneiden weggefallen ist (jenseits
// des Rands, Stummel, Insel oder ohne Gleise übrig geblieben). Bahnhöfe, die dadurch keine
// Halteposition mehr haben, entfallen ebenfalls. Liefert die entfallenen Bahnhöfe und die Zahl der
// entfernten Haltepositionen.
func (b *builder) dropDetachedStops() (map[int]bool, int) {
	lost := make(map[int]bool)
	var stops []*StopPosition
	for _, sp := range b.net.Stops {
		if _, ok := b.adj[sp.Node]; ok {
			stops = append(stops, sp)
			continue
		}
		lost[sp.Station] = true
		delete(b.stopNodes, sp.Node)
		delete(b.freightNodes, sp.Node)
	}
	removed := len(b.net.Stops) - len(stops)
	if removed == 0 {
		return lost, 0
	}
	for i, sp := range stops {
		sp.ID = i + 1
		delete(lost, sp.Station) // mindestens eine Halteposition ist noch am Netz
	}
	b.net.Stops = stops
	b.dropStations(lost)
	return lost, removed
}

// dropStations entfernt Stationen samt Haltepositionen und nummeriert neu (ids = Position + 1).
func (b *builder) dropStations(drop map[int]bool) {
	if len(drop) == 0 {
		return
	}
	renum := make(map[int]int)
	var stations []*Station
	for _, st := range b.net.Stations {
		if drop[st.ID] {
			continue
		}
		renum[st.ID] = len(stations) + 1
		st.ID = len(stations) + 1
		stations = append(stations, st)
	}
	b.net.Stations = stations
	var stops []*StopPosition
	for _, sp := range b.net.Stops {
		if drop[sp.Station] {
			delete(b.stopNodes, sp.Node)
			delete(b.freightNodes, sp.Node)
			continue
		}
		sp.Station = renum[sp.Station]
		sp.ID = len(stops) + 1
		stops = append(stops, sp)
	}
	b.net.Stops = stops
}

// WorldSummary: Übergabebahnhöfe zum Prüfen (Importprotokoll).
func (n *Network) WorldSummary() []string {
	var out []string
	for _, st := range n.Stations {
		if st.Kind == "handover" {
			out = append(out, fmt.Sprintf("%-40s %-5s %-10s %.4f,%.4f  Klasse %d, %.0f Einwohner", st.Name, st.Mode, st.Handover,
				st.Point.Lat, st.Point.Lon, st.SizeClass, st.Residents))
		}
	}
	slices.Sort(out)
	return out
}
