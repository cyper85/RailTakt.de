package main

import (
	"fmt"
	"math"
	"testing"

	"trainsimulator/internal/game"
	"trainsimulator/internal/network"
	"trainsimulator/internal/store"
)

// Flügelzug im Testnetz: Beide Teile fahren Westdorf → Mitte, Teil A fährt weiter nach Ostdorf und
// zurück, Teil B wartet in Mitte (Dauerhalt); vereinigt fahren beide nach Westdorf.
var (
	routeWM = network.Route{Steps: []network.Step{{Path: 1, Dir: 1}, {Path: 2, Dir: 1}}, Halts: []int{0, 2}}
	routeMO = network.Route{Steps: []network.Step{{Path: 3, Dir: 1}, {Path: 6, Dir: 1}}, Halts: []int{0, 2}}
	routeOM = network.Route{Steps: []network.Step{{Path: 6, Dir: -1}, {Path: 3, Dir: -1}}, Halts: []int{0, 2}}
	routeMW = network.Route{Steps: []network.Step{{Path: 2, Dir: -1}, {Path: 1, Dir: -1}}, Halts: []int{0, 2}}
)

func fluegelSchedule() (*store.Schedule, []*store.RouteRecord) {
	recs := []*store.RouteRecord{record(1, "West-Mitte", routeWM), record(2, "Mitte-Ost", routeMO),
		record(3, "Ost-Mitte", routeOM), record(4, "Mitte-West", routeMW)}
	return &store.Schedule{Routes: []int{1, 2, 3, 4}, Parts: [][]int{{0, 1}, {0}, {0}, {0, 1}}}, recs
}

func TestFluegelRows(t *testing.T) {
	s, _ := fluegelSchedule()
	if err := validateParts(s); err != nil {
		t.Fatal(err)
	}
	if got := partRows(s, 1); len(got) != 2 || got[0] != 0 || got[1] != 3 {
		t.Errorf("Zeilen von Teil B: %v", got)
	}
	if p := prevRow(s, 1, 3); p != 0 {
		t.Errorf("Teil B vor Zeile 4: Zeile %d, erwartet 1", p+1)
	}
	if p := prevRow(s, 0, 0); p != 3 {
		t.Errorf("Teil A vor der Taktabfahrt: Zeile %d, erwartet 4", p+1)
	}
	if n := nextRow(s, 1, 0); n != 3 {
		t.Errorf("Teil B nach Zeile 1: Zeile %d, erwartet 4", n+1)
	}
	if n := nextRow(s, 0, 3); n != 0 {
		t.Errorf("Teil A nach der letzten Zeile: Zeile %d, erwartet 1", n+1)
	}
	if c := couplingTime(s, 1); c != splitSeconds {
		t.Errorf("Flügeln vor Zeile 2: %.0f s", c)
	}
	if c := couplingTime(s, 2); c != 0 {
		t.Errorf("Zeile 3 ohne Flügeln: %.0f s", c)
	}
	if c := couplingTime(s, 3); c != joinSeconds {
		t.Errorf("Vereinigen vor Zeile 4: %.0f s", c)
	}

	for _, bad := range [][][]int{
		{{0}, {0, 1}, {0}, {0, 1}},    // Teil B fährt die Taktabfahrt nicht
		{{0, 1}, {}, {0}, {0, 1}},     // Zeile ohne Teil
		{{0, 1}, {0, 0}, {0}, {0, 1}}, // Teil doppelt
		{{0}, {0}, {0}, {0}},          // nur ein Teil
		{{0, 1}, {0}, {0}},            // Zeile fehlt
	} {
		if err := validateParts(&store.Schedule{Routes: s.Routes, Parts: bad}); err == nil {
			t.Errorf("%v: kein Fehler", bad)
		}
	}
}

