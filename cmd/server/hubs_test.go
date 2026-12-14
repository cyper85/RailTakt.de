package main

import (
	"testing"

	"trainsimulator/internal/freight"
)

// Automatische Umschlagplätze: Schwelle, Mindestabstand (größerer zuerst), Vorrang der gepflegten
// Liste und Ausschlüsse.
func TestAutoHubs(t *testing.T) {
	g := corridorNet("passengers")
	a, b := g.Stations[1], g.Stations[2] // Flensburg, Harrislee: 2,9 km auseinander
	names := func(ns []freightNode) []string {
		var out []string
		for _, n := range ns {
			out = append(out, n.def.Name)
		}
		return out
	}

	a.YardKm, b.YardKm = freight.HubYardKm-1, 0
	if hs := autoHubs(g, nil); len(hs) != 0 {
		t.Errorf("unter der Schwelle: %v", names(hs))
	}
	a.YardKm, b.YardKm = 30, 40
	if hs := autoHubs(g, nil); len(hs) != 1 || hs[0].station != b {
		t.Errorf("Mindestabstand: %v, erwartet nur Umschlag Harrislee (größer)", names(hs))
	}
	if hs := autoHubs(g, []freightNode{{freight.NodeDef{Kind: freight.KindHub}, a}}); len(hs) != 0 {
		t.Errorf("gepflegter Umschlagplatz in der Nähe: %v, erwartet keiner", names(hs))
	}
	old := freight.NoHub
	defer func() { freight.NoHub = old }()
	freight.NoHub = []freight.NoHubDef{{Name: "Abstellanlage", Lon: b.Lon, Lat: b.Lat}}
	if hs := autoHubs(g, nil); len(hs) != 0 {
		t.Errorf("Ausschluss deckt beide (3 km): %v", names(hs))
	}
	freight.NoHub = []freight.NoHubDef{{Name: "Abstellanlage", Lon: b.Lon, Lat: b.Lat + 0.02}} // 2,2 km nördlich von Harrislee, 5 km von Flensburg
	if hs := autoHubs(g, nil); len(hs) != 1 || hs[0].station != a || hs[0].def.Name != "Umschlag Flensburg" {
		t.Errorf("Ausschluss nur Harrislee: %v, erwartet Umschlag Flensburg", names(hs))
	}
}
