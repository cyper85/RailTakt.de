package game

import (
	"math"
	"testing"

	"trainsimulator/internal/msg"
)

func TestSatisfactionFactor(t *testing.T) {
	for _, c := range []struct{ s, f float64 }{{0, 0.3}, {25, 0.65}, {50, 1}, {75, 1.25}, {100, 1.5}, {150, 1.5}} {
		if got := SatisfactionFactor(c.s); math.Abs(got-c.f) > 1e-9 {
			t.Errorf("Zufriedenheit %.0f: Faktor %.3f, erwartet %.3f", c.s, got, c.f)
		}
	}
}

func TestRate(t *testing.T) {
	if s := Rate(ServiceInput{}); s.Score != 50 || s.Factor != 1 || !s.NoData {
		t.Errorf("ohne Fahrten: %+v", s)
	}
	good := Rate(ServiceInput{Runs: 50, Boarded: 5000, PKM: 50000, AgeDays: 10})
	if good.Score != 100 || good.Factor != 1.5 {
		t.Errorf("guter Betrieb: %.1f", good.Score)
	}
	bad := Rate(ServiceInput{Runs: 20, StarterRuns: 20, Breakdowns: 3, Boarded: 1000, LeftBehind: 500,
		DelayS: 20 * 1200, PKM: 10000, CrowdPKM: 6000, AgeDays: 10})
	if bad.Score != 0 || bad.Factor != 0.3 {
		t.Errorf("schlechter Betrieb: %.1f (%+v)", bad.Score, bad.Parts)
	}
	// Schonfrist: Einsteiger-Fahrzeuge zählen erst ab Spieltag 7
	young := Rate(ServiceInput{Runs: 10, StarterRuns: 10, Boarded: 500, PKM: 5000, AgeDays: 2})
	old := Rate(ServiceInput{Runs: 10, StarterRuns: 10, Boarded: 500, PKM: 5000, AgeDays: 9})
	if young.Score != 100 || old.Score != 85 {
		t.Errorf("Schonfrist: jung %.1f, alt %.1f", young.Score, old.Score)
	}
}

func TestPeakHours(t *testing.T) {
	v := make([]float64, 24)
	if got := PeakHours(v); got != nil {
		t.Errorf("ohne Werte: %v", got)
	}
	v[7], v[8], v[9], v[10], v[16] = 60, 100, 70, 40, 55
	if got := PeakHours(v); got.Error() != "sat.hours{from=7, to=10}" {
		t.Errorf("Spitze am Morgen: %q, erwartet 7–10 Uhr", got)
	}
}

func TestComfortWeightedText(t *testing.T) {
	s := Rate(ServiceInput{Runs: 10, Boarded: 1000, PKM: 10000, CrowdPKM: 1000, StandPKM: 4000, CrowdPeak: msg.New("sat.hours", "from", 7, "to", 9), AgeDays: 10})
	c := s.Parts[len(s.Parts)-1]
	if c.Key != "comfort" || c.Score != 80 {
		t.Fatalf("Komfort: %+v", c)
	}
	if c.Detail.Error() != "sat.withPeak{peak=sat.hours{from=7, to=9}, text=sat.standRated{pct=40, rated=10}}" {
		t.Errorf("Text: %q", c.Detail)
	}
}

func TestStandingWeight(t *testing.T) {
	for _, c := range []struct {
		units []UnitType
		w     float64
	}{
		{[]UnitType{{Mode: ModeTram, Seats: 50, Standing: 100}}, 0.25},
		{[]UnitType{{Mode: ModeSubway, Seats: 50, Standing: 100}}, 0.25},
		{[]UnitType{{Mode: ModeRail, Seats: 100, Standing: 250}}, 0.5}, // S-Bahn-Bauart
		{[]UnitType{{Mode: ModeRail, Seats: 120, Standing: 40}}, 1},
		{nil, 1},
	} {
		if got := StandingWeight(Train{Units: c.units}); got != c.w {
			t.Errorf("%+v: %.2f, erwartet %.2f", c.units, got, c.w)
		}
	}
}
