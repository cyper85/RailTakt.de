package network

import (
	"encoding/json"
	"slices"
	"testing"
)

// ── Testnetz 1: freie Strecke ───────────────────────────────────────────────
//
//	 1 ───p1─── 2 ───p2─── 3 ───p4─── 5 (Prellbock)
//	(Halt)     (Weiche)   (Halt)
//	            └──p3─── 4 (Halt)
//
// offset verschiebt alle Pfad-IDs – so simulieren wir einen Neuimport.
func testGraph(offset int, withStraight bool) *Graph {
	x := func(i float64) float64 { return 11 + i*0.001 }
	nodes := []*Node{
		{ID: 1, Kind: "stop", CanReverse: true, Lon: x(0), Lat: 51},
		{ID: 2, Kind: "switch", Lon: x(1), Lat: 51},
		{ID: 3, Kind: "stop", CanReverse: true, Lon: x(2), Lat: 51},
		{ID: 4, Kind: "stop", CanReverse: true, Lon: x(2), Lat: 51.001},
		{ID: 5, Kind: "end", CanReverse: true, Lon: x(3), Lat: 51},
	}
	path := func(id int, from, mid, to int64, coords ...[2]float64) *Path {
		return &Path{ID: id + offset, From: from, To: to, Length: 70, NodeIDs: []int64{from, mid, to}, Coords: coords}
	}
	paths := []*Path{
		path(1, 1, 10, 2, [2]float64{x(0), 51}, [2]float64{x(0.5), 51}, [2]float64{x(1), 51}),
		path(2, 2, 20, 3, [2]float64{x(1), 51}, [2]float64{x(1.5), 51}, [2]float64{x(2), 51}),
		path(3, 2, 30, 4, [2]float64{x(1), 51}, [2]float64{x(1.5), 51.0005}, [2]float64{x(2), 51.001}),
		path(4, 3, 40, 5, [2]float64{x(2), 51}, [2]float64{x(2.5), 51}, [2]float64{x(3), 51}),
	}
	transitions := []Transition{
		{Node: 2, A: End{1 + offset, 1}, B: End{3 + offset, 0}},
		{Node: 3, A: End{2 + offset, 1}, B: End{4 + offset, 0}},
	}
	if withStraight {
		transitions = append(transitions, Transition{Node: 2, A: End{1 + offset, 1}, B: End{2 + offset, 0}})
	}
	stops := []*Stop{
		{ID: 1, Node: 1, OSMType: "node", OSMID: 1, Lon: x(0), Lat: 51, Name: "Adorf"},
		{ID: 2, Node: 3, OSMType: "node", OSMID: 3, Lon: x(2), Lat: 51, Name: "Bstadt"},
		{ID: 3, Node: 4, OSMType: "node", OSMID: 4, Lon: x(2), Lat: 51.001, Name: "Cdorf"},
	}
	return New("v1", nodes, paths, transitions, stops, nil)
}

// Adorf → Weiche geradeaus → durch Bstadt durch → bis zum Prellbock → wenden → Halt in Bstadt.
// Bstadt wird zweimal passiert; gehalten wird erst beim zweiten Mal.
func testRoute() Route {
	return Route{
		Steps: []Step{{1, +1}, {2, +1}, {4, +1}, {4, -1}},
		Halts: []int{0, 4},
	}
}

func TestValidate(t *testing.T) {
	g := testGraph(0, true)
	if err := g.Validate(testRoute()); err != nil {
		t.Fatalf("gültiger Zuglauf abgelehnt: %v", err)
	}
	bad := Route{Steps: []Step{{1, +1}, {3, +1}, {2, -1}}, Halts: []int{0, 3}} // Spitzkehre an der Weiche
	if err := g.Validate(bad); err == nil {
		t.Error("Spitzkehre an der Weiche wurde nicht erkannt")
	}
	noHalt := Route{Steps: []Step{{1, +1}}, Halts: []int{0, 1}} // Ziel ist eine Weiche
	if err := g.Validate(noHalt); err == nil {
		t.Error("Ziel ohne Halteposition wurde nicht erkannt")
	}
}

func TestPlanItems(t *testing.T) {
	g := testGraph(0, true)
	plan, err := g.PlanFor(testRoute())
	if err != nil {
		t.Fatal(err)
	}
	// Erwartet: Start-Halt, Weiche (2 Möglichkeiten), Wenden am Prellbock, Ziel-Halt.
	// Bstadt beim ersten Passieren ist keine Entscheidung (nur eine Fortsetzung, kein Halt).
	var kinds []string
	for _, it := range plan.Items {
		kinds = append(kinds, it.Kind)
	}
	if want := []string{"halt", "switch", "reverse", "halt"}; !slices.Equal(kinds, want) {
		t.Fatalf("Items %v, erwartet %v", kinds, want)
	}
}

