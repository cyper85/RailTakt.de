package game

import (
	"strings"
	"testing"

	"trainsimulator/internal/network"
)

// powerGraph: wie lineGraph, aber B–C mit Fahrdraht/Spannung nach Wahl und wählbarer Länge.
func powerGraph(electrified, voltage string, lengthBC float64) *network.Graph {
	g := lineGraph(electrified, false)
	g.Paths[1].Voltage = "15000"
	g.Paths[2].Voltage, g.Paths[2].Length = voltage, lengthBC
	return g
}

var routeAC = network.Route{Steps: []network.Step{{Path: 1, Dir: 1}, {Path: 2, Dir: 1}}, Halts: []int{0, 2}}

func TestPowerSystems(t *testing.T) {
	for _, c := range []struct {
		el, volt string
		want     string // "" = unbekannt (nil)
	}{{"", "", "nil"}, {"no", "", ""}, {"contact_line", "15000", "ac"}, {"contact_line", "750", "dc"},
		{"contact_line", "15000;750", "ac,dc"}, {"contact_line", "", "nil"}} {
		p := &network.Path{Electrified: c.el, Voltage: c.volt}
		got := p.PowerSystems()
		s := strings.Join(got, ",")
		if got == nil {
			s = "nil"
		}
		if s != c.want {
			t.Errorf("%s/%s: %s, erwartet %s", c.el, c.volt, s, c.want)
		}
	}
}

func TestCatenaryAndSystems(t *testing.T) {
	et := train(t, "rb_et") // FLIRT: Wechselstrom
	if _, err := et.Check(powerGraph("contact_line", "15000", 10000), routeAC); err != nil {
		t.Errorf("E-Triebzug unter 15 kV: %v", err)
	}
	if _, err := et.Check(powerGraph("contact_line", "25000", 10000), routeAC); err != nil {
		t.Errorf("E-Triebzug unter 25 kV (beide Wechselstrom): %v", err)
	}
	if _, err := et.Check(powerGraph("no", "", 10000), routeAC); err == nil {
		t.Error("E-Triebzug ohne Fahrdraht zugelassen")
	}
	_, err := et.Check(powerGraph("contact_line", "750", 10000), routeAC)
	if err == nil || !strings.Contains(err.Error(), "Stromsystem") {
		t.Errorf("E-Triebzug unter Straßenbahn-Gleichstrom: %v", err)
	}
	if _, err := et.Check(powerGraph("", "", 10000), routeAC); err != nil {
		t.Errorf("unbekannter Fahrdraht muss zählen: %v", err)
	}
}

func TestBatteryRange(t *testing.T) {
	mireo := train(t, "mireo_b") // Akku 80 km
	if km := mireo.OffWireKm(); km != 80 {
		t.Fatalf("Reichweite %v, erwartet 80", km)
	}
	if mireo.NeedsCatenary() {
		t.Error("Akkuzug braucht keinen durchgehenden Fahrdraht")
	}
	if _, err := mireo.Check(powerGraph("no", "", 60000), routeAC); err != nil {
		t.Errorf("60 km ohne Fahrdraht: %v", err)
	}
	_, err := mireo.Check(powerGraph("no", "", 90000), routeAC)
	if err == nil || !strings.Contains(err.Error(), "Akku") {
		t.Errorf("90 km ohne Fahrdraht: %v", err)
	}
	if km := train(t, "ferkeltaxi").OffWireKm(); km < 1e9 {
		t.Errorf("Diesel: Reichweite %v, erwartet unbegrenzt", km)
	}
}
