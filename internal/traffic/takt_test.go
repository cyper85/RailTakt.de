package traffic

import (
	"math"
	"testing"
)

func TestTaktCurve(t *testing.T) {
	for _, c := range []struct {
		mode string
		d    float64
		want float64
	}{
		{"rail", 0, ServiceMin},
		{"rail", 4, 0.55},
		{"rail", 8, 1},
		{"rail", 16, 1.3},
		{"rail", 32, 1.5},
		{"rail", 100, 1.5},
		{"tram", 16, 1},
		{"tram", 48, 1.3},
		{"tram", 96, 1.5},
		{"tram", 8, 0.55},
	} {
		if got := taktLevel(c.mode, c.d); math.Abs(got-c.want) > 1e-9 {
			t.Errorf("%s %v Abfahrten: %.3f, erwartet %.3f", c.mode, c.d, got, c.want)
		}
	}
}

// Zwei Zugläufe ab Dorf 1: einer fährt stündlich in die Stadt, der andere (nach Dorf 3) nie.
// Die Wartenden nach Dorf 3 bleiben bei der Grundnachfrage, die in die Stadt wachsen mit dem Takt.
func TestDemandFollowsRelationTakt(t *testing.T) {
	e := NewEngine()
	e.SetStations(branchLine())
	toTown := keys("dorf1", "stadt")
	toVillage := keys("dorf1", "dorf2", "dorf3")
	e.SetRoutes(0, [][]string{toTown, toVillage})
	before := e.relLevel("dorf1", "stadt", 0)
	for h := range 16 {
		e.Halt(HaltInput{Now: float64(h) * 3600, Halts: toTown, Index: 0, Capacity: 1000})
	}
	now := 16 * 3600.0
	if lvl := e.relLevel("dorf1", "stadt", now); lvl <= 1.1 || before != ServiceMin {
		t.Errorf("Stundentakt: Faktor %.2f (vorher %.2f), erwartet > 1,1", lvl, before)
	}
	if lvl := e.relLevel("dorf1", "dorf3", now); lvl != ServiceMin {
		t.Errorf("nie bedient: Faktor %.2f, erwartet %.2f", lvl, ServiceMin)
	}
	w := e.WaitingAt("dorf1", now)
	var town, village *RelationInfo
	for i := range w.Relations {
		switch w.Relations[i].Key {
		case "stadt":
			town = &w.Relations[i]
		case "dorf3":
			village = &w.Relations[i]
		}
	}
	if town == nil || village == nil || town.PerDay < 10 || village.PerDay != 0 {
		t.Fatalf("Relationen: %+v", w.Relations)
	}
}

// Nach dem Laden (Snapshot) bleibt der Takt je Relation erhalten.
func TestRelationTaktSurvivesSnapshot(t *testing.T) {
	e := NewEngine()
	e.SetStations(branchLine())
	r := keys("dorf1", "stadt")
	e.SetRoutes(0, [][]string{r})
	for h := range 8 {
		e.Halt(HaltInput{Now: float64(h) * 3600, Halts: r, Index: 0, Capacity: 1000})
	}
	snap := e.Snapshot(8 * 3600)
	f := NewEngine()
	f.Restore(snap)
	f.SetStations(branchLine())
	f.SetRoutes(8*3600, [][]string{r})
	if a, b := e.relLevel("dorf1", "stadt", 9*3600), f.relLevel("dorf1", "stadt", 9*3600); math.Abs(a-b) > 1e-9 || !f.HasRelationService() {
		t.Errorf("Takt nach dem Laden %.3f, vorher %.3f", b, a)
	}
}

// Nachtragen alter Abfahrten (nach dem Update) in beliebiger Reihenfolge.
func TestSeedDeparture(t *testing.T) {
	e := NewEngine()
	e.SetStations(branchLine())
	r := keys("dorf1", "stadt")
	e.SetRoutes(0, [][]string{r})
	e.SeedDeparture(r, 0, 7200)
	e.SeedDeparture(r, 0, 3600) // ältere später nachgetragen
	want := math.Exp(-(10000-7200)/ServiceMemory) + math.Exp(-(10000-3600)/ServiceMemory)
	if got := e.relDepartures("dorf1", "stadt", 10000); math.Abs(got-want) > 1e-9 {
		t.Errorf("Abfahrten %.4f, erwartet %.4f", got, want)
	}
}

// Zwei Spieler bedienen dieselbe Relation: die Zufriedenheit zählt nach ihren Abfahrten gewichtet;
// Relationen ohne Abfahrten (oder Spieler ohne Wert) bleiben bei 1.
func TestSatisfactionPerRelation(t *testing.T) {
	e := NewEngine()
	e.SetStations(branchLine())
	r := keys("dorf1", "stadt")
	e.SetRoutes(0, [][]string{r, keys("dorf1", "dorf3")})
	for i := range 3 {
		e.Halt(HaltInput{Now: float64(i) * 60, Halts: r, Index: 0, Capacity: 1000, Player: 1})
	}
	e.Halt(HaltInput{Now: 200, Halts: r, Index: 0, Capacity: 1000, Player: 2})
	e.SetSatisfaction(map[int]float64{1: 1.5, 2: 0.3})
	got := e.satFactor("dorf1", "stadt")
	if got < 1.15 || got > 1.25 { // ≈ (3 · 1,5 + 1 · 0,3) / 4 = 1,2 (leicht abgeklungen)
		t.Errorf("Faktor %.3f, erwartet ≈ 1,2", got)
	}
	if f := e.satFactor("dorf1", "dorf3"); f != 1 {
		t.Errorf("ohne Abfahrten: %.3f", f)
	}
}
