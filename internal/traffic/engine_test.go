package traffic

import (
	"fmt"
	"math"
	"testing"
)

// Eine Nebenbahn: Kleinstadt am Ende, Dörfer dazwischen, alle ~4 km.
func branchLine() []Station {
	st := []Station{{Key: "stadt", Name: "Stadt", Mode: "rail", Lon: 11.0, Lat: 50.9, Residents: 15000, Jobs: 12000, Leisure: 300}}
	for i := 1; i <= 5; i++ {
		st = append(st, Station{Key: fmt.Sprintf("dorf%d", i), Name: fmt.Sprintf("Dorf %d", i), Mode: "rail",
			Lon: 11.0 + 0.057*float64(i), Lat: 50.9, Residents: 1500, Jobs: 300})
	}
	// weitere Stationen in der Region (nicht verbunden), damit die Normierung realistisch ist
	for i := range 40 {
		st = append(st, Station{Key: fmt.Sprintf("x%d", i), Mode: "rail", Lon: 10.5 + 0.03*float64(i), Lat: 51.2,
			Residents: 4000, Jobs: 2500})
	}
	return st
}

func keys(prefix ...string) []string { return prefix }

func TestGenerationGrowsAndExpires(t *testing.T) {
	e := NewEngine()
	e.SetStations(branchLine())
	e.SetRoutes(0, [][]string{keys("dorf1", "stadt")})
	// Montag 6–9 Uhr: Berufsverkehr Dorf → Stadt
	w := e.WaitingAt("dorf1", 9*3600)
	if w.Total <= 0 {
		t.Fatal("keine Fahrgäste entstanden")
	}
	// ohne Bedienung bleibt die Versorgung bei 10 %
	if math.Abs(w.Service-ServiceMin) > 1e-9 {
		t.Errorf("Versorgung %v, erwartet %v", w.Service, ServiceMin)
	}
	// Nachts verfallen sie: 9 Uhr → 3 Uhr am nächsten Tag
	later := e.WaitingAt("dorf1", 27*3600)
	if later.Total >= w.Total/4 {
		t.Errorf("Wartende verfallen nicht: %.1f → %.1f", w.Total, later.Total)
	}
	// Gegenrichtung ist nicht verbunden
	if back := e.WaitingAt("stadt", 9*3600); back.Total != 0 {
		t.Errorf("Gegenrichtung ohne Zuglauf hat %.1f Wartende", back.Total)
	}
}

func TestHaltBoardsAlightsAndPays(t *testing.T) {
	e := NewEngine()
	e.SetStations(branchLine())
	halts := keys("dorf2", "dorf1", "stadt")
	e.SetRoutes(0, [][]string{halts})
	now := 8 * 3600.0
	r0 := e.Halt(HaltInput{Now: now, Halts: halts, Index: 0, Capacity: 1000})
	if r0.Boarded <= 0 || r0.Revenue != 0 {
		t.Fatalf("Start: eingestiegen %.1f, Einnahmen %.2f", r0.Boarded, r0.Revenue)
	}
	r1 := e.Halt(HaltInput{Now: now + 300, Halts: halts, Index: 1, Load: r0.Load, Capacity: 1000})
	r2 := e.Halt(HaltInput{Now: now + 600, Halts: halts, Index: 2, Load: r1.Load, Capacity: 1000})
	if len(r2.Load) != 0 {
		t.Errorf("am Ende sitzen noch %d Gruppen im Zug", len(r2.Load))
	}
	if math.Abs(r2.Alighted-(r0.Boarded+r1.Boarded-r1.Alighted)) > 1e-6 {
		t.Errorf("Fahrgäste gehen verloren: %.2f + %.2f ≠ %.2f", r0.Boarded, r1.Boarded, r2.Alighted)
	}
	if r2.Revenue <= r2.Alighted*Fare(0) {
		t.Errorf("Einnahmen %.2f zu klein für %.1f Fahrgäste", r2.Revenue, r2.Alighted)
	}
	// Wer eingestiegen ist, wartet nicht mehr
	if w := e.WaitingAt("dorf2", now); w.Total > 1e-6 {
		t.Errorf("nach der Abfahrt warten noch %.2f", w.Total)
	}
}

