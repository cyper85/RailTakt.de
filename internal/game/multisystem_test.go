package game

import (
	"testing"

	"trainsimulator/internal/network"
)

// Railjet nach Děčín: Der Taurus (1116) kann nur Wechselstrom, der Taurus 3 (1216) auch 3 kV Gleichstrom;
// der Vectron MS dazu 1,5 kV. Auf Straßenbahn-Fahrdraht fährt keiner von ihnen.
func TestMultiSystemLocos(t *testing.T) {
	wire := func(v string) *network.Path { return &network.Path{Electrified: "contact_line", Voltage: v} }
	cases := []struct {
		units []string
		path  *network.Path
		ok    bool
	}{
		{[]string{"taurus", "rj_wagen", "rj_steuer"}, wire("15000"), true},
		{[]string{"taurus", "rj_wagen", "rj_steuer"}, wire("3000"), false},
		{[]string{"taurus_ms", "rj_wagen", "rj_steuer"}, wire("3000"), true},
		{[]string{"taurus_ms", "rj_wagen", "rj_steuer"}, wire("25000"), true},
		{[]string{"taurus_ms"}, wire("1500"), false},
		{[]string{"vectron_ms"}, wire("1500"), true},
		{[]string{"vectron_ms"}, wire("3000"), true},
		{[]string{"vectron_ms"}, wire("750"), false},
	}
	for _, c := range cases {
		tr, err := NewTrain(c.units, "")
		if err != nil {
			t.Fatal(err)
		}
		if got := tr.CanDraw(c.path); got != c.ok {
			t.Errorf("%v auf %s V: %v, erwartet %v", c.units, c.path.Voltage, got, c.ok)
		}
	}
}

// Zahnradbahnen Wendelstein und Zugspitze: Meterspur mit 1,5 kV (Zugspitze 1650 V). Die ersten Züge
// sind Museumszüge, die heutigen nicht; alle wenden ohne Umsetzen (Vorstellwagen bzw. Triebwagen).
func TestRackRailwayTrains(t *testing.T) {
	wire := func(v string) *network.Path {
		return &network.Path{Railway: "narrow_gauge", Electrified: "contact_line", Voltage: v}
	}
	for _, c := range []struct {
		preset string
		museum bool
	}{
		{"wendelstein_1912", true}, {"wendelstein_hge22", false}, {"bzb_1929", true}, {"bzb_stadler_2006", false},
	} {
		p, ok := PresetByID(c.preset)
		if !ok {
			t.Fatalf("Vorlage %s fehlt", c.preset)
		}
		tr, err := NewTrain(p.Units, "")
		if err != nil {
			t.Fatalf("%s: %v", c.preset, err)
		}
		if tr.Museum() != c.museum || tr.Historic() != c.museum {
			t.Errorf("%s: Museum %v, Historic %v, erwartet %v", c.preset, tr.Museum(), tr.Historic(), c.museum)
		}
		if !tr.CanDraw(wire("1500")) || !tr.CanDraw(wire("1650")) {
			t.Errorf("%s fährt nicht unter 1,5 kV", c.preset)
		}
		if tr.CanDraw(wire("750")) || tr.CanDraw(wire("15000")) {
			t.Errorf("%s fährt unter fremdem Stromsystem", c.preset)
		}
		if !tr.Units[0].FrontCab() || !tr.Units[len(tr.Units)-1].FrontCab() {
			t.Errorf("%s: nicht an beiden Enden ein Führerstand", c.preset)
		}
	}
}
