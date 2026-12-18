package game

import (
	"math"
	"strings"
	"testing"

	"trainsimulator/internal/network"
)

// Gerade Strecke A ── 10 km ── B ── 10 km ── C mit maxspeed 100 km/h.
// electrifiedBC: Fahrdraht auf B–C ("contact_line" oder "no"); zoneAtB: B liegt in einem Bahnhofsbereich.
func lineGraph(electrifiedBC string, zoneAtB bool) *network.Graph {
	nodes := []*network.Node{{ID: 1, Kind: "stop", CanReverse: true}, {ID: 2, Kind: "stop", CanReverse: true}, {ID: 3, Kind: "stop", CanReverse: true}}
	paths := []*network.Path{
		{ID: 1, From: 1, To: 2, Length: 10000, Railway: "rail", Gauge: "1435", Maxspeed: 100, Electrified: "contact_line",
			NodeIDs: []int64{1, 2}, Coords: [][2]float64{{11, 51}, {11.14, 51}}},
		{ID: 2, From: 2, To: 3, Length: 10000, Railway: "rail", Gauge: "1435", Maxspeed: 100, Electrified: electrifiedBC,
			NodeIDs: []int64{2, 3}, Coords: [][2]float64{{11.14, 51}, {11.28, 51}}},
	}
	trans := []network.Transition{{Node: 2, A: network.End{Path: 1, End: 1}, B: network.End{Path: 2, End: 0}}}
	stops := []*network.Stop{{ID: 1, Node: 1, Name: "A"}, {ID: 2, Node: 2, Name: "B"}, {ID: 3, Node: 3, Name: "C"}}
	var zones []*network.Zone
	if zoneAtB {
		zones = []*network.Zone{{ID: 1, Name: "B", Nodes: map[int64]bool{2: true}, Paths: map[int]bool{}}}
	}
	return network.New("t", nodes, paths, trans, stops, zones)
}

func train(t *testing.T, preset string) Train {
	t.Helper()
	p, ok := PresetByID(preset)
	if !ok {
		t.Fatalf("Vorlage %q fehlt", preset)
	}
	tr, err := NewTrain(p.Units, "")
	if err != nil {
		t.Fatal(err)
	}
	return tr
}

// intercity: lokbespannter Fernzug wie die frühere Vorlage „Intercity“ (E-Lok + 8 Reisezugwagen).
func intercity(t *testing.T) Train {
	t.Helper()
	tr, err := NewTrain(append([]string{"e_lok_fern"}, repeat("reisezugwagen", 8)...), "")
	if err != nil {
		t.Fatal(err)
	}
	return tr
}

func TestTrainProperties(t *testing.T) {
	rb, ic, re := train(t, "rb_et"), intercity(t), train(t, "re_twindexx")
	if ic.Accel(10) >= rb.Accel(10) {
		t.Errorf("IC (%.2f m/s²) sollte langsamer anfahren als RB (%.2f m/s²)", ic.Accel(10), rb.Accel(10))
	}
	if ic.VmaxKmh() != 200 {
		t.Errorf("IC vmax %.0f, erwartet 200 (Wagen begrenzen, nicht die Lok mit 220)", ic.VmaxKmh())
	}
	if ic.CabBothEnds() || !re.CabBothEnds() || !rb.CabBothEnds() {
		t.Error("Führerstände falsch: IC ohne Steuerwagen, RE als Wendezug, RB als Triebzug")
	}
	if !ic.NeedsCatenary() || train(t, "gueter_diesel").NeedsCatenary() {
		t.Error("Fahrdrahtbedarf falsch")
	}
	if _, err := NewTrain([]string{"reisezugwagen", "reisezugwagen"}, ""); err == nil {
		t.Error("Zug ohne Antrieb wurde akzeptiert")
	}
	if _, err := NewTrain([]string{"tram", "dosto"}, ""); err == nil {
		t.Error("Straßenbahn mit Doppelstockwagen gekuppelt")
	}
}

