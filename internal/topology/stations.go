package topology

import (
	"cmp"
	"fmt"
	"math"
	"regexp"
	"slices"
	"strconv"
	"strings"

	"trainsimulator/internal/geo"
	"trainsimulator/internal/osmdata"
)

// Suchradien in Metern, getrennt nach Bahn und Straßenbahn.
type radii struct {
	attachStop     float64 // Halteposition ohne stop_area → nächste Station
	attachPlatform float64 // Bahnsteig ohne stop_area → nächste Station
	platformTrack  float64 // Bahnsteig-Geometrie → angrenzendes Gleis
	stationTrack   float64 // Bahnhofspunkt → Gleise (Fallback 3)
	dedupe         float64 // Haltepositionen dichter beieinander werden zusammengefasst
	mergeNearby    float64 // Station ohne eigene Haltepositionen → benachbarte Station mit Haltepositionen
	// sameName: gleichnamige Stationen (z. B. je Fahrtrichtung ein Haltestellenbereich) bis zu diesem
	// Abstand werden eine Station – so groß wie der Umsteigeradius im Fahrgastmodell.
	sameName float64
}

var radiiByMode = map[string]radii{
	"rail": {attachStop: 500, attachPlatform: 400, platformTrack: 8, stationTrack: 150, dedupe: 15, mergeNearby: 200, sameName: 300},
	"tram": {attachStop: 100, attachPlatform: 80, platformTrack: 6, stationTrack: 30, dedupe: 8, mergeNearby: 40, sameName: 300},
	// U-Bahnhöfe: kurze Bahnsteige, oft mehrere Linien übereinander (Berlin Alexanderplatz)
	"subway": {attachStop: 200, attachPlatform: 150, platformTrack: 8, stationTrack: 60, dedupe: 15, mergeNearby: 80, sameName: 250},
	// Schwebebahn: je Richtung ein Bahnsteig an einem eigenen Gleis, Stationen nah beieinander
	"monorail": {attachStop: 120, attachPlatform: 80, platformTrack: 8, stationTrack: 40, dedupe: 15, mergeNearby: 60, sameName: 150},
}

// element ist ein OSM-Objekt (Node oder Way) mit seiner Geometrie.
type element struct {
	osmType string
	id      int64
	tags    map[string]string
	points  []geo.Point
	center  geo.Point
}

// stationGroup sammelt alles, was zu einer Station gehört, bevor Haltepositionen entstehen.
type stationGroup struct {
	station   *element
	name      string
	stops     []int64 // OSM-Nodes auf dem Gleis
	platforms []*element
	mode      string
	center    geo.Point
	relID     int64
	relName   string // Name der stop_area – nur Rückfall (groupName)
}

// pendingInsert ist ein neuer Knoten, der in einen Way eingefügt werden muss.
type pendingInsert struct {
	way    *osmdata.Way
	seg    int
	t      float64
	nodeID int64
}

func isStationTags(t map[string]string) bool {
	switch t["railway"] {
	case "station", "halt", "tram_stop":
		return true
	}
	// public_transport=station gibt es auch für Fähren, Seilbahnen und Busbahnhöfe.
	return t["public_transport"] == "station" &&
		(t["train"] == "yes" || t["tram"] == "yes" || t["light_rail"] == "yes" || t["subway"] == "yes" || t["monorail"] == "yes")
}

func isStopPositionTags(t map[string]string) bool {
	if t["public_transport"] == "stop_position" {
		return true
	}
	switch t["railway"] {
	case "stop", "tram_stop", "halt", "station":
		return true
	}
	return false
}

func isPlatformTags(t map[string]string) bool {
	railYes := t["train"] == "yes" || t["tram"] == "yes" || t["light_rail"] == "yes" || t["subway"] == "yes" || t["monorail"] == "yes"
	if t["railway"] == "platform" {
		// Manche Bussteige tragen fälschlich railway=platform (z. B. Zella-Mehlis,
		// node/2379860628 mit bus=yes, train=no). Ausdrücklich reine Bussteige ignorieren.
		busOnly := t["train"] == "no" || (t["bus"] == "yes" && !railYes)
		return !busOnly
	}
	return t["public_transport"] == "platform" && railYes
}

