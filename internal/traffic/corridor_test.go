package traffic

import (
	"math"
	"testing"
)

// Korridor: Fernreisende aus dem Hinterland (hier 100 km hinter der Grenze) verteilen sich auf die
// Fernverkehrshalte im Inland – zur nahen Großstadt mehr als zur fernen, zusammen so viele wie im
// Korridor angegeben, und ebenso viele zurück. Ohne Korridor nichts davon.
func TestCorridorPassengers(t *testing.T) {
	stations := func(daily float64) []Station {
		grenze := Station{Key: "grenze", Mode: "rail", Lon: 14.2, Lat: 50.85, LongDistance: true}
		if daily > 0 {
			grenze.Corridors = []Corridor{{Name: "Prag", Lon: 14.43, Lat: 50.08, Daily: daily}}
		}
		return []Station{
			grenze,
			{Key: "nah", Mode: "rail", Lon: 13.73, Lat: 51.04, Residents: 40000, Jobs: 30000, LongDistance: true},  // ≈ 130 km vom Hinterland
			{Key: "fern", Mode: "rail", Lon: 10.0, Lat: 53.55, Residents: 40000, Jobs: 30000, LongDistance: true},  // ≈ 600 km
			{Key: "klein", Mode: "rail", Lon: 13.80, Lat: 51.00, Residents: 3000, Jobs: 1000, LongDistance: false}, // kein Fernverkehrshalt
		}
	}
	nodes, _ := buildNodes(stations(3000))
	h := nodes["grenze"]
	nah, fern := corridorDaily(h, nodes["nah"]), corridorDaily(h, nodes["fern"])
	if nah <= fern || fern <= 0 {
		t.Errorf("Korridor: nah %.0f, fern %.0f je Tag – erwartet nah > fern > 0", nah, fern)
	}
	if k := corridorDaily(h, nodes["klein"]); k != 0 {
		t.Errorf("Korridor zu einem Bahnhof ohne Fernverkehr: %.0f", k)
	}
	if sum := nah + fern; math.Abs(sum-3000) > 1 {
		t.Errorf("Korridor verteilt %.0f statt 3000 je Tag", sum)
	}
	hin, rueck := newPair(h, nodes["nah"]), newPair(nodes["nah"], h)
	ohne, _ := buildNodes(stations(0))
	if d := hin.daily[purposeLeisure] - newPair(ohne["grenze"], ohne["nah"]).daily[purposeLeisure]; math.Abs(d) > 1e-6 {
		t.Errorf("Korridor-Fahrgäste im Freizeitverkehr: %.1f", d)
	}
	if math.Abs(hin.corridor-nah) > 1e-6 || math.Abs(rueck.corridor-nah) > 1e-6 {
		t.Errorf("Korridor hin %.1f, zurück %.1f, erwartet je %.1f", hin.corridor, rueck.corridor, nah)
	}
	// Tagesgang: rund um die Uhr, nachts etwa halb so viel wie tagsüber, am Wochenende gleich
	only := &pair{corridor: 2400}
	night, day := only.ratePerSecond(3*3600), only.ratePerSecond(12*3600)
	if night <= 0 || day/night < 2 || day/night > 3 {
		t.Errorf("Korridor nachts %.4f, mittags %.4f je s – erwartet leichter Bogen", night, day)
	}
	if sat := only.ratePerSecond(5*86400 + 12*3600); math.Abs(sat-day) > 1e-12 {
		t.Errorf("Korridor am Samstag %.4f, werktags %.4f", sat, day)
	}
	// Wartezeit: Korridor-Relation fast ganz Fernverkehr, Nahverkehr wie bisher
	if hin.tau < Tau+0.8*(LongTau-Tau) || hin.tau > LongTau {
		t.Errorf("Korridor-Relation wartet %.1f h", hin.tau/3600)
	}
	if k := newPair(h, nodes["klein"]); k.tau != Tau {
		t.Errorf("Relation ohne Fernverkehr wartet %.1f h, erwartet %.1f", k.tau/3600, Tau/3600)
	}
}
