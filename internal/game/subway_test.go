package game

import (
	"strings"
	"testing"

	"trainsimulator/internal/network"
)

// subwayGraph: lineGraph als U-Bahn mit Stromschiene und Profil.
func subwayGraph(electrified, voltage, contact, profile string) *network.Graph {
	g := lineGraph("", false)
	for _, id := range []int{1, 2} {
		p := g.Paths[id]
		p.Railway, p.Electrified, p.Voltage, p.RailContact, p.Profile = "subway", electrified, voltage, contact, profile
	}
	return g
}

func TestSubwayProfileAndRail(t *testing.T) {
	c2, jk, dt5, mf19 := train(t, "c2"), train(t, "bvg_jk"), train(t, "dt5"), train(t, "mf19")
	for name, tr := range map[string]Train{"C2": c2, "JK": jk, "DT5": dt5, "MF 19": mf19} {
		if tr.Mode() != ModeSubway {
			t.Errorf("%s: Verkehrsart %q", name, tr.Mode())
		}
	}
	munich := subwayGraph("rail", "750", "bottom", "München")
	if _, err := c2.Check(munich, routeAC); err != nil {
		t.Errorf("C2 in München: %v", err)
	}
	// So ist München in OSM erfasst: Stromschiene seitlich (electrified:rail=side)
	if _, err := c2.Check(subwayGraph("rail", "750", "side", "München"), routeAC); err != nil {
		t.Errorf("C2 in München (OSM: side): %v", err)
	}
	if _, err := train(t, "g1").Check(subwayGraph("rail", "750", "side", "München"), routeAC); err != nil {
		t.Errorf("G1 auf seitlicher Stromschiene: %v", err)
	}
	// JK (Kleinprofil, Stromschiene von oben) passt in der Breite, nicht beim Stromabnehmer
	if _, err := jk.Check(munich, routeAC); err == nil || !strings.HasPrefix(err.Error(), "err.otherSystem") {
		t.Errorf("JK in München: %v", err)
	}
	// C2 ist zu breit für Hamburg
	hamburg := subwayGraph("rail", "750", "side", "Hamburg")
	if _, err := c2.Check(hamburg, routeAC); err == nil || !strings.HasPrefix(err.Error(), "err.tooWide") {
		t.Errorf("C2 in Hamburg: %v", err)
	}
	for name, tr := range map[string]Train{"DT5": dt5, "MF 19": mf19} {
		if _, err := tr.Check(hamburg, routeAC); err != nil {
			t.Errorf("%s in Hamburg: %v", name, err)
		}
	}
	// Lage der Stromschiene unbekannt: jede passt
	if _, err := jk.Check(subwayGraph("rail", "750", "", "Kleinprofil"), routeAC); err != nil {
		t.Errorf("JK im Kleinprofil, Lage unbekannt: %v", err)
	}
	// Eisenbahn darf nicht auf U-Bahn-Gleise
	if _, err := train(t, "rb_et").Check(munich, routeAC); err == nil {
		t.Error("FLIRT auf U-Bahn-Gleis zugelassen")
	}
}

func TestSBahnThirdRail(t *testing.T) {
	berlin := lineGraph("rail", false)
	berlin.Paths[1].Electrified, berlin.Paths[1].Voltage, berlin.Paths[1].RailContact = "rail", "750", "bottom"
	berlin.Paths[2].Voltage, berlin.Paths[2].RailContact = "750", "bottom"
	if _, err := train(t, "br483").Check(berlin, routeAC); err != nil {
		t.Errorf("BR 483 in Berlin: %v", err)
	}
	if _, err := train(t, "rb_et").Check(berlin, routeAC); err == nil {
		t.Error("FLIRT (Wechselstrom) auf der Berliner Stromschiene zugelassen")
	}
	if _, err := train(t, "br474").Check(berlin, routeAC); err == nil {
		t.Error("BR 474 (1200 V) auf 750 V zugelassen")
	}
	// BR 490: Stromschiene 1200 V und 15 kV Fahrdraht
	hamburg := powerGraph("rail;contact_line", "1200;15000", 10000)
	if _, err := train(t, "br490").Check(hamburg, routeAC); err != nil {
		t.Errorf("BR 490 in Hamburg: %v", err)
	}
	if _, err := train(t, "br490").Check(powerGraph("contact_line", "15000", 10000), routeAC); err != nil {
		t.Errorf("BR 490 unter 15 kV: %v", err)
	}
	if _, err := train(t, "br474").Check(powerGraph("contact_line", "15000", 10000), routeAC); err == nil {
		t.Error("BR 474 unter 15 kV zugelassen")
	}
}

func TestTrackFitAtBase(t *testing.T) {
	hamburg := &network.Path{Railway: "subway", Electrified: "rail", Voltage: "750", RailContact: "side", Profile: "Hamburg"}
	if why := train(t, "dt5").TrackFit(hamburg); why != nil {
		t.Errorf("DT5 in Hamburg: %s", why)
	}
	if why := train(t, "c2").TrackFit(hamburg); why == nil || why.Error() != "fit.tooWide{profile=profile.Hamburg}" {
		t.Errorf("C2 in Hamburg: %q", why)
	}
	if why := train(t, "bvg_jk").TrackFit(hamburg); why == nil || why.Code != "fit.otherSystem" {
		t.Errorf("JK in Hamburg: %q", why)
	}
	c2, _ := UnitByID("c2_kopf")
	if why := UnitTrackFit(c2, hamburg); why == nil {
		t.Error("C2-Kopfteil in Hamburg passt angeblich")
	}
	// Eisenbahn: E-Triebzug ohne Fahrdraht nicht, Diesel überall
	diesel := &network.Path{Railway: "rail", Electrified: "no"}
	if why := train(t, "rb_et").TrackFit(diesel); why == nil || why.Code != "fit.noWire" {
		t.Errorf("FLIRT ohne Fahrdraht: %q", why)
	}
	if why := train(t, "ferkeltaxi").TrackFit(diesel); why != nil {
		t.Errorf("Ferkeltaxi: %s", why)
	}
	// unbekannte Angaben passen; eine von mehreren Gleisen reicht
	if why := FitAny([]*network.Path{diesel, {Railway: "rail"}}, train(t, "rb_et").TrackFit); why != nil {
		t.Errorf("FitAny: %s", why)
	}
}
