package game

import "testing"

func TestPartsRebuild(t *testing.T) {
	vario := func(n int, cab bool) []string {
		f, _ := familyByID("variobahn")
		return f.Composition(n, cab)
	}
	kt4d := func() []string {
		f, _ := familyByID("kt4d")
		return f.Composition(2, false)
	}
	cat := func(a ...[]string) []string {
		var out []string
		for _, x := range a {
			out = append(out, x...)
		}
		return out
	}
	tests := []struct {
		name     string
		old, new []string
		want     int
	}{
		{"unverändert", vario(5, true), vario(5, true), 0},
		{"verlängert", vario(5, true), vario(7, true), 1},
		{"Endteil getauscht", vario(5, true), vario(5, false), 1},
		{"zweites Fahrzeug angekuppelt", kt4d(), cat(kt4d(), kt4d()), 0},
		{"Fahrzeug abgekuppelt", cat(kt4d(), kt4d()), kt4d(), 0},
		{"Beiwagen dazu", []string{"t4d"}, []string{"t4d", "b4d"}, 0},
	}
	for _, tt := range tests {
		got := PartsRebuild(tt.old, tt.new)
		if len(got) != tt.want {
			t.Errorf("%s: %d umgebaute Fahrzeuge, erwartet %d (%v)", tt.name, len(got), tt.want, got)
		}
	}
	if fee := PartsFee(PartsRebuild(vario(5, true), vario(7, true))); fee != Cents(float64(UnitsPrice(vario(7, true)))*PartsFeeShare) {
		t.Errorf("Gebühr %d", fee)
	}
	// Mehrkosten verlängern: zwei Mittelteile zum Neupreis
	f, _ := familyByID("variobahn")
	mid, _ := UnitByID(f.partID(PartMid, false))
	if c := RebuildCost(vario(5, true), vario(7, true)); c != Cents(2*mid.Price*100) {
		t.Errorf("Umbaukosten %d, erwartet %d", c, 2*mid.Price*100)
	}
}
