package network

import (
	"slices"
	"testing"
)

func variantNodes(vs []TrackVariant) []int64 {
	var out []int64
	for _, v := range vs {
		out = append(out, v.Node)
	}
	return out
}

// Ende auf beliebigem Gleis: geplant Gleis 2, Variante Gleis 1.
func TestTrackVariantsEnd(t *testing.T) {
	g := stationGraph(0)
	r := Route{Steps: []Step{{1, 1}, {4, 1}}, Halts: []int{0, 2}, AnyTrack: []int{2}}
	vs := g.TrackVariants(r, 2)
	if !slices.Equal(variantNodes(vs), []int64{4, 3}) {
		t.Fatalf("Varianten %v", variantNodes(vs))
	}
	want := Route{Steps: []Step{{1, 1}, {2, 1}}, Halts: []int{0, 2}, AnyTrack: []int{2}}
	got := vs[1].Route
	if !slices.Equal(got.Steps, want.Steps) || !slices.Equal(got.Halts, want.Halts) || !slices.Equal(got.AnyTrack, want.AnyTrack) {
		t.Errorf("Variante %+v, erwartet %+v", got, want)
	}
}

// Halt unterwegs: über das andere Gleis zur selben Ausfahrt, der Rest bleibt.
func TestTrackVariantsMiddle(t *testing.T) {
	g := stationGraph(0)
	r := Route{Steps: []Step{{1, 1}, {4, 1}, {5, 1}, {6, 1}}, Halts: []int{0, 2, 4}, AnyTrack: []int{2}}
	vs := g.TrackVariants(r, 2)
	if len(vs) != 2 {
		t.Fatalf("Varianten %v", variantNodes(vs))
	}
	want := []Step{{1, 1}, {2, 1}, {3, 1}, {6, 1}}
	if got := vs[1].Route; !slices.Equal(got.Steps, want) || !slices.Equal(got.Halts, []int{0, 2, 4}) {
		t.Errorf("Variante %+v", got)
	}
}

// Start auf beliebigem Gleis: vom anderen Gleis zur selben Ausfahrt.
func TestTrackVariantsStart(t *testing.T) {
	g := stationGraph(0)
	r := Route{Steps: []Step{{5, 1}, {6, 1}}, Halts: []int{0, 2}, AnyTrack: []int{0}}
	vs := g.TrackVariants(r, 0)
	if !slices.Equal(variantNodes(vs), []int64{4, 3}) {
		t.Fatalf("Varianten %v", variantNodes(vs))
	}
	if got := vs[1].Route; !slices.Equal(got.Steps, []Step{{3, 1}, {6, 1}}) || !slices.Equal(got.Halts, []int{0, 2}) ||
		!slices.Equal(got.AnyTrack, []int{0}) {
		t.Errorf("Variante %+v", got)
	}
	// Ohne freie Gleiswahl gibt es keine Varianten.
	if vs := g.TrackVariants(Route{Steps: r.Steps, Halts: r.Halts}, 0); vs != nil {
		t.Errorf("unerwartet %v", variantNodes(vs))
	}
}

// Der Plan merkt sich den Start auf beliebigem Gleis (Neuimport).
func TestPlanKeepsAnyTrackStart(t *testing.T) {
	g := stationGraph(0)
	r := Route{Steps: []Step{{5, 1}, {6, 1}}, Halts: []int{0, 2}, AnyTrack: []int{0}}
	plan, err := g.PlanFor(r)
	if err != nil {
		t.Fatal(err)
	}
	got, err := g.Resolve(plan)
	if err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(got.AnyTrack, []int{0}) {
		t.Errorf("AnyTrack %v", got.AnyTrack)
	}
}