func modeFromTags(t map[string]string) string {
	if t["station"] == "monorail" || (t["monorail"] == "yes" && t["train"] != "yes") {
		return "monorail" // Schwebebahn (Halte ohne Schwebebahngleis bleiben ohne Halteposition)
	}
	if t["railway"] == "tram_stop" || (t["tram"] == "yes" && t["train"] != "yes") {
		return "tram"
	}
	if t["station"] == "light_rail" && t["tram"] == "yes" {
		return "tram"
	}
	if t["station"] == "subway" || (t["subway"] == "yes" && t["train"] != "yes") {
		return "subway" // Stadtbahn-Tunnel mit Fahrdraht: siehe finishGroup
	}
	if t["station"] == "train" || (t["train"] == "yes" && t["tram"] != "yes" && t["light_rail"] != "yes" && t["subway"] != "yes") {
		return "rail" // Bahnhof, auch wenn die stop_area zuerst einen Straßenbahnhalt nennt
	}
	return ""
}

func (b *builder) nodeElement(n *osmdata.Node) *element {
	return &element{osmType: "node", id: n.ID, tags: n.Tags, points: []geo.Point{n.Point}, center: n.Point}
}

func (b *builder) wayElement(w *osmdata.Way) *element {
	pts := b.data.WayPoints(w)
	if len(pts) == 0 {
		return nil
	}
	var c geo.Point
	for _, p := range pts {
		c.Lon += p.Lon
		c.Lat += p.Lat
	}
	c.Lon /= float64(len(pts))
	c.Lat /= float64(len(pts))
	return &element{osmType: "way", id: w.ID, tags: w.Tags, points: pts, center: c}
}

// resolveStations bildet Stationen und bestimmt deren Haltepositionen über die
// Fallback-Kette: OSM-Halteposition → Bahnsteig → Bahnhofspunkt.
func (b *builder) resolveStations() {
	// Haltepositionen nur an Gleisen für Züge, nicht an Standseilbahnen
	trainTracks := slices.DeleteFunc(slices.Clone(b.tracks), func(w *osmdata.Way) bool { return w.Tags["railway"] == "funicular" })
	index := newSegIndex(b.proj, b.data.Nodes, trainTracks)

	// Alle relevanten Objekte einsammeln.
	stopNodes := make(map[int64]bool)        // OSM-Haltepositionen auf dem Gleis
	stationEls := make(map[string]*element)  // "node/123" → Element
	platformEls := make(map[string]*element) // dto. für Bahnsteige
	for _, id := range sortedKeys(b.data.Nodes) {
		n := b.data.Nodes[id]
		switch {
		case b.onTrain[id] && isStopPositionTags(n.Tags):
			stopNodes[id] = true
		case isStationTags(n.Tags):
			stationEls[fmt.Sprintf("node/%d", id)] = b.nodeElement(n)
		case isPlatformTags(n.Tags):
			platformEls[fmt.Sprintf("node/%d", id)] = b.nodeElement(n)
		}
	}
	for _, id := range sortedKeys(b.data.Ways) {
		w := b.data.Ways[id]
		if trackTypes[w.Tags["railway"]] {
			continue
		}
		if isStationTags(w.Tags) {
			if el := b.wayElement(w); el != nil {
				stationEls[fmt.Sprintf("way/%d", id)] = el
			}
		} else if isPlatformTags(w.Tags) {
			if el := b.wayElement(w); el != nil {
				platformEls[fmt.Sprintf("way/%d", id)] = el
			}
		}
	}

	// 1. stop_area-Relationen fassen Station, Haltepositionen und Bahnsteige zusammen.
	var groups []*stationGroup
	usedStop := make(map[int64]bool)
	usedStation := make(map[string]bool)
	usedPlatform := make(map[string]bool)
	for _, rid := range sortedKeys(b.data.Relations) {
		r := b.data.Relations[rid]
		if r.Tags["public_transport"] != "stop_area" {
			continue
		}
		g := &stationGroup{relName: r.Tags["name"], relID: rid}
		for _, m := range r.Members {
			key := fmt.Sprintf("%s/%d", m.Type, m.Ref)
			switch {
			case m.Type == "node" && stopNodes[m.Ref]:
				if !usedStop[m.Ref] {
					g.stops = append(g.stops, m.Ref)
					usedStop[m.Ref] = true
				}
			case stationEls[key] != nil:
				if g.station == nil {
					g.station = stationEls[key]
				}
				usedStation[key] = true
			case platformEls[key] != nil:
				if !usedPlatform[key] {
					g.platforms = append(g.platforms, platformEls[key])
					usedPlatform[key] = true
				}
			}
		}
		if g.station != nil || len(g.stops) > 0 || len(g.platforms) > 0 {
			groups = append(groups, g)
		}
	}

	for _, g := range slices.Clone(groups) {
		b.finishGroup(g)
		if other := b.splitMixedModes(g); other != nil {
			groups = append(groups, other)
		}
	}

	// 2. Stationen ohne stop_area: Gibt es in der Nähe schon eine Gruppe gleichen Namens
	//    (z. B. eine stop_area ohne Stations-Node als Mitglied), gehört die Station dazu.
	//    Sonst bildet sie eine eigene Gruppe.
	for _, key := range sortedStringKeys(stationEls) {
		if usedStation[key] {
			continue
		}
		el := stationEls[key]
		g := &stationGroup{station: el}
		b.finishGroup(g)
		if same := sameNameGroup(groups, el.center, g.name, g.mode, radiiByMode[g.mode].attachStop); same != nil {
			if same.station == nil {
				same.station = el
				same.center = el.center
				same.name = b.groupName(same)
			}
			continue
		}
		groups = append(groups, g)
	}

	// 3. Haltepositionen ohne Gruppe an die nächste passende Station hängen, sonst neue Gruppe.
	for _, id := range sortedKeys(stopNodes) {
		if usedStop[id] {
			continue
		}
		n := b.data.Nodes[id]
		mode := b.trackModeAt(id)
		if g := nearestGroup(groups, n.Point, n.Tags["name"], mode, radiiByMode[mode].attachStop); g != nil {
			g.stops = append(g.stops, id)
		} else {
			g := &stationGroup{name: n.Tags["name"], stops: []int64{id}}
			b.finishGroup(g)
			groups = append(groups, g)
		}
	}

	// 4. Bahnsteige ohne Gruppe an die nächste Station hängen.
	for _, key := range sortedStringKeys(platformEls) {
		if usedPlatform[key] {
			continue
		}
		pl := platformEls[key]
		mode := "rail"
		if m := modeFromTags(pl.tags); m != "" {
			mode = m
		}
		if g := nearestGroup(groups, pl.center, pl.tags["name"], mode, radiiByMode[mode].attachPlatform); g != nil {
			g.platforms = append(g.platforms, pl)
		} else {
			b.issueCount["platform_orphan"]++
		}
	}

	// 5. Sicherheitsnetz: Eine Gruppe ohne eigene Haltepositionen und Bahnsteige würde
	//    per Fallback Positionen erzeugen. Liegt direkt daneben eine Station mit echten
	//    Haltepositionen, ist es fast immer dieselbe Station unter anderem Namen
	//    (z. B. "Zella-Mehlis, Bahnhof" als Bus-stop_area vor dem Bahnhof "Zella-Mehlis").
	groups = b.mergeIntoNearbyStations(groups, index)

	// 5b. Gleichnamige Stationen derselben Verkehrs- und Gleisart dicht beieinander zusammenführen
	//     (Erfurt „Universität“: je Richtung ein Haltestellenbereich, gut 100 m auseinander).
	groups = b.mergeSameName(groups)

	// 6. Haltepositionen nach der Fallback-Kette erzeugen.
	var inserts []pendingInsert
	for _, g := range groups {
		inserts = append(inserts, b.resolveGroup(g, index)...)
	}
	b.applyInserts(inserts)
}