func TestCapacityAndCompetition(t *testing.T) {
	e := NewEngine()
	e.SetStations(branchLine())
	halts := keys("dorf1", "stadt")
	e.SetRoutes(0, [][]string{halts})
	now := 9 * 3600.0
	waiting := e.WaitingAt("dorf1", now).Total
	a := e.Halt(HaltInput{Now: now, Halts: halts, Index: 0, Capacity: 1})
	if math.Abs(a.Boarded-1) > 1e-9 {
		t.Errorf("Zug mit 1 Platz nimmt %.2f mit", a.Boarded)
	}
	// Zweiter Zug kurz danach bekommt den Rest – Fahrgäste gibt es nur einmal.
	b := e.Halt(HaltInput{Now: now, Halts: halts, Index: 0, Capacity: 1000})
	if math.Abs(a.Boarded+b.Boarded-waiting) > 1e-6 {
		t.Errorf("%.2f + %.2f ≠ %.2f Wartende", a.Boarded, b.Boarded, waiting)
	}
}

// Umsteigen an einem Knoten aus Bahnhof und naher Straßenbahnhaltestelle.
func TestTransferAcrossModes(t *testing.T) {
	st := branchLine()
	st = append(st,
		Station{Key: "tram_bf", Name: "Bahnhof (Tram)", Mode: "tram", Lon: 11.001, Lat: 50.901, Residents: 500, Jobs: 500},
		Station{Key: "tram_uni", Name: "Universität", Mode: "tram", Lon: 11.03, Lat: 50.92, Residents: 2000, Jobs: 8000},
	)
	e := NewEngine()
	e.SetStations(st)
	bahn := keys("dorf1", "stadt")
	tram := keys("tram_bf", "tram_uni")
	e.SetRoutes(0, [][]string{bahn, tram})
	now := 8 * 3600.0
	r0 := e.Halt(HaltInput{Now: now, Halts: bahn, Index: 0, Capacity: 1000})
	r1 := e.Halt(HaltInput{Now: now + 600, Halts: bahn, Index: 1, Load: r0.Load, Capacity: 1000})
	if r1.Transferred < 0.49*r1.Alighted || r1.Transferred > 0.71*r1.Alighted {
		t.Fatalf("%.1f von %.1f steigen um, erwartet 50–70 %%", r1.Transferred, r1.Alighted)
	}
	w := e.WaitingAt("tram_bf", now+600)
	var toUni float64
	for _, d := range w.ByDest {
		if d.Key == "tram_uni" {
			toUni = d.N
		}
	}
	if toUni < r1.Transferred-1e-6 {
		t.Errorf("an der Straßenbahn warten %.2f Umsteiger zur Uni, erwartet ≥ %.2f", toUni, r1.Transferred)
	}
	// Umgestiegene fahren mit der Straßenbahn weiter und steigen dort nicht noch einmal
	// zurück Richtung Dorf um (das ist ohnehin nicht verbunden).
	t0 := e.Halt(HaltInput{Now: now + 700, Halts: tram, Index: 0, Capacity: 1000})
	if t0.Boarded < toUni-1e-6 {
		t.Errorf("Straßenbahn nimmt %.2f mit, erwartet ≥ %.2f", t0.Boarded, toUni)
	}
}

