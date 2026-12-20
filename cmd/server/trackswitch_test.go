package main

import (
	"errors"
	"testing"

	"trainsimulator/internal/game"
	"trainsimulator/internal/network"
)

// Testnetz aus internal/network (Bahnhof Mitte mit Gleis 1 über p2/p3 und Gleis 2 über p4/p5):
// festes Gleis 2 wechselt erst ab fixedSwitchGain Gewinn und nur bei Wartezeit, „Gleis egal“ schon bei
// kleinem Gewinn.
func TestPickTracks(t *testing.T) {
	g := lineNet(true)
	fixed := network.Route{Steps: []network.Step{{Path: 1, Dir: 1}, {Path: 4, Dir: 1}, {Path: 5, Dir: 1}, {Path: 6, Dir: 1}}, Halts: []int{0, 2, 4}}
	via1 := func(r network.Route) bool { return r.Steps[1].Path == 2 }
	// try: Gleis 2 kommt mit wait Wartezeit bei 1000 an, Gleis 1 bei alt
	pick := func(r network.Route, wait, alt float64) bool {
		got, _, err := pickTracks(g, r, switchOpts{}, func(r network.Route) (int, float64, float64, error) {
			if via1(r) {
				return 0, alt, 0, nil
			}
			return 0, 1000, wait, nil
		})
		if err != nil {
			t.Fatal(err)
		}
		return via1(got)
	}
	if pick(fixed, 300, 900) {
		t.Error("festes Gleis: 100 s Gewinn reichen nicht")
	}
	if !pick(fixed, 300, 850) {
		t.Error("festes Gleis: 150 s Gewinn sollten reichen")
	}
	if pick(fixed, 100, 500) {
		t.Error("festes Gleis: ohne 2 min Wartezeit kein Wechsel")
	}
	free := fixed
	free.AnyTrack = []int{2}
	if !pick(free, 10, 990) {
		t.Error("Gleis egal: 10 s Gewinn sollten reichen")
	}
	if pick(free, 0, 990) {
		t.Error("Gleis egal ohne Wartezeit (Takttrasse): kein Wechsel")
	}
	// Geplantes Gleis nicht buchbar: jedes buchbare andere
	got, _, err := pickTracks(g, fixed, switchOpts{}, func(r network.Route) (int, float64, float64, error) {
		if via1(r) {
			return 0, 5000, 0, nil
		}
		return 0, 0, 0, errors.New("belegt")
	})
	if err != nil || !via1(got) {
		t.Errorf("Ausweichen bei belegtem Gleis: %v", err)
	}
	// Umlauf: Ziel bleibt
	end := network.Route{Steps: []network.Step{{Path: 1, Dir: 1}, {Path: 4, Dir: 1}}, Halts: []int{0, 2}}
	got, _, _ = pickTracks(g, end, switchOpts{skip: func(sp network.SwitchPos) bool { return sp.Halt && sp.Pos == 2 }},
		func(r network.Route) (int, float64, float64, error) {
			if r.Steps[1].Path == 2 {
				return 0, 100, 0, nil
			}
			return 0, 1000, 900, nil
		})
	if got.Steps[1].Path != 4 {
		t.Error("Ziel im Umlauf darf nicht wechseln")
	}
}

// fakeBooking: Ergebnis mit Konfliktstellen (wie game.Booking).
type fakeBooking struct{ at []float64 }

func (f fakeBooking) ConflictPositions() []float64 { return f.at }

// Gleiswechsel nur dort, wo ein Konflikt im geänderten Bereich liegt: Mitte (Gleis 1 statt 2) ändert
// den Weg zwischen 5000 und 5600 m. Ein Konflikt bei 9000 m (auf der Strecke nach Ostdorf) – der
// Bahnsteig in Mitte wird gar nicht erst probiert; einer an der Einfahrt nach Mitte schon.
func TestPickTracksOnlyNearConflicts(t *testing.T) {
	g := lineNet(true)
	r := network.Route{Steps: []network.Step{{Path: 1, Dir: 1}, {Path: 4, Dir: 1}, {Path: 5, Dir: 1}, {Path: 6, Dir: 1}}, Halts: []int{0, 2, 4},
		AnyTrack: []int{2}}
	if from, to := changedRange(g, r, network.Route{Steps: []network.Step{{Path: 1, Dir: 1}, {Path: 2, Dir: 1}, {Path: 3, Dir: 1}, {Path: 6, Dir: 1}}}); from != 5000 || to != 5600 {
		t.Errorf("geänderter Bereich %v–%v m, erwartet 5000–5600", from, to)
	}
	for _, c := range []struct {
		at    float64
		tries bool
	}{{9000, false}, {4900, true}, {5300, true}} {
		tried := false
		_, _, err := pickTracks(g, r, switchOpts{}, func(v network.Route) (fakeBooking, float64, float64, error) {
			if v.Steps[1].Path == 2 {
				tried = true
				return fakeBooking{}, 900, 0, nil
			}
			return fakeBooking{at: []float64{c.at}}, 1000, 300, nil
		})
		if err != nil {
			t.Fatal(err)
		}
		if tried != c.tries {
			t.Errorf("Konflikt bei %.0f m: probiert %v, erwartet %v", c.at, tried, c.tries)
		}
	}
}

// Takttrasse: Kreuzung in Mitte. Der Gegenzug belegt Gleis 1 (fest geplant) – statt zu warten, bis er
// auch die Strecke nach Westdorf geräumt hat, kreuzt der Zug auf Gleis 2.
func TestPlanSlotSwitchesTrack(t *testing.T) {
	g, chain := testChain(t)
	const slot = 1000.0
	tr := rs1(t)
	revs, _ := tr.Check(g, routeEW1)
	other := game.Occupy(g, routeEW1, game.Compute(g, routeEW1, tr, revs), tr.Length(), slot, false, 77)
	// ohne Ausweichen: so lange müsste er warten
	revs, _ = tr.Check(g, routeWE)
	stay, err := game.Book(g, routeWE, tr, revs, slot+chain[0].off, other)
	if err != nil {
		t.Fatal(err)
	}
	plans, _, err := planSlot(g, chain, slot, 0, other, nil)
	if err != nil || len(plans) == 0 || plans[0].idx != 0 {
		t.Fatalf("%v %+v", err, plans)
	}
	p := plans[0]
	if p.route.Steps[1].Path != 4 {
		t.Fatalf("nicht ausgewichen (Wartezeit fest %.0f s): %+v", stay.TotalWait(), p.route.Steps)
	}
	if got := p.booking.Delay + p.booking.Profile.Duration; got > stay.Delay+stay.Profile.Duration-fixedSwitchGain {
		t.Errorf("Ausweichen bringt zu wenig: %.0f gegen %.0f", got, stay.Delay+stay.Profile.Duration)
	}
	if ch, n := g.TrackChanges(routeWE, p.route); len(ch) != 1 || n != 2 {
		t.Errorf("Gleiswechsel %v von %d", ch, n)
	}
}
