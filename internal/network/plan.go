package network

import (
	"math"
	"slices"

	"trainsimulator/internal/geo"
	"trainsimulator/internal/msg"
)

// Ein Plan ist die stabile Form eines Zuglaufs. Er enthält nur die Absichten des
// Spielers, verankert an OSM-Nodes und Koordinaten – keine Pfad-IDs, denn die werden
// bei jedem Import neu vergeben.
//
// Items ist die Folge der Absichten in Fahrtreihenfolge:
//   - halt:    Halt an einer Halteposition auf freier Strecke (das erste Item ist immer der Start)
//   - switch:  an Weiche Node in Richtung Next abbiegen (freie Strecke)
//   - reverse: an Node wenden (freie Strecke, z. B. Prellbock)
//   - zone:    Bahnhofsbereich: optional Halt (fest oder beliebiges Gleis), dann Ausfahrt
//     Richtung Exit – oder Ende in der Zone (Exit = nil). Den Weg dazwischen bestimmt die
//     Wegsuche, er wird nicht gespeichert.
//
// Zwischen zwei Items ist der Weg eindeutig, weil Pfade keine Verzweigungen haben.
type Plan struct {
	Version int       `json:"version"`
	Start   *PointRef `json:"start,omitempty"` // Abfahrtsrichtung, wenn der Start nicht in einer Zone liegt
	Items   []Item    `json:"items"`
	Length  float64   `json:"length"` // zur Plausibilitätsprüfung nach dem Nachbauen

	// Nur zum Einlesen alter Pläne (Version 0), siehe legacy.go.
	LegacyDecisions []Item       `json:"decisions,omitempty"`
	LegacyHalts     []legacyHalt `json:"halts,omitempty"`
}

// PlanVersion ist das aktuelle Format; ältere Pläne werden beim Laden umgestellt.
const PlanVersion = 2
const planVersion = PlanVersion

type Item struct {
	Kind     string    `json:"kind"`
	Node     *PointRef `json:"node,omitempty"`
	Next     *PointRef `json:"next,omitempty"`
	Halt     *HaltRef  `json:"halt,omitempty"`
	AnyTrack bool      `json:"any_track,omitempty"`
	Exit     *PointRef `json:"exit,omitempty"`
	Zone     string    `json:"zone,omitempty"` // nur zur Information
	// Via: Weg durch den Bahnhofsbereich Schritt für Schritt (erster Gleispunkt je Schritt) – nur, wenn
	// er vom kürzesten abweicht (Durchfahrt über ein bestimmtes Gleis, selbst gewählter Weg). Lässt er
	// sich nach einem Import nicht mehr nachfahren, gilt wieder der kürzeste.
	Via []PointRef `json:"via,omitempty"`
	// OpHalt: Betriebshalt in diesem Bereich (Knoten auf dem Weg, auch ohne Bahnsteig).
	OpHalt *PointRef `json:"op_halt,omitempty"`
}

// PointRef verweist auf einen Gleispunkt: OSM-Node-ID (falls von OSM, sonst 0) plus Koordinate.
type PointRef struct {
	ID  int64   `json:"id,omitempty"`
	Lon float64 `json:"lon"`
	Lat float64 `json:"lat"`
}

// HaltRef verweist auf eine Halteposition über ihre OSM-Herkunft und Koordinate.
type HaltRef struct {
	OSMType  string  `json:"osm_type,omitempty"`
	OSMID    int64   `json:"osm_id,omitempty"`
	Lon      float64 `json:"lon"`
	Lat      float64 `json:"lat"`
	Name     string  `json:"name,omitempty"`
	TrackRef string  `json:"track_ref,omitempty"`
}

// Halts liefert alle Halte des Plans in Fahrtreihenfolge (für Anzeige).
func (p Plan) Halts() []HaltRef {
	out := []HaltRef{}
	if p.IsLegacy() {
		for _, h := range p.LegacyHalts {
			out = append(out, h.HaltRef)
		}
		return out
	}
	for _, it := range p.Items {
		if it.Halt != nil {
			out = append(out, *it.Halt)
		}
		if it.OpHalt != nil { // Betriebshalt: gehört zur Halteliste (Namen je Halt), ohne Station
			out = append(out, HaltRef{Name: OpHaltName(it.Zone), Lon: it.OpHalt.Lon, Lat: it.OpHalt.Lat})
		}
	}
	return out
}

