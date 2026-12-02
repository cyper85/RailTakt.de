package freight

import (
	"math"
	"testing"
)

// Spurwechsel: Steinbruch a an der Schmalspur (Netz 2), Betonwerk d an der Regelspur (Netz 1).
// Umladestelle: Schmalspurbahnhof ts (Netz 2) neben dem Regelspurbahnhof tr (Netz 1). Ein Schmalspurzug
// bringt die Ladung nach ts (abgerechnet abzüglich Umladegebühr), nach der Umladezeit nimmt ein
// Regelspurzug sie in tr auf und fährt sie zum Ziel.
func transferEngine() *Engine {
	e := NewEngine()
	e.SetCustomers(0, []Customer{
		{Key: "a", Name: "Steinbruch", Category: "steine", Lon: 10.0, Lat: 51.0, AreaHa: 30, Nets: []int{2}},
		{Key: "ts", Name: "Umladen Schmalspur", Kind: KindTransfer, Lon: 10.5, Lat: 51.0, Nets: []int{2}, Links: []Link{{Key: "tr", Net: 1}}},
		{Key: "tr", Name: "Umladen Regelspur", Kind: KindTransfer, Lon: 10.501, Lat: 51.0, Nets: []int{1}, Links: []Link{{Key: "ts", Net: 2}}},
		{Key: "d", Name: "Betonwerk", Category: "baustoff", Lon: 10.9, Lat: 51.0, AreaHa: 10, Nets: []int{1}},
		{Key: "x", Name: "Betonwerk (Insel)", Category: "baustoff", Lon: 10.3, Lat: 51.0, AreaHa: 10, Nets: []int{3}},
	})
	return e
}

func TestTransferReachability(t *testing.T) {
	e := transferEngine()
	if relOf(e, "a", "d", "kies") == nil {
		t.Error("Ziel im Regelspurnetz über die Umladestelle nicht angeboten")
	}
	if relOf(e, "a", "x", "kies") != nil {
		t.Error("Ziel in einem unverbundenen Netz angeboten")
	}
}

func TestTransferBetweenGauges(t *testing.T) {
	e := transferEngine()
	r := relOf(e, "a", "d", "kies")
	r.W = 6 // mehr als Wagen da sind (verfällt bis zur Abfahrt etwas)
	wagons := map[string]int{string(CargoBulk): 4}
	now := 1000.0
	// Schmalspurzug a → ts: lädt über die Umladestelle (das Ziel liegt nicht in seinem Netz)
	res := e.Halt(HaltInput{Now: now, Halts: []string{"a", "ts"}, Index: 0, Capacity: wagons, Net: 2})
	if res.Loaded != 4 || res.Load[0].Via != "ts" {
		t.Fatalf("Beladen zur Umladestelle: %+v", res)
	}
	res = e.Halt(HaltInput{Now: now + 600, Halts: []string{"a", "ts"}, Index: 1, Load: res.Load, Capacity: wagons, Net: 2})
	leg1 := 4*GoodByID("kies").Freight(Kilometers(10.0, 51.0, 10.5, 51.0)) - 4*TransferFee
	if res.Unloaded != 4 || math.Abs(res.Revenue-leg1) > 0.01 {
		t.Fatalf("Umladen: entladen %d, Fracht %.2f (erwartet %.2f mit Umladegebühr)", res.Unloaded, res.Revenue, leg1)
	}
	if info, _ := e.InfoAt("tr", now+600); info.Waiting != 4 {
		t.Errorf("auf der Regelspurseite warten %.0f Wagen, erwartet 4", info.Waiting)
	}
	// Ein Schmalspurzug in tr dürfte sie nicht nehmen (anderes Netz) – und vor der Umladezeit niemand
	ready := now + 600 + TransferDelay + 1
	if early := e.Halt(HaltInput{Now: now + 700, Halts: []string{"tr", "d"}, Index: 0, Capacity: wagons, Net: 1}); early.Loaded != 0 {
		t.Errorf("vor Ende der Umladezeit geladen: %+v", early)
	}
	if wrong := e.Halt(HaltInput{Now: ready, Halts: []string{"tr", "d"}, Index: 0, Capacity: wagons, Net: 2}); wrong.Loaded != 0 {
		t.Errorf("Zug im falschen Netz hat umgeladene Ladung genommen: %+v", wrong)
	}
	res = e.Halt(HaltInput{Now: ready, Halts: []string{"tr", "d"}, Index: 0, Capacity: wagons, Net: 1})
	if res.Loaded != 4 || res.Load[0].Leg != "tr" || res.Load[0].Via != "" {
		t.Fatalf("Weiterfahrt ab der Umladestelle: %+v", res)
	}
	res = e.Halt(HaltInput{Now: ready + 900, Halts: []string{"tr", "d"}, Index: 1, Load: res.Load, Capacity: wagons, Net: 1})
	leg2 := FreightScale * 4 * GoodByID("kies").PerKm * Kilometers(10.501, 51.0, 10.9, 51.0)
	if res.Unloaded != 4 || math.Abs(res.Revenue-leg2) > 0.01 {
		t.Errorf("am Ziel: entladen %d, Fracht %.2f (erwartet %.2f)", res.Unloaded, res.Revenue, leg2)
	}
}

// Güterströme: Der Steinbruch versendet ins Regelspurnetz – der Strom läuft über die Umladestelle
// (beide Seiten); nach dem Abholen gilt er als bedient.
func TestFlowsViaTransfer(t *testing.T) {
	e := transferEngine()
	out, in, ok := e.Flows("a", 0)
	if !ok || len(in) != 0 {
		t.Fatalf("Ströme: ok=%v, eingehend %d", ok, len(in))
	}
	var toD *Flow
	for i := range out {
		if out[i].To.Key == "d" {
			toD = &out[i]
		}
	}
	if toD == nil || len(toD.Via) != 2 || toD.Via[0].Key != "ts" || toD.Via[1].Key != "tr" || toD.Served {
		t.Fatalf("Strom zum Betonwerk %+v, erwartet über ts → tr, unbedient", toD)
	}
	r := relOf(e, "a", "d", "kies")
	r.W = 6
	e.Halt(HaltInput{Now: 1000, Halts: []string{"a", "ts"}, Index: 0, Capacity: map[string]int{string(CargoBulk): 3}, Net: 2})
	out, _, _ = e.Flows("a", 1100)
	for _, f := range out {
		if f.To.Key == "d" && !f.Served {
			t.Error("Strom nach dem Abholen nicht als bedient markiert")
		}
	}
	if _, in, _ := e.Flows("d", 1100); len(in) == 0 {
		t.Error("Betonwerk ohne eingehenden Strom")
	}
}