// finishGroup bestimmt Name, Modus und Mittelpunkt einer Gruppe.
func (b *builder) finishGroup(g *stationGroup) {
	if g.station != nil {
		g.center = g.station.center
		g.mode = modeFromTags(g.station.tags)
		// Stadtbahnstation mit tram=yes: Straßenbahn nur, wenn auch eine Halteposition es sagt (Bonn,
		// Köln). In Stuttgart tragen einzelne Stationen tram=yes (Hölderlinplatz, Plieningen), ihre
		// Haltepositionen und alle Nachbarn aber nur light_rail=yes – sie richten sich nach dem Gleis wie
		// die Nachbarn, sonst bekämen sie als einzige Straßenbahn das ganze Einzugsgebiet für sich.
		if g.mode == "tram" && g.station.tags["station"] == "light_rail" && len(g.stops) > 0 &&
			!slices.ContainsFunc(g.stops, func(id int64) bool { return modeFromTags(b.data.Nodes[id].Tags) == "tram" }) {
			g.mode = ""
		}
	} else if len(g.stops) > 0 {
		g.center = b.point(g.stops[0])
	} else {
		g.center = g.platforms[0].center
	}
	if len(g.stops) > 0 && (g.mode == "" || g.mode == "subway" && !b.onSubway[g.stops[0]]) {
		// U-Bahnhof an einem Stadtbahngleis (Fahrdraht, light_rail): Verkehrsart des Gleises
		g.mode = b.trackModeAt(g.stops[0])
	}
	if g.mode == "" {
		g.mode = "rail"
	}
	g.name = b.groupName(g)
}

