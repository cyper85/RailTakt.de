package game

import (
	"math"
	"testing"

	"trainsimulator/internal/network"
)

// Strecke A ─ Weiche ═══ eingleisig 2 km ═══ Weiche ─ B
//
//	1 (Halt A) ─p1─ 2 (Weiche) ─p2─ 3 (Weiche) ─p3─ 4 (Halt B)
func singleTrack() (*network.Graph, network.Route, network.Route) {
	nodes := []*network.Node{{ID: 1, Kind: "stop"}, {ID: 2, Kind: "switch"}, {ID: 3, Kind: "switch"}, {ID: 4, Kind: "stop"}}
	paths := []*network.Path{
		{ID: 1, From: 1, To: 2, Length: 500, Railway: "tram"},
		{ID: 2, From: 2, To: 3, Length: 2000, Railway: "tram"},
		{ID: 3, From: 3, To: 4, Length: 500, Railway: "tram"},
	}
	g := network.New("t", nodes, paths, nil, nil, nil)
	ab := network.Route{Steps: []network.Step{{Path: 1, Dir: 1}, {Path: 2, Dir: 1}, {Path: 3, Dir: 1}}, Halts: []int{0, 3}}
	ba := network.Route{Steps: []network.Step{{Path: 3, Dir: -1}, {Path: 2, Dir: -1}, {Path: 1, Dir: -1}}, Halts: []int{0, 3}}
	return g, ab, ba
}

func blockOcc(occ []Occupation, g *network.Graph, path int) Occupation {
	b := g.BlockOf(path).Block
	for _, o := range occ {
		if o.Res.Block == b {
			return o
		}
	}
	return Occupation{}
}

func mustBook(t *testing.T, g *network.Graph, r network.Route, tr Train, now float64, booked []Occupation) Booking {
	t.Helper()
	b, err := Book(g, r, tr, nil, now, booked)
	if err != nil {
		t.Fatal(err)
	}
	return b
}

func TestBlocks(t *testing.T) {
	g, _, _ := singleTrack()
	if g.BlockOf(1).Block == g.BlockOf(2).Block || g.BlockOf(2).Block == g.BlockOf(3).Block {
		t.Error("Weichen müssen Blöcke trennen")
	}
	// Ein Halt unterbricht keinen Block: zwei Pfade über einen Haltepunkt, einer davon rückwärts
	nodes := []*network.Node{{ID: 1, Kind: "switch"}, {ID: 2, Kind: "stop"}, {ID: 3, Kind: "switch"}}
	paths := []*network.Path{{ID: 1, From: 1, To: 2, Length: 100}, {ID: 2, From: 3, To: 2, Length: 100}}
	h := network.New("t", nodes, paths, nil, nil, nil)
	a, b := h.BlockOf(1), h.BlockOf(2)
	if a.Block != b.Block || a.Sign == b.Sign {
		t.Errorf("Block über Haltepunkt: %+v %+v", a, b)
	}
}

// Entgegenkommende Straßenbahnen dürfen nicht gleichzeitig auf den eingleisigen Abschnitt.
func TestOpposingTramsWait(t *testing.T) {
	g, ab, ba := singleTrack()
	tram, _ := NewTrain([]string{"tram"}, "1000")
	first := mustBook(t, g, ab, tram, 0, nil)
	if first.TotalWait() != 0 {
		t.Fatalf("freie Strecke, trotzdem %v s Wartezeit", first.TotalWait())
	}
	second := mustBook(t, g, ba, tram, 0, first.Occupied)
	if second.TotalWait() <= 0 {
		t.Fatal("Gegenzug wartet nicht")
	}
	a, b := blockOcc(first.Occupied, g, 2), blockOcc(second.Occupied, g, 2)
	if b.From < a.To {
		t.Errorf("Gegenzug fährt in den eingleisigen Abschnitt (%.0f), bevor er frei ist (%.0f)", b.From, a.To)
	}
	// nirgends begegnen sie sich – auch nicht auf dem Stumpfgleis in B, wo der zweite Zug
	// steht: Er fährt deshalb erst ab, wenn der erste angekommen ist.
	for _, x := range first.Occupied {
		for _, y := range second.Occupied {
			if x.Res == y.Res && y.From < x.To && x.From < y.To {
				t.Errorf("Begegnung auf %+v: %.0f–%.0f und %.0f–%.0f", x.Res, x.From, x.To, y.From, y.To)
			}
		}
	}
}

