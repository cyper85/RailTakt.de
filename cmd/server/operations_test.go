package main

import (
	"math"
	"testing"
	"time"

	"trainsimulator/internal/game"
	"trainsimulator/internal/network"
	"trainsimulator/internal/store"
)

func testRun(t *testing.T, g *network.Graph, id int, r network.Route, start float64, waits []game.Wait) *activeRun {
	t.Helper()
	tr := rs1(t)
	revs, err := tr.Check(g, r)
	if err != nil {
		t.Fatal(err)
	}
	run := &store.Run{ID: id, VehicleID: id, Route: r, Waits: waits}
	return &activeRun{run: run, train: tr, revs: revs, start: start, prof: game.ComputeWithWaits(g, r, tr, revs, waits)}
}

func waitSum(ws []game.Wait) float64 {
	s := 0.0
	for _, w := range ws {
		s += w.Seconds
	}
	return s
}

// Zwei Züge wollen gleichzeitig über Gleis 1 in Mitte (Gegenrichtung): Der später gebuchte wartet,
// der früher gebuchte nicht – und ein zweiter Durchlauf legt nichts nach (kein Warten im Kreis).
func TestReplanRunsPriority(t *testing.T) {
	g := lineNet(true)
	for _, westID := range []int{1, 2} {
		west := testRun(t, g, westID, routeWE, 0, nil)
		east := testRun(t, g, 3-westID, routeEW1, 60, nil) // gleiches Gleis in Mitte
		active := []*activeRun{west, east}
		if west.run.ID > east.run.ID {
			active = []*activeRun{east, west} // nach Buchung sortiert wie loadActive
		}
		first, later := active[0], active[1]              // früher bzw. später gebucht
		failed, ok := replanRuns(g, active, -1, nil, nil) // vor der Abfahrt: noch keiner im Abschnitt
		if !ok || len(failed) != 0 {
			t.Fatalf("Neuplanung nicht zur Ruhe gekommen (ok=%v, ohne Lösung %d)", ok, len(failed))
		}
		if len(first.run.Waits) != 0 {
			t.Errorf("früher gebuchter Zug wartet: %+v", first.run.Waits)
		}
		if len(later.run.Waits) == 0 || later.run.Waits[0].By != first.run.ID {
			t.Fatalf("später gebuchter Zug wartet nicht auf %d: %+v", first.run.ID, later.run.Waits)
		}
		before := waitSum(later.run.Waits)
		if _, ok := replanRuns(g, active, -1, nil, nil); !ok {
			t.Error("zweiter Durchlauf nicht zur Ruhe gekommen")
		}
		if after := waitSum(later.run.Waits); math.Abs(after-before) > 0.5 || len(first.run.Waits) != 0 {
			t.Errorf("zweiter Durchlauf hat Wartezeit nachgelegt: %.0f → %.0f s", before, after)
		}
	}
}

// Neuplanung nur ab geänderten Fahrten: Ohne geänderte Fahrt bleibt alles, wie es ist; ist der früher
// gebuchte Zug geändert, wird auch der später gebuchte Nachbar (gleicher Abschnitt) neu geplant.
func TestReplanRunsSeeds(t *testing.T) {
	g := lineNet(true)
	first := testRun(t, g, 1, routeEW1, 60, nil)
	later := testRun(t, g, 2, routeWE, 0, nil)
	active := []*activeRun{first, later}
	if _, ok := replanRuns(g, active, -1, nil, map[*activeRun]bool{}); !ok || len(later.run.Waits) != 0 {
		t.Fatalf("ohne geänderte Fahrt neu geplant: %+v", later.run.Waits)
	}
	if _, ok := replanRuns(g, active, -1, nil, map[*activeRun]bool{first: true}); !ok {
		t.Fatal("nicht zur Ruhe gekommen")
	}
	if len(later.run.Waits) == 0 || later.run.Waits[0].By != first.run.ID {
		t.Errorf("Nachbar der geänderten Fahrt nicht neu geplant: %+v", later.run.Waits)
	}
}

