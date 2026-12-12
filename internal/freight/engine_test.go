package freight

import "testing"

func TestClassify(t *testing.T) {
	cases := []struct {
		tags map[string]string
		want string
		ok   bool
	}{
		{map[string]string{"landuse": "industrial", "name": "Deuna Zement GmbH"}, "zement", true},
		{map[string]string{"landuse": "industrial", "name": "Stahlwerk Thüringen GmbH"}, "stahl", true},
		{map[string]string{"landuse": "quarry"}, "steine", true},
		{map[string]string{"landuse": "industrial", "name": "Gewerbegebiet Bad Salzungen"}, Generic, true},
		{map[string]string{"power": "plant", "plant:source": "solar", "name": "Solarpark Beuna"}, "", false},
		{map[string]string{"man_made": "silo"}, "agrar", true},
		{map[string]string{"landuse": "industrial", "name": "GVZ Erfurt"}, "logistik", true},
		{map[string]string{"landuse": "industrial"}, Generic, true},
	}
	for _, c := range cases {
		cat, ok := Classify(c.tags)
		if ok != c.ok || (ok && cat.ID != c.want) {
			got := ""
			if cat != nil {
				got = cat.ID
			}
			t.Errorf("%v: got %q/%v, want %q/%v", c.tags, got, ok, c.want, c.ok)
		}
	}
}

func testEngine() *Engine {
	e := NewEngine()
	e.SetCustomers(0, []Customer{
		{Key: "zement", Name: "Zementwerk", Category: "zement", Lon: 11.0, Lat: 51.0, AreaHa: 50},
		{Key: "beton", Name: "Betonwerk", Category: "baustoff", Lon: 11.5, Lat: 51.0, AreaHa: 10}, // ≈ 35 km
		{Key: "kraft", Name: "Kraftwerk", Category: "kraftwerk", Lon: 11.2, Lat: 51.1, AreaHa: 20},
	})
	return e
}

func TestHaltLoadsMatchingWagonsOnly(t *testing.T) {
	e := testEngine()
	info, ok := e.InfoAt("zement", 0)
	if !ok || len(info.Offers) != 1 || info.Offers[0].To != "beton" {
		t.Fatalf("Angebot: %+v", info)
	}
	now := 2 * 86400.0
	halts := []string{"zement", "beton"}

	// Nur Schüttgutwagen: Zement braucht Silowagen → nichts geladen
	res := e.Halt(HaltInput{Now: now, Halts: halts, Index: 0, Capacity: map[string]int{"schuett": 5}})
	if res.Loaded != 0 {
		t.Fatalf("Schüttgutwagen haben Zement geladen: %+v", res)
	}
	res = e.Halt(HaltInput{Now: now, Halts: halts, Index: 0, Capacity: map[string]int{"silo": 30}})
	if res.Loaded < 1 || len(res.Load) != 1 || res.Load[0].Good != "zement" {
		t.Fatalf("Beladen: %+v", res)
	}
	loaded := res.Loaded
	res = e.Halt(HaltInput{Now: now + 3600, Halts: halts, Index: 1, Load: res.Load, Capacity: map[string]int{"silo": 30}})
	if res.Unloaded != loaded || len(res.Load) != 0 || res.Revenue <= 0 {
		t.Fatalf("Entladen: %+v", res)
	}
}

// Umlauf: Der Zuglauf endet am Zementwerk, der nächste fährt zum Betonwerk. Mit der Vorausschau
// (Halte des nächsten Zuglaufs hinten angehängt) lädt er schon am Endhalt.
func TestHaltLoadsForFollowingRun(t *testing.T) {
	e := testEngine()
	now := 2 * 86400.0
	wagons := map[string]int{"silo": 30}
	own := []string{"x", "zement"} // dieser Zuglauf: x → Zementwerk
	if res := e.Halt(HaltInput{Now: now, Halts: own, Index: 1, Capacity: wagons}); res.Loaded != 0 {
		t.Fatalf("ohne Vorausschau am Endhalt geladen: %+v", res)
	}
	ahead := append(own, "beton") // nächster Zuglauf: Zementwerk → Betonwerk
	res := e.Halt(HaltInput{Now: now, Halts: ahead, Index: 1, Capacity: wagons})
	if res.Loaded < 1 || len(res.Load) != 1 || res.Load[0].To != "beton" {
		t.Fatalf("mit Vorausschau: %+v", res)
	}
}

func TestServingGrowsOffer(t *testing.T) {
	e := testEngine()
	halts := []string{"zement", "beton"}
	base := e.rels[relKey{"zement", "beton", "zement"}]
	start := base.rate(0) * 86400
	// eine Woche lang alle sechs Spielstunden abholen
	for i := 1; i <= 28; i++ {
		e.Halt(HaltInput{Now: float64(i) * 6 * 3600, Halts: halts, Index: 0, Capacity: map[string]int{"silo": 40}})
	}
	grown := base.rate(28*6*3600) * 86400
	if grown <= start*1.5 {
		t.Fatalf("Angebot wächst nicht: %.2f → %.2f Wagen/Tag", start, grown)
	}
	if grown > base.max+1e-9 {
		t.Fatalf("über der Obergrenze: %.2f > %.2f", grown, base.max)
	}
	// danach liegen lassen → fällt zurück
	later := base.rate(28*6*3600+20*86400) * 86400
	if later > start*1.2 {
		t.Fatalf("Angebot fällt nicht zurück: %.2f", later)
	}
}
