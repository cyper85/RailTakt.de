package traffic

import (
	"math"
	"slices"
	"testing"
)

// Flügelzug Stadt → Dorf 1 (Flügelbahnhof), dort weiter als Teil A nach Dorf 3 und als Teil B nach Dorf 5
// (hier vereinfacht auf derselben Strecke). Wer in der Stadt nach Dorf 3 will, steigt dort ein, bleibt in
// Dorf 1 sitzen und kommt mit der Weiterfahrt ans Ziel – ohne Umsteigeverlust, Grundpreis nur einmal.
func TestThroughPassengers(t *testing.T) {
	e := NewEngine()
	e.SetStations(branchLine())
	row1 := keys("stadt", "dorf1")
	rowA := keys("dorf1", "dorf2", "dorf3")
	ahead := [][]string{{"dorf2", "dorf3"}}
	e.SetRoutes(0, [][]string{row1, rowA, append(slices.Clone(row1), ahead[0]...)})
	now := 8 * 3600.0

	r0 := e.Halt(HaltInput{Now: now, Halts: row1, Index: 0, Capacity: 1000, Ahead: ahead})
	through := 0.0
	for _, g := range r0.Load {
		if g.To == "dorf3" {
			through += g.N
		}
	}
	if through <= 0 {
		t.Fatalf("in der Stadt steigt niemand nach Dorf 3 ein: %+v", r0.Load)
	}
	// Endhalt Dorf 1: übergeben statt ausgestiegen, bezahlt nur die Strecke (ohne zweiten Grundpreis)
	r1 := e.Halt(HaltInput{Now: now + 300, Halts: row1, Index: 1, Load: r0.Load, Capacity: 1000, Ahead: ahead})
	if math.Abs(r1.ThroughOut-sum(r0.Load)+r1.Alighted) > 1e-6 || r1.ThroughOut < through-1e-6 {
		t.Errorf("übergeben %.2f, ausgestiegen %.2f, im Zug waren %.2f", r1.ThroughOut, r1.Alighted, sum(r0.Load))
	}
	if len(r1.Load) != 0 {
		t.Errorf("am Endhalt bleibt Ladung %+v", r1.Load)
	}
	// Weiterfahrt (Teil A) ab Dorf 1: nimmt die Durchfahrenden mit
	r2 := e.Halt(HaltInput{Now: now + 480, Halts: rowA, Index: 0, Capacity: 1000})
	if r2.ThroughIn < r1.ThroughOut*0.9 {
		t.Errorf("Weiterfahrt nimmt %.2f Durchfahrende mit, übergeben waren %.2f", r2.ThroughIn, r1.ThroughOut)
	}
	if r2.ThroughIn > r2.Boarded+1e-9 {
		t.Errorf("Durchfahrende %.2f > Einsteiger %.2f", r2.ThroughIn, r2.Boarded)
	}
}

// Kein Umweg: Nach einer Wende im Umlauf (Stadt → Dorf 2, zurück Dorf 2 → Stadt) gibt es ab Dorf 1 keine
// durchgehenden Ziele – Dorf 1 und die Stadt hat der Zug seit dem Einsteigen schon angefahren bzw. ist dort.
func TestThroughNotBackwards(t *testing.T) {
	e := NewEngine()
	e.SetStations(branchLine())
	out := keys("stadt", "dorf1", "dorf2")
	ahead := [][]string{{"dorf1", "stadt"}}
	got := e.boardingDests(HaltInput{Halts: out, Index: 1, Ahead: ahead})
	if !slices.Equal(got, []string{"dorf2"}) {
		t.Errorf("Ziele ab Dorf 1: %v, erwartet nur Dorf 2", got)
	}
	got = e.boardingDests(HaltInput{Halts: out, Index: 0, Ahead: ahead})
	if !slices.Equal(got, []string{"dorf1", "dorf2"}) {
		t.Errorf("Ziele ab Stadt: %v, erwartet Dorf 1 und Dorf 2", got)
	}
}

// Flügelzug mit zwei Weiterfahrten: Ziele beider Zugteile zusammen.
func TestThroughTwoParts(t *testing.T) {
	e := NewEngine()
	e.SetStations(branchLine())
	row1 := keys("stadt", "dorf1")
	got := e.boardingDests(HaltInput{Halts: row1, Index: 0, Ahead: [][]string{{"dorf2", "dorf3"}, {"dorf4", "dorf5"}}})
	slices.Sort(got)
	if want := []string{"dorf1", "dorf2", "dorf3", "dorf4", "dorf5"}; !slices.Equal(got, want) {
		t.Errorf("Ziele %v, erwartet %v", got, want)
	}
}
