package network

import (
	"fmt"
	"log"
	"strings"

	"trainsimulator/internal/geo"
)

// Schiffe an Bahnhöfen (docs/spielkonzept.md 11h): Kreuzfahrtterminals und Häfen der Fernfähren ins
// Ausland – kuratiert, weil OSM die Terminals kaum erfasst und die Zielhäfen außerhalb der Daten
// liegen. Jeder Eintrag wird ein Veranstaltungsort am genannten Bahnhof (Kalender und Tagesgang in
// internal/traffic).
//
// NEUES SPIELGEBIET: diese Listen um seine Häfen ergänzen (AGENTS.md).
//
// Station: Name des Bahnhofs, zu dem die Fahrgäste gehen (bei Kreuzfahrten der Fernbahnhof, nicht der
// nächste S-Bahn-Halt) – er muss im Umkreis shipRadius um das Terminal liegen. Eisenbahn oder U-Bahn,
// keine Straßenbahn. Die ID ist der stabile Schlüssel (nie umnummerieren).

// CruiseTerminals: An Anlauftagen wechseln die Gäste das Schiff – die Abreisenden fahren vormittags mit
// der Bahn ab, die Neuen kommen ab Mittag. Guests: Gäste je Schiff; PerWeek: Anläufe je Woche im
// Jahresmittel.
var CruiseTerminals = []struct {
	Region   string // Importgebiet (Graph.Region; Thüringen zählt zu germany)
	ID       int
	Name     string
	Lon, Lat float64
	Station  string
	Guests   float64
	PerWeek  float64
}{
	{"germany", 1, "Warnemünde Cruise Center", 12.0890, 54.1790, "Warnemünde", 3000, 4},
	{"germany", 2, "Ostseekai Kiel", 10.1370, 54.3200, "Kiel Hauptbahnhof", 3000, 3},
	{"germany", 3, "Cruise Center Altona", 9.9300, 53.5440, "Hamburg-Altona", 3000, 2},
	{"germany", 4, "Cruise Center HafenCity", 9.9990, 53.5410, "Hamburg Hauptbahnhof", 2500, 1},
	{"germany", 5, "Cruise Center Steinwerder", 9.9560, 53.5340, "Hamburg Hauptbahnhof", 4000, 2},
	{"germany", 6, "Columbus Cruise Center", 8.5700, 53.5600, "Bremerhaven Hauptbahnhof", 3000, 2},
	// Benelux: Zeebrugge (Gäste nach Brugge/Gent fahren ab dem Bahnhof am Hafen), Rotterdam, Amsterdam
	{"benelux", 7, "Cruise Terminal Zeebrugge", 3.2000, 51.3360, "Zeebrugge-Strand", 3500, 3},
	{"benelux", 8, "Cruise Port Rotterdam", 4.4870, 51.9070, "Rotterdam Centraal", 3000, 2},
	{"benelux", 9, "Passenger Terminal Amsterdam", 4.9120, 52.3780, "Amsterdam Centraal", 3000, 2},
}

