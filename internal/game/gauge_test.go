package game

import "testing"

// Fahrzeuge mit fester Spurweite bestimmen die des Zuges; Wagen ohne Angabe passen sich an.
func TestTrainGauge(t *testing.T) {
	tr, err := NewTrain([]string{"schmalspur_wagen", "br99_73", "schmalspur_packwagen"}, "1000")
	if err != nil {
		t.Fatal(err)
	}
	if tr.Gauge != "750" {
		t.Errorf("Spurweite %q, erwartet 750 (von der Lok)", tr.Gauge)
	}
	if _, err := NewTrain([]string{"br99_23", "br99_73"}, ""); err == nil {
		t.Error("Meterspur- und 750-mm-Lok ließen sich kuppeln")
	}
	tr, _ = NewTrain([]string{"schmalspur_dampf", "schmalspur_wagen"}, "750")
	if tr.Gauge != "750" {
		t.Errorf("Zug ohne feste Spurweite: %q, erwartet die der Basis", tr.Gauge)
	}
}

func TestStarterPresetGauge(t *testing.T) {
	if p, _ := StarterPreset(ModeNarrowGauge, "1000"); p.ID != "schmalspur_vt" {
		t.Errorf("Meterspur: %s", p.ID)
	}
	if p, _ := StarterPreset(ModeNarrowGauge, "750"); p.ID != "schmalspur_dampf" {
		t.Errorf("750 mm: %s", p.ID)
	}
	p, _ := StarterPreset(ModeNarrowGauge, "750")
	if _, err := NewTrain(p.Units, "750"); err != nil {
		t.Error(err)
	}
}
