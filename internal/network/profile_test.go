package network

import (
	"slices"
	"testing"
)

func TestProfileFromTags(t *testing.T) {
	cases := []struct{ gauge, op, want string }{
		{"Kleinprofil", "BVG", "Kleinprofil"},
		{"Großprofil", "", "Großprofil"},
		{"", "Hamburger Hochbahn AG", "Hamburg"},
		{"", "MVG", "München"},
		{"", "Münchner Verkehrsgesellschaft", "München"},
		{"", "VAG Nürnberg", "München"},
		{"", "VGF", ""},
	}
	for _, c := range cases {
		if got := ProfileFromTags(c.gauge, c.op); got != c.want {
			t.Errorf("ProfileFromTags(%q, %q) = %q, erwartet %q", c.gauge, c.op, got, c.want)
		}
	}
	p := &Path{Profile: "Kleinprofil"}
	if p.FitsProfile(2.65) || !p.FitsProfile(2.30) {
		t.Errorf("Kleinprofil: 2,65 m darf nicht passen, 2,30 m schon")
	}
	if !(&Path{}).FitsProfile(3.0) {
		t.Errorf("ohne Profil passt jeder Zug")
	}
}

func TestRailPowerSystems(t *testing.T) {
	berlin := &Path{Electrified: "rail", Voltage: "750", RailContact: "bottom"}
	if got := berlin.PowerSystems(); !slices.Equal(got, []string{"rail_bottom_750"}) {
		t.Errorf("Berlin: %v", got)
	}
	hamburg := &Path{Electrified: "rail;contact_line", Voltage: "1200;15000"}
	if got := hamburg.PowerSystems(); !slices.Equal(got, []string{"rail__1200", PowerAC}) {
		t.Errorf("Hamburg S-Bahn: %v", got)
	}
	cases := []struct {
		want, have string
		ok         bool
	}{
		{"rail_bottom_750", "rail_bottom_750", true},
		{"rail_bottom_750", "rail__750", true}, // Lage am Gleis unbekannt
		{"rail_top_750", "rail_bottom_750", false},
		{"rail_side_750", "rail__1200", false},
		{PowerDC, "rail__750", false},
	}
	for _, c := range cases {
		if got := PowerMatch(c.want, c.have); got != c.ok {
			t.Errorf("PowerMatch(%q, %q) = %v", c.want, c.have, got)
		}
	}
	if n := PowerName("rail_side_1200"); n != "Stromschiene 1200 V, seitlich" {
		t.Errorf("PowerName: %q", n)
	}
}

// Bahn-Gleichstrom (Tschechien 3 kV, Niederlande und Zahnradbahnen 1,5 kV) ist nicht der Fahrdraht der
// Straßenbahn.
func TestWireDCSystems(t *testing.T) {
	for volt, want := range map[string]string{"600": PowerDC, "750": PowerDC, "1500": PowerDC1500, "1650": PowerDC1500,
		"3000": PowerDC3000, "15000": PowerAC, "25000": PowerAC} {
		p := &Path{Electrified: "contact_line", Voltage: volt}
		if got := p.PowerSystems(); !slices.Equal(got, []string{want}) {
			t.Errorf("%s V: %v, erwartet %s", volt, got, want)
		}
	}
	if PowerMatch(PowerDC, PowerDC3000) || PowerMatch(PowerDC1500, PowerDC3000) {
		t.Error("Gleichstromsysteme verschiedener Spannung passen zusammen")
	}
	if n := PowerName(PowerDC3000); n != "Gleichstrom 3 kV" {
		t.Errorf("PowerName: %q", n)
	}
}
