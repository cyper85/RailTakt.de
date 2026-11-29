package network

import "testing"

func TestGaugeClass(t *testing.T) {
	for g, want := range map[string]string{
		"1435": GaugeStandard, "1520": GaugeStandard, "1668": GaugeStandard, "1000": GaugeMetre, "1067": GaugeMetre,
		"900": GaugeMetre, "750": GaugeNarrow, "760": GaugeNarrow, "600": GaugeField, "381": GaugeField,
		"": "", "narrow": "", "1000;1435": GaugeMetre,
	} {
		if got := GaugeClass(g); got != want {
			t.Errorf("GaugeClass(%q) = %q, erwartet %q", g, got, want)
		}
	}
}

func TestGaugesCompatible(t *testing.T) {
	for _, c := range []struct {
		a, b string
		ok   bool
	}{
		{"1435", "1520", true}, // Breitspur zählt als Regelspur
		{"1000", "1067", true},
		{"1000", "750", false},
		{"750", "760", true},
		{"1000;1435", "1435", true},
		{"1000;1435", "750", false},
		{"", "750", true}, // unbekannt: passt
		{"600", "750", false},
	} {
		if got := GaugesCompatible(c.a, c.b); got != c.ok {
			t.Errorf("GaugesCompatible(%q, %q) = %v, erwartet %v", c.a, c.b, got, c.ok)
		}
	}
}

func TestEffectiveRailway(t *testing.T) {
	for _, c := range []struct{ railway, gauge, want string }{
		{"rail", "1000", "narrow_gauge"}, // Ilfelder Viadukt
		{"rail", "750", "narrow_gauge"},
		{"rail", "1435", "rail"},
		{"rail", "1000;1435", "rail"}, // Dreischienengleis
		{"rail", "", "rail"},
		{"tram", "1000", "tram"},
	} {
		if got := EffectiveRailway(c.railway, c.gauge); got != c.want {
			t.Errorf("EffectiveRailway(%q, %q) = %q, erwartet %q", c.railway, c.gauge, got, c.want)
		}
	}
}
