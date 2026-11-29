package game

import (
	"testing"

	"trainsimulator/internal/network"
)

// tramTrainGraph: Straßenbahn (750 V) A–B, dann B–C auf einer Bahnstrecke (Gleisart und Fahrdraht nach Wahl).
func tramTrainGraph(railway, gauge, electrified, voltage string) *network.Graph {
	g := lineGraph(electrified, false)
	g.Paths[1].Railway, g.Paths[1].Gauge, g.Paths[1].Voltage = "tram", gauge, "750"
	g.Paths[2].Railway, g.Paths[2].Gauge, g.Paths[2].Voltage = railway, gauge, voltage
	return g
}

func tramTrain(t *testing.T, family string, gauge ...string) Train {
	t.Helper()
	ids := []string{family + "_kopf", family + "_mitte", family + "_ende_fs"}
	if family == "citadis_akku" {
		ids = []string{family + "_kopf", family + "_mitte", family + "_mitte", family + "_mitte", family + "_ende_fs"}
	}
	g := "1000"
	if len(gauge) > 0 {
		g = gauge[0]
	}
	tr, err := NewTrain(ids, g)
	if err != nil {
		t.Fatal(err)
	}
	return tr
}

func TestTramTrainRoutes(t *testing.T) {
	hsb := tramTrainGraph("narrow_gauge", "1000", "no", "") // wie Nordhausen – Ilfeld
	if _, err := tramTrain(t, "combino_duo").Check(hsb, routeAC); err != nil {
		t.Errorf("Combino Duo auf der HSB: %v", err)
	}
	if _, err := tramTrain(t, "gt8_2s").Check(hsb, routeAC); err == nil {
		t.Error("Zweisystemwagen ohne Diesel auf der HSB ohne Fahrdraht zugelassen")
	}
	t57, _ := NewTrain([]string{"t57"}, "1000")
	if _, err := t57.Check(hsb, routeAC); err == nil {
		t.Error("gewöhnliche Straßenbahn auf Schmalspurgleisen zugelassen")
	}
	db := tramTrainGraph("rail", "1435", "contact_line", "15000") // wie Karlsruhe
	if _, err := tramTrain(t, "gt8_2s", "1435").Check(db, routeAC); err != nil {
		t.Errorf("Zweisystemwagen unter 15 kV: %v", err)
	}
	if _, err := tramTrain(t, "citadis_akku", "1435").Check(db, routeAC); err == nil {
		t.Error("Akku-Straßenbahn auf Eisenbahngleisen zugelassen")
	}
	// Spurklasse: Meterspur-Stadtbahn passt nicht auf Regelspur
	if _, err := tramTrain(t, "combino_duo").Check(tramTrainGraph("rail", "1435", "no", ""), routeAC); err == nil {
		t.Error("Meterspur-Stadtbahn auf Regelspur zugelassen")
	}
}

// Auf Eisenbahngleisen fährt die Stadtbahn im Blockabstand (keine Straßenbahn-Belegung).
func TestTramTrainOccupation(t *testing.T) {
	g := tramTrainGraph("narrow_gauge", "1000", "no", "")
	tr := tramTrain(t, "combino_duo")
	prof := Compute(g, routeAC, tr, nil)
	for _, o := range Occupy(g, routeAC, prof, tr.Length(), 0, true, 1) {
		if o.Res.Node != 0 {
			continue
		}
		onTram := g.BlockOf(1).Block == o.Res.Block
		if o.Tram != onTram {
			t.Errorf("Block %d: Straßenbahnregeln %v, erwartet %v", o.Res.Block, o.Tram, onTram)
		}
	}
}