// Mit Ausweiche: Der Gegenzug wartet an der Weiche vor dem eingleisigen Abschnitt.
//
//	1 (Halt A) ─p1─ 2 (Weiche) ─p2─ 3 (Weiche) ─p3─ 4 (Halt B) … wobei der Gegenzug von 5 über p4
//	in die Weiche 3 kommt und nach 6 über p5 an Weiche 2 ausfährt.
func TestOpposingTramWaitsAtSwitch(t *testing.T) {
	nodes := []*network.Node{{ID: 1, Kind: "stop"}, {ID: 2, Kind: "switch"}, {ID: 3, Kind: "switch"}, {ID: 4, Kind: "stop"},
		{ID: 5, Kind: "stop"}, {ID: 6, Kind: "stop"}}
	paths := []*network.Path{
		{ID: 1, From: 1, To: 2, Length: 500, Railway: "tram"},
		{ID: 2, From: 2, To: 3, Length: 2000, Railway: "tram"},
		{ID: 3, From: 3, To: 4, Length: 500, Railway: "tram"},
		{ID: 4, From: 5, To: 3, Length: 500, Railway: "tram"},
		{ID: 5, From: 2, To: 6, Length: 500, Railway: "tram"},
	}
	g := network.New("t", nodes, paths, nil, nil, nil)
	ab := network.Route{Steps: []network.Step{{Path: 1, Dir: 1}, {Path: 2, Dir: 1}, {Path: 3, Dir: 1}}, Halts: []int{0, 3}}
	back := network.Route{Steps: []network.Step{{Path: 4, Dir: 1}, {Path: 2, Dir: -1}, {Path: 5, Dir: 1}}, Halts: []int{0, 3}}
	tram, _ := NewTrain([]string{"tram"}, "1000")
	first := mustBook(t, g, ab, tram, 0, nil)
	for i := range first.Occupied {
		first.Occupied[i].RunID = 7 // wie gebuchte Fahrten aus der Datenbank
	}
	second := mustBook(t, g, back, tram, 0, first.Occupied)
	if second.Delay != 0 || len(second.Waits) != 1 {
		t.Fatalf("Abfahrt %v s später, %d Wartehalte – erwartet: Wartehalt vor der Weiche", second.Delay, len(second.Waits))
	}
	if second.Waits[0].By != 7 || len(second.Profile.Waits) != 1 || second.Profile.Waits[0].By != 7 {
		t.Errorf("Wartegrund: Wait.By %d, Profil %+v – erwartet Fahrt 7", second.Waits[0].By, second.Profile.Waits)
	}
	a, b := blockOcc(first.Occupied, g, 2), blockOcc(second.Occupied, g, 2)
	if b.From < a.To {
		t.Errorf("Gegenzug fährt in den Abschnitt (%.0f), bevor er frei ist (%.0f)", b.From, a.To)
	}
	// Die Weiche 3 ist auch eine Ressource: nicht gleichzeitig befahren
	var w1, w2 Occupation
	for _, o := range first.Occupied {
		if o.Res.Node == 3 {
			w1 = o
		}
	}
	for _, o := range second.Occupied {
		if o.Res.Node == 3 {
			w2 = o
		}
	}
	if w1.To == 0 || w2.To == 0 || (w2.From < w1.To && w1.From < w2.To) {
		t.Errorf("Weiche 3: %.0f–%.0f und %.0f–%.0f", w1.From, w1.To, w2.From, w2.To)
	}
}