func TestPlanFluegel(t *testing.T) {
	g := lineNet(true)
	s, recs := fluegelSchedule()
	if err := checkParts(g, recs, s); err != nil {
		t.Fatal(err)
	}
	tr := rs1(t)
	items, err := planFluegel(g, recs, s, [][]game.Train{{tr}, {tr}})
	if err != nil {
		t.Fatal(err)
	}
	end := func(i int) float64 { return items[i].off + items[i].prof.Duration }
	if n := len(items[0].train.Units); n != 2 {
		t.Errorf("Taktabfahrt mit %d Fahrzeugen, erwartet 2 (gekuppelt)", n)
	}
	if n := len(items[1].train.Units); n != 1 {
		t.Errorf("Teil A allein mit %d Fahrzeugen", n)
	}
	// Flügeln in Mitte: weiter in dieselbe Richtung, nur die 3 min
	if want := end(0) + splitSeconds; math.Abs(items[1].off-want) > 0.5 {
		t.Errorf("Abfahrt nach Ostdorf %.0f s, erwartet %.0f", items[1].off, want)
	}
	// Vereinigen: Teil A kommt später als Teil B (der in Mitte wartet) – dann noch 7 min
	if items[3].off < end(2)+joinSeconds-0.5 {
		t.Errorf("Abfahrt vereinigt %.0f s – vor Ankunft von Teil A (%.0f) + Vereinigen", items[3].off, end(2))
	}
	if items[3].wait[1] <= joinSeconds {
		t.Errorf("Teil B muss in Mitte wenden: Mindestzeit %.0f s", items[3].wait[1])
	}
	if p := chainPreds(items, 3); len(p) != 2 {
		t.Errorf("Vorgänger der vereinigten Fahrt: %v", p)
	}
	cyc := partCycles(s, items)
	if math.Abs(cyc[0]-cyc[1]) > 0.5 || cyc[0] < end(3) {
		t.Errorf("Umlaufzeiten je Teil %v, Ende %.0f", cyc, end(3))
	}
	if items[0].length != 2*tr.Length() {
		t.Errorf("Belegung mit %.0f m, erwartet %.0f", items[0].length, 2*tr.Length())
	}

	// Reservierung: die vereinigte Fahrt wartet auf die spätere der beiden Ankünfte
	ex := map[int]existingRes{0: {end: 1000 + end(0)}, 2: {end: 1000 + end(2) + 300}}
	plans, _, err := planSlot(g, items, 1000, 0, nil, ex)
	if err != nil {
		t.Fatal(err)
	}
	found := false
	for _, p := range plans {
		if p.idx == 3 {
			found = true
			if want := 1000 + items[3].off + 300; math.Abs(p.dep-want) > 0.5 {
				t.Errorf("vereinigte Fahrt reserviert ab %.0f, erwartet %.0f (Teil A 5 min später)", p.dep, want)
			}
		}
	}
	if !found {
		t.Error("vereinigte Fahrt nicht reserviert")
	}
}

// Vereinigen über Taktfahrten: Teil B wartet in Mitte, Teil A fährt nach Ostdorf und zurück. Bei kurzem
// Takt vereinigt B mit dem A einer früheren Taktfahrt – B ist früher zurück und braucht weniger Züge.
func TestFluegelJoinEarlierSlot(t *testing.T) {
	g := lineNet(true)
	s, recs := fluegelSchedule()
	tr := rs1(t)
	base, err := planFluegel(g, recs, s, [][]game.Train{{tr}, {tr}})
	if err != nil {
		t.Fatal(err)
	}
	readyA := base[2].off + base[2].prof.Duration + base[3].wait[0]
	readyB := base[0].off + base[0].prof.Duration + base[3].wait[1]
	if readyA <= readyB {
		t.Fatalf("Testnetz: Teil A (%.0f s) muss später bereit sein als Teil B (%.0f s)", readyA, readyB)
	}
	s.IntervalMin = 1
	items, err := planFluegel(g, recs, s, [][]game.Train{{tr}, {tr}})
	if err != nil {
		t.Fatal(err)
	}
	m := int(math.Floor((readyA - readyB) / 60))
	if m < 1 {
		t.Fatalf("Testnetz zu kurz: Abstand %.0f s", readyA-readyB)
	}
	if items[3].lag[0] != 0 || items[3].lag[1] != m || items[3].predLag[0] != m || items[3].predLag[2] != 0 {
		t.Errorf("Versatz A %d, B %d (erwartet 0, %d), je Vorgänger %v", items[3].lag[0], items[3].lag[1], m, items[3].predLag)
	}
	if math.Abs(items[3].off-base[3].off) > 0.5 {
		t.Errorf("vereinigte Abfahrt %.0f s, ohne Takt %.0f s – der spätere Teil gibt sie vor", items[3].off, base[3].off)
	}
	cyc, cyc0 := partCycles(s, items), partCycles(s, base)
	if math.Abs(cyc[0]-cyc0[0]) > 0.5 || math.Abs(cyc[1]-(cyc0[1]-float64(m)*60)) > 0.5 {
		t.Errorf("Umlaufzeiten %v, ohne Takt %v – B sollte %d min kürzer sein", cyc, cyc0, m)
	}
	// Zug von Teil B aus Taktfahrt 10 fährt die vereinigte Zeile der Taktfahrt 10-m
	if got := rowSlot(items, 3, 1, 10); got != int64(10-m) {
		t.Errorf("Taktfahrt der vereinigten Zeile für B: %d, erwartet %d", got, 10-m)
	}
	if got := rowSlot(items, 3, 0, 10); got != 10 {
		t.Errorf("Taktfahrt der vereinigten Zeile für A: %d", got)
	}
	// Standzeit von B in Mitte: weniger als ein Takt
	if gap := rowGap(s, items, 1, 0, 3); gap < 0 || gap >= 60+base[3].wait[1] {
		t.Errorf("Standzeit Teil B in Mitte %.0f s", gap)
	}
	// Reservierung: B kommt aus einer anderen Taktfahrt – seine Verspätung verschiebt die Zeile nicht
	ex := map[int]existingRes{0: {end: 1000 + items[0].off + items[0].prof.Duration + 5000}, 2: {end: 1000 + items[2].off + items[2].prof.Duration}}
	plans, _, err := planSlot(g, items, 1000, 0, nil, ex)
	if err != nil {
		t.Fatal(err)
	}
	for _, p := range plans {
		if p.idx == 3 && math.Abs(p.dep-(1000+items[3].off)) > 0.5 {
			t.Errorf("vereinigte Fahrt ab %.0f, erwartet %.0f", p.dep, 1000+items[3].off)
		}
	}
}