func TestSnapshotRoundTrip(t *testing.T) {
	e := NewEngine()
	e.SetStations(branchLine())
	halts := keys("dorf1", "stadt")
	e.SetRoutes(0, [][]string{halts})
	e.Halt(HaltInput{Now: 3600, Halts: halts, Index: 0, Capacity: 10})
	now := 8 * 3600.0
	want := e.WaitingAt("dorf1", now)
	snap := e.Snapshot(now)

	f := NewEngine()
	f.SetStations(branchLine())
	f.Restore(snap)
	f.SetRoutes(now, [][]string{halts})
	got := f.WaitingAt("dorf1", now)
	if math.Abs(got.Total-want.Total) > 1e-9 || math.Abs(got.Service-want.Service) > 1e-9 {
		t.Errorf("nach dem Laden %.3f/%.3f, vorher %.3f/%.3f", got.Total, got.Service, want.Total, want.Service)
	}
}

// Kalibrierung: Ein Schienenbus pendelt alle 2 Spielstunden auf der Nebenbahn (6 Halte,
// ~16 km). Erwartung für den Einstieg: einige Dutzend Fahrgäste und gut 100 € je Fahrt.
func TestCalibrationBranchLine(t *testing.T) {
	e := NewEngine()
	e.SetStations(branchLine())
	out := keys("dorf5", "dorf4", "dorf3", "dorf2", "dorf1", "stadt")
	back := keys("stadt", "dorf1", "dorf2", "dorf3", "dorf4", "dorf5")
	e.SetRoutes(0, [][]string{out, back})
	var trips, pax, revenue float64
	for day := range 3 {
		for h := 5; h <= 21; h += 2 {
			for dir, halts := range [][]string{out, back} {
				start := float64(day*86400 + h*3600 + dir*3600)
				var load []Group
				for i := range halts {
					r := e.Halt(HaltInput{Now: start + float64(i)*240, Halts: halts, Index: i, Load: load, Capacity: 96})
					load = r.Load
					if day == 2 { // erst messen, wenn die Versorgung eingeschwungen ist
						pax += r.Boarded
						revenue += r.Revenue
					}
				}
				if day == 2 {
					trips++
				}
			}
		}
	}
	w := e.WaitingAt("dorf1", 2*86400+12*3600)
	t.Logf("je Fahrt: %.1f Fahrgäste, %.2f € Einnahmen; Versorgung Dorf 1: %.0f %%", pax/trips, revenue/trips, w.Service*100)
	if pax/trips < 10 || pax/trips > 96 {
		t.Errorf("%.1f Fahrgäste je Fahrt – Kalibrierung prüfen", pax/trips)
	}
}

// Rundfahrt Dorf 1 → Dorf 2 → Stadt → Dorf 2 → Dorf 1: In Dorf 2 steigt auf der Hinfahrt niemand
// nach Dorf 1 ein (das wäre die Gegenrichtung über die Stadt) – erst beim zweiten Durchgang.
func TestNoBoardingAgainstDirection(t *testing.T) {
	e := NewEngine()
	e.SetStations(branchLine())
	halts := keys("dorf1", "dorf2", "stadt", "dorf2", "dorf1")
	e.SetRoutes(0, [][]string{halts})
	if e.reach["dorf2"]["dorf1"] == nil {
		t.Fatal("Dorf 2 → Dorf 1 muss verbunden sein (zweiter Durchgang)")
	}
	now := 17 * 3600.0
	r := e.Halt(HaltInput{Now: now, Halts: halts, Index: 1, Capacity: 1000})
	for _, g := range r.Load {
		if g.To == "dorf1" {
			t.Errorf("%.1f Fahrgäste nach Dorf 1 steigen auf der Hinfahrt ein", g.N)
		}
	}
	r = e.Halt(HaltInput{Now: now + 900, Halts: halts, Index: 3, Capacity: 1000})
	found := false
	for _, g := range r.Load {
		found = found || g.To == "dorf1"
	}
	if !found {
		t.Error("beim zweiten Durchgang steigt niemand nach Dorf 1 ein")
	}
	// Stadt → Dorf 1 bleibt verbunden (keine Wiederkehr der Stadt dazwischen)
	if e.reach["stadt"]["dorf1"] == nil {
		t.Error("Stadt → Dorf 1 fehlt")
	}
	// Dorf 1 → Dorf 2: nur bis zur Wiederkehr von Dorf 1 – das ist das Ende, also verbunden
	if e.reach["dorf1"]["stadt"] == nil {
		t.Error("Dorf 1 → Stadt fehlt")
	}
}

