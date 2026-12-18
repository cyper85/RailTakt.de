package game

import (
	"strings"
	"testing"

	"trainsimulator/internal/network"
)

// Gütergleisharfe: Strecke A ─1─ Weiche W ─2 (Bahnhofsgleis, room m)─ X; von W zweigt rückwärts das
// Ladegleis 3 zur Ladestelle L ab (Sägefahrt: über W hinaus bis X, wenden, nach L drücken).
// inZone: W und X liegen in einem Bahnhofsbereich; service: Art des Gleises W–X (yard = Rangiergleis).
func yardGraph(room float64, inZone bool, service string) *network.Graph {
	nodes := []*network.Node{
		{ID: 1, Kind: "stop", CanReverse: true}, {ID: 2, Kind: "switch"}, {ID: 3, Kind: "joint"},
		{ID: 4, Kind: "stop", CanReverse: true},
	}
	pt := func(id int, from, to int64, length float64, service string) *network.Path {
		return &network.Path{ID: id, From: from, To: to, Length: length, Service: service, Railway: "rail", Gauge: "1435",
			Maxspeed: 60, Electrified: "no", NodeIDs: []int64{from, to}, Coords: [][2]float64{{11, 51}, {11.01, 51}}}
	}
	paths := []*network.Path{pt(1, 1, 2, 2000, ""), pt(2, 2, 3, room, service), pt(3, 2, 4, 300, "siding")}
	trans := []network.Transition{
		{Node: 2, A: network.End{Path: 1, End: 1}, B: network.End{Path: 2, End: 0}}, // Strecke ↔ Bahnhofsgleis
		{Node: 2, A: network.End{Path: 2, End: 0}, B: network.End{Path: 3, End: 0}}, // Bahnhofsgleis ↔ Ladegleis (Sägefahrt)
	}
	stops := []*network.Stop{{ID: 1, Node: 1, Name: "A"}, {ID: 2, Node: 4, Name: "Ladestelle"}}
	var zones []*network.Zone
	if inZone {
		zones = []*network.Zone{{ID: 1, Name: "Güterbahnhof", Nodes: map[int64]bool{2: true, 3: true}, Paths: map[int]bool{2: true}}}
	}
	return network.New("t", nodes, paths, trans, stops, zones)
}

// A → W → X, wenden, zurück über W ins Ladegleis bis L
var sawRoute = network.Route{
	Steps: []network.Step{{Path: 1, Dir: 1}, {Path: 2, Dir: 1}, {Path: 2, Dir: -1}, {Path: 3, Dir: 1}},
	Halts: []int{0, 4},
}

func TestShuntOnlyInStation(t *testing.T) {
	cases := []struct {
		name    string
		inZone  bool
		service string
		ok      bool
	}{
		{"im Bahnhofsbereich", true, "", true},
		{"Rangiergleis außerhalb des Bereichs", false, "yard", true},
		{"Abstellgleis außerhalb des Bereichs", false, "siding", true},
		{"Streckengleis", false, "", false},
		{"Anschlussgleis (Werksgleis mit eigener Weiche)", false, "spur", true},
	}
	for _, c := range cases {
		err := yardGraph(400, c.inZone, c.service).Validate(sawRoute)
		if (err == nil) != c.ok {
			t.Errorf("%s: Fehler %v, erlaubt erwartet: %v", c.name, err, c.ok)
		}
	}
}

func TestShuntTrainMustClearSwitch(t *testing.T) {
	short, err := NewTrain([]string{"diesellok", "kesselwagen", "kesselwagen"}, "")
	if err != nil {
		t.Fatal(err)
	}
	g := yardGraph(short.Length()+20, true, "yard")
	if _, err := short.Check(g, sawRoute); err != nil {
		t.Errorf("Zug passt hinter die Weiche, trotzdem: %v", err)
	}
	g = yardGraph(short.Length()-20, true, "yard")
	if _, err := short.Check(g, sawRoute); err == nil || !strings.HasPrefix(err.Error(), "err.shuntTooShort") || !strings.Contains(err.Error(), "Güterbahnhof") {
		t.Errorf("zu kurzes Gleis: Fehler %v, erwartet „Rangierwende in Güterbahnhof …“", err)
	}
}

// Ladestelle ohne Bahnhof (wie Ebeleben): Strecke A ─1─ Abzweig ─2 (Anschlussgleis)─ Harfe H ─3─ L (Ladestelle,
// Stumpfgleis); harp: an H liegt ein Nachbargleis 4 (Gleisharfe zum Umsetzen).
func sidingGraph(harp bool) *network.Graph {
	nodes := []*network.Node{
		{ID: 1, Kind: "stop", CanReverse: true}, {ID: 2, Kind: "switch"}, {ID: 3, Kind: "switch"},
		{ID: 4, Kind: "end", CanReverse: true}, {ID: 5, Kind: "end", CanReverse: true},
	}
	pt := func(id int, from, to int64, length float64, service string) *network.Path {
		return &network.Path{ID: id, From: from, To: to, Length: length, Service: service, Railway: "rail", Gauge: "1435",
			Maxspeed: 60, Electrified: "no", NodeIDs: []int64{from, to}, Coords: [][2]float64{{11, 51}, {11.01, 51}}}
	}
	paths := []*network.Path{pt(1, 1, 2, 2000, ""), pt(2, 2, 3, 800, "spur"), pt(3, 3, 4, 200, "spur")}
	trans := []network.Transition{
		{Node: 2, A: network.End{Path: 1, End: 1}, B: network.End{Path: 2, End: 0}},
		{Node: 3, A: network.End{Path: 2, End: 1}, B: network.End{Path: 3, End: 0}},
	}
	if harp {
		paths = append(paths, pt(4, 3, 5, 200, "spur"))
		trans = append(trans, network.Transition{Node: 3, A: network.End{Path: 2, End: 1}, B: network.End{Path: 4, End: 0}})
	}
	stops := []*network.Stop{{ID: 1, Node: 1, Name: "A"}, {ID: 2, Node: 4, Name: "Ladestelle"}}
	return network.New("t", nodes, paths, trans, stops, nil)
}

func TestRunAroundInTrackHarp(t *testing.T) {
	train, err := NewTrain([]string{"diesellok", "silowagen", "silowagen"}, "")
	if err != nil {
		t.Fatal(err)
	}
	// hin zur Ladestelle (Lok vorn), dort Kopf machen, zurück auf die Strecke
	r := network.Route{
		Steps: []network.Step{{Path: 1, Dir: 1}, {Path: 2, Dir: 1}, {Path: 3, Dir: 1}, {Path: 3, Dir: -1}, {Path: 2, Dir: -1}, {Path: 1, Dir: -1}},
		Halts: []int{0, 3, 6},
	}
	revs, err := train.Check(sidingGraph(true), r)
	if err != nil {
		t.Fatalf("mit Gleisharfe: %v", err)
	}
	around := false
	for _, rv := range revs {
		around = around || rv.RunAround
	}
	if !around {
		t.Errorf("mit Gleisharfe: Lok setzt nicht um (%+v)", revs)
	}
	if _, err := train.Check(sidingGraph(false), r); err == nil || !strings.HasPrefix(err.Error(), "err.pushLine") {
		t.Errorf("ohne Gleisharfe: Fehler %v, erwartet Schiebefahrt-Hinweis", err)
	}
}