// Vereinigen im Betrieb: bis 5 min Verspätung zur geplanten Zeit, Wartezeit ab der eigenen Bereitschaft.
func TestJoinWaits(t *testing.T) {
	const planned = 1000.0
	for _, c := range []struct {
		name                   string
		now, latest            float64
		missing, gone, waiting bool
	}{
		{"alle fertig gekuppelt: fährt (ohne Takttrasse wie bisher gleich)", 900, 800, false, false, false},
		{"alle bereit, zur Abfahrt", planned, 800, false, false, false},
		{"Teil 4 min zu spät: kuppelt schneller, fährt pünktlich", planned, planned + 240, false, false, false},
		{"Teil 4 min zu spät: nicht vor der Abfahrt", planned - 60, planned + 240, false, false, true},
		{"fehlt: wartet 10 min ab Plan", planned + 500, 800, true, false, true},
		{"fehlt: nach 10 min allein", planned + fluegelWait, 800, true, false, false},
		{"ganze Taktfahrt 20 min zu spät: wartet ab eigener Bereitschaft", planned + 1500, planned + 1200, true, false, true},
		{"… und nach 10 min allein", planned + 1200 + fluegelWait, planned + 1200, true, false, false},
		{"fehlender Teil schon weg: nicht warten", planned + 1500, planned + 1200, true, true, false},
	} {
		if got := joinWaits(c.now, planned, c.latest, c.missing, c.gone); got != c.waiting {
			t.Errorf("%s: wartet %v, erwartet %v", c.name, got, c.waiting)
		}
	}
}

// Ein Teil, dessen Zeilen nicht aneinander anschließen, fällt auf.
func TestCheckPartsGap(t *testing.T) {
	g := lineNet(true)
	_, recs := fluegelSchedule()
	s := &store.Schedule{Routes: []int{1, 2, 3, 4}, Parts: [][]int{{0, 1}, {0, 1}, {0}, {0, 1}}} // B fehlt Ost → Mitte
	if err := checkParts(g, recs, s); err == nil {
		t.Error("Lücke in Teil B nicht erkannt")
	}
}

// Bildfahrplan: je Zugteil eine Vorschaulinie, gekuppelte Zeilen nur beim ersten Teil.
func TestPreviewLines(t *testing.T) {
	s := &store.Schedule{Routes: []int{1, 2, 3, 4, 5, 6}, Parts: [][]int{{0, 1}, {0}, {1}, {0}, {1}, {0, 1}}}
	lines := previewLines(s, make([]chainItem, 6))
	if len(lines) != 2 {
		t.Fatalf("%d Linien, erwartet 2", len(lines))
	}
	a, b := lines[0], lines[1]
	if fmt.Sprint(a.rows) != "[0 1 3 5]" || fmt.Sprint(b.rows) != "[0 2 4 5]" {
		t.Errorf("Zeilen A %v, B %v", a.rows, b.rows)
	}
	if !a.draws(0) || b.draws(0) || !a.draws(5) || b.draws(5) || !b.draws(2) {
		t.Error("gekuppelte Zeilen falsch verteilt")
	}
	if a.suffix != " · Teil A, gekuppelt A+B" || b.suffix != " · Teil B" {
		t.Errorf("Beschriftung %q / %q", a.suffix, b.suffix)
	}
	if one := previewLines(&store.Schedule{Routes: []int{1, 2}}, make([]chainItem, 2)); len(one) != 1 || len(one[0].rows) != 2 || one[0].suffix != "" {
		t.Errorf("gewöhnlicher Umlauf: %+v", one)
	}
}
