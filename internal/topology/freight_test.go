package topology

import (
	"strings"
	"testing"

	"trainsimulator/internal/geo"
)

// Ein Güterkunde an einem Anschluss der Strecke und einer an einem Gleisstück ohne Verbindung:
// nur der zweite wird als freight_isolated gemeldet.
func TestFreightIsolated(t *testing.T) {
	td := newTestData()
	// Strecke mit drei Haltepunkten
	td.node(1, 10.98, 51.0)
	td.node(2, 11.00, 51.0)
	td.node(3, 11.02, 51.0)
	td.way(10, []int64{1, 2, 3}, "railway", "rail")
	for i, name := range []string{"Adorf", "Bstadt", "Cdorf"} {
		td.node(int64(40+i), 10.985+float64(i)*0.015, 51.0002, "railway", "halt", "name", name)
	}
	// Anschlussgleis von der Strecke
	td.node(5, 11.005, 51.003)
	td.way(11, []int64{2, 5}, "railway", "rail", "service", "spur")
	// einzelnes Gleisstück ohne Verbindung
	td.node(6, 11.03, 51.01)
	td.node(7, 11.031, 51.01)
	td.way(12, []int64{6, 7}, "railway", "rail", "service", "spur")

	site := func(id int64, name string, p geo.Point) FreightSite {
		return FreightSite{OSMType: "way", OSMID: id, Name: name, Category: "gewerbe", AreaHa: 2, Center: p,
			Bound: [4]float64{p.Lon - 0.0005, p.Lat - 0.0005, p.Lon + 0.0005, p.Lat + 0.0005},
			Dist:  func(q geo.Point) float64 { return geo.Distance(p, q) }}
	}
	opts := DefaultOptions()
	opts.FreightSites = []FreightSite{
		site(100, "Werk am Netz", geo.Point{Lon: 11.005, Lat: 51.003}),
		site(101, "Werk abgetrennt", geo.Point{Lon: 11.031, Lat: 51.01}),
	}
	net, err := Build(td.d, opts)
	if err != nil {
		t.Fatal(err)
	}
	var found []string
	for _, is := range net.Issues {
		if is.Kind == "freight_isolated" {
			found = append(found, is.Message)
		}
	}
	if len(found) != 1 || !strings.Contains(found[0], "Werk abgetrennt") {
		t.Errorf("Meldungen: %q", found)
	}
}
