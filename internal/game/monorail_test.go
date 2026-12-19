package game

import (
	"slices"
	"strings"
	"testing"

	"trainsimulator/internal/network"
)

// monorailGraph: lineGraph als Schwebebahn mit diesem System (Path.Profile).
func monorailGraph(system, electrified, voltage string) *network.Graph {
	g := lineGraph("", false)
	for _, id := range []int{1, 2} {
		p := g.Paths[id]
		p.Railway, p.Gauge, p.Profile, p.Electrified, p.Voltage, p.Maxspeed = "monorail", "", system, electrified, voltage, 60
	}
	return g
}

// Jedes Schwebebahnfahrzeug fährt nur auf seinem eigenen System; ein Gleis ohne System lässt keins zu.
func TestMonorailSystems(t *testing.T) {
	wuppertal := monorailGraph(network.HangWuppertal, "rail", "750")
	hbahn := monorailGraph(network.HangHBahn, "yes", "")
	unknown := monorailGraph("", "", "")
	for _, id := range []string{"wsw_gtw15", "wsw_gtw72", "wsw_kaiserwagen"} {
		tr := train(t, id)
		if tr.Mode() != ModeMonorail {
			t.Errorf("%s: Verkehrsart %q", id, tr.Mode())
		}
		if _, err := tr.Check(wuppertal, routeAC); err != nil {
			t.Errorf("%s in Wuppertal: %v", id, err)
		}
		if _, err := tr.Check(hbahn, routeAC); err == nil || !strings.HasPrefix(err.Error(), "err.hanging") {
			t.Errorf("%s auf der H-Bahn: %v", id, err)
		}
		if _, err := tr.Check(unknown, routeAC); err == nil || !strings.HasPrefix(err.Error(), "err.hangingUnknown") {
			t.Errorf("%s auf unbekannter Schwebebahn: %v", id, err)
		}
		if _, err := tr.Check(lineGraph("contact_line", false), routeAC); err == nil {
			t.Errorf("%s auf Eisenbahngleis zugelassen", id)
		}
	}
	for _, id := range []string{"hbahn_dortmund", "skytrain_dus"} {
		if _, err := train(t, id).Check(hbahn, routeAC); err != nil {
			t.Errorf("%s auf der H-Bahn: %v", id, err)
		}
		if _, err := train(t, id).Check(wuppertal, routeAC); err == nil {
			t.Errorf("%s in Wuppertal zugelassen", id)
		}
	}
	// Eine Straßenbahn fährt nicht auf der Schwebebahn
	if _, err := train(t, "t57").Check(wuppertal, routeAC); err == nil {
		t.Errorf("T57 auf der Schwebebahn zugelassen")
	}
	if fit := UnitTrackFit(mustUnit(t, "wsw_gtw15_kopf"), hbahn.Paths[1]); fit == nil || fit.Code != "fit.hanging" {
		t.Errorf("Katalog: Generation 15 an der H-Bahn: %v", fit)
	}
	if !train(t, "wsw_kaiserwagen").Historic() || !train(t, "wsw_kaiserwagen").Museum() {
		t.Errorf("Kaiserwagen nicht als Museumsfahrzeug")
	}
	if !train(t, "wsw_gtw72").Historic() || train(t, "wsw_gtw72").Museum() {
		t.Errorf("GTW 72 nicht als Nostalgiefahrzeug")
	}
}

// Wuppertal erkennt das System nur an 750 V Gleichstrom aus der Stromschiene.
func TestHangingSystemFromTags(t *testing.T) {
	cases := []struct {
		tags map[string]string
		want string
	}{
		{map[string]string{"electrified": "rail", "voltage": "750", "frequency": "0", "name": "Schwebebahn"}, network.HangWuppertal},
		{map[string]string{"electrified": "rail", "voltage": "600", "frequency": "0", "name": "Schwebebahn"}, ""},
		{map[string]string{"electrified": "rail", "voltage": "750", "frequency": "50"}, ""},
		{map[string]string{"electrified": "yes", "name": "H-Bahn21"}, network.HangHBahn},
		{map[string]string{"name": "SkyTrain"}, network.HangHBahn},
		{map[string]string{"name": "Schwebebahn", "operator": "Dresdner Verkehrsbetriebe"}, network.HangDresden},
		{map[string]string{"name": "Schwebebahn"}, ""},
	}
	for _, c := range cases {
		if got := network.HangingSystemFromTags(c.tags); got != c.want {
			t.Errorf("%v: %q, erwartet %q", c.tags, got, c.want)
		}
	}
}

func mustUnit(t *testing.T, id string) UnitType {
	t.Helper()
	u, ok := UnitByID(id)
	if !ok {
		t.Fatalf("Fahrzeug %q fehlt", id)
	}
	return u
}

// Generation 15 und GTW 72 kamen früher als ein Fahrzeug: Bestandszüge werden zu Kopf-, Mittel- und
// Endteil (Baukasten), der Kaiserwagen bleibt Triebwagen 5 (Beiwagen 22 per Umbau).
func TestWuppertalLegacyExpands(t *testing.T) {
	for _, id := range []string{"wsw_gtw15", "wsw_gtw72"} {
		got := ExpandLegacy([]string{id})
		want := []string{id + "_kopf", id + "_mitte", id + "_ende_fs"}
		if !slices.Equal(got, want) {
			t.Errorf("%s → %v, erwartet %v", id, got, want)
		}
		if _, err := NewTrain(got, ""); err != nil {
			t.Errorf("%s: %v", id, err)
		}
	}
}