// Wechselstellen: fester Halt (Gleis 2) und Durchfahrt auf festem Weg; der Start nie.
func TestSwitchPositions(t *testing.T) {
	g := stationGraph(0)
	r := Route{Steps: []Step{{1, 1}, {4, 1}, {5, 1}, {6, 1}}, Halts: []int{0, 2, 4}}
	sps := g.SwitchPositions(r)
	if len(sps) != 1 || sps[0] != (SwitchPos{Pos: 2, Halt: true, Fixed: true}) {
		t.Fatalf("Wechselstellen %+v", sps)
	}
	vs := g.SwitchVariants(r, sps[0])
	if !slices.Equal(variantNodes(vs), []int64{4, 3}) {
		t.Fatalf("Varianten %v", variantNodes(vs))
	}
	r.AnyTrack = []int{2}
	if sps := g.SwitchPositions(r); len(sps) != 1 || sps[0].Fixed {
		t.Errorf("Gleis egal: %+v", sps)
	}
	r.AnyTrack, r.OpHalts = nil, []int{2}
	if sps := g.SwitchPositions(r); len(sps) != 0 {
		t.Errorf("Betriebshalt: %+v", sps)
	}
	pass := Route{Steps: []Step{{1, 1}, {2, 1}, {3, 1}, {6, 1}}, Halts: []int{0, 4}}
	sps = g.SwitchPositions(pass)
	if len(sps) != 1 || sps[0] != (SwitchPos{Pos: 1, Fixed: true}) {
		t.Fatalf("Durchfahrt %+v", sps)
	}
	if vs := g.SwitchVariants(pass, sps[0]); len(vs) != 2 || !slices.Equal(vs[1].Route.Steps, []Step{{1, 1}, {4, 1}, {5, 1}, {6, 1}}) {
		t.Errorf("Durchfahrt-Varianten %+v", vs)
	}
}

// Wendet der Zug am geplanten Gleis, wendet er auch am anderen – und umgekehrt nie zusätzlich.
func TestHaltVariantsKeepTurn(t *testing.T) {
	g := stationGraph(0)
	r := Route{Steps: []Step{{1, 1}, {4, 1}, {4, -1}, {1, -1}}, Halts: []int{0, 2, 4}}
	vs := g.SwitchVariants(r, SwitchPos{Pos: 2, Halt: true, Fixed: true})
	if len(vs) != 2 || !slices.Equal(vs[1].Route.Steps, []Step{{1, 1}, {2, 1}, {2, -1}, {1, -1}}) {
		t.Fatalf("Varianten mit Wende %+v", vs)
	}
	// ohne Wende am geplanten Gleis: keine Variante, die zurück nach Westdorf führt
	r = Route{Steps: []Step{{1, 1}, {4, 1}, {5, 1}, {6, 1}}, Halts: []int{0, 2, 4}}
	for _, v := range g.SwitchVariants(r, SwitchPos{Pos: 2, Halt: true, Fixed: true}) {
		for k := range v.Route.Steps {
			if reversesAt(v.Route, k) {
				t.Errorf("Variante wendet: %+v", v.Route.Steps)
			}
		}
	}
}

// Gleiswechsel zählen nur an Halten mit festem Gleis; Start und Betriebshalte zählen nicht mit.
func TestTrackChanges(t *testing.T) {
	g := stationGraph(0)
	planned := Route{Steps: []Step{{1, 1}, {4, 1}, {5, 1}, {6, 1}}, Halts: []int{0, 2, 4}}
	moved := Route{Steps: []Step{{1, 1}, {2, 1}, {3, 1}, {6, 1}}, Halts: []int{0, 2, 4}}
	if ch, n := g.TrackChanges(planned, moved); !slices.Equal(ch, []int{1}) || n != 2 {
		t.Errorf("fest: %v von %d", ch, n)
	}
	planned.AnyTrack = []int{2}
	if ch, n := g.TrackChanges(planned, moved); len(ch) != 0 || n != 2 {
		t.Errorf("Gleis egal: %v von %d", ch, n)
	}
}

// Nach einem Import heißt die Station anders („Emden Hauptbahnhof“ → „Emden Hbf“): Der Halt auf
// beliebigem Gleis findet seine Gleise über die Station der gespeicherten Halteposition.
func TestPlanAnyTrackStationRenamed(t *testing.T) {
	r := Route{Steps: []Step{{1, 1}, {4, 1}, {5, 1}, {6, 1}}, Halts: []int{0, 2, 4}, AnyTrack: []int{2}}
	plan, err := stationGraph(0).PlanFor(r)
	if err != nil {
		t.Fatal(err)
	}
	g := stationGraph(0)
	for _, s := range g.Stops {
		if s.Name == "Mitte" {
			s.Name, s.Station = "Mitte Bf", 7
		}
	}
	got, err := g.Resolve(plan)
	if err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(got.AnyTrack, []int{2}) || !slices.Equal(got.Halts, []int{0, 2, 4}) {
		t.Errorf("Route %+v", got)
	}
	if _, err := g.ResolveLoose(plan); err != nil {
		t.Errorf("ResolveLoose: %v", err)
	}
}