// Reservierte Takttrassen zählen bei der Neuplanung; findet ein laufender Zug gegen sie keine Lösung,
// geht er vor (Notfall) statt als Blockade zu gelten.
func TestReplanRunsReservations(t *testing.T) {
	g := lineNet(true)
	tr := rs1(t)
	revs, _ := tr.Check(g, routeEW1)
	res := game.Occupy(g, routeEW1, game.Compute(g, routeEW1, tr, revs), tr.Length(), 60, false, -5)
	run := testRun(t, g, 1, routeWE, 0, nil)
	failed, ok := replanRuns(g, []*activeRun{run}, 0, map[int][]game.Occupation{1: res}, nil)
	if !ok || len(failed) != 0 || len(run.run.Waits) == 0 || run.run.Waits[0].By != -5 {
		t.Errorf("wartet nicht auf die Takttrasse: ok=%v, ohne Lösung %d, Wartehalte %+v", ok, len(failed), run.run.Waits)
	}
}

// Mehrere Wartehalte an derselben Stelle laufen nacheinander ab: der erste ist vorbei (bleibt), der
// zweite läuft gerade (endet jetzt), ein späterer ist noch nicht erreicht (fällt weg).
func TestRelaxWaitsStacked(t *testing.T) {
	g := lineNet(true)
	waits := []game.Wait{{D: 2000, Seconds: 300}, {D: 2000, Seconds: 300}, {D: 8000, Seconds: 100}}
	a := testRun(t, g, 1, routeWE, 0, waits)
	var arr float64
	for _, pw := range a.prof.Waits {
		if math.Abs(pw.D-2000) <= 15 {
			arr = pw.Arr
		}
	}
	if arr == 0 {
		t.Fatalf("Wartehalt bei 2000 m fehlt im Profil: %+v", a.prof.Waits)
	}
	now := time.Now()
	a.start = game.GameTime(now) - (arr + 450) // 450 s nach Ankunft am Wartehalt
	relaxWaits(g, []*activeRun{a}, now)
	got := a.run.Waits
	if len(got) != 2 || got[0].Seconds != 300 || math.Abs(got[1].Seconds-150) > 1 {
		t.Errorf("Wartehalte %+v – erwartet 300 s (vorbei) und 150 s (endet jetzt), der spätere entfällt", got)
	}
}

// Vorrang je Zugpaar: Der später gebuchte Zug steht schon im eingleisigen Abschnitt Westdorf–Mitte,
// den der früher gebuchte Gegenzug noch braucht (der ist noch nicht losgefahren). Er geht vor – auch
// über Gleis 1 in Mitte; der Gegenzug wartet. Früher ließ er dort dem früher gebuchten Vorrang, und
// beide schoben sich in jedem Durchlauf Wartezeit zu, bis einer abgeschleppt wurde.
func TestReplanRunsHolderGoesFirst(t *testing.T) {
	g := lineNet(true)
	east := testRun(t, g, 1, routeEW1, 60, nil) // früher gebucht, fährt in 60 s los
	west := testRun(t, g, 2, routeWE, 0, nil)   // später gebucht, steht schon im Abschnitt
	failed, ok := replanRuns(g, []*activeRun{east, west}, 0, nil, nil)
	if !ok || len(failed) != 0 {
		t.Fatalf("nicht zur Ruhe gekommen (ok=%v, ohne Lösung %d)", ok, len(failed))
	}
	if len(west.run.Waits) != 0 {
		t.Errorf("Zug im Abschnitt wartet: %+v", west.run.Waits)
	}
	if len(east.run.Waits) == 0 || east.run.Waits[0].By != west.run.ID {
		t.Errorf("Gegenzug wartet nicht auf den Zug im Abschnitt: %+v", east.run.Waits)
	}
}

// Gegenüber: Beide Züge stehen schon im eingleisigen Abschnitt, den der andere braucht (Westdorf–Mitte
// bzw. Mitte–Ostdorf, beide über Gleis 1). Keine einzelne Planung scheitert, aber zusammen schieben sie
// sich endlos Wartezeit zu: Das muss als Blockade erkannt werden – gemeldet werden nur die beiden
// beteiligten Züge.
func TestReplanRunsDetectsStandoff(t *testing.T) {
	g := lineNet(true)
	east := testRun(t, g, 1, routeEW1, 0, nil)
	west := testRun(t, g, 2, routeWE, 0, nil)
	failed, ok := replanRuns(g, []*activeRun{east, west}, 1, nil, nil)
	if ok {
		t.Fatal("Gegenüber nicht erkannt – Neuplanung gilt als ruhig")
	}
	if len(failed) == 0 {
		t.Fatal("keine beteiligten Züge gemeldet")
	}
	for _, a := range failed {
		if a != east && a != west {
			t.Errorf("unbeteiligte Fahrt %d gemeldet", a.run.ID)
		}
	}
}

