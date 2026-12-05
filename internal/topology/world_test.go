package topology

import (
	"slices"
	"testing"

	"trainsimulator/internal/geo"
)

// Kerngebiet westlich von 11 °O; Rand 15 km (≈ 0,21° Länge bei 51 °N).
func TestWorldHandover(t *testing.T) {
	td := newTestData()
	stop := func(name string) []string {
		return []string{"public_transport", "stop_position", "railway", "stop", "train", "yes", "name", name}
	}
	// A: Hauptstrecke nach Osten – erster Bahnhof draußen wird Übergabebahnhof (auch Güter), der zweite
	//    entfällt, die Strecke dahinter wird abgebaut.
	td.node(1, 10.90, 51.0)
	td.node(2, 10.95, 51.0, stop("Innen")...)
	td.node(3, 11.02, 51.0, stop("Draußen eins")...)
	td.node(4, 11.06, 51.0, stop("Draußen zwei")...)
	td.node(5, 11.50, 51.0)
	td.way(10, []int64{1, 2, 3, 4, 5}, "railway", "rail", "usage", "main")
	// B: Nebenstrecke ohne Bahnhof bis zum Rand – künstlicher Übergabepunkt, nur Fahrgäste
	td.node(21, 10.90, 51.5)
	td.node(22, 10.95, 51.5, stop("Innen zwei")...)
	td.node(23, 11.03, 51.5)
	td.node(24, 11.50, 51.5)
	td.way(20, []int64{21, 22, 23, 24}, "railway", "rail", "usage", "branch")
	// … mit zweitem Gleis daneben (draußen nicht verbunden): derselbe künstliche Übergabepunkt
	td.node(25, 10.95, 51.5004)
	td.node(26, 11.03, 51.5004)
	td.node(27, 11.50, 51.5004)
	td.way(25, []int64{25, 26, 27}, "railway", "rail", "usage", "branch")
	// E: Tram-Haltestelle direkt neben der Eisenbahn draußen hält die Eisenbahn nicht auf
	td.node(51, 10.90, 51.7)
	td.node(52, 10.95, 51.7, stop("Innen drei")...)
	td.node(53, 11.012, 51.7)
	td.node(54, 11.05, 51.7, stop("Bahn draußen")...)
	td.node(55, 11.08, 51.7)
	td.way(50, []int64{51, 52, 53, 54, 55}, "railway", "rail")
	td.node(56, 11.0, 51.7003)
	td.node(57, 11.012, 51.7003, "public_transport", "stop_position", "railway", "tram_stop", "tram", "yes", "name", "Tram draußen")
	td.node(58, 11.03, 51.7003)
	td.way(56, []int64{56, 57, 58}, "railway", "tram")
	// C: Insel draußen mit Bahnhof – entfällt ganz
	td.node(31, 11.10, 51.2)
	td.node(32, 11.12, 51.2, stop("Insel")...)
	td.way(30, []int64{31, 32}, "railway", "rail")
	// D: Stumpfgleis über die Grenze ohne Bahnhof – wird abgebaut, kein Übergabepunkt
	td.node(41, 10.95, 51.3)
	td.node(42, 10.99, 51.3)
	td.node(43, 11.03, 51.3, "railway", "buffer_stop")
	td.way(40, []int64{41, 42, 43}, "railway", "rail")

	core, err := geo.NewArea([][]geo.Point{{{Lon: 10, Lat: 50}, {Lon: 11, Lat: 50}, {Lon: 11, Lat: 52}, {Lon: 10, Lat: 52}}})
	if err != nil {
		t.Fatal(err)
	}
	opts := DefaultOptions()
	opts.BBox = [4]float64{9.5, 49.5, 12, 52.5}
	opts.Core, opts.Margin = core, 15000
	net, err := Build(td.d, opts)
	if err != nil {
		t.Fatal(err)
	}
	byName := map[string]*Station{}
	for _, st := range net.Stations {
		byName[st.Name] = st
	}
	if st := byName["Draußen eins"]; st == nil || st.Kind != "handover" || st.Handover != HandoverAll {
		t.Errorf("Draußen eins: %+v", st)
	}
	if st := byName["Grenze bei Innen zwei"]; st == nil || st.Kind != "handover" || st.Handover != HandoverPassengers {
		t.Errorf("künstlicher Übergabepunkt: %+v (Stationen %v)", st, names(net))
	}
	if st := byName["Bahn draußen"]; st == nil || st.Kind != "handover" {
		t.Errorf("Bahn draußen: %+v (Tram-Haltestelle darf die Eisenbahn nicht aufhalten)", st)
	}
	border := 0
	for _, st := range net.Stations {
		if st.Name == "Grenze bei Innen zwei" {
			border++
		}
	}
	borderStops := 0
	for _, sp := range net.Stops {
		if sp.Station == byName["Grenze bei Innen zwei"].ID {
			borderStops++
		}
	}
	if border != 1 || borderStops != 2 {
		t.Errorf("künstlicher Übergabepunkt: %d Stationen, %d Haltepositionen (erwartet 1, 2)", border, borderStops)
	}
	for _, n := range []string{"Draußen zwei", "Insel"} {
		if byName[n] != nil {
			t.Errorf("%s sollte entfallen", n)
		}
	}
	if byName["Innen"] == nil || byName["Innen"].Kind != "" {
		t.Error("Innen fehlt oder falsch")
	}
	// keine Gleise mehr über die Übergabepunkte hinaus, kein Stumpfgleis, keine Insel
	for _, p := range net.Paths {
		for _, id := range p.NodeIDs {
			if slices.Contains([]int64{4, 5, 24, 31, 32, 43}, id) {
				t.Errorf("Pfad %d enthält Knoten %d", p.ID, id)
			}
		}
	}
	// Haltepositionen zeigen auf gültige Stationen
	for _, sp := range net.Stops {
		if sp.Station < 1 || sp.Station > len(net.Stations) || net.Stations[sp.Station-1].ID != sp.Station {
			t.Errorf("Halteposition %d → Station %d", sp.ID, sp.Station)
		}
	}
}

func names(net *Network) []string {
	var out []string
	for _, st := range net.Stations {
		out = append(out, st.Name)
	}
	return out
}