// OpHaltName: Anzeigename eines Betriebshalts im Bahnhofsbereich zone.
func OpHaltName(zone string) string {
	if zone == "" {
		return "Betriebshalt"
	}
	return "Betriebshalt " + zone
}

const (
	nodeMatchRadius  = 10.0 // Meter: Knoten über Koordinate wiederfinden
	pointMatchRadius = 5.0  // Meter: Gleispunkt über Koordinate wiederfinden
	stopMatchRadius  = 50.0 // Meter: Halteposition gleicher Herkunft wiederfinden
	stopAnyRadius    = 15.0 // Meter: beliebige Halteposition wiederfinden
)

func (g *Graph) nodeRef(id int64) *PointRef {
	n := g.Nodes[id]
	ref := &PointRef{Lon: n.Lon, Lat: n.Lat}
	if id > 0 {
		ref.ID = id
	}
	return ref
}

func (g *Graph) haltRef(node int64) *HaltRef {
	s := g.StopAt(node)
	return &HaltRef{OSMType: s.OSMType, OSMID: s.OSMID, Lon: s.Lon, Lat: s.Lat, Name: s.Name, TrackRef: s.TrackRef}
}

// firstPoint liefert den ersten Gleispunkt nach dem Einfahrtsknoten eines Schritts.
func (g *Graph) firstPoint(s Step) *PointRef {
	p := g.Paths[s.Path]
	i := 1
	if s.Dir < 0 {
		i = len(p.NodeIDs) - 2
	}
	ref := &PointRef{Lon: p.Coords[i][0], Lat: p.Coords[i][1]}
	if p.NodeIDs[i] > 0 {
		ref.ID = p.NodeIDs[i]
	}
	return ref
}

// ── Plan erzeugen ────────────────────────────────────────────────────────────

// PlanFor erzeugt aus einem (gültigen) Zuglauf seinen stabilen Plan.
func (g *Graph) PlanFor(r Route) (Plan, error) {
	if err := g.Validate(r); err != nil {
		return Plan{}, err
	}
	plan := Plan{Version: planVersion, Length: g.Length(r)}
	halts := make(map[int]bool, len(r.Halts))
	for _, h := range r.Halts {
		halts[h] = true
	}
	anyTrack := make(map[int]bool, len(r.AnyTrack))
	for _, h := range r.AnyTrack {
		anyTrack[h] = true
	}
	anyPass := make(map[int]bool, len(r.AnyPass))
	for _, h := range r.AnyPass {
		anyPass[h] = true
	}
	opHalts := make(map[int]bool, len(r.OpHalts))
	for _, h := range r.OpHalts {
		opHalts[h] = true
	}

	passAt := make(map[int]zonePass) // Einfahrtsposition → Zonenabschnitt
	for _, zp := range g.zonePasses(r) {
		passAt[zp.from] = zp
	}

	plan.Items = append(plan.Items, Item{Kind: "halt", Halt: g.haltRef(g.NodeAt(r, 0)), AnyTrack: anyTrack[0]})
	if _, ok := passAt[0]; !ok {
		plan.Start = g.firstPoint(r.Steps[0])
	}

	for pos := 0; pos <= len(r.Steps); {
		if zp, ok := passAt[pos]; ok {
			it := Item{Kind: "zone", Zone: zp.zone.Name}
			for h := zp.from; h <= zp.to; h++ {
				switch {
				case halts[h] && opHalts[h]:
					it.OpHalt = g.nodeRef(g.NodeAt(r, h))
				case halts[h] && !(zp.startHere && h == 0):
					it.Halt = g.haltRef(g.NodeAt(r, h))
					it.AnyTrack = anyTrack[h]
				}
			}
			if zp.exitStep >= 0 {
				it.Exit = g.firstPoint(r.Steps[zp.exitStep])
			}
			if it.Halt == nil && anyPass[zp.from] {
				it.AnyTrack = true // Durchfahrt auf beliebigem Gleis
			}
			it.Via = g.zoneVia(r, zp, it)
			plan.Items = append(plan.Items, it)
			if zp.exitStep < 0 {
				break
			}
			pos = zp.exitStep + 1 // Knoten nach dem Ausfahrtsschritt
			continue
		}

		node := g.NodeAt(r, pos)
		if pos > 0 && halts[pos] {
			plan.Items = append(plan.Items, Item{Kind: "halt", Halt: g.haltRef(node)})
		}
		if pos > 0 && pos < len(r.Steps) {
			cur, next := r.Steps[pos-1], r.Steps[pos]
			switch {
			case isReversal(cur, next):
				plan.Items = append(plan.Items, Item{Kind: "reverse", Node: g.nodeRef(node)})
			case len(g.Continuations(cur)) > 1:
				plan.Items = append(plan.Items, Item{Kind: "switch", Node: g.nodeRef(node), Next: g.firstPoint(next)})
			}
		}
		pos++
	}
	return plan, nil
}