// Kernfall: Nach einem Neuimport haben alle Pfade neue IDs. Der Plan muss den
// Zuglauf trotzdem exakt nachbauen.
func TestResolveAfterReimport(t *testing.T) {
	plan, err := testGraph(0, true).PlanFor(testRoute())
	if err != nil {
		t.Fatal(err)
	}
	got, err := testGraph(100, true).Resolve(plan)
	if err != nil {
		t.Fatalf("Nachbau fehlgeschlagen: %v", err)
	}
	want := Route{Steps: []Step{{101, +1}, {102, +1}, {104, +1}, {104, -1}}, Halts: []int{0, 4}}
	if !slices.Equal(got.Steps, want.Steps) || !slices.Equal(got.Halts, want.Halts) {
		t.Errorf("nachgebaut %+v, erwartet %+v", got, want)
	}
}

// Wird der gerade Strang der Weiche abgebaut, darf der Nachbau nicht still etwas
// anderes liefern, sondern muss mit Begründung scheitern.
func TestResolveFailsWhenTrackRemoved(t *testing.T) {
	plan, err := testGraph(0, true).PlanFor(testRoute())
	if err != nil {
		t.Fatal(err)
	}
	if _, err := testGraph(100, false).Resolve(plan); err == nil {
		t.Error("Nachbau trotz fehlendem Gleis erfolgreich")
	} else {
		t.Logf("erwarteter Fehler: %v", err)
	}
}

// ── Testnetz 2: Bahnhof als Zone ────────────────────────────────────────────
//
//	Westdorf ──p1── A ──p2── S1 ──p3── B ──p6── Ostdorf
//	 (Halt)        (W)  Gleis 1 (kurz) (W)       (Halt)
//	                └──p4── S2 ──p5────┘
//	                    Gleis 2 (lang)
//
// Zone "Mitte" = {A, B, S1, S2} mit den Pfaden p2–p5.
func stationGraph(offset int) *Graph {
	x := func(i float64) float64 { return 11 + i*0.001 }
	nodes := []*Node{
		{ID: 1, Kind: "stop", CanReverse: true, Lon: x(0), Lat: 51},
		{ID: 2, Kind: "switch", Lon: x(1), Lat: 51},
		{ID: 3, Kind: "stop", CanReverse: true, Lon: x(2), Lat: 51},
		{ID: 4, Kind: "stop", CanReverse: true, Lon: x(2), Lat: 51.0005},
		{ID: 5, Kind: "switch", Lon: x(3), Lat: 51},
		{ID: 6, Kind: "stop", CanReverse: true, Lon: x(4), Lat: 51},
	}
	coord := map[int64][2]float64{}
	for _, n := range nodes {
		coord[n.ID] = [2]float64{n.Lon, n.Lat}
	}
	path := func(id int, from, to int64, length float64) *Path {
		return &Path{ID: id + offset, From: from, To: to, Length: length,
			NodeIDs: []int64{from, to}, Coords: [][2]float64{coord[from], coord[to]}}
	}
	paths := []*Path{
		path(1, 1, 2, 100), path(2, 2, 3, 70), path(3, 3, 5, 70),
		path(4, 2, 4, 100), path(5, 4, 5, 100), path(6, 5, 6, 100),
	}
	e := func(p, end int) End { return End{p + offset, end} }
	transitions := []Transition{
		{Node: 2, A: e(1, 1), B: e(2, 0)}, {Node: 2, A: e(1, 1), B: e(4, 0)},
		{Node: 3, A: e(2, 1), B: e(3, 0)}, {Node: 4, A: e(4, 1), B: e(5, 0)},
		{Node: 5, A: e(3, 1), B: e(6, 0)}, {Node: 5, A: e(5, 1), B: e(6, 0)},
	}
	stops := []*Stop{
		{ID: 1, Node: 1, OSMType: "node", OSMID: 1, Lon: x(0), Lat: 51, Name: "Westdorf"},
		{ID: 2, Node: 3, OSMType: "node", OSMID: 3, Lon: x(2), Lat: 51, Name: "Mitte", TrackRef: "1"},
		{ID: 3, Node: 4, OSMType: "node", OSMID: 4, Lon: x(2), Lat: 51.0005, Name: "Mitte", TrackRef: "2"},
		{ID: 4, Node: 6, OSMType: "node", OSMID: 6, Lon: x(4), Lat: 51, Name: "Ostdorf"},
	}
	zone := &Zone{ID: 1, Name: "Mitte",
		Nodes: map[int64]bool{2: true, 3: true, 4: true, 5: true},
		Paths: map[int]bool{2 + offset: true, 3 + offset: true, 4 + offset: true, 5 + offset: true}}
	return New("v1", nodes, paths, transitions, stops, []*Zone{zone})
}