// Abgeschleppt wird nur bei echter Blockade (ein Zug hat schon über 2 Stunden gewartet) – und dann der,
// der am längsten festhängt (nicht irgendein anderer, der sich gerade noch anpasst).
func TestBlockadeVictim(t *testing.T) {
	g := lineNet(true)
	a := testRun(t, g, 1, routeWE, 0, []game.Wait{{D: 2000, Seconds: 600}})
	b := testRun(t, g, 2, routeEW1, 0, nil)
	if v := blockadeVictim([]*activeRun{a, b}); v != nil {
		t.Errorf("abgeschleppt ohne lange Wartezeit: Fahrt %d", v.run.ID)
	}
	a.run.Waits = append(a.run.Waits, game.Wait{D: 2000, Seconds: blockadeWait})
	if v := blockadeVictim([]*activeRun{a, b}); v == nil || v.run.ID != 1 {
		t.Errorf("Blockade: abgeschleppt würde %v, erwartet Fahrt 1 (hängt fest)", v)
	}
	if v := blockadeVictim(nil); v != nil {
		t.Error("ohne Beteiligte abgeschleppt")
	}
}

// Ein unbeteiligter Zug, der sich nur einmal anpasst, gilt nicht als blockiert – auch wenn anderswo
// ein Gegenüber die Neuplanung nicht zur Ruhe kommen lässt.
func TestReplanRunsStandoffOnlyInvolved(t *testing.T) {
	g := lineNet(true)
	east := testRun(t, g, 1, routeEW1, 0, nil)
	west := testRun(t, g, 2, routeWE, 0, nil)
	// dritter Zug, später gebucht, fährt erst 3 Stunden später – hat mit dem Gegenüber nichts zu tun
	follower := testRun(t, g, 3, routeEW, 3*3600, nil)
	failed, ok := replanRuns(g, []*activeRun{east, west, follower}, 1, nil, nil)
	if ok {
		t.Fatal("Gegenüber nicht erkannt")
	}
	for _, a := range failed {
		if a == follower {
			t.Error("unbeteiligter Zug als blockiert gemeldet")
		}
	}
}

// Wartehalt auf eine Fahrt, die nicht mehr unterwegs ist: noch nicht abgewartet → neu planen;
// schon vorbei oder Grund noch da → nichts tun.
func TestStaleWaitPending(t *testing.T) {
	g := lineNet(true)
	a := testRun(t, g, 1, routeWE, 0, []game.Wait{{D: 2000, Seconds: 600, By: 7}, {D: 2000, Seconds: 300, By: 8}})
	var arr float64
	for _, pw := range a.prof.Waits {
		if math.Abs(pw.D-2000) <= 15 {
			arr = pw.Arr
		}
	}
	gone7 := func(by int) bool { return by == 7 }
	if !staleWaitPending(a, arr+100, gone7) {
		t.Error("Wartehalt auf eine angekommene Fahrt läuft noch – sollte neu geplant werden")
	}
	if staleWaitPending(a, arr+700, gone7) {
		t.Error("Wartehalt auf Fahrt 7 ist schon vorbei – nichts zu tun")
	}
	if staleWaitPending(a, arr+100, func(int) bool { return false }) {
		t.Error("Grund noch da – nichts zu tun")
	}
}

