package network

import (
	"fmt"
	"strconv"
	"strings"
)

// PlaceOf liefert einen Schlüssel für "denselben Bahnhof": Haltepositionen im selben
// Bahnhofsbereich gehören zusammen (egal welches Gleis), sonst zählt die Station.
// Der Schlüssel gilt nur für diese Importversion – zum Speichern dient HaltRef.
func (g *Graph) PlaceOf(node int64) string {
	if z := g.ZoneOf(node); z != nil {
		return fmt.Sprintf("zone:%d", z.ID)
	}
	if s := g.StopAt(node); s != nil {
		return fmt.Sprintf("station:%d", s.Station)
	}
	return fmt.Sprintf("node:%d", node)
}

// HaltRefAt liefert die stabile Referenz der Halteposition an einem Knoten.
func (g *Graph) HaltRefAt(node int64) (HaltRef, bool) {
	if g.StopAt(node) == nil {
		return HaltRef{}, false
	}
	return *g.haltRef(node), true
}

// FindStop sucht eine Halteposition über ihre stabile Referenz.
func (g *Graph) FindStop(h HaltRef) (int64, bool) { return g.findStop(h) }

// RailwayAt liefert die Gleisart an einem Knoten (Straßenbahn/Schmalspur haben Vorrang,
// damit eine Haltestelle an einem Gleiswechsel eindeutig zugeordnet wird).
func (g *Graph) RailwayAt(node int64) (railway, gauge string) {
	for _, e := range g.nodeEnds[node] {
		p := g.Paths[e.Path]
		if railway == "" || p.Railway == "tram" || p.Railway == "narrow_gauge" {
			railway, gauge = p.Railway, p.Gauge
		}
	}
	return railway, gauge
}

// GaugesCompatible: gibt es mindestens eine gemeinsame Spurweite? Fehlt die Angabe,
// nehmen wir Kompatibilität an.
func GaugesCompatible(a, b string) bool {
	if a == "" || b == "" {
		return true
	}
	for _, ga := range strings.Split(a, ";") {
		for _, gb := range strings.Split(b, ";") {
			if strings.TrimSpace(ga) == strings.TrimSpace(gb) {
				return true
			}
		}
	}
	return false
}

// ParseMaxspeed liest OSM-maxspeed ("120", "80 km/h", "50 mph"); unbekannt → 0.
func ParseMaxspeed(s string) float64 {
	s = strings.TrimSpace(strings.ToLower(s))
	factor := 1.0
	if strings.HasSuffix(s, "mph") {
		factor = 1.609344
		s = strings.TrimSpace(strings.TrimSuffix(s, "mph"))
	}
	s = strings.TrimSpace(strings.TrimSuffix(s, "km/h"))
	if i := strings.IndexByte(s, ';'); i >= 0 { // mehrere Werte: den ersten nehmen
		s = s[:i]
	}
	v, err := strconv.ParseFloat(s, 64)
	if err != nil || v <= 0 {
		return 0
	}
	return v * factor
}
