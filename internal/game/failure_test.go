package game

import (
	"math"
	"testing"
)

func TestMileageFactor(t *testing.T) {
	rj := train(t, "railjet") // 230 km/h
	rs1 := train(t, "rs1")    // Regionalverkehr: Faktor 1
	if k := rs1.MileageFactor(); k != 1 {
		t.Fatalf("RS1: k = %.2f, erwartet 1", k)
	}
	want := math.Pow(230.0/160, 3)
	if k := rj.MileageFactor(); math.Abs(k-want) > 1e-9 {
		t.Fatalf("Railjet: k = %.3f, erwartet %.3f", k, want)
	}
	// Verschleiß und Störungen je km sinken mit k
	if w := rj.WearPerKm(); math.Abs(w-defaultWearPerKm/want) > 1e-12 {
		t.Fatalf("Railjet: Verschleiß %.6f/km, erwartet %.6f", w, defaultWearPerKm/want)
	}
	if a, b := BreakdownChance(0.7, 100_000, 1), BreakdownChance(0.7, 100_000, want); b >= a {
		t.Fatalf("Störungsrisiko schnell %.3f nicht kleiner als %.3f", b, a)
	}
}

func TestRepairPrice(t *testing.T) {
	rj := train(t, "railjet")
	k := rj.MileageFactor()
	full := float64(UnitsPrice(rj.IDs()))
	// Wartung: mal k – je gefahrenem km kostet sie so viel wie beim Regionalzug
	if got, want := float64(RepairPrice(rj, 0.9, false)), full*RepairShare*0.1*k; math.Abs(got-want) > 1 {
		t.Fatalf("Wartung %.0f, erwartet %.0f", got, want)
	}
	// nach einem Ausfall immer teurer als die Wartung im selben Zustand
	for _, c := range []float64{0.9, 0.5, 0.1, 0} {
		if br, mt := RepairPrice(rj, c, true), RepairPrice(rj, c, false); br <= mt {
			t.Fatalf("Zustand %.0f %%: Reparatur %d nicht teurer als Wartung %d", c*100, br, mt)
		}
	}
	// Regionalzug: wie bisher
	rs1 := train(t, "rs1")
	if got, want := RepairPrice(rs1, 0.5, true), Cents(float64(UnitsPrice(rs1.IDs()))*RepairShare); got != want {
		t.Fatalf("RS1 Ausfall %d, erwartet %d", got, want)
	}
}

func TestMaintenanceUrgency(t *testing.T) {
	for _, c := range []struct {
		cond   float64
		broken bool
		want   int
	}{{0.95, false, MaintNone}, {0.81, false, MaintNone}, {0.8, false, MaintDue}, {0.61, false, MaintDue},
		{0.6, false, MaintUrgent}, {0.2, false, MaintUrgent}, {0.95, true, MaintUrgent}} {
		if got := MaintenanceUrgency(c.cond, c.broken); got != c.want {
			t.Errorf("Zustand %.2f defekt %v: %d, erwartet %d", c.cond, c.broken, got, c.want)
		}
	}
}