// Linie mit Wendeschleife neben der Endhaltestelle (wie Zwätzen Schleife – Zwätzen, < 300 m):
// Schleife → Zwätzen → Dorf 1 → Stadt → Dorf 1 → Zwätzen → Schleife. Dass „Zwätzen“ im selben
// Umsteigeknoten wie die Schleife liegt, darf die Fahrgäste ab der Schleife nicht abschneiden.
func TestLoopNextToTerminus(t *testing.T) {
	st := branchLine()
	st = append(st,
		Station{Key: "schleife", Name: "Schleife", Mode: "rail", Lon: 11.4, Lat: 50.9, Residents: 2000, Jobs: 500},
		Station{Key: "end", Name: "Endhalt", Mode: "rail", Lon: 11.4025, Lat: 50.9, Residents: 2000, Jobs: 500}, // ≈ 175 m
	)
	e := NewEngine()
	e.SetStations(st)
	halts := keys("schleife", "end", "dorf5", "stadt", "dorf5", "end", "schleife")
	e.SetRoutes(0, [][]string{halts})
	for _, from := range []string{"schleife", "end"} {
		if e.reach[from]["stadt"] == nil || e.reach[from]["dorf5"] == nil {
			t.Errorf("%s: Ziele abgeschnitten: %v", from, e.reach[from])
		}
		if e.reach[from]["schleife"] != nil || e.reach[from]["end"] != nil {
			t.Errorf("%s: Ziel im eigenen Umsteigeknoten", from)
		}
	}
	// Stadt fährt zurück bis zur Schleife
	if e.reach["stadt"]["end"] == nil || e.reach["stadt"]["schleife"] == nil {
		t.Errorf("Stadt: Rückweg fehlt: %v", e.reach["stadt"])
	}
	r := e.Halt(HaltInput{Now: 8 * 3600, Halts: halts, Index: 0, Capacity: 1000})
	if len(r.Load) == 0 {
		t.Error("an der Schleife steigt niemand ein")
	}
}

func TestConnectivityBonus(t *testing.T) {
	st := branchLine()
	st[0].Class = 3 // die Stadt erfüllt den Anschluss für die Dörfer
	e := NewEngine()
	e.SetStations(st)
	halts := keys("dorf5", "dorf4", "dorf3", "dorf2", "dorf1", "stadt")
	e.SetRoutes(0, [][]string{halts})
	now := 8 * 3600.0
	if c := e.WaitingAt("dorf5", now).Connect; c.Value != 0 {
		t.Fatalf("ohne Fahrt schon Anbindung %v", c.Value)
	}
	var load []Group
	for i := range halts {
		r := e.Halt(HaltInput{Now: now + float64(i)*300, Halts: halts, Index: i, Load: load, Capacity: 1000})
		load = r.Load
	}
	w := e.WaitingAt("dorf5", now+3600)
	// Anschluss an Klasse 3 erfüllt (50 %), 5 von 10 Zielen (25 %)
	if math.Abs(w.Connect.Value-0.75) > 1e-9 || w.Connect.Dests != 5 || w.Connect.Hubs[0].Have != 1 {
		t.Errorf("Anbindung Dorf 5: %+v", w.Connect)
	}
	// Dorf 1 erreicht nur die Stadt: 50 % + 1/10 · 50 %
	if c := e.WaitingAt("dorf1", now+3600).Connect; math.Abs(c.Value-0.55) > 1e-9 {
		t.Errorf("Anbindung Dorf 1: %+v", c)
	}
	// nach einem Spieltag ohne Fahrt ist die Anbindung weg
	if c := e.WaitingAt("dorf5", now+2*86400).Connect; c.Value != 0 {
		t.Errorf("Anbindung bleibt ohne Fahrten: %v", c.Value)
	}
}

