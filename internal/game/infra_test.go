package game

import (
	"math"
	"testing"
)

func TestSizeFactor(t *testing.T) {
	for _, c := range []struct{ assets, rev, want float64 }{
		{0, 0, 1}, {1e6, 0, 1}, {1e7, 0, 1.5}, {5e7, 0, 2}, {1e9, 0, 2},
		{0, 5e6, 1.5}, {2e6, 5e6, 1.5}, // der höhere zählt
		{math.Sqrt(1e6 * 1e7), 0, 1.25}, // logarithmisch dazwischen
	} {
		if got := SizeFactor(c.assets, c.rev); math.Abs(got-c.want) > 1e-6 {
			t.Errorf("SizeFactor(%.0f, %.0f) = %.3f, erwartet %.3f", c.assets, c.rev, got, c.want)
		}
	}
}

func TestFeeLevelAndStateGrab(t *testing.T) {
	if l := NextFeeLevel(1, -1); l != 1.15 {
		t.Errorf("Kasse im Minus: %.2f", l)
	}
	if l := NextFeeLevel(1, 10); l != 1 {
		t.Errorf("Reserve normal: %.2f", l)
	}
	if l := NextFeeLevel(1, 25); l != 0.95 {
		t.Errorf("Reserve hoch: %.2f", l)
	}
	if l := NextFeeLevel(4.9, -1); l != FeeLevelMax {
		t.Errorf("Obergrenze: %.2f", l)
	}
	if g := StateGrab(25*100, 100); g != 0 {
		t.Errorf("unter 30 Tagen: %d", g)
	}
	if g := StateGrab(40*100, 100); g != 1250 { // (4000 − 1500) / 2
		t.Errorf("über 30 Tagen: %d", g)
	}
}
