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