// groupName: Name einer Station (docs/spielkonzept.md 11f, Abschnitt Namen). Maßgeblich ist der Name
// des Bahnhofsobjekts (railway=station/halt, public_transport=station) – dort pflegen die Mapper den
// Bahnhofsnamen. Ohne Bahnhofsobjekt gilt der häufigste Name der Haltepositionen, erst dann der Name
// der stop_area. Den vergeben oft Verkehrsverbünde in eigener Schreibweise („Hp. Freital-Deuben“,
// „Cloppenburg, Bahnhof“, „Hauptbahnhof“ für Chemnitz Hbf); Zusätze wie „Hp.“ und „, Bahnhof“ fallen
// bei ihm weg (stripStationWords).
func (b *builder) groupName(g *stationGroup) string {
	if g.station != nil && g.station.tags["name"] != "" {
		return g.station.tags["name"]
	}
	if n := b.stopsName(g.stops); n != "" {
		return n
	}
	return stripStationWords(g.relName)
}

// stopsName: häufigster Name der Haltepositionen (bei Gleichstand der alphabetisch erste).
func (b *builder) stopsName(stops []int64) string {
	count := map[string]int{}
	for _, id := range stops {
		if n := b.data.Nodes[id].Tags["name"]; n != "" {
			count[n]++
		}
	}
	best := ""
	for _, n := range sortedStringKeys(count) {
		if count[n] > count[best] {
			best = n
		}
	}
	return best
}

var (
	stationWordPrefix = regexp.MustCompile(`^(?:Hp\.?|Bf\.?|Bhf\.?|Haltepunkt|Bahnhof)\s+`)
	stationWordSuffix = regexp.MustCompile(`(?:,\s*|\s+)(?:Bahnhof|S-Bahnhof|Bf\.?|Bhf\.?|Hp\.?)$`)
	// stationNameMarker: Betriebsstellen-Zusatz im name eines Bahnhofsobjekts – gehört dort nicht hin
	// (Inspektor: station_name_marker, in OSM zu korrigieren).
	stationNameMarker = regexp.MustCompile(`^(?:Hp|Bf|Bhf)\.?\s|^Haltepunkt\s|\s(?:Hp|Bf|Bhf)\.?$`)
)

// checkNameMarker meldet „Hp“, „Bf“ oder „Haltepunkt“ im name des Bahnhofsobjekts bzw. der
// Halteposition, von der der Stationsname kommt – in OSM zu korrigieren, der Import übernimmt ihn
// unverändert (Namen aus der stop_area bereinigt stripStationWords).
func (b *builder) checkNameMarker(g *stationGroup) {
	if !stationNameMarker.MatchString(g.name) {
		return
	}
	if g.station != nil && g.station.tags["name"] == g.name {
		b.issue("station_name_marker", fmt.Sprintf("%q: Zusatz „Hp“/„Bf“ gehört nicht in name (Bahnhofsname ohne Betriebsstellenart)", g.name),
			g.station.osmType, g.station.id, g.station.center)
		return
	}
	for _, id := range g.stops {
		if n := b.data.Nodes[id]; n.Tags["name"] == g.name {
			b.issue("station_name_marker", fmt.Sprintf("%q: Zusatz „Hp“/„Bf“ gehört nicht in name (Bahnhofsname ohne Betriebsstellenart)", g.name),
				"node", id, n.Point)
			return
		}
	}
}

// stripStationWords entfernt Zusätze, die einen stop_area-Namen zum Haltestellennamen machen:
// „Hp. Dresden-Plauen“ → „Dresden-Plauen“, „Cloppenburg, Bahnhof“ → „Cloppenburg“. Bleibt nichts
// übrig („Bahnhof“), bleibt der Name.
func stripStationWords(name string) string {
	s := stationWordSuffix.ReplaceAllString(stationWordPrefix.ReplaceAllString(name, ""), "")
	if s = strings.TrimSpace(s); s == "" {
		return name
	}
	return s
}

// splitMixedModes: Eine stop_area fasst manchmal Bahnhof und Straßenbahnhalt zusammen (Chemnitz Hbf,
// Jena-Göschwitz). Haltepositionen an Straßenbahngleisen eines Bahnhofs bilden eine eigene
// Straßenbahn-Station; ihr Name kommt aus ihren Haltepositionen. Liegen alle Haltepositionen an
// Straßenbahngleisen, ist die ganze Gruppe Straßenbahn. Umgekehrt bleibt alles beim Alten:
// Straßenbahnhalte an Eisenbahngleisen (Kölner Rheinuferbahn, Stadtbahn auf Eisenbahnstrecken) sind
// Straßenbahn-Stationen.
func (b *builder) splitMixedModes(g *stationGroup) *stationGroup {
	if g.mode != "rail" {
		return nil
	}
	other := "tram"
	foreign := func(id int64) bool { return b.trackType[id] == "tram" }
	var own, moved []int64
	for _, id := range g.stops {
		if foreign(id) {
			moved = append(moved, id)
		} else {
			own = append(own, id)
		}
	}
	if len(moved) == 0 {
		return nil
	}
	if len(own) == 0 {
		g.mode = other
		g.name = b.groupName(g)
		return nil
	}
	g.stops = own
	o := &stationGroup{stops: moved, relName: g.relName, mode: other}
	var keep []*element
	for _, pl := range g.platforms {
		if modeFromTags(pl.tags) == other {
			o.platforms = append(o.platforms, pl)
		} else {
			keep = append(keep, pl)
		}
	}
	g.platforms = keep
	o.center = b.point(moved[0])
	o.name = b.groupName(o)
	b.issueCount["station_mode_split"]++
	return o
}

