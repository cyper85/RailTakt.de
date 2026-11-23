package demand

import (
	"testing"

	"trainsimulator/internal/geo"
)

func TestParsePopulation(t *testing.T) {
	for in, want := range map[string]float64{"12345": 12345, "12 345": 12345, "12.345": 12345, "ca. 300": 300, "1200;1300": 1200, "": 0} {
		if got := parsePopulation(in); got != want {
			t.Errorf("parsePopulation(%q) = %v, erwartet %v", in, got, want)
		}
	}
}

func TestClassOf(t *testing.T) {
	cases := map[float64]int{100000: 1, 80000: 1, 79999: 2, 33000: 3, 15000: 5, 3199: 7, 0: 7}
	for score, want := range cases {
		if got := classOf(score, ModeRail); got != want {
			t.Errorf("classOf(%v, rail) = %d, erwartet %d", score, got, want)
		}
	}
	// Straßenbahn: eigene, niedrigere Schwellen
	tram := map[float64]int{20000: 1, 10000: 3, 5000: 6, 1999: 7}
	for score, want := range tram {
		if got := classOf(score, ModeTram); got != want {
			t.Errorf("classOf(%v, tram) = %d, erwartet %d", score, got, want)
		}
	}
}

// Gebäude gehören zum nächstgelegenen Ort, aber nur innerhalb seiner Reichweite –
// ein Dorf (2,5 km) reicht weniger weit als eine Stadt (12 km).
func TestAssignPlaces(t *testing.T) {
	places := []place{
		{kind: "city", population: 100000, x: 0, y: 0},
		{kind: "village", population: 500, x: 6000, y: 0},
		{kind: "suburb", population: 9999, x: 100, y: 0}, // Stadtteil: zählt nicht als eigener Ort
	}
	buildings := []building{
		{x: 200, y: 0, resident: true},   // in der Stadt (Stadtteil wird ignoriert)
		{x: 5500, y: 0, resident: true},  // näher am Dorf
		{x: 9000, y: 0, resident: true},  // 3 km vom Dorf: zu weit für das Dorf, aber in Stadtreichweite
		{x: 20000, y: 0, resident: true}, // außerhalb jeder Reichweite
		{x: 300, y: 0},                   // kein Wohngebäude
	}
	got := assignPlaces(buildings, places)
	want := []int{0, 1, 0, -1, -1}
	for i := range want {
		if got[i] != want[i] {
			t.Errorf("Gebäude %d → Ort %d, erwartet %d", i, got[i], want[i])
		}
	}
}

func TestStationIndexNearest(t *testing.T) {
	proj := geo.NewProjection(11, 51)
	stations := []Station{
		{ID: 1, Mode: ModeRail, Points: []geo.Point{{Lon: 11, Lat: 51}}},
		{ID: 2, Mode: ModeRail, Points: []geo.Point{{Lon: 11.01, Lat: 51}}}, // ca. 700 m östlich
		{ID: 3, Mode: ModeTram, Points: []geo.Point{{Lon: 11.002, Lat: 51}}},
	}
	idx := newStationIndex(proj, stations, ModeRail, 500)
	x, y := proj.ToXY(geo.Point{Lon: 11.008, Lat: 51})
	if id, ok := idx.nearest(x, y, 1500); !ok || id != 2 {
		t.Errorf("nächste Bahnstation %d (%v), erwartet 2", id, ok)
	}
	if _, ok := idx.nearest(x, y, 100); ok {
		t.Error("Station außerhalb des Radius gefunden")
	}
}
