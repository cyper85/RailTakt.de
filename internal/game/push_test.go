package game

import (
	"strings"
	"testing"

	"trainsimulator/internal/network"
)

// Testnetz: A ──p1 (10 km)── B ──p4 (200 m)── J ──p3 (10 km)── C
//
//	(Bahnhof)     └──p2 (800 m, Anschlussgleis)── L (Prellbock, Ladestelle)
//
// Der Bahnhofsbereich B umfasst B, die Weiche J und p4. withZone = false: B ist nur ein Haltepunkt.
func pushGraph(withZone bool) *network.Graph {
	nodes := []*network.Node{{ID: 1, Kind: "stop", CanReverse: true}, {ID: 2, Kind: "stop", CanReverse: true},
		{ID: 5, Kind: "switch"}, {ID: 4, Kind: "stop", CanReverse: true}, {ID: 3, Kind: "end", CanReverse: true}}
	path := func(id int, from, to int64, length float64, service string) *network.Path {
		return &network.Path{ID: id, From: from, To: to, Length: length, Railway: "rail", Gauge: "1435", Maxspeed: 100,
			Service: service, NodeIDs: []int64{from, to}, Coords: [][2]float64{{11, 51}, {11.01, 51}}}
	}
	paths := []*network.Path{path(1, 1, 2, 10000, ""), path(4, 2, 5, 200, ""), path(3, 5, 4, 10000, ""), path(2, 5, 3, 800, "spur")}
	trans := []network.Transition{
		{Node: 2, A: network.End{Path: 1, End: 1}, B: network.End{Path: 4, End: 0}},
		{Node: 5, A: network.End{Path: 4, End: 1}, B: network.End{Path: 3, End: 0}},
		{Node: 5, A: network.End{Path: 4, End: 1}, B: network.End{Path: 2, End: 0}},
	}
	stops := []*network.Stop{{ID: 1, Node: 1, Name: "A"}, {ID: 2, Node: 2, Name: "B"}, {ID: 3, Node: 4, Name: "C"}, {ID: 4, Node: 3, Name: "Werk"}}
	var zones []*network.Zone
	if withZone {
		zones = []*network.Zone{{ID: 1, Name: "B", Nodes: map[int64]bool{2: true, 5: true}, Paths: map[int]bool{4: true}}}
	}
	return network.New("t", nodes, paths, trans, stops, zones)
}

func freightTrain(t *testing.T) Train {
	t.Helper()
	tr, err := NewTrain([]string{"diesellok", "kesselwagen", "kesselwagen", "kesselwagen"}, "")
	if err != nil {
		t.Fatal(err)
	}
	return tr
}

func steps(s ...int) []network.Step {
	var out []network.Step
	for i := 0; i+1 < len(s); i += 2 {
		out = append(out, network.Step{Path: s[i], Dir: s[i+1]})
	}
	return out
}

// Von C kommend: im Bahnhof B Kopf machen und ins Anschlussgleis schieben (kein Umsetzen).
func TestPushIntoSiding(t *testing.T) {
	g := pushGraph(true)
	tr := freightTrain(t)
	r := network.Route{Steps: steps(3, -1, 4, -1, 4, 1, 2, 1), Halts: []int{0, 4}}
	revs, err := tr.Check(g, r)
	if err != nil {
		t.Fatal(err)
	}
	if len(revs) != 1 || !revs[0].PushAfter || revs[0].RunAround {
		t.Fatalf("Wende in B: %+v – erwartet Kopf machen und schieben", revs)
	}
	if !tr.EndPushing(revs) {
		t.Error("am Ende sollte der Zug geschoben stehen")
	}
	// Geschoben höchstens 25 km/h: das letzte Stück (1 km) dauert mindestens 1000 m / (25/3,6) s
	prof := Compute(g, r, tr, revs)
	slow := 1000 / (pushVmax / 3.6)
	pushStart := 0.0 // Wende nach 10 km + 200 m: ab dort 1 km geschoben
	for _, p := range prof.Points {
		if p.D <= 10200+1 {
			pushStart = p.T // letzter Punkt an der Wende = nach der Wendezeit
		}
	}
	if prof.Duration-pushStart < slow*0.9 {
		t.Errorf("Schiebeabschnitt %.0f s, erwartet mindestens %.0f s", prof.Duration-pushStart, slow)
	}
}