// trackModeAt: liegt der Node auf einem Straßenbahngleis?
func (b *builder) trackModeAt(nodeID int64) string {
	if b.onTram[nodeID] {
		return "tram"
	}
	if b.onSubway[nodeID] {
		return "subway"
	}
	if b.onMonorail[nodeID] {
		return "monorail"
	}
	return "rail"
}

func nearestGroup(groups []*stationGroup, p geo.Point, name, mode string, radius float64) *stationGroup {
	var best *stationGroup
	bestScore := math.Inf(1)
	for _, g := range groups {
		if g.mode != mode {
			continue
		}
		d := geo.Distance(p, g.center)
		if d > radius {
			continue
		}
		if name != "" && normalizeName(name) == normalizeName(g.name) {
			d /= 4 // gleicher Name wiegt schwerer als die reine Entfernung
		}
		if d < bestScore {
			best, bestScore = g, d
		}
	}
	return best
}

// mergeIntoNearbyStations entfernt Gruppen, die nur aus einem Stationspunkt bestehen,
// wenn eine Gruppe gleicher Verkehrsart mit echten Haltepositionen sehr nah liegt.
//
// Zusätzlich muss die Gleisart passen: Benndorf (Schmalspur, Mansfelder Bergwerksbahn)
// liegt direkt neben Klostermansfeld (Normalspur), ist aber eine eigene Station.
func (b *builder) mergeIntoNearbyStations(groups []*stationGroup, index *segIndex) []*stationGroup {
	out := groups[:0:0] // neues Slice, damit wir groups beim Durchlaufen nicht verändern
	for _, g := range groups {
		if len(g.stops) > 0 || len(g.platforms) > 0 {
			out = append(out, g)
			continue
		}
		radius := radiiByMode[g.mode].mergeNearby
		ownType := b.nearestTrackType(index, g.center, radiiByMode[g.mode].stationTrack)
		var near *stationGroup
		for _, o := range groups {
			if o != g && o.mode == g.mode && len(o.stops) > 0 && geo.Distance(g.center, o.center) <= radius &&
				(ownType == "" || b.trackType[o.stops[0]] == ownType) {
				near = o
				break
			}
		}
		if near == nil {
			out = append(out, g)
			continue
		}
		osmType, osmID := "relation", g.relID
		if g.station != nil {
			osmType, osmID = g.station.osmType, g.station.id
		}
		b.issue("station_merged",
			fmt.Sprintf("%q ohne eigene Haltepositionen – der benachbarten Station %q zugeordnet", g.name, near.name),
			osmType, osmID, g.center)
	}
	return out
}

// nearestTrackType liefert die Gleisart (railway=…) des nächsten Streckengleises.
func (b *builder) nearestTrackType(index *segIndex, p geo.Point, radius float64) string {
	x, y := b.proj.ToXY(p)
	best, bestDist := "", radius
	for _, h := range index.nearestPerWay(x, y, radius) {
		if h.way.Tags["service"] == "" && h.dist <= bestDist {
			best, bestDist = wayRailway(h.way.Tags), h.dist
		}
	}
	return best
}

// sameNameGroup sucht die nächste Gruppe mit (normalisiert) gleichem Namen.
func sameNameGroup(groups []*stationGroup, p geo.Point, name, mode string, radius float64) *stationGroup {
	if name == "" {
		return nil
	}
	var best *stationGroup
	bestDist := radius
	for _, g := range groups {
		if g.mode != mode || normalizeName(g.name) != normalizeName(name) {
			continue
		}
		if d := geo.Distance(p, g.center); d <= bestDist {
			best, bestDist = g, d
		}
	}
	return best
}

// normalizeName macht "Ilmenau-Roda", "Ilmenau Roda" und "ilmenau roda" vergleichbar.
func normalizeName(s string) string {
	s = strings.ToLower(s)
	return strings.Join(strings.FieldsFunc(s, func(r rune) bool {
		return r == ' ' || r == '-' || r == '.' || r == ',' || r == '(' || r == ')'
	}), " ")
}

