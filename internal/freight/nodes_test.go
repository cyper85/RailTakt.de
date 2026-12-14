package freight

import (
	"math"
	"testing"
)

// Die gepflegte Liste: bekannte Arten und Waren.
func TestNodeList(t *testing.T) {
	for _, n := range Nodes {
		if n.Kind != KindGateway && n.Kind != KindHub {
			t.Errorf("%s: unbekannte Art %q", n.Station, n.Kind)
		}
		for _, g := range n.Goods {
			if GoodByID(g) == nil {
				t.Errorf("%s: unbekannte Ware %q", n.Station, g)
			}
		}
		if n.Kind == KindGateway && n.OutsideKm <= 0 {
			t.Errorf("%s: Übergabepunkt ohne Weg außerhalb", n.Station)
		}
	}
	for _, g := range TransitGoods {
		if GoodByID(g) == nil {
			t.Errorf("Transit: unbekannte Ware %q", g)
		}
	}
}

func relOf(e *Engine, from, to, good string) *relation { return e.rels[relKey{from, to, good}] }

// Übergabepunkt: versendet und empfängt, kleines Grundangebot, Fracht mit Übergabezuschlag;
// Transit zu einem weit entfernten zweiten Übergabepunkt, begrenzt.
func TestGatewayRelations(t *testing.T) {
	e := NewEngine()
	e.SetCustomers(0, []Customer{
		{Key: "gvz", Name: "GVZ", Category: "logistik", Lon: 11.0, Lat: 51.0, AreaHa: 40},
		{Key: "nord", Name: "Übergabe Nord", Kind: KindGateway, Lon: 11.0, Lat: 51.8, OutsideKm: 300, Goods: []string{"container"}, Transit: true},
		{Key: "sued", Name: "Übergabe Süd", Kind: KindGateway, Lon: 11.0, Lat: 50.1, OutsideKm: 200, Goods: []string{"container"}, Transit: true},
	})
	out := relOf(e, "gvz", "nord", "container")
	if out == nil {
		t.Fatal("Kunde versendet nichts an den Übergabepunkt")
	}
	in := relOf(e, "nord", "gvz", "container")
	if in == nil {
		t.Fatal("Übergabepunkt versendet nichts an den Kunden")
	}
	if want := math.Max(BaseMin, GatewayBaseShare*in.max); math.Abs(in.base-want) > 1e-9 {
		t.Errorf("Grundangebot %.2f, erwartet %.2f (5 %%)", in.base, want)
	}
	luft := Kilometers(11.0, 51.0, 11.0, 51.8)
	if want := luft + OutsideShare*300; math.Abs(out.km-want) > 0.01 {
		t.Errorf("Frachtentfernung %.1f km, erwartet %.1f (mit Übergabezuschlag)", out.km, want)
	}
	tr := relOf(e, "nord", "sued", "container")
	if tr == nil || tr.max != TransitMax {
		t.Fatalf("Transit Nord → Süd fehlt oder nicht begrenzt: %+v", tr)
	}
	if relOf(e, "nord", "sued", "kohle") != nil {
		t.Error("Transit nur für Fernverkehrsgüter und die Waren des Übergabepunkts")
	}
}

// Umschlag: Ladung von A zu D, der Zug fährt nur bis zum Umschlagplatz H – dort wird abgerechnet
// (mit Grundbetrag) und umgeschlagen; nach der Umschlagzeit nimmt ein zweiter Zug sie mit nach D
// (ohne zweiten Grundbetrag).
func TestHubTransfer(t *testing.T) {
	e := NewEngine()
	e.SetCustomers(0, []Customer{
		{Key: "a", Name: "Steinbruch", Category: "steine", Lon: 10.0, Lat: 51.0, AreaHa: 30},
		{Key: "h", Name: "Umschlag", Kind: KindHub, Lon: 10.9, Lat: 51.0},
		{Key: "d", Name: "Betonwerk", Category: "baustoff", Lon: 11.4, Lat: 51.0, AreaHa: 10},
	})
	r := relOf(e, "a", "d", "kies")
	if r == nil {
		t.Fatal("keine Relation Steinbruch → Betonwerk")
	}
	r.W = 5
	wagons := map[string]int{string(CargoBulk): 3}
	now := 1000.0
	res := e.Halt(HaltInput{Now: now, Halts: []string{"a", "h"}, Index: 0, Capacity: wagons})
	if res.Loaded != 3 || len(res.Load) != 1 || res.Load[0].Via != "h" || res.Load[0].To != "d" {
		t.Fatalf("Beladen über den Umschlagplatz: %+v", res)
	}
	res = e.Halt(HaltInput{Now: now + 600, Halts: []string{"a", "h"}, Index: 1, Load: res.Load, Capacity: wagons})
	leg1 := 3 * GoodByID("kies").Freight(Kilometers(10.0, 51.0, 10.9, 51.0))
	if res.Unloaded != 3 || len(res.Load) != 0 || math.Abs(res.Revenue-leg1) > 0.01 {
		t.Fatalf("Umschlag: entladen %d, Ladung %+v, Fracht %.2f (erwartet %.2f)", res.Unloaded, res.Load, res.Revenue, leg1)
	}
	if info, _ := e.InfoAt("h", now+600); info.Waiting != 3 {
		t.Errorf("am Umschlagplatz warten %.0f Wagen, erwartet 3", info.Waiting)
	}
	// vor Ende der Umschlagzeit: nichts
	early := e.Halt(HaltInput{Now: now + 700, Halts: []string{"h", "d"}, Index: 0, Capacity: wagons})
	if early.Loaded != 0 {
		t.Errorf("schon vor der Umschlagzeit geladen: %+v", early)
	}
	later := now + 600 + HubDelay + 1
	res = e.Halt(HaltInput{Now: later, Halts: []string{"h", "d"}, Index: 0, Capacity: wagons})
	if res.Loaded != 3 || res.Load[0].Leg != "h" || res.Load[0].Via != "" {
		t.Fatalf("Weiterfahrt ab Umschlagplatz: %+v", res)
	}
	snap := e.Snapshot() // leerer Bestand: nichts zu speichern
	if len(snap.Stock) != 0 {
		t.Errorf("Bestand nach dem Abholen: %+v", snap.Stock)
	}
	res = e.Halt(HaltInput{Now: later + 900, Halts: []string{"h", "d"}, Index: 1, Load: res.Load, Capacity: wagons})
	leg2 := FreightScale * 3 * GoodByID("kies").PerKm * Kilometers(10.9, 51.0, 11.4, 51.0)
	if res.Unloaded != 3 || math.Abs(res.Revenue-leg2) > 0.01 {
		t.Errorf("am Ziel: entladen %d, Fracht %.2f (erwartet %.2f – ohne zweiten Grundbetrag)", res.Unloaded, res.Revenue, leg2)
	}
}

