// Package game enthält die Spielregeln: Fahrzeugkatalog und Zugbildung, Fahrzeitrechnung
// und die Prüfung, ob ein Zug einen Zuglauf fahren darf.
package game

// GameSpeed: Die Spielzeit läuft für alle Spieler viermal so schnell wie die echte Zeit.
const GameSpeed = 4.0

// Verkehrsarten. Eine Basis hat genau eine; dort gibt es nur Fahrzeuge dieser Art.
const (
	ModeRail        = "rail"
	ModeTram        = "tram"
	ModeNarrowGauge = "narrow_gauge"
	ModeSubway      = "subway"
	ModeMonorail    = "monorail" // Schwebebahn (hängende Einschienenbahn)
)

// ModeOfRailway ordnet einer OSM-Gleisart die Verkehrsart zu.
func ModeOfRailway(railway string) string {
	switch railway {
	case "tram":
		return ModeTram
	case "narrow_gauge":
		return ModeNarrowGauge
	case "subway":
		return ModeSubway
	case "monorail":
		return ModeMonorail
	default:
		return ModeRail
	}
}
