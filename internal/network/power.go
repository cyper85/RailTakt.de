package network

import (
	"strconv"
	"strings"
)

// Stromsysteme, vereinfacht: Gleichstrom (Straßen- und Stadtbahn, S-Bahn, bis 3 kV) und
// Wechselstrom (Bahnstrom 15 kV 16,7 Hz und 25 kV 50 Hz). Eisenbahn-Elektrofahrzeuge können im
// Spiel beide Wechselstromsysteme, Straßenbahnen nur Gleichstrom – Zweisystemfahrzeuge beides.
const (
	PowerDC = "dc"
	PowerAC = "ac"
)

// PowerNames: Anzeigenamen der Stromsysteme.
var PowerNames = map[string]string{PowerDC: "Gleichstrom (Straßen-/Stadtbahn)", PowerAC: "Bahnstrom (Wechselstrom)"}

// PowerSystems: Welche Stromsysteme liefert der Fahrdraht dieses Gleises? nil = unbekannt (alles
// erlaubt), leere Liste = kein Fahrdraht.
func (p *Path) PowerSystems() []string {
	switch p.Electrified {
	case "":
		return nil
	case "no", "proposed", "abandoned":
		return []string{}
	}
	var out []string
	for _, v := range strings.Split(p.Voltage, ";") {
		volt, err := strconv.Atoi(strings.TrimSpace(v))
		if err != nil || volt <= 0 {
			continue
		}
		sys := PowerDC
		if volt >= 5000 {
			sys = PowerAC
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