// ── Plan nachbauen ───────────────────────────────────────────────────────────

// Resolve baut aus einem Plan den Zuglauf auf diesem Netz nach.
// Klappt das nicht (z. B. Weiche abgebaut), kommt ein Fehler mit Begründung zurück.
func (g *Graph) Resolve(plan Plan) (Route, error) {
	if plan.Version != planVersion || len(plan.Items) < 2 || plan.Items[0].Kind != "halt" {
		return Route{}, msg.New("net.badFormat")
	}
	start, ok := g.findStop(*plan.Items[0].Halt)
	if !ok {
		return Route{}, msg.New("net.startGone", "name", plan.Items[0].Halt.Name)
	}
	rb := &routeBuilder{g: g, route: Route{Halts: []int{0}}}
	if plan.Items[0].AnyTrack {
		rb.route.AnyTrack = []int{0} // Start auf beliebigem Gleis
	}
	idx := 1

	if z := g.ZoneOf(start); z != nil {
		done, err := rb.zone(z, g.Departures(start), plan.Items[idx])
		if err != nil {
			return Route{}, err
		}
		idx++
		if done {
			return rb.finish(idx, len(plan.Items))
		}
	} else {
		if plan.Start == nil {
			return Route{}, msg.New("net.noDepartureDir")
		}
		first, ok := g.matchStep(g.Departures(start), *plan.Start)
		if !ok {
			return Route{}, msg.New("net.departureGone")
		}
		rb.route.Steps = append(rb.route.Steps, first)
	}

	for guard := 0; guard < 100000; guard++ {
		cur := rb.route.Steps[len(rb.route.Steps)-1]
		node := g.Exit(cur)
		pos := len(rb.route.Steps)
		var item *Item
		if idx < len(plan.Items) {
			item = &plan.Items[idx]
		}

		// Einfahrt in einen Bahnhofsbereich.
		if z := g.ZoneOf(node); z != nil && !z.Internal(cur) {
			if item == nil || item.Kind != "zone" {
				return Route{}, msg.New("net.zoneNoInfo", "zone", z.Name)
			}
			done, err := rb.zone(z, g.Continuations(cur), *item)
			if err != nil {
				return Route{}, err
			}
			idx++
			if done {
				return rb.finish(idx, len(plan.Items))
			}
			continue
		}

		// Halt auf freier Strecke.
		if item != nil && item.Kind == "halt" {
			if hn, ok := g.findStop(*item.Halt); ok && hn == node {
				rb.route.Halts = append(rb.route.Halts, pos)
				idx++
				if idx == len(plan.Items) {
					return rb.route, nil
				}
				item = &plan.Items[idx]
			}
		}

		options := g.Continuations(cur)
		var next Step
		atItem := item != nil && item.Node != nil && g.nodeMatches(*item.Node, node)
		switch {
		case atItem && item.Kind == "reverse":
			if !g.CanShunt(node) {
				return Route{}, msg.New("net.noReverseAt", "node", node)
			}
			next = Step{Path: cur.Path, Dir: -cur.Dir}
			idx++
		case atItem && item.Kind == "switch":
			// Auch wenn nur noch eine Fortsetzung übrig ist: Sie muss die gespeicherte sein.
			if next, ok = g.matchStep(options, *item.Next); !ok {
				return Route{}, msg.New("net.trackGone", "node", node)
			}
			idx++
		case len(options) == 1:
			next = options[0]
		case len(options) == 0:
			return Route{}, msg.New("net.trackEnds", "node", node)
		default:
			return Route{}, msg.New("net.newOptions", "node", node, "n", len(options))
		}
		rb.route.Steps = append(rb.route.Steps, next)
	}
	return Route{}, msg.New("net.loop")
}