// Straßenbahnen in gleicher Richtung fahren auf Sicht hinterher.
func TestFollowingTramsShareBlock(t *testing.T) {
	g, ab, _ := singleTrack()
	tram, _ := NewTrain([]string{"tram"}, "1000")
	first := mustBook(t, g, ab, tram, 0, nil)
	second := mustBook(t, g, ab, tram, 0, first.Occupied)
	a, b := blockOcc(first.Occupied, g, 2), blockOcc(second.Occupied, g, 2)
	if b.From >= a.To {
		t.Errorf("Folgezug wartet, bis der Abschnitt ganz frei ist – auf Sicht dürfte er hinterher")
	}
	if b.From < a.From+tramHeadway || b.To < a.To+tramHeadway {
		t.Errorf("Folgezug hält keinen Abstand: %.0f–%.0f hinter %.0f–%.0f", b.From, b.To, a.From, a.To)
	}
}

// Eisenbahn: auch in gleicher Richtung nur ein Zug je (ungeteiltem) Block.
func TestRailOneTrainPerBlock(t *testing.T) {
	g, ab, _ := singleTrack()
	for _, p := range g.Paths {
		p.Railway = "rail"
	}
	g.Paths[2].Length = 1500 // zu kurz für Unterblöcke
	bus, _ := NewTrain([]string{"ferkeltaxi"}, "1435")
	first := mustBook(t, g, ab, bus, 0, nil)
	second := mustBook(t, g, ab, bus, 0, first.Occupied)
	a, b := blockOcc(first.Occupied, g, 2), blockOcc(second.Occupied, g, 2)
	if b.From < a.To+railBuffer {
		t.Errorf("zweiter Zug im belegten Block: %.0f < %.0f", b.From, a.To)
	}
}

// Wer viel später kommt, wartet nicht.
func TestNoWaitWhenLater(t *testing.T) {
	g, ab, ba := singleTrack()
	tram, _ := NewTrain([]string{"tram"}, "1000")
	first := mustBook(t, g, ab, tram, 0, nil)
	second := mustBook(t, g, ba, tram, first.Profile.Duration+60, first.Occupied)
	if second.TotalWait() != 0 {
		t.Errorf("Wartezeit %v s, obwohl die Strecke längst frei ist", second.TotalWait())
	}
}

// Lange Strecke (8 km, 120 km/h): Folgezüge der Eisenbahn fahren im Abstand der Unterblöcke
// hinterher, statt auf den ganzen Abschnitt zu warten. Gegenzüge warten weiter auf den ganzen Block.
func TestRailSubBlocks(t *testing.T) {
	nodes := []*network.Node{{ID: 1, Kind: "stop"}, {ID: 2, Kind: "switch"}, {ID: 3, Kind: "joint"}, {ID: 4, Kind: "switch"}, {ID: 5, Kind: "stop"}}
	paths := []*network.Path{
		{ID: 1, From: 1, To: 2, Length: 300, Railway: "rail"},
		{ID: 2, From: 2, To: 3, Length: 5000, Railway: "rail", Maxspeed: 120},
		{ID: 3, From: 4, To: 3, Length: 3000, Railway: "rail", Maxspeed: 120}, // andersherum digitalisiert
		{ID: 4, From: 4, To: 5, Length: 300, Railway: "rail"},
	}
	g := network.New("t", nodes, paths, nil, nil, nil)
	if cuts := g.Block(g.BlockOf(2).Block).Cuts; len(cuts) < 3 || cuts[0] < 1000 || cuts[0] > 2000 {
		t.Fatalf("Unterblöcke %v", cuts)
	}
	ab := network.Route{Steps: []network.Step{{Path: 1, Dir: 1}, {Path: 2, Dir: 1}, {Path: 3, Dir: -1}, {Path: 4, Dir: 1}}, Halts: []int{0, 4}}
	ba := network.Route{Steps: []network.Step{{Path: 4, Dir: -1}, {Path: 3, Dir: 1}, {Path: 2, Dir: -1}, {Path: 1, Dir: -1}}, Halts: []int{0, 4}}
	bus, _ := NewTrain([]string{"ferkeltaxi"}, "1435")
	first := mustBook(t, g, ab, bus, 0, nil)
	second := mustBook(t, g, ab, bus, 0, first.Occupied)
	a, b := blockOcc(first.Occupied, g, 2), blockOcc(second.Occupied, g, 2)
	if b.From >= a.To {
		t.Errorf("Folgezug wartet auf den ganzen Abschnitt (%.0f ≥ %.0f) – Unterblöcke wirken nicht", b.From, a.To)
	}
	// Unterblöcke nie gleichzeitig
	subs := 0
	for _, x := range first.Occupied {
		for _, y := range second.Occupied {
			if x.Res.Sub > 0 && x.Res == y.Res {
				subs++
				if y.From < x.To {
					t.Errorf("Unterblock %+v doppelt belegt: %.0f–%.0f / %.0f–%.0f", x.Res, x.From, x.To, y.From, y.To)
				}
			}
		}
	}
	if subs < 4 {
		t.Errorf("nur %d gemeinsame Unterblöcke", subs)
	}
	// Gegenzug: wartet, bis der ganze Abschnitt frei ist
	third := mustBook(t, g, ba, bus, 0, append(first.Occupied, second.Occupied...))
	c := blockOcc(third.Occupied, g, 2)
	if c.From < blockOcc(second.Occupied, g, 2).To {
		t.Error("Gegenzug fährt in den belegten Abschnitt")
	}
}

