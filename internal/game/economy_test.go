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

func TestScheduleLimitAndOperates(t *testing.T) {
	for _, c := range []struct {
		p    float64
		want int
	}{{999, 0}, {1000, 1}, {9999, 1}, {10000, 2}, {20000, 3}, {35000, 4}} {
		if got := ScheduleLimit(c.p); got != c.want {
			t.Errorf("ScheduleLimit(%v) = %d, want %d", c.p, got, c.want)
		}
	}
	at := func(day, hour int) float64 { return float64(day*86400 + hour*3600 + 60) }
	// ganztags, alle Tage
	if !Operates(0, 24, AllDays, at(6, 3)) {
		t.Error("ganztags")
	}
	// 6–20 Uhr
	if Operates(6, 20, AllDays, at(0, 5)) || !Operates(6, 20, AllDays, at(0, 6)) || Operates(6, 20, AllDays, at(0, 20)) {
		t.Error("6–20 Uhr")
	}
	// Nachtlinie 22–5 nur freitags (Bit 4): Fr 23 Uhr und Sa 2 Uhr ja, Sa 23 Uhr und Fr 2 Uhr nein
	fri := 1 << 4
	if !Operates(22, 5, fri, at(4, 23)) || !Operates(22, 5, fri, at(5, 2)) {
		t.Error("Nacht von Freitag auf Samstag")
	}
	if Operates(22, 5, fri, at(5, 23)) || Operates(22, 5, fri, at(4, 2)) {
		t.Error("andere Nächte")
	}
	// nur werktags
	if Operates(0, 24, 0x1f, at(5, 10)) || !Operates(0, 24, 0x1f, at(4, 10)) {
		t.Error("werktags")
	}
}

func TestGothaCoupling(t *testing.T) {
	ok := [][]string{{"t57"}, {"t57", "b57"}, {"t57", "b57", "b57"}, {"t57", "b57", "b57", "t57"}, {"t57", "t57"},
		{"t4_62", "b4_62"}, {"g4_65_a", "g4_65_b"}}
	for _, ids := range ok {
		if _, err := NewTrain(ids, "1000"); err != nil {
			t.Errorf("%v: %v", ids, err)
		}
	}
	bad := [][]string{{"t57", "b57", "b57", "b57"}, {"t57", "t57", "t57"}, {"t57", "b4_62"}, {"t57", "tram_beiwagen"},
		{"g4_65_a"}, {"g4_65_b", "g4_65_a"}, {"g4_65_a", "g4_65_b", "b57"}, {"g4_65_a", "g4_65_b", "g4_65_a", "g4_65_b"}}
	for _, ids := range bad {
		if _, err := NewTrain(ids, "1000"); err == nil {
			t.Errorf("%v: hätte abgelehnt werden müssen", ids)
		}
	}
	wend := func(ids ...string) bool { tr, _ := NewTrain(ids, "1000"); return tr.CabBothEnds() }
	if !wend("t57") || wend("t57", "b57") || !wend("t57", "b57", "t57") || wend("t4_62") || wend("g4_65_a", "g4_65_b") {
		t.Error("Wendbarkeit falsch")
	}
}
