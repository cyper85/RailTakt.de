package network

import "testing"

// Ein Terminal kommt an den genannten Bahnhof, nicht an den nächsten S-Bahn-Halt.
func TestCruiseTerminals(t *testing.T) {
	stations := map[int]*Station{
		1: {ID: 1, Name: "Warnemünde", Mode: "rail", Lon: 12.0860, Lat: 54.1770},
		2: {ID: 2, Name: "Warnemünde Werft", Mode: "rail", Lon: 12.0900, Lat: 54.1800},
		3: {ID: 3, Name: "Kiel Hbf", Mode: "rail", Lon: 10.1318, Lat: 54.3149},
		4: {ID: 4, Name: "Warnemünde", Mode: "tram", Lon: 12.0890, Lat: 54.1790},
	}
	addShips(stations, "germany")
	if v := stations[1].Venues; len(v) != 1 || v[0].Kind != VenueCruise || v[0].Key != "cruise/1" || v[0].PerWeek != 4 {
		t.Errorf("Warnemünde: %+v", v)
	}
	if len(stations[2].Venues)+len(stations[4].Venues) != 0 {
		t.Error("Terminal am falschen Bahnhof")
	}
	if v := stations[3].Venues; len(v) == 0 || v[0].Name != "Ostseekai Kiel" { // dazu die Fähren ab Kiel
		t.Errorf("Kiel (Hbf = Hauptbahnhof): %+v", v)
	}
	for i, a := range CruiseTerminals {
		for _, b := range CruiseTerminals[i+1:] {
			if a.ID == b.ID {
				t.Errorf("Kreuzfahrt: ID %d doppelt", a.ID)
			}
		}
	}
	for i, a := range FerryLines {
		for _, b := range FerryLines[i+1:] {
			if a.ID == b.ID {
				t.Errorf("Fähre: ID %d doppelt", a.ID)
			}
		}
		for _, h := range append(append([]int{}, a.Departs...), a.Arrives...) {
			if h < 0 || h > 23 {
				t.Errorf("Fähre %s: Stunde %d", a.Dest, h)
			}
		}
		if len(a.Departs) == 0 || len(a.Arrives) == 0 {
			t.Errorf("Fähre %s ohne Zeiten", a.Dest)
		}
	}
}

// Eine Fernfähre kommt mit ihren Zeiten an den Bahnhof am Terminal.
func TestFerryLines(t *testing.T) {
	stations := map[int]*Station{
		1: {ID: 1, Name: "Kiel Hbf", Mode: "rail", Lon: 10.1318, Lat: 54.3149},
	}
	addShips(stations, "germany")
	var dests []string
	for _, v := range stations[1].Venues {
		if v.Kind == VenueFerry {
			dests = append(dests, v.Name)
			if v.Name == "Oslo" && (len(v.Departs) != 1 || v.Departs[0] != 14 || v.PerWeek != 7) {
				t.Errorf("Oslo: %+v", v)
			}
		}
	}
	if len(dests) != 2 {
		t.Errorf("Kiel: Fähren %v, erwartet Oslo und Göteborg", dests)
	}
}