func TestCapacityPenalty(t *testing.T) {
	e := NewEngine()
	e.SetStations(branchLine())
	halts := keys("dorf1", "stadt")
	e.SetRoutes(0, [][]string{halts})
	now := 9 * 3600.0
	before := e.WaitingAt("dorf1", now)
	r := e.Halt(HaltInput{Now: now, Halts: halts, Index: 0, Capacity: 1})
	if r.Boarded > 1.001 || before.Total < 3 {
		t.Fatalf("Testannahme: %.1f Wartende, %.1f eingestiegen", before.Total, r.Boarded)
	}
	c := e.WaitingAt("dorf1", now+60).Connect
	if c.Capacity >= 0.9 || c.LeftPct <= 0.5 {
		t.Errorf("voller Zug ohne Abzug: %+v", c)
	}
	// ein Zug mit Platz für alle: der Anteil Zurückgelassener sinkt wieder
	e.Halt(HaltInput{Now: now + 3*86400, Halts: halts, Index: 0, Capacity: 1000})
	if c2 := e.WaitingAt("dorf1", now+3*86400+60).Connect; c2.Capacity <= c.Capacity {
		t.Errorf("Abzug erholt sich nicht: %v → %v", c.Capacity, c2.Capacity)
	}
}

func TestBusBonus(t *testing.T) {
	for _, c := range []struct {
		class   int
		feeders float64
		want    float64
	}{
		{7, 0, 0}, {7, 25, 0.05}, {7, 500, 0.05}, // Dorfhalt: höchstens +5 %
		{6, 25, 0.075}, {3, 100, 0.125}, {1, 600, 0.40},
	} {
		if got := BusBonus(c.class, c.feeders); math.Abs(got-c.want) > 1e-9 {
			t.Errorf("BusBonus(%d, %.0f) = %.3f, erwartet %.3f", c.class, c.feeders, got, c.want)
		}
	}
	// wirkt auf die Nachfrage: gleiche Relation, Dorf mit Zubringern erzeugt mehr Fahrgäste
	demand := func(feeders float64) float64 {
		st := branchLine()
		st[1].Class, st[1].BusFeeders = 7, feeders
		e := NewEngine()
		e.SetStations(st)
		e.SetRoutes(0, [][]string{keys("dorf1", "stadt")})
		return e.WaitingAt("dorf1", 9*3600).PerDay
	}
	if a, b := demand(0), demand(25); b < a*1.049 {
		t.Errorf("Bus-Zubringer ohne Wirkung: %.1f → %.1f", a, b)
	}
}

// Zwei Halte hintereinander an derselben Station (zwei Haltepositionen, Erfurt „Brühler Garten“):
// ein Halt, keine Wiederkehr – Fahrgäste von vorher fahren darüber hinaus, und an beiden steigt man ein.
func TestRepeatedStationIsOneStop(t *testing.T) {
	e := NewEngine()
	e.SetStations(branchLine())
	halts := keys("dorf1", "dorf2", "dorf2", "dorf3", "stadt")
	e.SetRoutes(0, [][]string{halts})
	for _, d := range []string{"dorf2", "dorf3", "stadt"} {
		if e.reach["dorf1"][d] == nil {
			t.Errorf("Dorf 1 → %s fehlt: %v", d, e.reach["dorf1"])
		}
	}
	if got := e.destinations(halts, 1); len(got) != 2 || got[0] != "dorf3" || got[1] != "stadt" {
		t.Errorf("Ziele am ersten der beiden Halte: %v", got)
	}
	// Wiederkehr nach einem anderen Halt bleibt Wiederkehr
	if got := e.destinations(keys("dorf1", "dorf2", "dorf3", "dorf2", "stadt"), 0); len(got) != 2 {
		t.Errorf("Umweg über Dorf 2 nicht abgeschnitten: %v", got)
	}
}