// Halt an Gleis 2 (fest): Im Plan steht nur "Zone Mitte, Halt Gleis 2, Ausfahrt Ost",
// keine Weichen. Nach dem Neuimport kommt derselbe Weg heraus.
func TestZoneFixedTrack(t *testing.T) {
	route := Route{Steps: []Step{{1, 1}, {4, 1}, {5, 1}, {6, 1}}, Halts: []int{0, 2, 4}}
	plan, err := stationGraph(0).PlanFor(route)
	if err != nil {
		t.Fatal(err)
	}
	var kinds []string
	for _, it := range plan.Items {
		kinds = append(kinds, it.Kind)
	}
	if want := []string{"halt", "zone", "halt"}; !slices.Equal(kinds, want) {
		t.Fatalf("Items %v, erwartet %v", kinds, want)
	}
	if h := plan.Items[1].Halt; h == nil || h.TrackRef != "2" {
		t.Fatalf("Zonenhalt %+v, erwartet Gleis 2", h)
	}
	got, err := stationGraph(100).Resolve(plan)
	if err != nil {
		t.Fatal(err)
	}
	want := Route{Steps: []Step{{101, 1}, {104, 1}, {105, 1}, {106, 1}}, Halts: []int{0, 2, 4}}
	if !slices.Equal(got.Steps, want.Steps) || !slices.Equal(got.Halts, want.Halts) {
		t.Errorf("nachgebaut %+v, erwartet %+v", got, want)
	}
}

// Beliebiges Gleis: Geplant über Gleis 2, aber der Nachbau darf das kürzere Gleis 1 nehmen.
func TestZoneAnyTrack(t *testing.T) {
	route := Route{Steps: []Step{{1, 1}, {4, 1}, {5, 1}, {6, 1}}, Halts: []int{0, 2, 4}, AnyTrack: []int{2}}
	plan, err := stationGraph(0).PlanFor(route)
	if err != nil {
		t.Fatal(err)
	}
	got, err := stationGraph(0).Resolve(plan)
	if err != nil {
		t.Fatal(err)
	}
	want := Route{Steps: []Step{{1, 1}, {2, 1}, {3, 1}, {6, 1}}, Halts: []int{0, 2, 4}, AnyTrack: []int{2}}
	if !slices.Equal(got.Steps, want.Steps) || !slices.Equal(got.Halts, want.Halts) || !slices.Equal(got.AnyTrack, want.AnyTrack) {
		t.Errorf("nachgebaut %+v, erwartet %+v", got, want)
	}
}

// Durchfahrt: Im Plan steht die Ausfahrt; über das kürzere Gleis genügt das. Fährt der Zuglauf über
// ein anderes Gleis (Überholgleis, selbst gewählter Weg), steht der Weg im Plan (Via) und bleibt auch
// nach einem Neuimport erhalten – vorher wurde daraus stillschweigend der kürzeste.
func TestZonePassThrough(t *testing.T) {
	short := Route{Steps: []Step{{1, 1}, {2, 1}, {3, 1}, {6, 1}}, Halts: []int{0, 4}}
	plan, err := stationGraph(0).PlanFor(short)
	if err != nil {
		t.Fatal(err)
	}
	if it := plan.Items[1]; it.Kind != "zone" || it.Halt != nil || it.Exit == nil || len(it.Via) != 0 {
		t.Fatalf("Durchfahrt über den kürzesten Weg als %+v", it)
	}
	other := Route{Steps: []Step{{1, 1}, {4, 1}, {5, 1}, {6, 1}}, Halts: []int{0, 4}}
	plan, err = stationGraph(0).PlanFor(other)
	if err != nil {
		t.Fatal(err)
	}
	if len(plan.Items[1].Via) != 2 {
		t.Fatalf("Weg über Gleis 2 nicht im Plan: %+v", plan.Items[1])
	}
	got, err := stationGraph(100).Resolve(plan)
	if err != nil {
		t.Fatal(err)
	}
	if want := []Step{{101, 1}, {104, 1}, {105, 1}, {106, 1}}; !slices.Equal(got.Steps, want) {
		t.Errorf("Weg %+v, erwartet %+v (über Gleis 2)", got.Steps, want)
	}
}