// Fahrzeit: mindestens reine Fahrzeit bei 100 km/h, plus begrenzter Zuschlag für Anfahren/Bremsen.
func TestComputeDuration(t *testing.T) {
	g := lineGraph("contact_line", false)
	rb := train(t, "rb_et")
	r := network.Route{Steps: []network.Step{{Path: 1, Dir: 1}}, Halts: []int{0, 1}}
	prof := Compute(g, r, rb, nil)
	cruise := 10000 / (100 / 3.6)
	if prof.Duration < cruise || prof.Duration > cruise+90 {
		t.Errorf("Fahrzeit %.1f s, erwartet zwischen %.0f und %.0f s", prof.Duration, cruise, cruise+90)
	}
	// Der schwere Güterzug braucht länger.
	if slow := Compute(g, r, train(t, "gueter_container"), nil); slow.Duration <= prof.Duration {
		t.Errorf("Güterzug (%.0f s) nicht langsamer als Triebzug (%.0f s)", slow.Duration, prof.Duration)
	}
}

func TestComputeIntermediateHalt(t *testing.T) {
	g := lineGraph("contact_line", false)
	rb := train(t, "rb_et")
	prof := Compute(g, network.Route{Steps: []network.Step{{Path: 1, Dir: 1}, {Path: 2, Dir: 1}}, Halts: []int{0, 1, 2}}, rb, nil)
	if len(prof.Halts) != 3 {
		t.Fatalf("%d Halte, erwartet 3", len(prof.Halts))
	}
	if b := prof.Halts[1]; math.Abs(b.Dep-b.Arr-rb.Dwell()) > 0.2 {
		t.Errorf("Haltezeit in B %.1f s, erwartet %.0f s", b.Dep-b.Arr, rb.Dwell())
	}
	for i := 1; i < len(prof.Points); i++ {
		if prof.Points[i].T < prof.Points[i-1].T || prof.Points[i].D < prof.Points[i-1].D {
			t.Fatalf("Stützpunkt %d nicht monoton: %+v nach %+v", i, prof.Points[i], prof.Points[i-1])
		}
	}
}

// Planmäßige Wartezeit (Taktplanung) verlängert den Halt – am Ziel zählt sie nicht.
func TestComputeHold(t *testing.T) {
	g := lineGraph("contact_line", false)
	rb := train(t, "rb_et")
	r := network.Route{Steps: []network.Step{{Path: 1, Dir: 1}, {Path: 2, Dir: 1}}, Halts: []int{0, 1, 2}}
	base := Compute(g, r, rb, nil)
	r.Holds = []network.Hold{{K: 1, S: 240}, {K: 2, S: 600}}
	prof := Compute(g, r, rb, nil)
	if b := prof.Halts[1]; math.Abs(b.Dep-b.Arr-rb.Dwell()-240) > 0.2 {
		t.Errorf("Halt in B %.1f s, erwartet %.0f s", b.Dep-b.Arr, rb.Dwell()+240)
	}
	if d := prof.Duration - base.Duration; math.Abs(d-240) > 0.2 {
		t.Errorf("Fahrzeit %.1f s länger, erwartet 240 s", d)
	}
	if len(prof.Waits) != 0 {
		t.Errorf("Wartezeit als Wartehalt verbucht: %+v", prof.Waits)
	}
}

