package geo

import (
	"math"
	"os"
	"path/filepath"
	"testing"
)

func TestArea(t *testing.T) {
	// Quadrat 10–11 °O, 50–51 °N mit Loch 10.4–10.6 / 50.4–50.6
	sq := []Point{{10, 50}, {11, 50}, {11, 51}, {10, 51}, {10, 50}}
	hole := []Point{{10.4, 50.4}, {10.6, 50.4}, {10.6, 50.6}, {10.4, 50.6}, {10.4, 50.4}}
	a, err := NewArea([][]Point{sq, hole})
	if err != nil {
		t.Fatal(err)
	}
	for _, c := range []struct {
		p  Point
		in bool
	}{{Point{10.2, 50.2}, true}, {Point{10.5, 50.5}, false}, {Point{11.2, 50.5}, false}, {Point{10.9, 50.95}, true}} {
		if got := a.Contains(c.p); got != c.in {
			t.Errorf("Contains(%v) = %v", c.p, got)
		}
	}
	// 0,1° östlich der Ostkante bei 50,5 °N ≈ 7,1 km
	d := a.EdgeDistance(Point{11.1, 50.5}, 15000)
	if want := 0.1 * 111_320 * math.Cos(rad(50.5)); math.Abs(d-want) > 50 {
		t.Errorf("Abstand %.0f, erwartet ≈ %.0f", d, want)
	}
	if !a.Within(Point{11.1, 50.5}, 15000) || a.Within(Point{11.3, 50.5}, 15000) {
		t.Error("Within")
	}
	if len(a.bands) < 100 {
		t.Errorf("nur %d Breitenstreifen", len(a.bands))
	}
}

func TestLoadArea(t *testing.T) {
	dir := t.TempDir()
	poly := filepath.Join(dir, "x.poly")
	os.WriteFile(poly, []byte("x\n1\n  10 50\n  11 50\n  11 51\n  10 51\nEND\nEND\n"), 0o644)
	gj := filepath.Join(dir, "x.geojson")
	os.WriteFile(gj, []byte(`{"type":"FeatureCollection","features":[{"type":"Feature","properties":{},"geometry":{"type":"Polygon","coordinates":[[[10.2,50.2],[10.3,50.2],[10.3,50.3],[10.2,50.2]]]}},{"type":"Feature","properties":{},"geometry":{"type":"MultiPolygon","coordinates":[[[[10,50],[11,50],[11,50.5],[11,51],[10,51],[10,50]]]]}}]}`), 0o644)
	for _, p := range []string{poly, gj} {
		a, err := LoadArea(p)
		if err != nil {
			t.Fatal(err)
		}
		if !a.Contains(Point{10.5, 50.5}) || a.Contains(Point{9.5, 50.5}) {
			t.Errorf("%s: Contains falsch", p)
		}
	}
}

// Mehrere Grenzrelationen (osmium export --attributes=type,id, eine Zeile je Feature): alle zählen,
// Ways mit Attributen nicht.
func TestLoadAreaRelations(t *testing.T) {
	gj := filepath.Join(t.TempDir(), "core.geojson")
	os.WriteFile(gj, []byte(`{"type":"Feature","geometry":{"type":"Polygon","coordinates":[[[0,0],[1,0],[1,1],[0,1],[0,0]]]},"properties":{"@type":"relation","@id":1}}
{"type":"Feature","geometry":{"type":"Polygon","coordinates":[[[1,0],[2,0],[2,1],[1,1],[1,0]],[[1.4,0.4],[1.6,0.4],[1.6,0.6],[1.4,0.4]]]},"properties":{"@type":"relation","@id":2}}
{"type":"Feature","geometry":{"type":"Polygon","coordinates":[[[5,5],[9,5],[9,9],[5,9],[5,5]]]},"properties":{"@type":"way","@id":3}}
`), 0o644)
	a, err := LoadArea(gj)
	if err != nil {
		t.Fatal(err)
	}
	for _, c := range []struct {
		p  Point
		in bool
	}{{Point{0.5, 0.5}, true}, {Point{1.8, 0.5}, true}, {Point{1.55, 0.45}, false}, {Point{7, 7}, false}} {
		if a.Contains(c.p) != c.in {
			t.Errorf("Contains(%v) = %v", c.p, !c.in)
		}
	}
}