// Start im Bahnhof: der Zuglauf beginnt an Gleis 2 und fährt nach Osten aus.
func TestZoneStartInside(t *testing.T) {
	route := Route{Steps: []Step{{5, 1}, {6, 1}}, Halts: []int{0, 2}}
	plan, err := stationGraph(0).PlanFor(route)
	if err != nil {
		t.Fatal(err)
	}
	got, err := stationGraph(100).Resolve(plan)
	if err != nil {
		t.Fatal(err)
	}
	if want := []Step{{105, 1}, {106, 1}}; !slices.Equal(got.Steps, want) {
		t.Errorf("Weg %+v, erwartet %+v", got.Steps, want)
	}
}

func TestZoneExitsAndHalts(t *testing.T) {
	g := stationGraph(0)
	z := g.Zones[1]
	starts := g.Continuations(Step{1, 1})
	halts := g.ZoneHalts(z, starts)
	if len(halts) != 2 {
		t.Fatalf("%d erreichbare Halte, erwartet 2", len(halts))
	}
	exits := g.ZoneExits(z, starts)
	if len(exits) != 1 {
		t.Fatalf("%d Ausfahrten, erwartet 1", len(exits))
	}
	for exit, path := range exits {
		if exit != (Step{6, 1}) || len(path) != 3 || path[0] != (Step{2, 1}) {
			t.Errorf("Ausfahrt %+v über %+v – erwartet kürzesten Weg über Gleis 1", exit, path)
		}
	}
}

// Ein Plan im alten Format (vor den Bahnhofsbereichen, mit jeder Weiche einzeln) muss
// sich nachbauen und auf das neue Format umstellen lassen.
func TestLegacyPlanMigration(t *testing.T) {
	const legacyJSON = `{
	  "start": {"id": 2, "lon": 11.001, "lat": 51},
	  "decisions": [{"kind": "switch", "node": {"id": 2, "lon": 11.001, "lat": 51}, "next": {"id": 4, "lon": 11.002, "lat": 51.0005}}],
	  "halts": [
	    {"osm_type": "node", "osm_id": 1, "lon": 11.0, "lat": 51, "name": "Westdorf", "after_decisions": 0},
	    {"osm_type": "node", "osm_id": 4, "lon": 11.002, "lat": 51.0005, "name": "Mitte", "track_ref": "2", "after_decisions": 1},
	    {"osm_type": "node", "osm_id": 6, "lon": 11.004, "lat": 51, "name": "Ostdorf", "after_decisions": 1}
	  ],
	  "length": 470
	}`
	var plan Plan
	if err := json.Unmarshal([]byte(legacyJSON), &plan); err != nil {
		t.Fatal(err)
	}
	if !plan.IsLegacy() {
		t.Fatal("alter Plan nicht erkannt")
	}
	g := stationGraph(0)
	route, err := g.ResolveLegacy(plan)
	if err != nil {
		t.Fatal(err)
	}
	if want := []Step{{1, 1}, {4, 1}, {5, 1}, {6, 1}}; !slices.Equal(route.Steps, want) {
		t.Fatalf("Weg %+v, erwartet %+v", route.Steps, want)
	}
	newPlan, err := g.PlanFor(route)
	if err != nil {
		t.Fatal(err)
	}
	if newPlan.Version != PlanVersion || len(newPlan.Halts()) != 3 || newPlan.Items[1].Kind != "zone" {
		t.Errorf("umgestellter Plan %+v", newPlan)
	}
}