// modeAllows: darf an einem Gleis dieser Art eine Halteposition für den Modus entstehen?
func modeAllows(mode string, w *osmdata.Way) bool {
	switch wayRailway(w.Tags) {
	case "tram":
		return mode == "tram"
	case "subway":
		return mode == "subway"
	case "monorail":
		return mode == "monorail"
	case "light_rail":
		return mode != "subway"
	default:
		return mode == "rail"
	}
}

// isHaltGroup: reiner Haltepunkt (railway=halt) – am Stationselement oder, wenn es keins gibt bzw. der
// Halt-Knoten auf dem Gleis liegt (dann ist er Halteposition), an den Haltepositionen. Ein
// railway=station irgendwo in der Gruppe macht ihn zum Bahnhof.
func isHaltGroup(b *builder, g *stationGroup) bool {
	tags := make([]map[string]string, 0, len(g.stops)+1)
	for _, id := range g.stops {
		tags = append(tags, b.data.Nodes[id].Tags)
	}
	if g.station != nil {
		tags = append(tags, g.station.tags)
	}
	halt := false
	for _, t := range tags {
		switch t["railway"] {
		case "station":
			return false
		case "halt":
			halt = true
		}
	}
	return halt
}

func (b *builder) resolveGroup(g *stationGroup, index *segIndex) []pendingInsert {
	st := &Station{ID: len(b.net.Stations) + 1, Name: g.name, Mode: g.mode, Point: g.center}
	if g.station != nil {
		st.OSMType, st.OSMID = g.station.osmType, g.station.id
		st.Category, _ = strconv.Atoi(g.station.tags["railway:station_category"])
	} else if g.relID != 0 {
		st.OSMType, st.OSMID = "relation", g.relID
	}
	st.Halt = isHaltGroup(b, g)
	b.net.Stations = append(b.net.Stations, st)
	b.checkNameMarker(g)
	r := radiiByMode[g.mode]

	// Stufe 1: echte Haltepositionen aus OSM.
	if len(g.stops) > 0 {
		withRef := 0 // Haltepositionen mit Gleisnummer – fehlt sie nur bei einigen, ist das auffällig
		for _, id := range g.stops {
			if trackRef(b.data.Nodes[id].Tags) != "" {
				withRef++
			}
		}
		for _, id := range g.stops {
			n := b.data.Nodes[id]
			ref := trackRef(n.Tags)
			b.addStop(st, id, SourceOSM, ref, firstNonEmpty(n.Tags["name"], g.name), "node", id)
			// Gleisnummern prüfen (nur Eisenbahn – Straßenbahnen haben meist keine): Im Planer
			// unterscheidet sie die Halte eines Bahnhofs.
			if g.mode != "rail" {
				continue
			}
			switch {
			case ref != "" && firstNonEmpty(n.Tags["railway:track_ref"], n.Tags["local_ref"]) == "":
				b.issue("track_ref_in_ref",
					fmt.Sprintf("%q: Gleis %s steht nur in ref – übernommen; in OSM besser local_ref=%s", g.name, ref, ref),
					"node", id, n.Point)
			case ref == "" && withRef > 0:
				// Haltepunkte an einem Gleis (je Richtung eine Halteposition) brauchen keine
				// Gleisnummer – auffällig ist nur, wenn andere Haltepositionen desselben
				// Bahnhofs eine haben.
				b.issue("track_ref_missing",
					fmt.Sprintf("%q: Halteposition ohne Gleisnummer, andere des Bahnhofs haben eine (railway:track_ref/local_ref) – im Planer nicht unterscheidbar",
						g.name), "node", id, n.Point)
			}
		}
		return nil
	}

	var hits []hit
	var origin []*element

	// Stufe 2: Bahnsteige auf die angrenzenden Gleise projizieren.
	for _, pl := range g.platforms {
		ways := make(map[int64]*osmdata.Way)
		for _, pt := range pl.points {
			x, y := b.proj.ToXY(pt)
			radius := r.platformTrack
			if pl.osmType == "node" {
				radius *= 2.5 // Bahnsteig nur als Punkt: etwas großzügiger suchen
			}
			for wid, h := range index.nearestPerWay(x, y, radius) {
				ways[wid] = h.way
			}
		}
		cx, cy := b.proj.ToXY(pl.center)
		var plHits []hit
		for _, wid := range sortedKeys(ways) {
			h := index.nearestOnWay(ways[wid], cx, cy)
			if h.dist <= 60 {
				plHits = append(plHits, h)
			}
		}
		for _, h := range dedupeHits(b.dropThroughClamped(plHits), r.dedupe) {
			hits = append(hits, h)
			origin = append(origin, pl)
		}
	}

	// Stufe 3: Bahnhofspunkt auf die nahen Haupt-/Streckengleise projizieren.
	source := SourcePlatform
	if len(hits) == 0 {
		source = SourceGenerated
		x, y := b.proj.ToXY(g.center)
		// Nur Gleise derselben Art wie das nächstgelegene Streckengleis: Ein
		// Schmalspurbahnhof neben einem DB-Bahnhof (Benndorf/Klostermansfeld)
		// bekommt keine Haltepositionen auf den Normalspurgleisen.
		ownType := b.nearestTrackType(index, g.center, r.stationTrack)
		var stHits []hit
		for _, h := range index.nearestPerWay(x, y, r.stationTrack) {
			if h.way.Tags["service"] == "" && modeAllows(g.mode, h.way) && h.way.Tags["railway"] == ownType {
				stHits = append(stHits, h)
			}
		}
		for _, h := range dedupeHits(b.dropThroughClamped(stHits), r.dedupe) {
			hits = append(hits, h)
			origin = append(origin, g.station)
		}
	}

	if len(hits) == 0 {
		b.issue("station_unresolved", fmt.Sprintf("Keine Halteposition für %q gefunden", g.name),
			st.OSMType, st.OSMID, st.Point)
		return nil
	}

	var inserts []pendingInsert
	for i, h := range hits {
		nodeID, ins := b.nodeAtHit(h)
		if ins != nil {
			inserts = append(inserts, *ins)
		}
		ref, osmType, osmID := "", st.OSMType, st.OSMID
		if el := origin[i]; el != nil {
			ref = firstNonEmpty(el.tags["railway:track_ref"], el.tags["local_ref"], el.tags["ref"])
			osmType, osmID = el.osmType, el.id
		}
		b.addStop(st, nodeID, source, ref, g.name, osmType, osmID)
	}
	return inserts
}