// U-Bahn mit zwei Halten zwischen zwei Weichen (1,8 km, zu kurz für den Streckenblock nach Bremsweg):
// Der Folgezug wartet nicht, bis der vordere den ganzen Abschnitt geräumt hat, sondern nur auf den
// nächsten Bahnsteigbereich – geteilt wird vor und hinter jedem Halt.
func TestRailSubBlocksAtStops(t *testing.T) {
	nodes := []*network.Node{{ID: 1, Kind: "stop"}, {ID: 2, Kind: "switch"}, {ID: 3, Kind: "stop"}, {ID: 4, Kind: "stop"},
		{ID: 5, Kind: "switch"}, {ID: 6, Kind: "stop"}}
	paths := []*network.Path{
		{ID: 1, From: 1, To: 2, Length: 300, Railway: "rail"},
		{ID: 2, From: 2, To: 3, Length: 600, Railway: "rail"},
		{ID: 3, From: 3, To: 4, Length: 700, Railway: "rail"},
		{ID: 4, From: 4, To: 5, Length: 500, Railway: "rail"},
		{ID: 5, From: 5, To: 6, Length: 300, Railway: "rail"},
	}
	g := network.New("t", nodes, paths, nil, nil, nil)
	if cuts := g.Block(g.BlockOf(2).Block).Cuts; len(cuts) != 4 {
		t.Fatalf("Unterblöcke %v – erwartet vor und hinter beiden Halten", cuts)
	}
	ab := network.Route{Steps: []network.Step{{Path: 1, Dir: 1}, {Path: 2, Dir: 1}, {Path: 3, Dir: 1}, {Path: 4, Dir: 1}, {Path: 5, Dir: 1}},
		Halts: []int{0, 2, 3, 5}}
	bus, _ := NewTrain([]string{"ferkeltaxi"}, "1435")
	first := mustBook(t, g, ab, bus, 0, nil)
	second := mustBook(t, g, ab, bus, 0, first.Occupied)
	a, b := blockOcc(first.Occupied, g, 2), blockOcc(second.Occupied, g, 2)
	if b.From >= a.To {
		t.Errorf("Folgezug wartet auf den ganzen Abschnitt (%.0f ≥ %.0f)", b.From, a.To)
	}
	for _, x := range first.Occupied {
		for _, y := range second.Occupied {
			if x.Res.Sub > 0 && x.Res == y.Res && y.From < x.To {
				t.Errorf("Unterblock %+v doppelt belegt: %.0f–%.0f / %.0f–%.0f", x.Res, x.From, x.To, y.From, y.To)
			}
		}
	}
}