func TestCheckRules(t *testing.T) {
	r := network.Route{Steps: []network.Step{{Path: 1, Dir: 1}, {Path: 2, Dir: 1}}, Halts: []int{0, 2}}

	// Fahrdraht
	noWire := lineGraph("no", false)
	if _, err := intercity(t).Check(noWire, r); err == nil || !strings.HasPrefix(err.Error(), "err.noWire") {
		t.Errorf("E-Lok auf Strecke ohne Fahrdraht: %v", err)
	}
	if _, err := train(t, "gueter_diesel").Check(noWire, r); err != nil {
		t.Errorf("Diesellok ohne Fahrdraht abgelehnt: %v", err)
	}
	// Gleisart
	tram, _ := NewTrain([]string{"tram"}, "1000")
	if _, err := tram.Check(lineGraph("contact_line", false), r); err == nil {
		t.Error("Straßenbahn auf Eisenbahngleis erlaubt")
	}

	// Wenden in B: Wendezug überall, lokbespannter Zug nur im Bahnhofsbereich (Lok umsetzen).
	back := network.Route{Steps: []network.Step{{Path: 1, Dir: 1}, {Path: 1, Dir: -1}}, Halts: []int{0, 1, 2}}
	open, station := lineGraph("contact_line", false), lineGraph("contact_line", true)
	if _, err := train(t, "re_twindexx").Check(open, back); err != nil {
		t.Errorf("Wendezug darf überall wenden: %v", err)
	}
	if _, err := intercity(t).Check(open, back); err == nil {
		t.Error("IC ohne Steuerwagen durfte auf freier Strecke wenden")
	}
	revs, err := intercity(t).Check(station, back)
	if err != nil || len(revs) != 1 || !revs[0].RunAround {
		t.Fatalf("IC im Bahnhofsbereich: revs=%+v err=%v – erwartet Umsetzen", revs, err)
	}
	// Umsetzen kostet Zeit, und am Wendepunkt steht der Zug.
	ic := intercity(t)
	prof := Compute(station, back, ic, revs)
	if b := prof.Halts[1]; b.Dep-b.Arr < runAround-0.1 {
		t.Errorf("Aufenthalt beim Umsetzen %.0f s, erwartet mindestens %.0f s", b.Dep-b.Arr, runAround)
	}
	if len(prof.Reversals) != 1 || math.Abs(prof.Reversals[0]-10000) > 1 {
		t.Errorf("Richtungswechsel bei %v m, erwartet bei 10000 m", prof.Reversals)
	}
}

// Ein Wartehalt eine Zelle vor einem Halt (wie nach dem Entstören kurz vor der nächsten Haltestelle)
// darf die Fahrzeit nicht explodieren lassen – früher wurde für die Zelle durch fast null geteilt.
func TestWaitOneCellBeforeHalt(t *testing.T) {
	g := lineGraph("contact_line", false)
	r := network.Route{Steps: []network.Step{{Path: 1, Dir: 1}, {Path: 2, Dir: 1}}, Halts: []int{0, 1, 2}}
	tr := train(t, "rb_vt")
	base := Compute(g, r, tr, nil)
	for _, d := range []float64{10000 - cellLength, 10000 - 1.5*cellLength, cellLength, 20000 - cellLength} {
		p := ComputeWithWaits(g, r, tr, nil, []Wait{{D: d, Seconds: 60}})
		if extra := p.Duration - base.Duration; extra < 60 || extra > 60+60 {
			t.Errorf("Wartehalt bei %.0f m: Fahrzeit %.0f s statt etwa %.0f s", d, p.Duration, base.Duration+60)
		}
	}
}

// Straßenbahn: Am Halt steht die Mitte des ersten Fahrzeugs über der Halteposition, der Rest
// dahinter – der Fahrtverlauf (Zugmitte) ist um Offset nach hinten verschoben. Eisenbahn: mittig.
func TestTramHaltsWithLeadVehicle(t *testing.T) {
	g := lineGraph("contact_line", false)
	r := network.Route{Steps: []network.Step{{Path: 1, Dir: 1}, {Path: 2, Dir: 1}}, Halts: []int{0, 1, 2}}
	tram := train(t, "t57_b57")
	off := (tram.Length() - tram.Units[0].LengthM) / 2
	if off <= 0 || math.Abs(tram.LeadOffset()-off) > 1e-9 {
		t.Fatalf("LeadOffset %.1f, erwartet %.1f", tram.LeadOffset(), off)
	}
	p := Compute(g, r, tram, nil)
	if math.Abs(p.Offset-round1(off)) > 0.05 || math.Abs(p.Points[0].D+off) > 0.1 {
		t.Errorf("Start: Offset %.1f, Zugmitte bei %.1f m, erwartet −%.1f", p.Offset, p.Points[0].D, off)
	}
	if math.Abs(p.Halts[1].D-(10000-off)) > 0.1 || math.Abs(p.Halts[2].D-(20000-off)) > 0.1 {
		t.Errorf("Halte (Zugmitte) bei %.1f / %.1f, erwartet %.1f / %.1f", p.Halts[1].D, p.Halts[2].D, 10000-off, 20000-off)
	}
	if p.Length != 20000 {
		t.Errorf("Länge %.1f", p.Length)
	}
	// Wendet der Zuglauf, bleibt es bei der Zugmitte (das erste Fahrzeug wechselt).
	if p := Compute(g, r, tram, []Reversal{{Pos: 1}}); p.Offset != 0 {
		t.Errorf("mit Richtungswechsel Offset %.1f, erwartet 0", p.Offset)
	}
	if p := Compute(g, r, train(t, "rb_et"), nil); p.Offset != 0 || p.Points[0].D != 0 {
		t.Errorf("Eisenbahn verschoben: Offset %.1f", p.Offset)
	}
}

