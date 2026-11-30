package network

import "testing"

// Standseilbahn zwischen Tal (Station 1 am Gleis 1) und Berg (Station 2 am Gleis 3): verbindet die
// beiden Stationen; Züge kommen nicht hinauf (keine Übergänge).
func TestFunicularLinks(t *testing.T) {
	nodes := []*Node{
		{ID: 1, Lon: 11.000, Lat: 50.600}, {ID: 2, Lon: 11.010, Lat: 50.600},
		{ID: 10, Lon: 11.0105, Lat: 50.6005}, {ID: 11, Lon: 11.020, Lat: 50.610},
		{ID: 12, Lon: 11.0202, Lat: 50.6101}, {ID: 13, Lon: 11.030, Lat: 50.610},
	}
	paths := []*Path{
		{ID: 1, From: 1, To: 2, Length: 700, Railway: "rail", Gauge: "1435"},
		{ID: 2, From: 10, To: 11, Length: 1300, Railway: "funicular", Gauge: "1800", Name: "Bergbahn"},
		{ID: 3, From: 12, To: 13, Length: 700, Railway: "rail", Gauge: "1435"},
	}
	stops := []*Stop{
		{ID: 1, Station: 1, Node: 2, Lon: 11.010, Lat: 50.600, Name: "Tal"},
		{ID: 2, Station: 2, Node: 12, Lon: 11.0202, Lat: 50.6101, Name: "Berg"},
	}
	g := New("t", nodes, paths, nil, stops, nil)
	g.Stations[1] = &Station{ID: 1, Name: "Tal"}
	g.Stations[2] = &Station{ID: 2, Name: "Berg"}
	links := g.FunicularLinks()
	if len(links) != 1 || links[0].A != 1 || links[0].B != 2 || links[0].Name != "Bergbahn" {
		t.Fatalf("Verbindung %+v, erwartet Tal–Berg (Bergbahn)", links)
	}
	if n := g.FreightNets(2); len(n) != 0 {
		t.Errorf("Standseilbahn gehört zu einem Güternetz: %v", n)
	}
}