// Bearbeiten: Halt in Mitte (Bahnhofsbereich) hinzufügen und wieder entfernen.
func TestWithHalts(t *testing.T) {
	g := stationGraph(0)
	pass := Route{Steps: []Step{{1, 1}, {2, 1}, {3, 1}, {6, 1}}, Halts: []int{0, 4}} // Durchfahrt Gleis 1
	plan, got, err := g.WithHalts(pass, []int{2}, nil)
	if err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(got.Halts, []int{0, 2, 4}) || !slices.Equal(got.Steps, pass.Steps) {
		t.Errorf("mit Halt: %+v", got)
	}
	if h := plan.Items[1].Halt; h == nil || h.Name != "Mitte" || h.TrackRef != "1" {
		t.Errorf("Zonenhalt %+v", h)
	}
	_, back, err := g.WithHalts(got, nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(back.Halts, []int{0, 4}) {
		t.Errorf("ohne Halt: %+v", back)
	}
	// keine Halteposition an der Weiche
	if _, _, err := g.WithHalts(pass, []int{1}, nil); err == nil {
		t.Error("Halt an einer Weiche angenommen")
	}
}

// Auf freier Strecke darf eine zweimal passierte Halteposition auch zweimal Halt sein
// (Testnetz 1: Bstadt vor und nach dem Wenden am Prellbock).
func TestWithHaltsTwiceOnOpenLine(t *testing.T) {
	g := testGraph(0, true)
	_, got, err := g.WithHalts(testRoute(), []int{2}, nil)
	if err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(got.Halts, []int{0, 2, 4}) {
		t.Errorf("Halte %v, erwartet [0 2 4]", got.Halts)
	}
}

// Durchfahrt mit beliebigem Gleis: Der Betrieb kann über Gleis 1 oder Gleis 2 fahren; im Plan steht
// das als Angabe am Bereich (ohne festen Weg), der Nachbau behält sie.
func TestZoneAnyPass(t *testing.T) {
	g := stationGraph(0)
	route := Route{Steps: []Step{{1, 1}, {2, 1}, {3, 1}, {6, 1}}, Halts: []int{0, 4}, AnyPass: []int{1}}
	if err := g.Validate(route); err != nil {
		t.Fatal(err)
	}
	vs := g.TrackVariants(route, 1)
	if len(vs) != 2 || !slices.Equal(vs[1].Route.Steps, []Step{{1, 1}, {4, 1}, {5, 1}, {6, 1}}) {
		t.Fatalf("Varianten %+v, erwartet die geplante und die über Gleis 2", vs)
	}
	plan, err := g.PlanFor(route)
	if err != nil {
		t.Fatal(err)
	}
	if it := plan.Items[1]; !it.AnyTrack || len(it.Via) != 0 {
		t.Fatalf("Durchfahrt im Plan %+v, erwartet beliebiges Gleis ohne festen Weg", it)
	}
	got, err := stationGraph(100).Resolve(plan)
	if err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(got.AnyPass, []int{1}) {
		t.Errorf("nach dem Nachbau AnyPass %v, erwartet [1]", got.AnyPass)
	}
	bad := Route{Steps: route.Steps, Halts: route.Halts, AnyPass: []int{2}}
	if g.Validate(bad) == nil {
		t.Error("beliebiges Gleis an einer Stelle ohne Einfahrt in einen Bereich angenommen")
	}
}

// Betriebshalt im Bahnhofsbereich: im Plan als eigene Angabe am Bereich (ohne Station), in der
// Halteliste mit Namen „Betriebshalt …“; der Nachbau setzt ihn wieder; keine Station für Fahrgäste.
func TestZoneOpHalt(t *testing.T) {
	g := stationGraph(0)
	route := Route{Steps: []Step{{1, 1}, {4, 1}, {5, 1}, {6, 1}}, Halts: []int{0, 2, 4}, OpHalts: []int{2}}
	if err := g.Validate(route); err != nil {
		t.Fatal(err)
	}
	plan, err := g.PlanFor(route)
	if err != nil {
		t.Fatal(err)
	}
	if it := plan.Items[1]; it.OpHalt == nil || it.Halt != nil {
		t.Fatalf("Bereich im Plan %+v, erwartet Betriebshalt ohne Bahnsteighalt", it)
	}
	if hs := plan.Halts(); len(hs) != 3 || hs[1].Name != "Betriebshalt Mitte" {
		t.Errorf("Halteliste %+v, erwartet „Betriebshalt Mitte“ in der Mitte", hs)
	}
	got, err := stationGraph(100).Resolve(plan)
	if err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(got.Halts, []int{0, 2, 4}) || !slices.Equal(got.OpHalts, []int{2}) {
		t.Errorf("nachgebaut Halte %v, Betriebshalte %v", got.Halts, got.OpHalts)
	}
	if st := g.HaltStations(route); st[1] != nil {
		t.Error("Betriebshalt hat eine Station (Fahrgastwechsel)")
	}
	// Nachträglich setzen und wieder entfernen (Bearbeiten), auch an der Weiche ist er nicht erlaubt
	_, with, err := g.WithHalts(Route{Steps: route.Steps, Halts: []int{0, 4}}, nil, []int{2})
	if err != nil || !slices.Equal(with.OpHalts, []int{2}) {
		t.Fatalf("Betriebshalt setzen: %v, %+v", err, with)
	}
	_, without, err := g.WithHalts(with, nil, nil)
	if err != nil || len(without.OpHalts) != 0 || !slices.Equal(without.Halts, []int{0, 4}) {
		t.Errorf("Betriebshalt entfernen: %v, %+v", err, without)
	}
	if _, _, err := g.WithHalts(route, nil, []int{4}); err == nil {
		t.Error("Betriebshalt am Ziel angenommen")
	}
}
