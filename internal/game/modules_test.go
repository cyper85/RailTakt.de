package game

import (
	"fmt"
	"math"
	"os"
	"slices"
	"strings"
	"testing"
)

func TestArticulatedLengths(t *testing.T) {
	for _, c := range []struct {
		preset string
		length float64
		cab    bool
	}{
		{"tina", 43.96, false},       // Darmstadt/Gera: 43,95 m, Einrichtung
		{"flexity", 45.07, false},    // Dresden NGT D12DD: 45,09 m
		{"flexity_3e", 30.05, false}, // NGT D8DD: 30,04 m
		{"citadis", 32.4, true},      // Citadis 302
		{"citadis_7z", 44, true},     // Citadis 402
		{"variobahn", 31.5, true},
		{"rb_vt", 41.8, true}, // wie LINT 41
		{"rb_et", 74.7, true}, // wie FLIRT 4-teilig
		{"kt4d", 19, false},
		{"kt8d5", 30.3, true},
	} {
		p, ok := PresetByID(c.preset)
		if !ok {
			t.Fatalf("Vorlage %s fehlt", c.preset)
		}
		tr, err := NewTrain(p.Units, "1000")
		if err != nil {
			t.Fatalf("%s: %v", c.preset, err)
		}
		if math.Abs(tr.Length()-c.length) > 0.1 {
			t.Errorf("%s: Länge %.2f, erwartet %.2f", c.preset, tr.Length(), c.length)
		}
		if tr.CabBothEnds() != c.cab {
			t.Errorf("%s: Führerstand hinten = %v, erwartet %v", c.preset, tr.CabBothEnds(), c.cab)
		}
	}
}

func TestArticulatedRules(t *testing.T) {
	tina, _ := familyByID("tina")
	vario, _ := familyByID("variobahn")
	kt4d, _ := familyByID("kt4d")
	bad := map[string][]string{
		"nur Kopfteil":             {"tina_kopf"},
		"falsche Teilzahl":         tina.Composition(4, false),
		"Mittelteil fehlt am Ende": {"tina_kopf", "tina_mitte", "tina_mitte"},
		"Endteil vorn":             {"tina_ende", "tina_mitte", "tina_mitte", "tina_mitte", "tina_kopf"},
		"Doppeltraktion Tina":      slices.Concat(tina.Composition(5, true), tina.Composition(5, true)),
		"vierfach KT4D":            slices.Concat(kt4d.Composition(2, false), kt4d.Composition(2, false), kt4d.Composition(2, false), kt4d.Composition(2, false)),
		"Familien gemischt":        slices.Concat(vario.Composition(5, true)[:4], []string{"tina_ende"}),
	}
	for name, ids := range bad {
		if _, err := NewTrain(ids, "1000"); err == nil {
			t.Errorf("%s: sollte abgelehnt werden", name)
		}
	}
	good := map[string][]string{
		"Variobahn 7-teilig Einrichtung": vario.Composition(7, false),
		"KT4D dreifach":                  slices.Concat(kt4d.Composition(2, false), kt4d.Composition(2, false), kt4d.Composition(2, false)),
	}
	for name, ids := range good {
		if _, err := NewTrain(ids, "1000"); err != nil {
			t.Errorf("%s: %v", name, err)
		}
	}
}

// Zweirichtungs-Endteil: weniger Sitz-, mehr Stehplätze, teurer.
func TestCabTailTradeOff(t *testing.T) {
	e, _ := UnitByID("variobahn_ende")
	z, _ := UnitByID("variobahn_ende_fs")
	if !(z.Seats < e.Seats && z.Standing > e.Standing && z.Price > e.Price) {
		t.Errorf("Endteile: ohne %+v, mit %+v", e, z)
	}
}

func TestLegacyExpansion(t *testing.T) {
	got := ExpandLegacy([]string{"kt4d", "kt4d"})
	want := []string{"kt4d_kopf", "kt4d_ende", "kt4d_kopf", "kt4d_ende"}
	if !slices.Equal(got, want) {
		t.Errorf("ExpandLegacy = %v", got)
	}
	tr, err := NewTrain([]string{"tina"}, "1000")
	if err != nil || len(tr.Units) != 5 || tr.CabBothEnds() {
		t.Errorf("tina: %v %d", err, len(tr.Units))
	}
	if n := TrainName([]string{"tina"}, "de"); n != "Stadler Tina" {
		t.Errorf("TrainName = %q", n)
	}
	vario, _ := familyByID("variobahn")
	if s := (Train{Units: mustUnits(vario.Composition(7, false))}).Summary("de"); s != "Stadler Variobahn (7-teilig, Einrichtung)" {
		t.Errorf("Summary = %q", s)
	}
}

