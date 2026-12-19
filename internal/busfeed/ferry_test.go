package busfeed

import (
	"testing"

	"trainsimulator/internal/geo"
)

// Eine Fähre mit einem abseitigen Anleger ist ein Zubringer – ein Bus bräuchte zwei Halte.
func TestFerryFeeder(t *testing.T) {
	stations := []Station{{ID: 1, Lon: 9.27, Lat: 47.66}} // Bahnhof am Anleger
	far := geo.Point{Lon: 9.27, Lat: 47.70}               // anderes Ufer, gut 4 km
	fe := Ferries{Lines: [][]geo.Point{{{Lon: 9.2705, Lat: 47.6605}, far}}}
	res, err := FromOSM("", fe, stations)
	if err != nil {
		t.Fatal(err)
	}
	if r := res[1]; r.Lines != 1 || r.FeederLines != 1 {
		t.Errorf("Fähre: %+v, erwartet eine Zubringer-Linie", r)
	}
	fe.Lines[0][1] = geo.Point{Lon: 9.27, Lat: 47.665} // anderes Ufer mit dem Bahnhof in der Nähe
	if res, _ := FromOSM("", fe, stations); res[1].FeederLines != 0 {
		t.Errorf("Fähre ohne abseitigen Anleger als Zubringer: %+v", res[1])
	}
}
