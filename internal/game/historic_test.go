package game

import "testing"

func TestHistoricTrain(t *testing.T) {
	for _, id := range []string{"dampf_sonderzug", "brockenzug", "molli", "neubaulok_zug", "br479", "selkirk_zug", "krokodil_zug", "flying_scotsman", "durango_silverton"} {
		if !train(t, id).Historic() {
			t.Errorf("%s: sollte ein historischer Zug sein", id)
		}
	}
	// Nicht komplett historisch: Dampflok mit modernen Reisezugwagen, Einsteiger-Triebwagen
	mixed, err := NewTrain([]string{"dampflok", "reisezugwagen"}, "")
	if err != nil {
		t.Fatal(err)
	}
	for name, tr := range map[string]Train{"Dampflok + Reisezugwagen": mixed, "Fischstäbchen": train(t, "schmalspur_vt")} {
		if tr.Historic() {
			t.Errorf("%s: kein historischer Zug", name)
		}
		if got := tr.HistoricSurchargeOf(10000); got != 0 {
			t.Errorf("%s: Betriebszuschlag %d, erwartet 0", name, got)
		}
	}
	// Der Katalog kennt das Merkmal (für die Anzeige im Frontend).
	if u, _ := UnitByID("donnerbuechse"); !u.Historic {
		t.Error("Donnerbüchse: Historic nicht gesetzt")
	}
	if u, _ := UnitByID("reisezugwagen"); u.Historic {
		t.Error("Reisezugwagen: fälschlich historisch")
	}
}

func TestHistoricCosts(t *testing.T) {
	hist := train(t, "dampf_sonderzug")
	if got := hist.HistoricSurchargeOf(12345); got != 12345 {
		t.Errorf("Betriebszuschlag %d, erwartet 12345 (= Trassengebühr)", got)
	}
	mixed, _ := NewTrain([]string{"dampflok", "reisezugwagen"}, "")
	if hist.WearPerKm() != 2*mixed.WearPerKm() {
		t.Errorf("Verschleiß historisch %v, sonst %v – erwartet doppelt", hist.WearPerKm(), mixed.WearPerKm())
	}
	if hist.Starter() {
		t.Error("historischer Zug zählt nicht als Einsteiger-Material")
	}
}

func TestTraditionBonus(t *testing.T) {
	cases := []struct {
		hist, runs int
		want       float64
	}{
		{0, 100, 0}, {0, 0, 0}, {5, 100, 2.5}, {10, 100, 5}, {50, 100, 5}, {3, 3, 5},
	}
	for _, c := range cases {
		if got := TraditionBonus(c.hist, c.runs); got != c.want {
			t.Errorf("TraditionBonus(%d, %d) = %v, erwartet %v", c.hist, c.runs, got, c.want)
		}
	}
	// Nur Bonus: ohne historische Fahrten unverändert, mit ihnen höher (höchstens 100)
	base := ServiceInput{Runs: 100, Boarded: 1000, LeftBehind: 100, PKM: 1000, AgeDays: 10}
	with := base
	with.HistoricRuns = 10
	a, b := Rate(base), Rate(with)
	if a.Bonus != nil {
		t.Errorf("ohne historische Fahrten kein Bonus, bekam %+v", a.Bonus)
	}
	if b.Bonus == nil || b.Score != a.Score+5 {
		t.Errorf("mit 10 %% historischen Fahrten: %v statt %v + 5 (Bonus %+v)", b.Score, a.Score, b.Bonus)
	}
	perfect := ServiceInput{Runs: 10, HistoricRuns: 10, Boarded: 100, PKM: 100, AgeDays: 10}
	if s := Rate(perfect).Score; s != 100 {
		t.Errorf("Höchstwert 100, bekam %v", s)
	}
}

func TestNostalgiaTrain(t *testing.T) {
	ft, _ := NewTrain([]string{"ferkeltaxi"}, "1435")
	tatra, _ := NewTrain([]string{"t4d", "b4d"}, "1000")
	for _, tr := range []Train{ft, tatra} {
		if !tr.Historic() || tr.Museum() {
			t.Fatalf("%v: Nostalgiezug erwartet", tr.Units[0].ID)
		}
		if s := tr.HistoricSurchargeOf(1000); s != 0 {
			t.Errorf("%v: kein Zuschlag erwartet, %d", tr.Units[0].ID, s)
		}
		if w := tr.WearPerKm(); w != 0.002 {
			t.Errorf("%v: Einsteiger-Verschleiß erwartet, %v", tr.Units[0].ID, w)
		}
		if !tr.Starter() {
			t.Errorf("%v: zählt als Einsteigerfahrzeug", tr.Units[0].ID)
		}
	}
}

// SVT Görlitz (DR VT 18.16): 4-, 5- und 6-teilig, ganz historisch (Museumszug) mit der Freischaltung
// „Historische Züge“; Länge wie das Vorbild.
func TestSVTGoerlitz(t *testing.T) {
	for id, length := range map[string]float64{"svt_goerlitz": 98.06, "svt_goerlitz_5z": 121.58, "svt_goerlitz_6z": 145.1} {
		tr := train(t, id)
		if !tr.Museum() {
			t.Errorf("%s: kein Museumszug", id)
		}
		if got := tr.Length(); got < length-0.05 || got > length+0.05 {
			t.Errorf("%s: Länge %.2f m, erwartet %.2f", id, got, length)
		}
		if tr.VmaxKmh() != 160 {
			t.Errorf("%s: %v km/h", id, tr.VmaxKmh())
		}
		for _, u := range tr.Units {
			if UnitUnlock(u.ID) != UnlockHistoric {
				t.Errorf("%s: Freischaltung %q", u.ID, UnitUnlock(u.ID))
			}
		}
	}
	if got := train(t, "svt_goerlitz").Seats(); got < 152 || got > 154 { // je Teil gerundet
		t.Errorf("Plätze %d, erwartet ≈ 153", got)
	}
}

// Abzug „Gleiswechsel“: anteilig bis 5 Punkte ab 10 % der Halte.
func TestTrackChangeMalus(t *testing.T) {
	if m := TrackChangeMalus(0, 100); m != 0 {
		t.Errorf("ohne Wechsel %.1f", m)
	}
	if m := TrackChangeMalus(5, 100); m != 2.5 {
		t.Errorf("5 %% %.1f", m)
	}
	if m := TrackChangeMalus(30, 100); m != TrackChangeMalusMax {
		t.Errorf("30 %% %.1f", m)
	}
	base := ServiceInput{Runs: 10, Boarded: 100, PKM: 100, AgeDays: 10, Halts: 100}
	with := base
	with.TrackChanges = 10
	a, b := Rate(base), Rate(with)
	if b.Malus == nil || b.Malus.Points != -5 || a.Score-b.Score != 5 {
		t.Errorf("Zufriedenheit %.1f → %.1f, Abzug %+v", a.Score, b.Score, b.Malus)
	}
}