// Tram hält mit der Mitte des ersten Wagens – bei Gelenkwagen des Kopfteils.
func TestLeadOffsetArticulated(t *testing.T) {
	kt4d, _ := familyByID("kt4d")
	single, _ := NewTrain(kt4d.Composition(2, false), "1000")
	double, _ := NewTrain(slices.Concat(kt4d.Composition(2, false), kt4d.Composition(2, false)), "1000")
	if math.Abs(single.LeadOffset()-4.75) > 0.01 || math.Abs(double.LeadOffset()-14.25) > 0.01 {
		t.Errorf("LeadOffset: einzeln %.2f, doppelt %.2f", single.LeadOffset(), double.LeadOffset())
	}
}

func mustUnits(ids []string) []UnitType {
	var out []UnitType
	for _, id := range ids {
		u, _ := UnitByID(id)
		out = append(out, u)
	}
	return out
}

// Übersicht der erzeugten Teile (go test -run TestPrintModules -v).
func TestPrintModules(t *testing.T) {
	if !testing.Verbose() {
		t.Skip()
	}
	var b strings.Builder
	for _, u := range familyUnits() {
		fmt.Fprintf(&b, "%-22s %-48s %5.2f m %4.0f kW %5.1f t %3d+%3d %6d € %s\n", u.ID, u.Name, u.LengthM, u.PowerKW, u.MassT, u.Seats, u.Standing, u.Price, u.Unlock)
	}
	for _, p := range familyPresets() {
		tr, _ := NewTrain(p.Units, "1000")
		fmt.Fprintf(&b, "%-14s %-52s %5.1f m %3d Plätze %6d € shop=%v\n", p.ID, p.Name, tr.Length(), tr.Capacity(), tr.Price(), p.Shop)
	}
	t.Log("\n" + b.String())
}

// Zweikraftlok fährt auch ohne Fahrdraht, die TRAXX-Diesellok sowieso.
func TestDieselAndDualModeLocos(t *testing.T) {
	for _, id := range []string{"re_traxx", "ic_vectron_dm"} {
		p, _ := PresetByID(id)
		tr, err := NewTrain(p.Units, "")
		if err != nil {
			t.Fatalf("%s: %v", id, err)
		}
		if tr.NeedsCatenary() {
			t.Errorf("%s braucht angeblich Fahrdraht", id)
		}
		if tr.VmaxKmh() != 160 {
			t.Errorf("%s: %v km/h", id, tr.VmaxKmh())
		}
	}
}

// Jede Vorlage muss ein gültiger Zug sein; alle Fahrzeuge haben eine Grafik.
func TestAllPresetsBuild(t *testing.T) {
	for _, p := range Presets {
		if _, err := NewTrain(p.Units, "1435"); err != nil {
			t.Errorf("Vorlage %s (%s): %v", p.ID, p.Name, err)
		}
	}
	for _, u := range UnitTypes {
		if _, err := os.Stat("../../frontend/public/units/" + u.Image + ".svg"); err != nil {
			t.Errorf("%s: Grafik %s.svg fehlt", u.ID, u.Image)
		}
	}
}

// Akkutriebzug fährt ohne Fahrdraht; Talent 2 braucht ihn.
func TestBatteryTrain(t *testing.T) {
	b, _ := PresetByID("mireo_b")
	e, _ := PresetByID("talent2")
	tb, err1 := NewTrain(b.Units, "")
	te, err2 := NewTrain(e.Units, "")
	if err1 != nil || err2 != nil || tb.NeedsCatenary() || !te.NeedsCatenary() {
		t.Errorf("Mireo Plus B %v/%v, Talent 2 %v/%v", err1, tb.NeedsCatenary(), err2, te.NeedsCatenary())
	}
	if n := TrainName(e.Units, "de"); n != "Bombardier Talent 2" {
		t.Errorf("TrainName = %q", n)
	}
}