// Störung: A bleibt mitten im eingleisigen Abschnitt liegen. Der Gegenzug B (wartet schon an der
// Weiche) wird neu geplant und wartet länger; A's bisheriger Verlauf bleibt unverändert.
func TestReplanAfterBreakdown(t *testing.T) {
	nodes := []*network.Node{{ID: 1, Kind: "stop"}, {ID: 2, Kind: "switch"}, {ID: 3, Kind: "switch"}, {ID: 4, Kind: "stop"},
		{ID: 5, Kind: "stop"}, {ID: 6, Kind: "stop"}}
	paths := []*network.Path{
		{ID: 1, From: 1, To: 2, Length: 500, Railway: "tram"},
		{ID: 2, From: 2, To: 3, Length: 2000, Railway: "tram"},
		{ID: 3, From: 3, To: 4, Length: 500, Railway: "tram"},
		{ID: 4, From: 5, To: 3, Length: 500, Railway: "tram"},
		{ID: 5, From: 2, To: 6, Length: 500, Railway: "tram"},
	}
	g := network.New("t", nodes, paths, nil, nil, nil)
	ab := network.Route{Steps: []network.Step{{Path: 1, Dir: 1}, {Path: 2, Dir: 1}, {Path: 3, Dir: 1}}, Halts: []int{0, 3}}
	back := network.Route{Steps: []network.Step{{Path: 4, Dir: 1}, {Path: 2, Dir: -1}, {Path: 5, Dir: 1}}, Halts: []int{0, 3}}
	tram, _ := NewTrain([]string{"tram"}, "1000")
	a := mustBook(t, g, ab, tram, 0, nil)
	for i := range a.Occupied {
		a.Occupied[i].RunID = 1
	}
	b := mustBook(t, g, back, tram, 0, a.Occupied)

	// A erreicht 1500 m (mitten im Abschnitt) und bleibt liegen
	now := timeline{a.Profile.Points}.enter(1500)
	d, v := a.Profile.Position(now)
	broken := append(append([]Wait(nil), a.Waits...), Wait{D: d + v*v/(2*tram.Decel()), Seconds: 2400})
	aProf := ComputeWithWaits(g, ab, tram, nil, broken)
	old := timeline{a.Profile.Points}
	if d2, _ := aProf.Position(now - 1); math.Abs(d2-old.at2(now-1)) > 2 {
		t.Errorf("Verlauf vor der Störung verändert: %.1f statt %.1f", d2, old.at2(now-1))
	}
	aOcc := Occupy(g, ab, aProf, tram.Length(), 0, true, 1)

	nb, added, err := Replan(g, back, tram, nil, b.Waits, 0, now, aOcc, 2)
	if err != nil || !added {
		t.Fatalf("Gegenzug nicht neu geplant: %v %v", added, err)
	}
	x, y := blockOcc(aOcc, g, 2), blockOcc(nb.Occupied, g, 2)
	if y.From < x.To {
		t.Errorf("Gegenzug fährt auf den liegengebliebenen Zug zu: %.0f < %.0f", y.From, x.To)
	}
	// B's Verlauf bis jetzt bleibt gleich
	bOld, bNew := timeline{b.Profile.Points}, timeline{nb.Profile.Points}
	if d1, d2 := bOld.at2(now), bNew.at2(now); math.Abs(d1-d2) > 2 {
		t.Errorf("Gegenzug springt: %.1f → %.1f", d1, d2)
	}
}

func (tl timeline) at2(t float64) float64 { d, _ := tl.at(t); return d }