// Wendezug: umgedreht nach einer ungeraden Zahl von Richtungswechseln (Umsetzen zählt nicht);
// Züge ohne Führerstand an beiden Enden haben keine Richtung in diesem Sinn.
func TestEndFlipped(t *testing.T) {
	mu := train(t, "rb_et")
	if !mu.CabBothEnds() {
		t.Skip("Vorlage hat keinen Führerstand an beiden Enden")
	}
	revs := []Reversal{{Pos: 1}, {Pos: 2, InPlace: true}}
	if !mu.EndFlipped(revs) {
		t.Error("ein Richtungswechsel – sollte umgedreht sein")
	}
	mu.Flipped = true
	if mu.EndFlipped(revs) {
		t.Error("umgedreht begonnen, ein Richtungswechsel – wieder richtig herum")
	}
	if mu.EndFlipped(append(revs, Reversal{Pos: 3})) == false {
		t.Error("umgedreht begonnen, zwei Richtungswechsel – bleibt umgedreht")
	}
}

// Betriebshalt: Der Zug hält an, aber ohne Haltezeit – kürzer als ein normaler Halt, länger als
// die Durchfahrt.
func TestOpHaltNoDwell(t *testing.T) {
	g := lineGraph("contact_line", true)
	rb := train(t, "rb_et")
	r := network.Route{Steps: []network.Step{{Path: 1, Dir: 1}, {Path: 2, Dir: 1}}, Halts: []int{0, 1, 2}}
	halt := Compute(g, r, rb, nil).Duration
	r.OpHalts = []int{1}
	op := Compute(g, r, rb, nil).Duration
	through := Compute(g, network.Route{Steps: r.Steps, Halts: []int{0, 2}}, rb, nil).Duration
	if math.Abs(halt-op-rb.Dwell()) > 1 || op <= through {
		t.Errorf("Halt %.0f s, Betriebshalt %.0f s, Durchfahrt %.0f s – erwartet Halt − Haltezeit = Betriebshalt > Durchfahrt", halt, op, through)
	}
}

// Betriebshalt an einem Knoten (meist die Ausfahrweiche des Überholgleises): Der Zug hält davor,
// die Spitze mindestens opHaltClear vor dem Knoten – die Weiche bleibt frei.
func TestOpHaltBeforeSwitch(t *testing.T) {
	g := lineGraph("contact_line", true)
	rb := train(t, "rb_et")
	r := network.Route{Steps: []network.Step{{Path: 1, Dir: 1}, {Path: 2, Dir: 1}}, Halts: []int{0, 1, 2}, OpHalts: []int{1}}
	prof := Compute(g, r, rb, nil)
	head := prof.Halts[1].D + rb.Length()/2
	if head > 10000-opHaltClear+1 || head < 9000 {
		t.Errorf("Zugspitze am Betriebshalt bei %.0f m, erwartet höchstens %.0f (Knoten bei 10000)", head, 10000-opHaltClear)
	}
}