// nodeAtHit liefert einen Knoten an der projizierten Stelle: einen vorhandenen,
// wenn einer sehr nah liegt, sonst einen neuen (der später in den Way eingefügt wird).
func (b *builder) nodeAtHit(h hit) (int64, *pendingInsert) {
	p := b.proj.ToPoint(h.x, h.y)
	for _, cand := range []int64{h.way.NodeIDs[h.seg], h.way.NodeIDs[h.seg+1]} {
		if geo.Distance(p, b.point(cand)) < 2 {
			return cand, nil
		}
	}
	id := b.nextGenID
	b.nextGenID--
	b.data.Nodes[id] = &osmdata.Node{ID: id, Point: p}
	return id, &pendingInsert{way: h.way, seg: h.seg, t: h.t, nodeID: id}
}

func (b *builder) addStop(st *Station, nodeID int64, source, ref, name, osmType string, osmID int64) {
	if b.stopNodes[nodeID] {
		return // dieselbe Stelle wurde schon von einer anderen Quelle belegt
	}
	if b.onFunicular[nodeID] && !b.onTrain[nodeID] {
		return // an Standseilbahnen keine Haltepositionen (Züge fahren dort nicht)
	}
	b.stopNodes[nodeID] = true
	b.onTrack[nodeID] = true
	b.net.Stops = append(b.net.Stops, &StopPosition{
		ID: len(b.net.Stops) + 1, Station: st.ID, Node: nodeID, Source: source,
		TrackRef: ref, Name: name, OSMType: osmType, OSMID: osmID, Point: b.point(nodeID),
	})
}

// applyInserts fügt die neuen Knoten in die Ways ein. Wir arbeiten pro Way von hinten
// nach vorne, damit sich die Positionen der noch ausstehenden Einfügungen nicht verschieben.
func (b *builder) applyInserts(inserts []pendingInsert) {
	byWay := make(map[int64][]pendingInsert)
	for _, ins := range inserts {
		byWay[ins.way.ID] = append(byWay[ins.way.ID], ins)
	}
	for _, list := range byWay {
		slices.SortFunc(list, func(a, c pendingInsert) int {
			if a.seg != c.seg {
				return cmp.Compare(c.seg, a.seg)
			}
			return cmp.Compare(c.t, a.t)
		})
		w := list[0].way
		for _, ins := range list {
			w.NodeIDs = slices.Insert(w.NodeIDs, ins.seg+1, ins.nodeID)
		}
	}
}