// Straßenbahn auf Sicht: Der Vordermann bleibt liegen, der Folgezug ist schon im selben Block –
// er hält hinter ihm an, statt durchzufahren.
func TestTramStopsBehindBrokenLeader(t *testing.T) {
	g, ab, _ := singleTrack()
	tram, _ := NewTrain([]string{"tram"}, "1000")
	a := mustBook(t, g, ab, tram, 0, nil)
	for i := range a.Occupied {
		a.Occupied[i].RunID = 1
	}
	b := mustBook(t, g, ab, tram, 0, a.Occupied)
	now := timeline{a.Profile.Points}.enter(1500)
	d, v := a.Profile.Position(now)
	aWaits := []Wait{{D: d + v*v/(2*tram.Decel()), Seconds: 2400}}
	aOcc := Occupy(g, ab, ComputeWithWaits(g, ab, tram, nil, aWaits), tram.Length(), 0, true, 1)
	if bd, _ := b.Profile.Position(now - b.Delay); bd < 500 {
		t.Fatalf("Folgezug noch nicht im Block (%.0f m) – Test passt nicht", bd)
	}
	nb, added, err := Replan(g, ab, tram, nil, b.Waits, b.Delay, now, aOcc, 2)
	if err != nil || !added {
		t.Fatalf("Folgezug nicht neu geplant: %v %v", added, err)
	}
	x, y := blockOcc(aOcc, g, 2), blockOcc(nb.Occupied, g, 2)
	if y.To < x.To+tramHeadway {
		t.Errorf("Folgezug verlässt den Block (%.0f) vor dem liegengebliebenen Zug (%.0f)", y.To, x.To)
	}
}

// Auf Sicht: Hält die vordere Bahn an einer Haltestelle, rückt die hintere nur bis kurz dahinter
// auf – die beiden Züge überlappen sich zu keinem Zeitpunkt.
func TestFollowingTramsDoNotOverlap(t *testing.T) {
	nodes := []*network.Node{{ID: 1, Kind: "stop"}, {ID: 2, Kind: "stop"}, {ID: 3, Kind: "stop"}}
	paths := []*network.Path{
		{ID: 1, From: 1, To: 2, Length: 800, Railway: "tram"},
		{ID: 2, From: 2, To: 3, Length: 800, Railway: "tram"},
	}
	g := network.New("t", nodes, paths, nil, nil, nil)
	r := network.Route{Steps: []network.Step{{Path: 1, Dir: 1}, {Path: 2, Dir: 1}}, Halts: []int{0, 1, 2}}
	for _, ids := range [][]string{{"tram"}, {"t57", "b57", "b57", "t57"}} {
		tr, err := NewTrain(ids, "1000")
		if err != nil {
			t.Fatal(err)
		}
		a := mustBook(t, g, r, tr, 0, nil)
		b := mustBook(t, g, r, tr, 0, a.Occupied) // will gleichzeitig los
		ta, tb := timeline{a.Profile.Points}, timeline{b.Profile.Points}
		end := a.Profile.Halts[len(a.Profile.Halts)-1].D // Zugmitte am Ziel (Straßenbahn: hinter der Halteposition)
		for now := 0.0; now < a.Profile.Duration+b.Delay; now += 1 {
			da, _ := ta.at(now - 0)
			db, _ := tb.at(now - b.Delay)
			if now-b.Delay < 0 || da >= end-1 { // hinten noch nicht los bzw. vorn am Ziel
				continue
			}
			if gap := da - db; gap < tr.Length() {
				t.Fatalf("%v: bei %.0f s überlappen sich die Züge (Abstand der Mitten %.1f m, Zuglänge %.1f m)", ids, now, gap, tr.Length())
			}
		}
	}
}

