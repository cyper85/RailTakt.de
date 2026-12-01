package traffic

import (
	"math"
	"testing"
)

// Bergbahn: Talort, Zwischenhalt und ein Gipfel ohne Einwohner mit großem Ausflugsziel.
func mountainLine() []Station {
	st := branchLine()
	st = append(st,
		Station{Key: "tal", Name: "Tal", Mode: "rail", Lon: 11.3, Lat: 50.9, Residents: 6000, Jobs: 3000, Leisure: 200},
		Station{Key: "gipfel", Name: "Gipfel", Mode: "rail", Lon: 11.42, Lat: 50.9, Jobs: 100, Leisure: 2600, Excursion: true},
	)
	return st
}

func TestExcursionTargetDetection(t *testing.T) {
	cases := []struct {
		name                     string
		mode                     string
		residents, jobs, leisure float64
		want                     bool
	}{
		{"Brocken", "rail", 0, 106, 2640, true},
		{"Schierke (Dorf)", "rail", 504, 361, 1820, false},
		{"Stadtpark an der Straßenbahn", "tram", 0, 30, 3000, false},
		{"Klosterruine (zu klein)", "rail", 0, 0, 700, false},
		{"Messe (viele Arbeitsplätze)", "rail", 0, 4000, 3000, false},
	}
	for _, c := range cases {
		if got := IsExcursionTarget(c.mode, c.residents, c.jobs, c.leisure); got != c.want {
			t.Errorf("%s: %v, erwartet %v", c.name, got, c.want)
		}
	}
}

// Erlebnistarif: Fahrten zu einem Ausflugsziel zahlen das Doppelte – mit jedem Zug.
func TestExcursionFare(t *testing.T) {
	e := NewEngine()
	e.SetStations(mountainLine())
	e.SetRoutes(0, [][]string{keys("tal", "gipfel")})
	load := []Group{{From: "tal", To: "gipfel", N: 10}}
	r := e.Halt(HaltInput{Now: 10 * 3600, Halts: keys("tal", "gipfel"), Index: 1, Load: load, Capacity: 100})
	km := Kilometers(e.nodes["tal"].Station, e.nodes["gipfel"].Station)
	if want := 10 * Fare(km) * ExcursionFare; math.Abs(r.Revenue-want) > 1e-6 {
		t.Errorf("Einnahmen %.2f, erwartet %.2f (Erlebnistarif)", r.Revenue, want)
	}
	// Ausflügler zahlen zusätzlich den Nostalgiezuschlag
	load = []Group{{From: "tal", To: "gipfel", Level: excursionLevel, N: 10}}
	r = e.Halt(HaltInput{Now: 10 * 3600, Halts: keys("tal", "gipfel"), Index: 1, Load: load, Capacity: 100, Historic: true})
	if want := 10 * Fare(km) * ExcursionFare * NostalgiaFare; math.Abs(r.Revenue-want) > 1e-6 {
		t.Errorf("Ausflügler: Einnahmen %.2f, erwartet %.2f", r.Revenue, want)
	}
}

// Ausflügler entstehen erst, wenn historische Züge fahren, und steigen nur in historische Züge.
func TestExcursionistsOnlyHistoric(t *testing.T) {
	e := NewEngine()
	e.SetStations(mountainLine())
	halts := keys("tal", "gipfel")
	e.SetRoutes(0, [][]string{halts})
	day := 5 * 86400.0 // Samstag (Tag 0 = Montag)

	// moderne Züge: keine Ausflügler
	for h := 8.0; h <= 16; h++ {
		e.Halt(HaltInput{Now: day + h*3600, Halts: halts, Index: 0, Capacity: 1000})
	}
	if w := e.WaitingAt("tal", day+17*3600); w.Excursionists > 0 {
		t.Fatalf("ohne historische Züge %.2f Ausflügler", w.Excursionists)
	}

	// historische Züge: ab jetzt entstehen Ausflügler
	for h := 8.0; h <= 16; h++ {
		e.Halt(HaltInput{Now: day + 86400 + h*3600, Halts: halts, Index: 0, Capacity: 1000, Historic: true})
	}
	w := e.WaitingAt("tal", day+86400+16.9*3600)
	if w.Excursionists <= 0 {
		t.Fatal("historische Züge, aber keine Ausflügler")
	}

	// ein moderner Zug lässt sie stehen (und zählt sie nicht als zurückgelassen)
	modern := e.Halt(HaltInput{Now: day + 86400 + 17*3600, Halts: halts, Index: 0, Capacity: 1000})
	for _, g := range modern.Load {
		if g.IsExcursion() {
			t.Fatal("Ausflügler im modernen Zug")
		}
	}
	if modern.Left > 1e-6 {
		t.Errorf("moderner Zug: %.2f zurückgelassen – Ausflügler wollten gar nicht mit", modern.Left)
	}
	// der historische Zug nimmt sie mit
	hist := e.Halt(HaltInput{Now: day + 86400 + 17.1*3600, Halts: halts, Index: 0, Capacity: 1000, Historic: true})
	got := 0.0
	for _, g := range hist.Load {
		if g.IsExcursion() {
			got += g.N
		}
	}
	if got <= 0 {
		t.Error("historischer Zug nimmt keine Ausflügler mit")
	}
}

// Speichern und Laden behält das Angebot historischer Züge.
func TestExcursionSnapshot(t *testing.T) {
	e := NewEngine()
	e.SetStations(mountainLine())
	halts := keys("tal", "gipfel")
	e.SetRoutes(0, [][]string{halts})
	e.Halt(HaltInput{Now: 10 * 3600, Halts: halts, Index: 0, Capacity: 1000, Historic: true})
	s := e.Snapshot(11 * 3600)
	if len(s.Historic) != 1 {
		t.Fatalf("%d historische Relationen gespeichert, erwartet 1", len(s.Historic))
	}
	f := NewEngine()
	f.SetStations(mountainLine())
	f.Restore(s)
	f.SetRoutes(11*3600, [][]string{halts})
	if f.historicLevel("tal", "gipfel", 11*3600) <= 0 {
		t.Error("historisches Angebot nach dem Laden verloren")
	}
}

func TestCuratedExcursion(t *testing.T) {
	// Bahnhof Rennsteig: kaum Einwohner, Freizeitgewicht 0 in den Daten – kuratiert mit Ausflugsgewicht
	ok, leisure := ExcursionStation("Rennsteig", "rail", 10.83544, 50.61515, 40, 23, 0)
	if !ok || leisure < 1000 {
		t.Errorf("Rennsteig: Ausflugsziel %v, Freizeit %v – erwartet ja, ≥ 1000", ok, leisure)
	}
	// gleicher Name woanders (z. B. eine Straßenbahnhaltestelle „Rennsteig“) zählt nicht
	if ok, _ := ExcursionStation("Rennsteig", "rail", 11.5, 50.9, 40, 23, 0); ok {
		t.Error("Rennsteig 50 km entfernt fälschlich als Ausflugsziel")
	}
	if ok, l := ExcursionStation("Dorf", "rail", 10.83544, 50.61515, 400, 20, 30); ok || l != 30 {
		t.Errorf("anderer Name am selben Ort: %v, %v", ok, l)
	}
}
