package topology

import "testing"

// Schwebebahn: Nur hängende Einschienenbahnen werden Gleis (railway=monorail mit monorail=hanging).
// Ihr System folgt aus Strom (Wuppertal: Stromschiene 750 V Gleichstrom) bzw. Name oder Betreiber;
// Gleise ohne Angaben übernehmen es vom angrenzenden Gleis. Der Halt bekommt die Verkehrsart monorail.
func TestMonorailTracksAndStations(t *testing.T) {
	td := newTestData()
	// Koordinaten im Importgebiet (Thüringen), damit Auffälligkeiten gemeldet werden
	// Wuppertal: Strecke mit Strom, Betriebshofgleis ohne Angaben
	td.node(1, 11.00, 50.90)
	td.node(2, 11.01, 50.90, "public_transport", "stop_position", "railway", "stop", "monorail", "yes", "name", "Zoo/Stadion")
	td.node(3, 11.02, 50.90)
	td.way(10, []int64{1, 2}, "railway", "monorail", "monorail", "hanging", "electrified", "rail", "voltage", "750", "frequency", "0", "name", "Schwebebahn")
	td.way(11, []int64{2, 3}, "railway", "monorail", "monorail", "hanging", "service", "yard")
	td.node(50, 11.01, 50.9002, "railway", "halt", "public_transport", "station", "station", "monorail", "monorail", "yes", "name", "Zoo/Stadion")
	// H-Bahn Dortmund: ohne Spannung, erkannt am Namen
	td.node(4, 11.10, 50.95)
	td.node(5, 11.11, 50.95)
	td.way(12, []int64{4, 5}, "railway", "monorail", "monorail", "hanging", "electrified", "yes", "name", "H-Bahn21")
	// Hängend, aber ohne erkennbares System
	td.node(6, 11.20, 50.85)
	td.node(7, 11.21, 50.85)
	td.way(13, []int64{6, 7}, "railway", "monorail", "monorail", "hanging")
	// Gummireifen-Bahn (Frankfurt SkyLine): kein Gleis
	td.node(8, 11.30, 50.80)
	td.node(9, 11.31, 50.80)
	td.way(14, []int64{8, 9}, "railway", "monorail", "monorail", "rubber_tyres", "name", "SkyLine")

	net := build(t, td)

	want := map[int64]string{10: "Wuppertal", 11: "Wuppertal", 12: "H-Bahn", 13: ""}
	seen := map[int64]bool{}
	for _, p := range net.Paths {
		w := p.WayIDs[0]
		seen[w] = true
		if w == 14 {
			t.Errorf("SkyLine (Gummireifen) als Gleis importiert")
			continue
		}
		if p.Attrs.Railway != "monorail" || p.Attrs.Profile != want[w] {
			t.Errorf("Way %d: %s/%q, erwartet monorail/%q", w, p.Attrs.Railway, p.Attrs.Profile, want[w])
		}
	}
	for w := range want {
		if !seen[w] {
			t.Errorf("Way %d fehlt", w)
		}
	}
	mode := ""
	for _, s := range net.Stations {
		if s.Name == "Zoo/Stadion" {
			mode = s.Mode
		}
	}
	if mode != "monorail" {
		t.Errorf("Zoo/Stadion: Verkehrsart %q, erwartet monorail", mode)
	}
	kinds := map[string]bool{}
	for _, is := range net.Issues {
		kinds[is.Kind] = true
	}
	if !kinds["monorail_system_unknown"] || !kinds["monorail_system_inferred"] {
		t.Errorf("Auffälligkeiten fehlen: %v", kinds)
	}
}