type routeBuilder struct {
	g     *Graph
	route Route
}

func (rb *routeBuilder) finish(idx, n int) (Route, error) {
	if idx != n {
		return Route{}, msg.New("net.leftover", "n", n-idx)
	}
	return rb.route, nil
}

// zone baut den Weg durch einen Bahnhofsbereich: optional zum Halt, dann zur Ausfahrt.
// starts sind die möglichen ersten Schritte (nach der Einfahrt bzw. ab dem Start).
// done = true, wenn der Zuglauf in der Zone endet.
func (rb *routeBuilder) zone(z *Zone, starts []Step, it Item) (done bool, err error) {
	if it.Kind != "zone" {
		return false, msg.New("net.zoneNoInfo", "zone", z.Name)
	}
	if len(it.Via) > 0 {
		if done, ok := rb.zoneByVia(z, starts, it); ok {
			return done, nil
		}
	}
	return rb.zoneDefault(z, starts, it)
}

// zoneDefault: der kürzeste Weg durch den Bereich (zum Halt, dann zur Ausfahrt).
func (rb *routeBuilder) zoneDefault(z *Zone, starts []Step, it Item) (done bool, err error) {
	g := rb.g
	exitOK := func(s Step) bool { return it.Exit != nil && g.pointMatches(*it.Exit, g.firstPoint(s)) }

	type candidate struct {
		steps    []Step
		haltIdx  int // Index in steps, nach dem gehalten wird (-1 = kein Halt)
		cost     float64
		haltNode int64
	}
	var best *candidate
	consider := func(c candidate) {
		if best == nil || c.cost < best.cost {
			best = &c
		}
	}

	if it.Halt == nil {
		// Durchfahrt (oder Abfahrt aus der Startzone) direkt zur Ausfahrt.
		for exit, path := range g.ZoneExits(z, starts) {
			if exitOK(exit) {
				consider(candidate{steps: path, haltIdx: -1, cost: g.pathCost(path)})
			}
		}
	} else {
		targets, err := rb.haltTargets(z, it)
		if err != nil {
			return false, err
		}
		toHalt := g.ZoneHalts(z, starts)
		for _, t := range targets {
			legA, ok := toHalt[t]
			if !ok {
				continue
			}
			if it.Exit == nil {
				consider(candidate{steps: legA, haltIdx: len(legA) - 1, cost: g.pathCost(legA), haltNode: t})
				continue
			}
			for exit, legB := range g.ZoneExits(z, g.DeparturesAfterHalt(legA[len(legA)-1])) {
				if exitOK(exit) {
					steps := append(slices.Clone(legA), legB...)
					consider(candidate{steps: steps, haltIdx: len(legA) - 1, cost: g.pathCost(steps), haltNode: t})
				}
			}
		}
	}

	if best == nil {
		what := msg.New("net.wp.exit")
		if it.Halt != nil {
			what = msg.New("net.wayVia", "name", it.Halt.Name, "track", it.Halt.TrackRef)
		}
		return false, msg.New("net.zoneImpossible", "zone", z.Name, "what", what)
	}

	opIdx := -1
	if it.OpHalt != nil {
		if opIdx = rb.opHaltIndex(best.steps, *it.OpHalt); opIdx < 0 {
			return false, msg.New("net.opHaltOffPath", "zone", z.Name)
		}
	}
	base := len(rb.route.Steps)
	rb.route.Steps = append(rb.route.Steps, best.steps...)
	rb.addOpHalt(base, opIdx)
	if it.Halt == nil && it.AnyTrack && it.Exit != nil && base > 0 {
		rb.route.AnyPass = append(rb.route.AnyPass, base) // Durchfahrt auf beliebigem Gleis
	}
	if best.haltIdx >= 0 {
		pos := base + best.haltIdx + 1
		rb.route.Halts = append(rb.route.Halts, pos)
		if it.AnyTrack {
			rb.route.AnyTrack = append(rb.route.AnyTrack, pos)
		}
	}
	return it.Exit == nil, nil
}