// Nachbau Arnstadt (Nov. 2026): Halt H, 20 m dahinter Weiche W1, 19 m weiter Weiche W2, dann die
// eingleisige Strecke. Der Gegenzug kommt über die Strecke und biegt an W1 ab. Der erste Wartepunkt
// vor der Strecke lag so, dass der Zug beim Warten schon auf W1 stand; beim Zurückverlegen an den
// Halt wurde die Wartezeit doppelt gezählt (1.781 s statt ≈ 890 s). Jetzt: nur so lange wie nötig.
func TestWaitNotDoubledWhenMovedBack(t *testing.T) {
	nodes := []*network.Node{{ID: 1, Kind: "stop"}, {ID: 2, Kind: "stop"}, {ID: 3, Kind: "switch"}, {ID: 4, Kind: "switch"},
		{ID: 5, Kind: "switch"}, {ID: 6, Kind: "stop"}, {ID: 7, Kind: "stop"}}
	path := func(id int, from, to int64, length float64) *network.Path {
		return &network.Path{ID: id, From: from, To: to, Length: length, Railway: "rail", Gauge: "1435", Maxspeed: 100}
	}
	g := network.New("t", nodes, []*network.Path{path(1, 1, 2, 1000), path(2, 2, 3, 20), path(3, 3, 4, 19),
		path(4, 4, 5, 4000), path(5, 5, 6, 500), path(6, 3, 7, 1000)}, nil, nil, nil)
	ours := network.Route{Steps: []network.Step{{Path: 1, Dir: 1}, {Path: 2, Dir: 1}, {Path: 3, Dir: 1}, {Path: 4, Dir: 1}, {Path: 5, Dir: 1}},
		Halts: []int{0, 1, 5}}
	opp := network.Route{Steps: []network.Step{{Path: 5, Dir: -1}, {Path: 4, Dir: -1}, {Path: 3, Dir: -1}, {Path: 6, Dir: 1}},
		Halts: []int{0, 4}}
	tr, err := NewTrain([]string{"ferkeltaxi", "ferkeltaxi"}, "1435")
	if err != nil {
		t.Fatal(err)
	}
	first := mustBook(t, g, opp, tr, 0, nil)
	b := mustBook(t, g, ours, tr, 0, first.Occupied)
	// so lange muss unser Zug mindestens/höchstens warten: bis der Gegenzug W1 geräumt hat
	var oppW1 Occupation
	for _, o := range first.Occupied {
		if o.Res.Node == 3 {
			oppW1 = o
		}
	}
	free := Occupy(g, ours, Compute(g, ours, tr, nil), tr.Length(), 0, false, 0)
	var ourW1 Occupation
	for _, o := range free {
		if o.Res.Node == 3 {
			ourW1 = o
		}
	}
	ideal := oppW1.To + railBuffer - ourW1.From
	if b.TotalWait() > ideal+60 {
		t.Errorf("Wartezeit %.0f s, nötig wären etwa %.0f s", b.TotalWait(), ideal)
	}
	for _, o := range b.Occupied {
		if o.Res.Node == 3 && o.From < oppW1.To {
			t.Errorf("unser Zug fährt auf W1 (%.0f), bevor der Gegenzug sie geräumt hat (%.0f)", o.From, oppW1.To)
		}
	}
}

// Conflict (Bildfahrplan): gleiche Ressource, zu dicht beieinander – ja; mit Puffer oder anderer
// Ressource – nein; Folgezüge im geteilten Block – nein.
func TestConflict(t *testing.T) {
	a := Occupation{Res: Resource{Block: 1}, Dir: 1, From: 100, To: 200}
	cases := []struct {
		name string
		b    Occupation
		want bool
	}{
		{"überlappt", Occupation{Res: Resource{Block: 1}, Dir: -1, From: 150, To: 250}, true},
		{"Puffer fehlt", Occupation{Res: Resource{Block: 1}, Dir: -1, From: 210, To: 300}, true},
		{"mit Puffer", Occupation{Res: Resource{Block: 1}, Dir: -1, From: 200 + railBuffer + 1, To: 400}, false},
		{"andere Ressource", Occupation{Res: Resource{Block: 2}, Dir: 1, From: 150, To: 250}, false},
	}
	for _, c := range cases {
		if got := Conflict(a, c.b); got != c.want {
			t.Errorf("%s: Conflict = %v, erwartet %v", c.name, got, c.want)
		}
	}
	s1 := Occupation{Res: Resource{Block: 3}, Dir: 1, From: 100, To: 200, Split: true}
	s2 := Occupation{Res: Resource{Block: 3}, Dir: 1, From: 120, To: 220, Split: true}
	if Conflict(s1, s2) {
		t.Error("geteilter Block, gleiche Richtung: Unterblöcke sichern den Abstand – kein Konflikt")
	}
}
