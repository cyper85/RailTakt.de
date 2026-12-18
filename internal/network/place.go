package network

import (
	"fmt"
	"slices"
	"strconv"
	"strings"
	"trainsimulator/internal/msg"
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

// Spurklassen: Das Spiel unterscheidet Spurweiten nur grob, damit der Fahrzeugkatalog klein bleibt.
// Regelspur umfasst auch alle Breitspuren (1520, 1600, 1668, 1676 mm) – bewusst vereinheitlicht.
// Feldbahnen (unter 700 mm: Park-, Museums-, Grubenbahnen) sind nicht spielbar.
const (
	GaugeStandard = "regel"  // ab 1350 mm
	GaugeMetre    = "meter"  // 900–1349 mm (1000, 1067 …)
	GaugeNarrow   = "schmal" // 700–899 mm (750, 760, 785 …)
	GaugeField    = "feld"   // unter 700 mm
)

// GaugeMsg: Spurklasse einer Spurweite als Meldung für Spieler (Schlüssel gauge.*).
func GaugeMsg(gauge string) *msg.Msg { return msg.New("gauge." + GaugeClass(gauge)) }

// GaugeClassNames: Anzeigenamen der Spurklassen (Protokolle und Werkzeuge; Spieler sehen GaugeMsg).
var GaugeClassNames = map[string]string{GaugeStandard: "Regelspur", GaugeMetre: "Meterspur", GaugeNarrow: "Schmalspur (750 mm)", GaugeField: "Feldbahn"}

// GaugeClass ordnet eine Spurweite in mm ihrer Klasse zu ("" = unbekannt). Bei mehreren Werten
// ("1000;1435") zählt der erste.
func GaugeClass(gauge string) string {
	if i := strings.IndexByte(gauge, ';'); i >= 0 {
		gauge = gauge[:i]
	}
	mm, err := strconv.Atoi(strings.TrimSpace(gauge))
	switch {
	case err != nil || mm <= 0:
		return ""
	case mm >= 1350:
		return GaugeStandard
	case mm >= 900:
		return GaugeMetre
	case mm >= 700:
		return GaugeNarrow
	default:
		return GaugeField
	}
}

// EffectiveRailway korrigiert eine häufige OSM-Ungenauigkeit: Ein Gleis mit railway=rail, aber nur
// Meter- oder Schmalspurweite (z. B. die Brücke „Ilfelder Viadukt“ der Harzquerbahn), ist ein
// Schmalspurgleis. Gleise mit Regelspur-Anteil (Dreischienengleis „1000;1435“) bleiben Eisenbahn.
func EffectiveRailway(railway, gauge string) string {
	if railway != "rail" {
		return railway
	}
	cs := gaugeClasses(gauge)
	if len(cs) == 0 || slices.Contains(cs, GaugeStandard) {
		return railway
	}
	return "narrow_gauge"
}

// RailwaySQL: EffectiveRailway als SQL-Ausdruck über den Spalten railway und gauge von net.path.
const RailwaySQL = `CASE WHEN railway = 'rail' AND gauge ~ '^\s*[0-9]+\s*(;\s*[0-9]+\s*)*$'
	AND (SELECT bool_and(g::int < 1350) FROM unnest(string_to_array(gauge, ';')) g) THEN 'narrow_gauge' ELSE railway END`

// gaugeClasses: alle Klassen einer (ggf. mehrfachen) Spurweitenangabe; nil = unbekannt.
func gaugeClasses(gauge string) []string {
	var out []string
	for _, g := range strings.Split(gauge, ";") {
		if c := GaugeClass(g); c != "" {
			out = append(out, c)
		}
	}
	return out
}

// GaugesCompatible: gibt es mindestens eine gemeinsame Spurklasse? Fehlt die Angabe,
// nehmen wir Kompatibilität an.
func GaugesCompatible(a, b string) bool {
	ca, cb := gaugeClasses(a), gaugeClasses(b)
	if ca == nil || cb == nil {
		return true
	}
	for _, x := range ca {
		if slices.Contains(cb, x) {
			return true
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

// SpeedSeg: Höchstgeschwindigkeit auf einem Teil eines Gleisstücks, ab From (m vom Anfang) bis zum
// nächsten Abschnitt – je Fahrtrichtung (Fwd in Pfadrichtung, Bwd dagegen; km/h, 0 = unbekannt).
// Aus maxspeed bzw. maxspeed:forward/backward jedes OSM-Wegs.
type SpeedSeg struct {
	From float64 `json:"f"`
	Fwd  float64 `json:"a,omitempty"`
	Bwd  float64 `json:"b,omitempty"`
}

// LimitAt: Höchstgeschwindigkeit (km/h, 0 = unbekannt) an der Stelle offset (m ab Pfadanfang) in
// Fahrtrichtung dir (+1 in Pfadrichtung). Ohne Abschnitte (älterer Import) gilt Maxspeed.
func (p *Path) LimitAt(offset float64, dir int) float64 {
	if len(p.Speeds) == 0 {
		return p.Maxspeed
	}
	seg := p.Speeds[0]
	for _, s := range p.Speeds[1:] {
		if s.From > offset {
			break
		}
		seg = s
	}
	if dir < 0 {
		return seg.Bwd
	}
	return seg.Fwd
}
