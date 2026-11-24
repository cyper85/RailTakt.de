package game

import (
	"testing"

	"trainsimulator/internal/network"
)

func TestRebuildCost(t *testing.T) {
	// Lok + 2 Wagen → Lok + 3 Wagen: ein Wagen zum Neupreis
	old := []string{"e_lok_regio", "dosto", "dosto"}
	if got, want := RebuildCost(old, []string{"e_lok_regio", "dosto", "dosto", "dosto"}), UnitsPrice([]string{"dosto"}); got != want {
		t.Errorf("anhängen kostet %d, erwartet %d", got, want)
	}
	// nur umsortieren kostet nichts
	if got := RebuildCost(old, []string{"dosto", "e_lok_regio", "dosto"}); got != 0 {
		t.Errorf("umsortieren kostet %d", got)
	}
	// abhängen bringt den Verkaufserlös
	if got, want := RebuildCost(old, []string{"e_lok_regio", "dosto"}), -ResaleValue([]string{"dosto"}); got != want {
		t.Errorf("abhängen bringt %d, erwartet %d", got, want)
	}
}

func TestBasePrices(t *testing.T) {
	if BasePrice(1, ModeRail) <= BasePrice(7, ModeRail) {
		t.Error("große Bahnhöfe müssen teurer sein")
	}
	if BasePrice(5, ModeTram) >= BasePrice(5, ModeRail) {
		t.Error("Straßenbahn-Basis sollte günstiger sein")
	}
	if SlotPrice(7, ModeTram) < minSlotPrice {
		t.Error("Mindestpreis für Stellplatz")
	}
}

// Trassengebühr: Hauptbahn teurer als Nebenbahn, schwerer Zug teurer als leichter.
func TestTrackFee(t *testing.T) {
	nodes := []*network.Node{{ID: 1}, {ID: 2}}
	mk := func(usage string) *network.Graph {
		paths := []*network.Path{{ID: 1, From: 1, To: 2, Length: 10000, Railway: "rail", Usage: usage}}
		return network.New("t", nodes, paths, nil, nil, nil)
	}
	r := network.Route{Steps: []network.Step{{Path: 1, Dir: 1}}, Halts: []int{0, 1}}
	bus, _ := NewTrain([]string{"schienenbus"}, "1435")
	ic, _ := NewTrain(append([]string{"e_lok_fern"}, repeat("reisezugwagen", 8)...), "1435")
	branch, main := TrackFee(mk("branch"), r, bus), TrackFee(mk("main"), r, bus)
	if main.Track <= branch.Track {
		t.Errorf("Hauptbahn %d ≤ Nebenbahn %d", main.Track, branch.Track)
	}
	if heavy := TrackFee(mk("branch"), r, ic); heavy.Track <= 3*branch.Track {
		t.Errorf("Intercity %d nicht deutlich teurer als Schienenbus %d", heavy.Track, branch.Track)
	}
	// 10 km Nebenbahn mit dem Schienenbus: rund 6 € + 2 × 0,50 € an unbekannten Halten
	if branch.Total < 500 || branch.Total > 1000 {
		t.Errorf("Schienenbus auf 10 km Nebenbahn kostet %d Cent", branch.Total)
	}
}

func TestUnlocks(t *testing.T) {
	p := Progress{Passengers: 999, Bought: map[string]bool{}}
	if p.Has(UnlockSchedule) {
		t.Error("Takt schon vor 1000 Fahrgästen frei")
	}
	p.Passengers = 1000
	if !p.Has(UnlockSchedule) {
		t.Error("Takt nach 1000 Fahrgästen nicht frei")
	}
	if ok, _ := p.CanBuy(UnlockSchedule); ok {
		t.Error("Takt darf nicht käuflich sein")
	}
	if ok, _ := p.CanBuy(UnlockExpress); ok {
		t.Error("Schnellzüge ohne Elektrozüge kaufbar")
	}
	if miss := p.MissingUnlock([]string{"schienenbus", "et_regio"}); miss != UnlockElectric {
		t.Errorf("fehlende Freischaltung %q", miss)
	}
	p.Bought[UnlockElectric] = true
	if ok, why := p.CanBuy(UnlockExpress); !ok {
		t.Errorf("Schnellzüge nicht kaufbar: %s", why)
	}
}
