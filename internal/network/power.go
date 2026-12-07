package network

import (
	"strconv"
	"strings"
)

// Stromsysteme, vereinfacht: Fahrdraht mit Gleichstrom (Straßen- und Stadtbahn, bis 3 kV) oder
// Wechselstrom (Bahnstrom 15 kV 16,7 Hz und 25 kV 50 Hz) und Stromschienen (U-Bahn, S-Bahn Berlin
// und Hamburg). Eisenbahn-Elektrofahrzeuge können im Spiel beide Wechselstromsysteme, Straßenbahnen
// nur Gleichstrom – Zweisystemfahrzeuge beides.
//
// Eine Stromschiene ist ein eigenes System je Spannungsklasse und Lage des Stromabnehmers:
// „rail_bottom_750“ (von unten bestrichen, 750 V: Berliner S-Bahn, U-Bahn-Großprofil, München,
// Nürnberg), „rail_top_750“ (Berliner Kleinprofil), „rail_side_750“ (Hamburger U-Bahn),
// „rail_side_1200“ (Hamburger S-Bahn). Ist die Lage unbekannt, passt jede (RailSystemsMatch).
const (
	PowerDC = "dc"
	PowerAC = "ac"
)

// PowerNames: Anzeigenamen der Stromsysteme.
var PowerNames = map[string]string{PowerDC: "Gleichstrom (Straßen-/Stadtbahn)", PowerAC: "Bahnstrom (Wechselstrom)"}

// PowerName: Anzeigename, auch für Stromschienen („Stromschiene 750 V, von unten“).
func PowerName(sys string) string {
	if n, ok := PowerNames[sys]; ok {
		return n
	}
	contact, volt, ok := parseRailSystem(sys)
	if !ok {
		return sys
	}
	n := "Stromschiene " + volt + " V"
	if s := map[string]string{"top": "von oben", "side": "seitlich", "bottom": "von unten"}[contact]; s != "" {
		n += ", " + s
	}
	return n
}

// RailSystem: Stromsystem einer Stromschiene ("" bei unbekannter Lage).
func RailSystem(contact string, volt int) string {
	class := "750"
	if volt >= 1000 {
		class = "1200"
	}
	return "rail_" + contact + "_" + class
}

func parseRailSystem(sys string) (contact, volt string, ok bool) {
	rest, ok := strings.CutPrefix(sys, "rail_")
	if !ok {
		return "", "", false
	}
	contact, volt, ok = strings.Cut(rest, "_")
	return contact, volt, ok
}

// PowerMatch: Kann ein Fahrzeug mit System want Strom aus have nehmen? Gleich – oder bei der
// Stromschiene gleiche Spannung und unbekannte Lage am Gleis.
func PowerMatch(want, have string) bool {
	if want == have {
		return true
	}
	wc, wv, ok1 := parseRailSystem(want)
	hc, hv, ok2 := parseRailSystem(have)
	return ok1 && ok2 && wv == hv && (hc == "" || wc == "")
}

// PowerSystems: Welche Stromsysteme liefert der Fahrdraht bzw. die Stromschiene dieses Gleises?
// nil = unbekannt (alles erlaubt), leere Liste = nicht elektrifiziert. Bei Fahrdraht und Stromschiene
// zugleich (Hamburger S-Bahn: rail;contact_line, 1200;15000 V) gehört Gleichspannung zur Schiene.
func (p *Path) PowerSystems() []string {
	switch p.Electrified {
	case "":
		return nil
	case "no", "proposed", "abandoned":
		return []string{}
	}
	rail := strings.Contains(p.Electrified, "rail")
	var out []string
	for _, v := range strings.Split(p.Voltage, ";") {
		volt, err := strconv.Atoi(strings.TrimSpace(v))
		if err != nil || volt <= 0 {
			continue
		}
		sys := PowerDC
		switch {
		case volt >= 5000:
			sys = PowerAC
		case rail:
			sys = RailSystem(p.RailContact, volt)
		}
		if !contains(out, sys) {
			out = append(out, sys)
		}
	}
	if len(out) == 0 {
		return nil // elektrifiziert, Spannung unbekannt
	}
	return out
}

func contains(list []string, s string) bool {
	for _, x := range list {
		if x == s {
			return true
		}
	}
	return false
}
