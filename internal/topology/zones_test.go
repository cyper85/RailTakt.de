package topology

import "testing"

// Nachbau Nürnberg Hasenbuck – Frankenstraße (U-Bahn): Das Gleis vom Halt Hasenbuck läuft ohne
// Weiche 560 m bis zu den Weichen von Frankenstraße (Grenze für U-Bahn-Bahnsteiggleise: 600 m).
// Früher wurden so beide Stationen ein Bereich, und ein Zuglauf durfte nur an einer halten.
func TestZoneKeepsStationsApart(t *testing.T) {
	td := newTestData()
	sub := []string{"railway", "subway"}
	stop := func(id int64, lon float64, name string) {
		td.node(id, lon, 51.0, "railway", "stop", "public_transport", "stop_position", "subway", "yes", "name", name)
	}
	td.node(1, 10.990, 51.0)
	td.node(2, 10.995, 51.0, "railway", "switch") // Hasenbuck: Weichen mit Abstellgleis
	td.node(3, 10.996, 51.0003)
	td.node(4, 10.997, 51.0, "railway", "switch")
	stop(5, 10.9975, "Hasenbuck")
	td.node(6, 11.005, 51.0, "railway", "switch") // Frankenstraße: Weichen mit Abstellgleis
	td.node(7, 11.0055, 51.0003)
	td.node(8, 11.006, 51.0, "railway", "switch")
	stop(9, 11.007, "Frankenstraße")
	td.node(10, 11.009, 51.0, "railway", "switch")
	td.node(11, 11.010, 51.0003)
	td.node(12, 11.015, 51.0)
	td.way(20, []int64{1, 2, 4, 5, 6, 8, 9, 10, 12}, sub...)
	td.way(21, []int64{2, 3, 4}, append(sub, "service", "siding")...)
	td.way(22, []int64{6, 7, 8}, append(sub, "service", "siding")...)
	td.way(23, []int64{10, 11}, append(sub, "service", "siding")...)

	net := build(t, td)
	zoneOf := map[int64]int{}
	for _, z := range net.Zones {
		for _, n := range z.Nodes {
			zoneOf[n] = z.ID
		}
	}
	if zoneOf[9] == 0 {
		t.Fatalf("Halt Frankenstraße in keinem Bereich (Zonen: %+v)", net.Zones)
	}
	if zoneOf[5] == zoneOf[9] {
		t.Errorf("Hasenbuck und Frankenstraße im selben Bereich %d", zoneOf[9])
	}
	if zoneOf[2] == zoneOf[6] {
		t.Errorf("Weichen von Hasenbuck und Frankenstraße im selben Bereich %d", zoneOf[2])
	}
}

func TestSameStation(t *testing.T) {
	for _, c := range []struct {
		names []string
		want  bool
	}{
		{nil, true},
		{[]string{"Frankenstraße", "Frankenstraße"}, true},
		{[]string{"München Hbf", "München Hbf Gl. 27-36"}, true},
		{[]string{"Berlin Hauptbahnhof (tief)", "Berlin Hauptbahnhof"}, true},
		{[]string{"Herne", "Herne Bahnhof"}, true},
		{[]string{"Bad Dürkheim", "Bad Dürkheim Bahnhof (RHB)"}, true},
		{[]string{"Norddeich", "Norddeich Mole"}, false},
		{[]string{"Bad Nauheim Nord", "Bad Nauheim"}, false},
		{[]string{"Falkenau", "Falkenau (Sachs) Süd"}, false},
		{[]string{"Frankenstraße", "Hasenbuck"}, false},
		{[]string{"Halle Nietleben", "Halle-Neustadt"}, false},
	} {
		if got := sameStation(c.names); got != c.want {
			t.Errorf("sameStation(%q) = %v, erwartet %v", c.names, got, c.want)
		}
	}
}