// dedupeHits entfernt doppelte Treffer auf demselben physischen Gleis.
//
// Ist ein Gleis in der Nähe in zwei Ways geteilt, liefert der eine Way den echten
// Lotfußpunkt und der andere nur seinen Endpunkt ("geklemmter" Treffer). Solche
// geklemmten Treffer verwerfen wir, wenn ein anderer Treffer näher als minDist liegt.
// Parallele Gleise (ca. 4–5 m Abstand) bleiben dagegen erhalten, weil dort beide
// Treffer echte Lotfußpunkte sind.
func dedupeHits(hits []hit, minDist float64) []hit {
	// Echte Lotfußpunkte zuerst, danach nach Abstand.
	slices.SortFunc(hits, func(a, c hit) int {
		if a.clamped() != c.clamped() {
			if a.clamped() {
				return 1
			}
			return -1
		}
		return cmp.Compare(a.dist, c.dist)
	})
	var out []hit
	for _, h := range hits {
		dup := false
		for _, o := range out {
			d := math.Hypot(h.x-o.x, h.y-o.y)
			if d < 1 || (h.clamped() && d < minDist) {
				dup = true
				break
			}
		}
		if !dup {
			out = append(out, h)
		}
	}
	return out
}

// dropThroughClamped verwirft geklemmte Treffer, deren Way-Endpunkt kein echtes
// Gleisende ist. Dort geht das Gleis in einem anderen Way weiter, und der echte
// Lotfußpunkt liegt – falls er im Suchradius ist – auf diesem anderen Way.
// Ohne diesen Filter entstünde z. B. am Übergang zu einem Brücken-Way eine
// Halteposition weit weg vom Bahnhof.
func (b *builder) dropThroughClamped(hits []hit) []hit {
	out := hits[:0]
	for _, h := range hits {
		if h.clamped() {
			end := h.way.NodeIDs[0]
			if h.seg > 0 || h.t > 0 {
				end = h.way.NodeIDs[len(h.way.NodeIDs)-1]
			}
			if b.trackDegree[end] > 1 {
				continue
			}
		}
		out = append(out, h)
	}
	return out
}

// clamped: die Projektion fiel auf den Endpunkt des Ways (der Lotfußpunkt liegt dahinter).
func (h hit) clamped() bool {
	return (h.seg == 0 && h.t == 0) || (h.seg == len(h.way.NodeIDs)-2 && h.t == 1)
}

// trackRef: Gleisnummer einer Halteposition. Richtig getaggt ist railway:track_ref oder local_ref;
// oft steht sie aber in ref (Jena West Gleis 2) – das übernehmen wir, wenn es wie eine
// Gleisnummer aussieht (1–2 Ziffern, ggf. mit Buchstabe: "2", "12", "3a").
func trackRef(t map[string]string) string {
	if r := firstNonEmpty(t["railway:track_ref"], t["local_ref"]); r != "" {
		return r
	}
	if looksLikeTrack.MatchString(t["ref"]) {
		return t["ref"]
	}
	return ""
}

var looksLikeTrack = regexp.MustCompile(`^[0-9]{1,2}[a-zA-Z]?$`)

func firstNonEmpty(vals ...string) string {
	for _, v := range vals {
		if v != "" {
			return v
		}
	}
	return ""
}

func sortedStringKeys[V any](m map[string]V) []string {
	keys := make([]string, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	slices.Sort(keys)
	return keys
}

// mergeSameName führt gleichnamige Gruppen (normalisierter Name) derselben Verkehrsart und
// Gleisart zusammen, wenn sie höchstens radii.sameName auseinanderliegen – typisch: je
// Fahrtrichtung ein eigener Haltestellenbereich. Die zuerst gebildete Gruppe bleibt (stabiler
// Stationsschlüssel), die anderen geben ihre Haltepositionen und Bahnsteige ab.
func (b *builder) mergeSameName(groups []*stationGroup) []*stationGroup {
	trackOf := func(g *stationGroup) string {
		if len(g.stops) > 0 {
			return b.trackType[g.stops[0]]
		}
		return ""
	}
	merged := make([]bool, len(groups))
	for i, g := range groups {
		if merged[i] || g.name == "" {
			continue
		}
		key, radius := normalizeName(g.name), radiiByMode[g.mode].sameName
		for j := i + 1; j < len(groups); j++ {
			o := groups[j]
			if merged[j] || o.mode != g.mode || normalizeName(o.name) != key || geo.Distance(g.center, o.center) > radius {
				continue
			}
			if tg, to := trackOf(g), trackOf(o); tg != "" && to != "" && tg != to {
				continue // z. B. Schmalspur neben Normalspur
			}
			g.stops = append(g.stops, o.stops...)
			g.platforms = append(g.platforms, o.platforms...)
			if g.station == nil && o.station != nil {
				g.station = o.station
				g.name = b.groupName(g)
			}
			merged[j] = true
			b.issueCount["station_same_name_merged"]++
		}
	}
	out := groups[:0:0]
	for i, g := range groups {
		if !merged[i] {
			out = append(out, g)
		}
	}
	return out
}
