package topology

import (
	"math"
	"testing"

	"trainsimulator/internal/geo"
)

// Rangiergleise: eine Gleisgruppe am Bahnhof Rbfstadt zählt für ihn, die Werksbahn auf der Fläche
// eines Güterkunden bei Werkstadt nicht.
func TestMeasureYards(t *testing.T) {
	td := newTestData()
	td.node(1, 10.90, 51.0)
	td.node(2, 10.95, 51.0)
	td.node(3, 11.05, 51.0)
	td.node(4, 11.10, 51.0)
	td.way(10, []int64{1, 2, 3, 4}, "railway", "rail")
	td.node(40, 10.96, 51.0002, "railway", "station", "name", "Rbfstadt")
	td.node(41, 11.06, 51.0002, "railway", "station", "name", "Werkstadt")
	// vier Rangiergleise ab Knoten 2 bzw. 3, je gut 1,4 km, nebeneinander
	for k := int64(0); k < 4; k++ {
		td.node(100+k, 10.97, 51.0003+0.0004*float64(k))
		td.way(200+k, []int64{2, 100 + k}, "railway", "rail", "service", "yard")
		td.node(110+k, 11.07, 51.0003+0.0004*float64(k))
		td.way(210+k, []int64{3, 110 + k}, "railway", "rail", "service", "yard")
	}
	werk := geo.Point{Lon: 11.065, Lat: 51.001}
	opts := DefaultOptions()
	opts.FreightSites = []FreightSite{{OSMType: "way", OSMID: 900, Name: "Stahlwerk", Category: "stahl", AreaHa: 300,
		Center: werk, Bound: [4]float64{11.04, 50.99, 11.09, 51.01},
		Dist: func(q geo.Point) float64 {
			if q.Lon >= 11.04 && q.Lon <= 11.09 && q.Lat >= 50.99 && q.Lat <= 51.01 {
				return 0
			}
			return geo.Distance(werk, q)
		}}}
	net, err := Build(td.d, opts)
	if err != nil {
		t.Fatal(err)
	}
	want := 0.0
	for _, p := range net.Paths {
		if p.Attrs.Service == "yard" && p.Points[0].Lon < 11 {
			want += p.Length / 1000
		}
	}
	got := map[string]float64{}
	for _, st := range net.Stations {
		got[st.Name] = st.YardKm
	}
	if want < 5 || math.Abs(got["Rbfstadt"]-want) > 1e-6 {
		t.Errorf("Rbfstadt: %.2f km Rangiergleis, erwartet %.2f", got["Rbfstadt"], want)
	}
	if got["Werkstadt"] != 0 {
		t.Errorf("Werkstadt: %.2f km – Werksbahn darf nicht zählen", got["Werkstadt"])
	}
}
