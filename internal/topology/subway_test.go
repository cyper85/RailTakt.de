package topology

import "testing"

// U-Bahn: Gleise mit Stromschiene werden „subway“ mit Lage der Stromschiene und Profil; der
// U-Bahnhof bekommt die Verkehrsart subway. Ein U-Bahn-Gleis mit Fahrdraht (Stadtbahn-Tunnel)
// wird light_rail, sein Bahnhof eine Straßenbahn-Station.
func TestSubwayTracksAndStations(t *testing.T) {
	td := newTestData()
	// Berlin-Großprofil: Profil am Gleis, Stromschiene von unten
	td.node(1, 13.40, 52.50)
	td.node(2, 13.41, 52.50, "public_transport", "stop_position", "subway", "yes", "name", "Alexanderplatz")
	td.node(3, 13.42, 52.50)
	td.way(10, []int64{1, 2}, "railway", "subway", "electrified", "rail", "voltage", "750",
		"electrified:rail", "bottom", "loading_gauge", "Großprofil", "operator", "BVG")
	// Fortsetzung ohne Profil: übernimmt es vom angrenzenden Gleis
	td.way(11, []int64{2, 3}, "railway", "subway", "electrified", "rail", "voltage", "750")
	td.node(50, 13.41, 52.5003, "railway", "station", "station", "subway", "name", "Alexanderplatz")

	// Stadtbahn-Tunnel mit Fahrdraht (Frankfurt)
	td.node(4, 8.60, 50.10)
	td.node(5, 8.61, 50.10, "public_transport", "stop_position", "subway", "yes", "light_rail", "yes", "name", "Hauptwache")
	td.node(6, 8.62, 50.10)
	td.way(12, []int64{4, 5, 6}, "railway", "subway", "electrified", "contact_line", "voltage", "600")

	net := build(t, td)

	for _, p := range net.Paths {
		switch {
		case p.WayIDs[0] == 10 || p.WayIDs[0] == 11:
			if p.Attrs.Railway != "subway" || p.Attrs.Profile != "Großprofil" {
				t.Errorf("Way %d: %+v – erwartet subway, Großprofil", p.WayIDs[0], p.Attrs)
			}
			if p.WayIDs[0] == 10 && p.Attrs.RailContact != "bottom" {
				t.Errorf("Way 10: Stromschiene %q, erwartet bottom", p.Attrs.RailContact)
			}
		case p.WayIDs[0] == 12:
			if p.Attrs.Railway != "light_rail" {
				t.Errorf("Stadtbahn-Tunnel: %q, erwartet light_rail", p.Attrs.Railway)
			}
		}
	}
	modes := map[string]string{}
	for _, s := range net.Stations {
		modes[s.Name] = s.Mode
	}
	if modes["Alexanderplatz"] != "subway" {
		t.Errorf("Alexanderplatz: Verkehrsart %q, erwartet subway", modes["Alexanderplatz"])
	}
	if modes["Hauptwache"] == "subway" {
		t.Errorf("Hauptwache (Stadtbahn): Verkehrsart subway, erwartet die des Gleises")
	}
	if net.Stats["subway.profile_inferred"] == 0 {
		t.Errorf("kein Profil übernommen: %v", net.Stats)
	}
}

// Zwischen zwei Profilen (Betriebsgleis Klein-/Großprofil) bleibt ein Gleis ohne Angabe unbekannt.
func TestSubwayProfileAmbiguous(t *testing.T) {
	td := newTestData()
	td.node(1, 13.40, 52.50)
	td.node(2, 13.41, 52.50)
	td.node(3, 13.42, 52.50)
	td.node(4, 13.43, 52.50)
	td.way(10, []int64{1, 2}, "railway", "subway", "loading_gauge", "Kleinprofil")
	td.way(11, []int64{2, 3}, "railway", "subway")
	td.way(12, []int64{3, 4}, "railway", "subway", "loading_gauge", "Großprofil")

	net := build(t, td)
	for _, p := range net.Paths {
		if p.WayIDs[0] == 11 && p.Attrs.Profile != "" {
			t.Errorf("Verbindungsgleis: Profil %q, erwartet unbekannt", p.Attrs.Profile)
		}
	}
}
