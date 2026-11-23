// Package game enthält die Spielregeln: Zugtypen, Fahrzeitrechnung und die Prüfung,
// ob ein Fahrzeug einen Zuglauf fahren darf.
package game

import (
	"fmt"
	"slices"

	"trainsimulator/internal/network"
)

// GameSpeed: Die Spielzeit läuft für alle Spieler viermal so schnell wie die echte Zeit.
const GameSpeed = 4.0

// Verkehrsarten. Eine Basis hat genau eine; dort gibt es nur Fahrzeuge dieser Art.
const (
	ModeRail        = "rail"
	ModeTram        = "tram"
	ModeNarrowGauge = "narrow_gauge"
)

// ModeOfRailway ordnet einer OSM-Gleisart die Verkehrsart zu.
func ModeOfRailway(railway string) string {
	switch railway {
	case "tram":
		return ModeTram
	case "narrow_gauge":
		return ModeNarrowGauge
	default:
		return ModeRail
	}
}

// VehicleType beschreibt einen Zugtyp. Die Werte sind bewusst einfach gehalten.
type VehicleType struct {
	ID       string   `json:"id"`
	Name     string   `json:"name"`
	Mode     string   `json:"mode"`
	Railways []string `json:"railways"`        // befahrbare Gleisarten
	Gauge    string   `json:"gauge,omitempty"` // feste Spurweite; leer = Spurweite der Basis
	VmaxKmh  float64  `json:"vmax_kmh"`
	Accel    float64  `json:"accel"`   // m/s²
	Decel    float64  `json:"decel"`   // m/s² (Betriebsbremsung)
	Length   float64  `json:"length"`  // m
	DwellS   float64  `json:"dwell_s"` // Haltezeit je Zwischenhalt (Spielsekunden)
}

var VehicleTypes = []VehicleType{
	{ID: "regio", Name: "Regionaltriebwagen", Mode: ModeRail, Railways: []string{"rail", "light_rail"}, Gauge: "1435",
		VmaxKmh: 160, Accel: 1.0, Decel: 0.9, Length: 70, DwellS: 40},
	{ID: "ic", Name: "Intercity", Mode: ModeRail, Railways: []string{"rail", "light_rail"}, Gauge: "1435",
		VmaxKmh: 200, Accel: 0.5, Decel: 0.7, Length: 200, DwellS: 120},
	{ID: "freight", Name: "Güterzug", Mode: ModeRail, Railways: []string{"rail"}, Gauge: "1435",
		VmaxKmh: 100, Accel: 0.2, Decel: 0.4, Length: 600, DwellS: 300},
	{ID: "tram", Name: "Straßenbahn", Mode: ModeTram, Railways: []string{"tram", "light_rail"},
		VmaxKmh: 70, Accel: 1.2, Decel: 1.2, Length: 30, DwellS: 20},
	{ID: "narrow", Name: "Schmalspurzug", Mode: ModeNarrowGauge, Railways: []string{"narrow_gauge"},
		VmaxKmh: 50, Accel: 0.4, Decel: 0.5, Length: 60, DwellS: 60},
}

func TypeByID(id string) (VehicleType, bool) {
	for _, t := range VehicleTypes {
		if t.ID == id {
			return t, true
		}
	}
	return VehicleType{}, false
}

// CheckRoute prüft, ob ein Fahrzeug (Typ + Spurweite) jeden Pfad des Zuglaufs befahren darf.
func CheckRoute(g *network.Graph, r network.Route, vt VehicleType, gauge string) error {
	for _, s := range r.Steps {
		p := g.Paths[s.Path]
		if !slices.Contains(vt.Railways, p.Railway) {
			return fmt.Errorf("%s darf nicht auf Gleisart %q fahren", vt.Name, p.Railway)
		}
		if !network.GaugesCompatible(p.Gauge, gauge) {
			return fmt.Errorf("Spurweite passt nicht (Gleis %s mm, Fahrzeug %s mm)", p.Gauge, gauge)
		}
	}
	return nil
}