// FerryLines: Fernfähren ins Ausland mit festen Zeiten. Die Fahrgäste kommen ein bis zwei Stunden vor
// der Abfahrt und fahren nach der Ankunft weiter; die meisten reisen mit Auto oder Lkw (Bahnanteil in
// internal/traffic). Dest: Zielhafen (Eigenname); Passengers: Fahrgäste je Schiff im Mittel;
// Departs/Arrives: volle Stunde der Abfahrten bzw. Ankünfte am Tag; PerWeek: Tage mit Fahrten je Woche.
//
// Ohne Bahnhof am Terminal und daher nicht in der Liste: Rostock Überseehafen (Gedser, Trelleborg) und
// Puttgarden (Rødby); in Benelux IJmuiden (Newcastle) und Europoort (Hull). Hoek van Holland Haven und
// Vlaardingen West sind Halte der Metrolinie B auf der früheren Hoekse Lijn.
var FerryLines = []struct {
	Region     string // wie bei CruiseTerminals
	ID         int
	Dest       string
	Lon, Lat   float64
	Station    string
	Passengers float64
	Departs    []int
	Arrives    []int
	PerWeek    float64
}{
	{"germany", 1, "Oslo", 10.1395, 54.3150, "Kiel Hauptbahnhof", 2000, []int{14}, []int{10}, 7},                                    // Color Line, Norwegenkai
	{"germany", 2, "Göteborg", 10.1310, 54.3185, "Kiel Hauptbahnhof", 1300, []int{18}, []int{9}, 7},                                 // Stena Line, Schwedenkai
	{"germany", 3, "Trelleborg", 10.8560, 53.9480, "Lübeck-Travemünde Skandinavienkai", 600, []int{3, 10, 22}, []int{7, 14, 21}, 7}, // TT-Line
	{"germany", 4, "Malmö", 10.8560, 53.9480, "Lübeck-Travemünde Skandinavienkai", 300, []int{2, 21}, []int{8, 20}, 7},              // Finnlines
	{"germany", 5, "Helsinki", 10.8560, 53.9480, "Lübeck-Travemünde Skandinavienkai", 500, []int{3}, []int{21}, 7},                  // Finnlines
	{"germany", 6, "Rønne", 13.5800, 54.4880, "Sassnitz Fährhafen", 800, []int{13}, []int{12}, 4},                                   // Bornholmslinjen, Mukran
	// Benelux (Zeiten und Zahlen geschätzt): Stena Line nach Harwich mit Tag- und Nachtfahrt; die übrigen
	// sind Frachtfähren mit wenigen Fahrgästen (Lkw-Fahrer, Mitreisende).
	{"benelux", 7, "Harwich", 4.1240, 51.9785, "Hoek van Holland Haven", 600, []int{14, 22}, []int{8, 17}, 7}, // Stena Line
	{"benelux", 8, "Immingham", 4.3170, 51.8930, "Vlaardingen West", 30, []int{20}, []int{6}, 6},              // DFDS, Rotterdam Vlaardingen
	{"benelux", 9, "Tilbury", 3.1900, 51.3350, "Zeebrugge-Dorp", 30, []int{21}, []int{7}, 6},
	{"benelux", 10, "Teesport", 3.1900, 51.3350, "Zeebrugge-Dorp", 30, []int{19}, []int{8}, 6},
}

// Arten der Veranstaltungsorte für Schiffe.
const (
	VenueCruise = "kreuzfahrt"
	VenueFerry  = "faehre"
)

const shipRadius = 6000.0 // m

// addShips hängt Kreuzfahrtterminals und Fernfähren als Veranstaltungsorte an ihre Bahnhöfe.
func addShips(stations map[int]*Station, region string) {
	if region == "thueringen" {
		region = "germany"
	}
	for _, t := range CruiseTerminals {
		if t.Region != region {
			continue
		}
		if s := shipStation(stations, t.Name, t.Station, t.Lon, t.Lat); s != nil {
			s.Venues = append(s.Venues, Venue{Key: fmt.Sprintf("cruise/%d", t.ID), Name: t.Name,
				Kind: VenueCruise, Visitors: t.Guests, PerWeek: t.PerWeek})
		}
	}
	for _, f := range FerryLines {
		if f.Region != region {
			continue
		}
		if s := shipStation(stations, "Fähre "+f.Dest, f.Station, f.Lon, f.Lat); s != nil {
			s.Venues = append(s.Venues, Venue{Key: fmt.Sprintf("ferry/%d", f.ID), Name: f.Dest,
				Kind: VenueFerry, Visitors: f.Passengers, PerWeek: f.PerWeek, Departs: f.Departs, Arrives: f.Arrives})
		}
	}
}

// shipStation: der genannte Bahnhof im Umkreis des Terminals (nil, wenn es ihn nicht gibt).
func shipStation(stations map[int]*Station, what, name string, lon, lat float64) *Station {
	at := geo.Point{Lon: lon, Lat: lat}
	var best *Station
	bestM := shipRadius
	for _, s := range stations {
		if (s.Mode != "rail" && s.Mode != "subway") || s.Kind == "freight" || stationName(s.Name) != stationName(name) {
			continue
		}
		if m := geo.Distance(at, geo.Point{Lon: s.Lon, Lat: s.Lat}); m < bestM {
			best, bestM = s, m
		}
	}
	if best == nil && len(stations) > 0 {
		log.Printf("%s: kein Bahnhof %q im Umkreis (internal/network/ships.go)", what, name)
	}
	return best
}

// stationName: Name zum Vergleichen – ohne Groß-/Kleinschreibung, „Hbf“ wie „Hauptbahnhof“.
func stationName(s string) string {
	s = strings.ToLower(strings.TrimSpace(s))
	if strings.HasSuffix(s, " hbf") {
		s = strings.TrimSuffix(s, " hbf") + " hauptbahnhof"
	}
	return s
}