// Fahrtrichtung am Ende bzw. Anfang eines Schritts: Ankunft West → Ost in Ostdorf und Abfahrt
// Ost → West dort zeigen in entgegengesetzte Richtungen (gewendet), Weiterfahrt in gleicher Richtung nicht.
func TestHeadingTurn(t *testing.T) {
	g := lineNet(true)
	arrival := routeWE.Steps[len(routeWE.Steps)-1] // auf p6 nach Osten
	ax, ay := heading(g, arrival, true)
	dx, dy := heading(g, routeEW.Steps[0], false) // p6 nach Westen
	if ax*dx+ay*dy >= 0 {
		t.Errorf("Ankunft (%.4f,%.4f) und Rückfahrt (%.4f,%.4f) sollten entgegengesetzt sein", ax, ay, dx, dy)
	}
	sx, sy := heading(g, routeWE.Steps[0], false) // p1 nach Osten
	if ax*sx+ay*sy <= 0 {
		t.Error("gleiche Richtung als gewendet erkannt")
	}
}

// Kette: Zug 1 wartet auf Fahrt 7 (angekommen), Zug 2 wartet auf Zug 1. Fällt die Wartezeit von Zug 1
// weg, fährt er früher – dann ist auch die Wartezeit von Zug 2 (auf die alte Planung von Zug 1)
// überholt und wird zurückgenommen; ein dritter Zug ohne Bezug bleibt, wie er ist.
func TestRelaxStaleChain(t *testing.T) {
	g := lineNet(true)
	now := time.Now()
	nowGame := game.GameTime(now)
	first := testRun(t, g, 1, routeEW1, nowGame-100, []game.Wait{{D: 200, Seconds: 1800, By: 7}})
	second := testRun(t, g, 2, routeWE, nowGame-100, []game.Wait{{D: 4000, Seconds: 2400, By: 1}})
	other := testRun(t, g, 3, routeWE, nowGame-100, []game.Wait{{D: 4000, Seconds: 900, By: 9}})
	gone := func(by int) bool { return by == 7 }
	if !relaxStale(g, []*activeRun{first, second, other}, now, gone) {
		t.Fatal("nichts zurückgenommen")
	}
	if waitSum(first.run.Waits) >= 1800 {
		t.Errorf("Zug 1 wartet weiter auf die angekommene Fahrt: %+v", first.run.Waits)
	}
	if waitSum(second.run.Waits) >= 2400 {
		t.Errorf("Zug 2 wartet weiter auf die alte Planung von Zug 1: %+v", second.run.Waits)
	}
	if waitSum(other.run.Waits) != 900 {
		t.Errorf("unbeteiligter Zug verändert: %+v", other.run.Waits)
	}
}

// Ein Zug ist gerade losgefahren; die Takttrasse des nächsten Zuges auf demselben Weg beginnt kurz
// danach. Der laufende Zug darf nicht anhalten, um sie „vorbeizulassen“ – ihr Zug steht hinter ihm und
// käme nicht vorbei (Lobeda-Ost im 2-min-Takt: Stillstand, bis die Trasse verfällt, dann die nächste).
func TestReplanRunsIgnoresReservationBehind(t *testing.T) {
	g := lineNet(true)
	tr := rs1(t)
	revs, _ := tr.Check(g, routeWE)
	follower := game.Occupy(g, routeWE, game.Compute(g, routeWE, tr, revs), tr.Length(), 60, false, -6)
	a := testRun(t, g, 1, routeWE, 0, nil)
	failed, ok := replanRuns(g, []*activeRun{a}, 10, map[int][]game.Occupation{1: follower}, nil)
	if !ok || len(failed) != 0 || len(a.run.Waits) != 0 {
		t.Errorf("laufender Zug wartet auf die Takttrasse hinter ihm: ok=%v, ohne Lösung %d, Wartehalte %+v", ok, len(failed), a.run.Waits)
	}
	// Noch nicht losgefahren (in keinem Abschnitt): Eine Trasse kurz vor ihm zählt weiter – er wartet.
	b := testRun(t, g, 2, routeWE, 100, nil)
	ahead := game.Occupy(g, routeWE, game.Compute(g, routeWE, tr, revs), tr.Length(), 90, false, -7)
	if _, ok := replanRuns(g, []*activeRun{b}, 0, map[int][]game.Occupation{2: ahead}, nil); !ok || len(b.run.Waits) == 0 || b.run.Waits[0].By != -7 {
		t.Errorf("vor der Abfahrt wartet der Zug nicht auf die Trasse vor ihm: ok=%v, Wartehalte %+v", ok, b.run.Waits)
	}
}

