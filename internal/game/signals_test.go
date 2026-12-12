package game

import (
	"testing"

	"trainsimulator/internal/network"
)

// Zugsicherung: VDE 8 nur mit ETCS (und Freischaltung), über 160 km/h nur mit LZB oder ETCS.
func TestSignals(t *testing.T) {
	nodes := []*network.Node{{ID: 1}, {ID: 2}}
	line := func(sig string) (*network.Graph, network.Route) {
		p := &network.Path{ID: 1, From: 1, To: 2, Length: 20000, Railway: "rail", Usage: "main", Maxspeed: 300,
			Signals: network.ParseSignals(sig)}
		return network.New("t", nodes, []*network.Path{p}, nil, nil, nil),
			network.Route{Steps: []network.Step{{Path: 1, Dir: 1}}, Halts: []int{0, 1}}
	}
	vde8, r := line("etcs")
	lzb, _ := line("lzb;pzb")
	untagged, _ := line("") // ältere Importe: gilt als LZB-Strecke

	ice := train(t, "ice4")
	if _, err := ice.Check(vde8, r); err == nil {
		t.Fatal("ICE 4 ohne Freischaltung auf VDE 8")
	}
	ice.ETCS = true
	if _, err := ice.Check(vde8, r); err != nil {
		t.Fatalf("ICE 4 mit ETCS: %v", err)
	}
	ice.ETCS = false
	if _, err := ice.Check(lzb, r); err != nil {
		t.Fatalf("ICE 4 auf LZB-Strecke: %v", err)
	}
	// Bestandsschutz: auf LZB-Strecken und ungetaggten Strecken volle Geschwindigkeit ohne Freischaltung
	for name, g := range map[string]*network.Graph{"LZB": lzb, "ohne Angabe": untagged} {
		if !ice.CabSignalled(g.Paths[1]) {
			t.Errorf("ICE 4 auf %s nicht mit Führerraumsignalisierung", name)
		}
	}
	// ein Zug ohne LZB/ETCS fährt höchstens 160 km/h
	flying, err := NewTrain([]string{"lner_a3"}, "1435") // 161 km/h, nur PZB
	if err != nil {
		t.Fatal(err)
	}
	if flying.CabSignalled(lzb.Paths[1]) {
		t.Fatal("Flying Scotsman mit LZB")
	}
	revs, err := flying.Check(lzb, r)
	if err != nil {
		t.Fatal(err)
	}
	prof := Compute(lzb, r, flying, revs)
	if v := 20000 / prof.Duration * 3.6; v > 160.5 {
		t.Fatalf("PZB-Zug %.1f km/h im Schnitt, höchstens 160 erwartet", v)
	}
	// Wendezug: der Steuerwagen ohne ETCS nimmt dem Zug das ETCS
	mixed, err := NewTrain([]string{"vectron_ac", "reisezugwagen", "dosto_steuer"}, "1435")
	if err == nil {
		mixed.ETCS = true
		if mixed.Signals()&network.SigETCS != 0 {
			t.Fatal("Wendezug mit Doppelstock-Steuerwagen hat ETCS")
		}
	}
	// Güterzug mit Vectron auf VDE 8 (Container 120 km/h)
	freight, err := NewTrain([]string{"vectron_ac", "containerwagen", "containerwagen"}, "1435")
	if err != nil {
		t.Fatal(err)
	}
	freight.ETCS = true
	if _, err := freight.Check(vde8, r); err != nil {
		t.Fatalf("Containerzug mit Vectron: %v", err)
	}
}

func TestETCSOnly(t *testing.T) {
	for _, c := range []struct {
		sig   string
		speed float64
		want  bool
	}{{"etcs", 300, true}, {"etcs;pzb", 300, false}, {"etcs;lzb", 300, false}, {"etcs", 160, false}, {"", 300, false}} {
		p := &network.Path{Railway: "rail", Maxspeed: c.speed, Signals: network.ParseSignals(c.sig)}
		if got := p.ETCSOnly(); got != c.want {
			t.Errorf("%q bei %.0f km/h: %v, erwartet %v", c.sig, c.speed, got, c.want)
		}
	}
	if got := network.ProtectionFromTags(map[string]string{"railway:etcs": "2", "railway:lzb": "no", "railway:pzb": "yes"}); got != "etcs;pzb" {
		t.Errorf("Tags → %q", got)
	}
}