// Vorwärts ins Anschlussgleis, am Prellbock wenden, herausschieben – und zurück nach A: Vor der
// Ausfahrt auf die Strecke setzt die Lok im Bahnhofsbereich um.
func TestPushOutAndRunAroundBeforeMainLine(t *testing.T) {
	g := pushGraph(true)
	tr := freightTrain(t)
	r := network.Route{Steps: steps(1, 1, 4, 1, 2, 1, 2, -1, 4, -1, 1, -1), Halts: []int{0, 6}}
	revs, err := tr.Check(g, r)
	if err != nil {
		t.Fatal(err)
	}
	if len(revs) != 2 || !revs[0].PushAfter || revs[0].Pos != 3 || !revs[1].InPlace || !revs[1].RunAround || revs[1].Pos != 5 {
		t.Fatalf("erwartet: am Prellbock schieben, vor p1 umsetzen – %+v", revs)
	}
	prof := Compute(g, r, tr, revs)
	if len(prof.Reversals) != 1 || len(prof.Arounds) != 1 {
		t.Errorf("Profil: Wenden %v, Umsetzen %v", prof.Reversals, prof.Arounds)
	}
	if tr.EndPushing(revs) {
		t.Error("nach dem Umsetzen läuft der Zug wieder gezogen")
	}
}

// Ohne Bahnhofsbereich darf der geschobene Zug nicht auf die Strecke.
func TestPushNotOnMainLine(t *testing.T) {
	g := pushGraph(false)
	tr := freightTrain(t)
	r := network.Route{Steps: steps(1, 1, 4, 1, 2, 1, 2, -1, 4, -1, 1, -1), Halts: []int{0, 6}}
	if _, err := tr.Check(g, r); err == nil || !strings.HasPrefix(err.Error(), "err.pushLine") {
		t.Errorf("erwartet Fehler zur Schiebefahrt, bekommen %v", err)
	}
	// Am Prellbock wenden und auf der Strecke weiterfahren war früher dank Umsetzen an der
	// Ladestelle möglich – jetzt nicht mehr.
}

// Beginnt der Zug geschoben (vorher hineingeschoben) und wendet am Anfang, zieht er.
func TestPushStartAndPullOut(t *testing.T) {
	g := pushGraph(true)
	tr := freightTrain(t)
	tr.PushStart = true
	// Vom Werk aus (Zug steht geschoben, Lok hinten) – geht es geschoben weiter Richtung Strecke,
	// setzt die Lok in B um.
	r := network.Route{Steps: steps(2, -1, 4, -1, 1, -1), Halts: []int{0, 3}}
	revs, err := tr.Check(g, r)
	if err != nil || len(revs) != 1 || !revs[0].InPlace {
		t.Fatalf("revs %+v, err %v", revs, err)
	}
	if !Compute(g, r, tr, revs).PushStart {
		t.Error("Profil sollte mit geschobenem Zug beginnen")
	}
}

// Zu lange Schiebefahrt und Straßenbahn.
func TestPushLimits(t *testing.T) {
	g := pushGraph(true)
	g.Paths[2].Length = 3500
	tr := freightTrain(t)
	r := network.Route{Steps: steps(3, -1, 4, -1, 4, 1, 2, 1), Halts: []int{0, 4}}
	revs, err := tr.Check(g, r)
	// Schieben ginge nicht (zu lang) – also setzt die Lok in B um und fährt vorwärts hinein.
	if err != nil || len(revs) != 1 || !revs[0].RunAround || revs[0].PushAfter {
		t.Fatalf("revs %+v, err %v", revs, err)
	}
	// Vorwärts hinein, am Ende wenden: 3,5 km schieben ist zu weit.
	r2 := network.Route{Steps: steps(1, 1, 4, 1, 2, 1, 2, -1), Halts: []int{0, 4}}
	if _, err := tr.Check(g, r2); err == nil || !strings.HasPrefix(err.Error(), "err.pushTooFar") {
		t.Errorf("erwartet Fehler zur Länge, bekommen %v", err)
	}
}