// zoneVia: der Weg durch den Bereich als Gleispunkte – nil, wenn der Nachbau ohnehin denselben
// (kürzesten) Weg fände.
func (g *Graph) zoneVia(r Route, zp zonePass, it Item) []PointRef {
	if it.AnyTrack {
		return nil // Gleis egal: welches Gleis, entscheidet ohnehin der Betrieb
	}
	var starts []Step
	if zp.from == 0 {
		starts = g.Departures(g.NodeAt(r, 0))
	} else {
		starts = g.Continuations(r.Steps[zp.from-1])
	}
	end := len(r.Steps)
	if zp.exitStep >= 0 {
		end = zp.exitStep
	}
	inside := r.Steps[zp.from:end]
	rb := &routeBuilder{g: g}
	if _, err := rb.zoneDefault(g.ZoneOf(g.NodeAt(r, zp.from)), starts, it); err == nil {
		want := r.Steps[zp.from:min(end+1, len(r.Steps))]
		if slices.Equal(rb.route.Steps, want) {
			return nil
		}
	}
	via := make([]PointRef, len(inside))
	for i, st := range inside {
		via[i] = *g.firstPoint(st)
	}
	return via
}

// zoneByVia folgt dem gespeicherten Weg (Item.Via) Schritt für Schritt; ok = false, wenn das nicht mehr geht.
func (rb *routeBuilder) zoneByVia(z *Zone, starts []Step, it Item) (done, ok bool) {
	g := rb.g
	var steps []Step
	opts := starts
	for _, v := range it.Via {
		st, found := g.matchStep(opts, v)
		if !found {
			return false, false
		}
		steps = append(steps, st)
		node := g.Exit(st)
		opts = g.Continuations(st)
		if g.CanShunt(node) { // selbst gewählter Weg im Bereich: auch Rangierwenden
			opts = append(opts, Step{Path: st.Path, Dir: -st.Dir})
		}
	}
	if it.Exit != nil {
		st, found := g.matchStep(opts, *it.Exit)
		if !found {
			return false, false
		}
		steps = append(steps, st)
	}
	haltIdx := -1
	if it.Halt != nil {
		targets, err := rb.haltTargets(z, it)
		if err != nil {
			return false, false
		}
		for i, st := range steps {
			if slices.Contains(targets, g.Exit(st)) {
				haltIdx = i
				break
			}
		}
		if haltIdx < 0 {
			return false, false
		}
	}
	opIdx := -1
	if it.OpHalt != nil {
		if opIdx = rb.opHaltIndex(steps, *it.OpHalt); opIdx < 0 {
			return false, false
		}
	}
	base := len(rb.route.Steps)
	rb.route.Steps = append(rb.route.Steps, steps...)
	if haltIdx >= 0 {
		pos := base + haltIdx + 1
		rb.route.Halts = append(rb.route.Halts, pos)
		if it.AnyTrack {
			rb.route.AnyTrack = append(rb.route.AnyTrack, pos)
		}
	}
	rb.addOpHalt(base, opIdx)
	return it.Exit == nil, true
}

// opHaltIndex: Index des Schritts, an dessen Ende der Betriebshalt liegt (-1 = nicht auf dem Weg).
func (rb *routeBuilder) opHaltIndex(steps []Step, ref PointRef) int {
	for i, st := range steps[:max(0, len(steps)-1)] { // nicht am Ausfahrtsschritt
		if rb.g.nodeMatches(ref, rb.g.Exit(st)) {
			return i
		}
	}
	return -1
}

func (rb *routeBuilder) addOpHalt(base, idx int) {
	if idx < 0 {
		return
	}
	pos := base + idx + 1
	rb.route.Halts = append(rb.route.Halts, pos)
	rb.route.OpHalts = append(rb.route.OpHalts, pos)
}

// haltTargets: in Frage kommende Haltepositionen (Knoten) in der Zone.
func (rb *routeBuilder) haltTargets(z *Zone, it Item) ([]int64, error) {
	g := rb.g
	if it.AnyTrack {
		var out []int64
		station := g.haltStation(*it.Halt)
		for _, s := range g.Stops {
			if z.Nodes[s.Node] && (s.Name == it.Halt.Name || station != 0 && s.Station == station) {
				out = append(out, s.Node)
			}
		}
		if len(out) == 0 {
			return nil, msg.New("net.zoneNoStop", "zone", z.Name, "name", it.Halt.Name)
		}
		return out, nil
	}
	node, ok := g.findStop(*it.Halt)
	if !ok || !z.Nodes[node] {
		return nil, msg.New("net.haltTrackGone", "name", it.Halt.Name, "track", it.Halt.TrackRef)
	}
	return []int64{node}, nil
}