// Abfahrt am Bahnsteig: Die Takttrasse eines Folgezuges vom selben Gleis zählt nicht (er steht hinter
// uns), eine Takttrasse auf einem anderen Weg – hier entgegen, durch Gleis 1 in Mitte – weiter.
func TestWithoutReservationsBehindStart(t *testing.T) {
	g := lineNet(true)
	tr := rs1(t)
	revs, _ := tr.Check(g, routeWE)
	follower := game.Occupy(g, routeWE, game.Compute(g, routeWE, tr, revs), tr.Length(), 1060, false, -6)
	revsEW, _ := tr.Check(g, routeEW1)
	other := game.Occupy(g, routeEW1, game.Compute(g, routeEW1, tr, revsEW), tr.Length(), 1100, false, -7)
	running := []game.Occupation{{Res: game.Resource{Block: 99}, From: 900, To: 1200, RunID: 3}}
	booked := append(append(append([]game.Occupation(nil), follower...), other...), running...)
	got := withoutReservationsBehindStart(g, routeWE, tr, booked, 1000)
	ids := map[int]bool{}
	for _, o := range got {
		ids[o.RunID] = true
	}
	if ids[-6] || !ids[-7] || !ids[3] {
		t.Errorf("übrig: %v – erwartet ohne Folgezug (−6), mit Gegenzug (−7) und laufender Fahrt (3)", ids)
	}
}

// holds: Zwei Straßenbahnen in gleicher Richtung im selben Block (auf Sicht hintereinander) stehen sich
// nicht im Weg; eine Gegenbahn oder ein gemeinsamer Sichtabschnitt schon.
func TestHoldsSharedBlock(t *testing.T) {
	block := game.Resource{Block: 7}
	ahead := []game.Occupation{{Res: block, Dir: 1, From: 0, To: 100, Tram: true, Split: true}}
	behind := []game.Occupation{{Res: block, Dir: 1, From: 20, To: 120, Tram: true, Split: true}}
	opposite := []game.Occupation{{Res: block, Dir: -1, From: 200, To: 300, Tram: true, Split: true}}
	if holds(ahead, behind, 50) || holds(behind, ahead, 50) {
		t.Error("Straßenbahnen auf Sicht hintereinander stehen sich im Weg")
	}
	if !holds(ahead, opposite, 50) {
		t.Error("Gegenbahn: Block nicht als belegt erkannt")
	}
	sight := game.Resource{Block: 7, Sub: 2}
	if !holds([]game.Occupation{{Res: sight, Dir: 1, From: 0, To: 100, Tram: true, Split: true}},
		[]game.Occupation{{Res: sight, Dir: 1, From: 80, To: 160, Tram: true, Split: true}}, 50) {
		t.Error("gemeinsamer Sichtabschnitt nicht als belegt erkannt")
	}
}

// Zwei Züge stehen hintereinander am selben Startbahnsteig (beide warten noch auf die Abfahrt) und
// fahren in dieselbe Richtung: Der vordere fährt einfach los – er wartet nicht darauf, dass der
// hintere den Abschnitt räumt, in dem beide stehen.
func TestReplanRunsLeaderIgnoresFollower(t *testing.T) {
	g := lineNet(true)
	for _, leaderID := range []int{1, 2} {
		leader := testRun(t, g, leaderID, routeWE, 0, []game.Wait{{D: 0, Seconds: 300}})
		follower := testRun(t, g, 3-leaderID, routeWE, 0, []game.Wait{{D: 0, Seconds: 600}})
		active := []*activeRun{leader, follower}
		if leaderID == 2 {
			active = []*activeRun{follower, leader}
		}
		failed, ok := replanRuns(g, active, 10, nil, nil)
		if !ok || len(failed) != 0 {
			t.Errorf("vorderer Zug %d: nicht zur Ruhe gekommen (ok=%v, ohne Lösung %d)", leaderID, ok, len(failed))
		}
		if s := waitSum(leader.run.Waits); s > 300.5 {
			t.Errorf("vorderer Zug %d wartet auf den hinteren: %+v", leaderID, leader.run.Waits)
		}
	}
}
