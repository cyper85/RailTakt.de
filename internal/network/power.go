package network

import (
	"strconv"
	"strings"
	"trainsimulator/internal/msg"
)

// Stromsysteme, vereinfacht: Fahrdraht mit Gleichstrom der Straßen- und Stadtbahn (unter 1 kV),
// Bahn-Gleichstrom 1,5 kV (Niederlande, Zahnradbahnen) und 3 kV (Tschechien, Polen, Belgien), Wechselstrom
// (Bahnstrom 15 kV 16,7 Hz und 25 kV 50 Hz) und Stromschienen (U-Bahn, S-Bahn Berlin und Hamburg).
// Eisenbahn-Elektrofahrzeuge können im Spiel beide Wechselstromsysteme, Straßenbahnen nur Gleichstrom –
// Zwei- und Mehrsystemfahrzeuge mehrere.
//
// Eine Stromschiene ist ein eigenes System je Spannungsklasse und Lage des Stromabnehmers:
// „rail_bottom_750“ (von unten bestrichen, 750 V: Berliner S-Bahn, U-Bahn-Großprofil, München,
// Nürnberg), „rail_top_750“ (Berliner Kleinprofil), „rail_side_750“ (Hamburger U-Bahn),
// „rail_side_1200“ (Hamburger S-Bahn). Ist die Lage unbekannt, passt jede (RailSystemsMatch).
const (
	PowerDC     = "dc"
	PowerAC     = "ac"
	PowerDC1500 = "dc_1500" // Bahn-Gleichstrom 1,5 kV (Fahrdraht ab 1 kV)
	PowerDC3000 = "dc_3000" // Bahn-Gleichstrom 3 kV (Fahrdraht ab 2,2 kV)
)

// PowerNames: Anzeigenamen der Stromsysteme.
var PowerNames = map[string]string{PowerDC: "Gleichstrom (Straßen-/Stadtbahn)", PowerAC: "Bahnstrom (Wechselstrom)",
	PowerDC1500: "Gleichstrom 1,5 kV", PowerDC3000: "Gleichstrom 3 kV"}

// wireDC: Gleichstromsystem eines Fahrdrahts mit volt Volt.
func wireDC(volt int) string {
	switch {
	case volt >= 2200:
		return PowerDC3000
	case volt >= 1000:
		return PowerDC1500
	}
	return PowerDC
}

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

// PowerMsg: Stromsystem als Meldung für Spieler (Schlüssel sys.*, Text im Frontend).
func PowerMsg(sys string) *msg.Msg {
	if _, ok := PowerNames[sys]; ok {
		return msg.New("sys." + sys)
	}
	contact, volt, ok := parseRailSystem(sys)
	if !ok {
		return msg.New("err.text", "text", sys)
	}
	switch contact {
	case "top", "side", "bottom":
		return msg.New("sys.rail_"+contact, "volt", volt)
	}
	return msg.New("sys.rail", "volt", volt)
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
		sys := wireDC(volt)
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