// haltStation: Station der gespeicherten Halteposition (0, wenn sie nicht mehr da ist). Halte „beliebiges
// Gleis“ finden ihre Gleise über den Namen und – falls die Station nach einem Import anders heißt
// („Emden Hauptbahnhof“ → „Emden Hbf“) – über diese Station.
func (g *Graph) haltStation(h HaltRef) int {
	if node, ok := g.findStop(h); ok {
		if s := g.StopAt(node); s != nil {
			return s.Station
		}
	}
	return 0
}

// ── Wiederfinden über OSM-Referenzen ─────────────────────────────────────────

func (g *Graph) pointMatches(ref PointRef, p *PointRef) bool {
	if ref.ID != 0 && p.ID != 0 {
		return ref.ID == p.ID
	}
	return dist(p.Lon, p.Lat, ref.Lon, ref.Lat) <= pointMatchRadius
}

func (g *Graph) nodeMatches(ref PointRef, node int64) bool {
	if ref.ID != 0 {
		return ref.ID == node
	}
	n := g.Nodes[node]
	return dist(n.Lon, n.Lat, ref.Lon, ref.Lat) <= nodeMatchRadius
}

// matchStep wählt den Schritt, dessen erster Gleispunkt zur Referenz passt.
func (g *Graph) matchStep(options []Step, ref PointRef) (Step, bool) {
	if ref.ID != 0 {
		for _, s := range options {
			if g.firstPoint(s).ID == ref.ID {
				return s, true
			}
		}
	}
	best, bestDist := Step{}, pointMatchRadius
	found := false
	for _, s := range options {
		fp := g.firstPoint(s)
		if d := dist(fp.Lon, fp.Lat, ref.Lon, ref.Lat); d <= bestDist {
			best, bestDist, found = s, d, true
		}
	}
	return best, found
}

// findStop sucht die Halteposition: bevorzugt gleiche OSM-Herkunft, sonst die nächste.
// findStop sucht die Halteposition zu h. Die Suche läuft über alle Halte des Netzes (bundesweit
// zehntausende) – der Betrieb fragt dieselben Positionen in jedem Takt viele Male ab, daher gemerkt.
func (g *Graph) findStop(h HaltRef) (int64, bool) {
	if v, ok := g.stopMemo.Load(h); ok {
		hit := v.(stopHit)
		return hit.node, hit.ok
	}
	node, ok := g.searchStop(h)
	g.stopMemo.Store(h, stopHit{node, ok})
	return node, ok
}

type stopHit struct {
	node int64
	ok   bool
}

// stopBoxDeg: grobe Vorauswahl vor der genauen Distanz – deutlich mehr als stopMatchRadius
// (50 m ≈ 0,00045° Breite, bis 60° Breite ≈ 0,0009° Länge).
const stopBoxDeg = 0.002

func (g *Graph) searchStop(h HaltRef) (int64, bool) {
	var best *Stop
	bestDist := math.Inf(1)
	for _, s := range g.Stops {
		if math.Abs(s.Lat-h.Lat) > stopBoxDeg || math.Abs(s.Lon-h.Lon) > stopBoxDeg {
			continue
		}
		d := dist(s.Lon, s.Lat, h.Lon, h.Lat)
		sameOrigin := h.OSMID != 0 && s.OSMType == h.OSMType && s.OSMID == h.OSMID
		if (sameOrigin && d <= stopMatchRadius) || d <= stopAnyRadius {
			if sameOrigin {
				d /= 10 // gleiche Herkunft bevorzugen
			}
			if d < bestDist {
				best, bestDist = s, d
			}
		}
	}
	if best == nil {
		return 0, false
	}
	return best.Node, true
}

func dist(lon1, lat1, lon2, lat2 float64) float64 { return geo.Meters(lon1, lat1, lon2, lat2) }
