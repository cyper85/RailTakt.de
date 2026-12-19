package ferry

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"trainsimulator/internal/geo"
)

// Testküste: Festland südlich von 54,0° N. Inseln als Quadrate:
//   - Nordinsel (54,10–54,14): 6.000 Einwohner, Fähre zum Hafen mit Bahnhof
//   - Außeninsel (54,20–54,22): nur über die Nordinsel erreichbar (wie Amrum über Föhr)
//   - Sielinsel (östlich): Fähre zu einem Anleger ohne Bahnhof (wie Langeoog über Bensersiel)
//   - Bahninsel (westlich): Fähre zum Hafen, aber auch ein Bahnhof im selben Gleisnetz (wie Rügen)
func testData(t *testing.T) *Data {
	t.Helper()
	sq := func(lon0, lat0, lon1, lat1 float64) string {
		return fmt.Sprintf(`[[[%g,%g],[%g,%g],[%g,%g],[%g,%g],[%g,%g]]]`, lon0, lat0, lon1, lat0, lon1, lat1, lon0, lat1, lon0, lat0)
	}
	island := func(id int, name, coords string) string {
		return fmt.Sprintf(`{"type":"Feature","geometry":{"type":"Polygon","coordinates":%s},"properties":{"@type":"way","@id":%d,"place":"island","name":%q}}`, coords, id, name)
	}
	place := func(lon, lat float64, kind, pop string) string {
		return fmt.Sprintf(`{"type":"Feature","geometry":{"type":"Point","coordinates":[%g,%g]},"properties":{"place":%q,"population":%q}}`, lon, lat, kind, pop)
	}
	line := func(id int, a, b [2]float64) string {
		return fmt.Sprintf(`{"type":"Feature","geometry":{"type":"LineString","coordinates":[[%g,%g],[%g,%g]]},"properties":{"@type":"way","@id":%d,"route":"ferry"}}`, a[0], a[1], b[0], b[1], id)
	}
	rows := []string{
		island(1, "Nordinsel", sq(10.0, 54.10, 10.1, 54.14)),
		island(2, "Außeninsel", sq(10.0, 54.20, 10.1, 54.22)),
		island(3, "Sielinsel", sq(10.5, 54.10, 10.6, 54.14)),
		island(4, "Bahninsel", sq(9.5, 54.10, 9.6, 54.14)),
		place(10.05, 54.12, "town", "6000"),
		place(10.05, 54.21, "village", ""), // 400 ohne Angabe
		place(10.55, 54.12, "village", "1500"),
		place(9.55, 54.12, "town", "60000"),
		place(10.05, 53.90, "city", "100000"),                            // Festland
		line(100, [2]float64{10.05, 54.001}, [2]float64{10.05, 54.0995}), // Hafen – Nordinsel (Hafenbecken vor der Küste)
		line(101, [2]float64{10.05, 54.139}, [2]float64{10.05, 54.201}),  // Nordinsel – Außeninsel
		line(102, [2]float64{10.55, 54.001}, [2]float64{10.55, 54.101}),  // Siel – Sielinsel
		line(103, [2]float64{9.55, 54.001}, [2]float64{9.55, 54.101}),    // Hafen West – Bahninsel
		line(104, [2]float64{11.0, 53.8}, [2]float64{11.0, 53.85}),       // Binnenfähre
	}
	path := filepath.Join(t.TempDir(), "ferry.geojsonseq")
	if err := os.WriteFile(path, []byte(strings.Join(rows, "\n")+"\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	d, err := Load(path)
	if err != nil {
		t.Fatal(err)
	}
	return d
}

func TestLoad(t *testing.T) {
	d := testData(t)
	if len(d.Lines) != 5 || len(d.Islands) != 4 {
		t.Fatalf("%d Linien, %d Inseln", len(d.Lines), len(d.Islands))
	}
	pop := map[string]float64{}
	for _, is := range d.Islands {
		pop[is.Name] = is.Population
	}
	if pop["Nordinsel"] != 6000 || pop["Außeninsel"] != 400 || pop["Sielinsel"] != 1500 {
		t.Errorf("Einwohner: %v", pop)
	}
}

func TestPorts(t *testing.T) {
	d := testData(t)
	stations := []Station{
		{ID: 1, Point: geo.Point{Lon: 10.052, Lat: 54.0}, Component: 7},  // Hafen, ~150 m vom Anleger
		{ID: 2, Point: geo.Point{Lon: 9.551, Lat: 53.999}, Component: 8}, // Hafen West
		{ID: 3, Point: geo.Point{Lon: 9.55, Lat: 54.13}, Component: 8},   // Bahnhof auf der Bahninsel
		{ID: 4, Point: geo.Point{Lon: 10.55, Lat: 53.95}, Component: 9},  // 5 km vom Siel: zu weit
	}
	ports := d.Ports(stations)
	got := map[int]string{}
	for id, ps := range ports {
		var names []string
		for _, p := range ps {
			names = append(names, p.Island)
		}
		got[id] = strings.Join(names, ",")
	}
	if got[1] != "Nordinsel,Außeninsel" {
		t.Errorf("Hafen: %q, erwartet Nordinsel und (über sie) Außeninsel", got[1])
	}
	if len(got) != 1 {
		t.Errorf("nur ein Fährhafen erwartet (Bahninsel hat Gleise, Sielinsel keinen Bahnhof): %v", got)
	}

	// Eine eigene Inselbahn (anderes Gleisnetz) hindert nicht: Borkum.
	stations[2].Component = 99
	if ps := d.Ports(stations)[2]; len(ps) != 1 || ps[0].Island != "Bahninsel" {
		t.Errorf("Inselbahn ohne Verbindung: %v", ps)
	}
}

func TestFeeders(t *testing.T) {
	d := testData(t)
	ports := d.PortIslands(map[string]bool{"Nordinsel": true, "Außeninsel": true})
	f := d.Feeders(ports)
	// ohne die Linien 100 und 101 (Inseln mit Fährhafen)
	if len(f) != 3 {
		t.Fatalf("%d Zubringer-Fähren, erwartet 3", len(f))
	}
	for _, l := range f {
		if OnAny(ports, l[0]) || OnAny(ports, l[1]) {
			t.Errorf("Fähre zur Insel mit Fährhafen als Zubringer: %v", l)
		}
	}
}

func TestSizes(t *testing.T) {
	if r, l := Residents(6000), Leisure(6000); r != 3000 || l != 9600 {
		t.Errorf("Einwohner %v, Freizeit %v", r, l)
	}
}