// Kein Umweg: liegt der Umschlagplatz nicht deutlich näher am Ziel, bleibt die Ladung liegen.
func TestHubOnlyIfCloser(t *testing.T) {
	e := NewEngine()
	e.SetCustomers(0, []Customer{
		{Key: "a", Name: "Steinbruch", Category: "steine", Lon: 10.0, Lat: 51.0, AreaHa: 30},
		{Key: "h", Name: "Umschlag", Kind: KindHub, Lon: 10.2, Lat: 51.0}, // kaum näher
		{Key: "d", Name: "Betonwerk", Category: "baustoff", Lon: 11.0, Lat: 51.0, AreaHa: 10},
	})
	relOf(e, "a", "d", "kies").W = 5
	res := e.Halt(HaltInput{Now: 100, Halts: []string{"a", "h"}, Index: 0, Capacity: map[string]int{string(CargoBulk): 3}})
	if res.Loaded != 0 {
		t.Errorf("über einen Umschlagplatz geladen, der kaum näher am Ziel liegt: %+v", res.Load)
	}
}

// Umgeschlagene Ladung übersteht Speichern und Laden.
func TestSnapshotStock(t *testing.T) {
	e := NewEngine()
	e.stock["h"] = []*batch{{From: "a", To: "d", Good: "kies", N: 4, Ready: 10, Expire: 99999}}
	e2 := NewEngine()
	e2.Restore(e.Snapshot())
	if got := e2.stock["h"]; len(got) != 1 || got[0].N != 4 || got[0].To != "d" {
		t.Errorf("Bestand nach dem Laden: %+v", got)
	}
}

// Eigene Plätze für Übergabepunkte: Container gehen zusätzlich zu den Nahzielen an die zwei mit dem
// längsten Weg nach draußen (Seehäfen); Kies nur an den nächsten.
func TestGatewayDestinations(t *testing.T) {
	e := NewEngine()
	e.SetCustomers(0, []Customer{
		{Key: "gvz", Name: "GVZ", Category: "logistik", Lon: 11.0, Lat: 51.0, AreaHa: 40},
		{Key: "stein", Name: "Steinbruch", Category: "steine", Lon: 11.1, Lat: 51.0, AreaHa: 30},
		{Key: "hafen", Kind: KindGateway, Lon: 10.0, Lat: 51.7, OutsideKm: 300},
		{Key: "mitte", Kind: KindGateway, Lon: 12.0, Lat: 51.6, OutsideKm: 200},
		{Key: "nah", Kind: KindGateway, Lon: 11.3, Lat: 51.2, OutsideKm: 100},
	})
	for to, want := range map[string]bool{"hafen": true, "mitte": true, "nah": false} {
		if got := relOf(e, "gvz", to, "container") != nil; got != want {
			t.Errorf("Container GVZ → %s: %v, erwartet %v", to, got, want)
		}
	}
	for to, want := range map[string]bool{"nah": true, "hafen": false, "mitte": false} {
		if got := relOf(e, "stein", to, "kies") != nil; got != want {
			t.Errorf("Kies → %s: %v, erwartet %v", to, got, want)
		}
	}
}

// Übergabebahnhof ohne Korridor: kleine Obergrenze (GatewayMax), kein Transit; mit Korridor die
// Obergrenze des Korridors.
func TestGatewayCorridor(t *testing.T) {
	e := NewEngine()
	e.SetCustomers(0, []Customer{
		{Key: "gvz", Name: "GVZ", Category: "logistik", Lon: 11.0, Lat: 51.0, AreaHa: 40},
		{Key: "klein", Kind: KindGateway, Lon: 11.0, Lat: 51.8, OutsideKm: GatewayOutsideKm, Goods: []string{"container"}},
		{Key: "hafen", Kind: KindGateway, Lon: 11.0, Lat: 50.1, OutsideKm: 300, Goods: []string{"container"}, Max: 120, Transit: true},
	})
	if relOf(e, "klein", "hafen", "container") != nil || relOf(e, "hafen", "klein", "container") != nil {
		t.Error("Transit über einen Übergabebahnhof ohne Korridor")
	}
	small, big := relOf(e, "klein", "gvz", "container"), relOf(e, "hafen", "gvz", "container")
	if small == nil || big == nil {
		t.Fatal("Übergabepunkt versendet nichts an den Kunden")
	}
	if small.max > GatewayMax+1e-9 || big.max <= small.max {
		t.Errorf("Obergrenzen: ohne Korridor %.1f, mit Korridor %.1f je Tag", small.max, big.max)
	}
}
