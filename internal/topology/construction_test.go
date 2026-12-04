package topology

import "testing"

// Straßenbahn West–Ost, in der Mitte eine Baustelle (railway=construction, construction=tram) mit
// einer Haltestelle, die nur mit disused:-Präfix getaggt ist. Erwartet: durchgehend befahrbar, der
// Baustellenabschnitt ein eigener Pfad mit Langsamfahrstelle, die Haltestelle wird erkannt.
// Eine disused:-Haltestelle an einem normalen Gleis bleibt draußen.
func TestConstructionTrack(t *testing.T) {
	td := newTestData()
	td.node(1, 11.000, 51.0)
	td.node(2, 11.002, 51.0)
	td.node(3, 11.004, 51.0, "disused:railway", "tram_stop", "disused:public_transport", "stop_position", "disused:name", "Baustelle Mitte")
	td.node(4, 11.006, 51.0)
	td.node(5, 11.008, 51.0, "disused:railway", "tram_stop", "disused:name", "Alt")
	td.way(10, []int64{1, 2}, "railway", "tram", "maxspeed", "50")
	td.way(11, []int64{2, 3, 4}, "railway", "construction", "construction", "tram", "maxspeed", "50")
	td.way(12, []int64{4, 5}, "railway", "tram", "maxspeed", "50")

	net := build(t, td)

	if len(net.Paths) < 3 {
		t.Fatalf("%d Pfade, erwartet mindestens 3 (Baustelle eigener Pfad)", len(net.Paths))
	}
	var site, normal int
	for _, p := range net.Paths {
		if !p.Attrs.Construction {
			normal++
			continue
		}
		site++
		for _, s := range p.Speeds {
			if s.Fwd != 20 || s.Bwd != 20 {
				t.Errorf("Baustelle: Geschwindigkeit %+v, erwartet 20 km/h", s)
			}
		}
	}
	if site == 0 || normal == 0 {
		t.Fatalf("Baustellenpfade %d, normale %d", site, normal)
	}
	names := map[string]bool{}
	for _, st := range net.Stations {
		names[st.Name] = true
	}
	if !names["Baustelle Mitte"] {
		t.Errorf("Haltestelle auf der Baustelle fehlt: %v", names)
	}
	if names["Alt"] {
		t.Errorf("stillgelegte Haltestelle am normalen Gleis wurde aufgenommen")
	}
}
