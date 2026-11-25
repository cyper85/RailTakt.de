package demand

import (
	"fmt"
	"math"
	"strconv"
	"strings"
)

// ── Freizeitziele und Veranstaltungsorte ─────────────────────────────────────
//
// Freizeitwert = „Besucher pro Tag“ (grob) aus OSM-Zielen in der Nähe einer Station. Kleine,
// unbedeutende Objekte sind oft genauso getaggt wie große Ziele – deshalb zählt ein
// Wikidata-Eintrag als Zeichen für ein bekanntes Ziel; Messen, Hallen, Bühnen und Parks zählen
// NUR mit Wikidata-Eintrag (oder einer eigenen Korrektur).
//
// Gemessen wird vom RAND der Fläche (nächster Eckpunkt), nicht vom Schwerpunkt: Bei großen
// Anlagen wie dem egapark (fast 1,3 km Ausdehnung) liegt der Schwerpunkt Hunderte Meter von der
// Haltestelle am Eingang entfernt.
//
// Messen, Veranstaltungshallen und Stadien sind außerdem Veranstaltungsorte: An Veranstaltungs-
// tagen kommen viele Besucher zusätzlich (siehe internal/traffic, Veranstaltungskalender). Der
// Grundwert hier deckt nur den Alltag ab.

var leisureWeights = map[string]struct{ known, other float64 }{
	"tourism=theme_park": {3000, 300}, "tourism=zoo": {2000, 100},
	"leisure=water_park": {800, 200}, "tourism=museum": {300, 30}, "tourism=attraction": {400, 20},
	"natural=peak": {1500, 0},
	// Veranstaltungsorte: Alltag gering, Spitzen über den Veranstaltungskalender
	"leisure=stadium": {400, 100}, "amenity=exhibition_centre": {500, 0},
	"amenity=events_venue": {300, 0}, "amenity=concert_hall": {300, 0}, "amenity=theatre": {300, 0},
	// Parks: nach Fläche (parkPerHa), nur bekannte
	"leisure=park": {0, 0},
}

const (
	parkPerHa = 60.0   // Besucher je Hektar und Tag in bekannten Parks …
	parkMax   = 3000.0 // … höchstens so viele (große Landschaftsparks)
)

// Veranstaltungsorte: Art und Besucher je Veranstaltung, wenn OSM keine Kapazität nennt.
var venueKinds = map[string]struct {
	kind     string
	visitors float64
}{
	"amenity=exhibition_centre": {VenueFair, 8000},
	"amenity=events_venue":      {VenueHall, 3000},
	"amenity=concert_hall":      {VenueHall, 1500},
	"leisure=stadium":           {VenueStadium, 15000},
}

// Arten von Veranstaltungsorten (je eigener Kalender und Tagesgang, siehe internal/traffic).
const (
	VenueFair    = "messe"
	VenueHall    = "halle"
	VenueStadium = "stadion"
)

// Venue ist ein Veranstaltungsort an einer Station.
type Venue struct {
	OSMType  string
	OSMID    int64
	Name     string
	Kind     string  // messe | halle | stadion
	Visitors float64 // Besucher je Veranstaltung (alle Verkehrsmittel)
}

// Override: eigene Korrektur eines Freizeitziels (custom.leisure_override). Leere Felder = automatisch.
type Override struct {
	OSMType       string
	OSMID         int64
	Visitors      *float64 // Freizeitwert (Besucher pro Tag im Alltag)
	EventKind     *string  // messe | halle | stadion | "" (kein Veranstaltungsort)
	EventVisitors *float64 // Besucher je Veranstaltung
	Name          string
}

// OverrideKey: Schlüssel einer Korrektur, z. B. "way/123".
func OverrideKey(osmType string, id int64) string { return fmt.Sprintf("%s/%d", osmType, id) }

// leisureOf: Freizeitwert und – falls Veranstaltungsort – die Veranstaltung eines Ziels.
func leisureOf(p *poi, ov *Override) (weight float64, venue *Venue) {
	for _, key := range p.keys { // ein Objekt, mehrere passende Tags: der höchste Wert zählt
		w := leisureWeights[key]
		v := w.other
		if p.known {
			v = w.known
		}
		if key == "leisure=park" && p.known {
			v = math.Min(parkMax, parkPerHa*p.areaHa)
		}
		weight = math.Max(weight, v)
		if vk, ok := venueKinds[key]; ok && p.known && venue == nil {
			n := vk.visitors
			if c := parseCapacity(p.capacity); c > 0 {
				n = c
			}
			venue = &Venue{OSMType: p.osmType, OSMID: p.osmID, Name: p.name, Kind: vk.kind, Visitors: n}
		}
	}
	if ov != nil {
		if ov.Visitors != nil {
			weight = *ov.Visitors
		}
		if ov.EventKind != nil {
			if *ov.EventKind == "" {
				venue = nil
			} else {
				if venue == nil {
					venue = &Venue{OSMType: p.osmType, OSMID: p.osmID, Name: p.name, Visitors: 3000}
				}
				venue.Kind = *ov.EventKind
			}
		}
		if venue != nil && ov.EventVisitors != nil {
			venue.Visitors = *ov.EventVisitors
		}
		if ov.Name != "" {
			p.name = ov.Name
			if venue != nil {
				venue.Name = ov.Name
			}
		}
	}
	return weight, venue
}

// parseCapacity liest die OSM-Kapazität ("18599", "18 599", "ca. 5000"); 0 = unbekannt.
func parseCapacity(s string) float64 {
	v := parsePopulation(s)
	if v < 100 || v > 100000 {
		return 0
	}
	return v
}

// nearestToShape: nächste Station (im Umkreis r) zum Rand bzw. Punkt eines Ziels.
func (idx *stationIndex) nearestToShape(p *poi, r float64) (int, bool) {
	best, ok := idx.nearestDist(p.x, p.y, r)
	bestD := r
	if ok {
		bestD = best.d
	}
	for _, v := range p.edge {
		if c, found := idx.nearestDist(v[0], v[1], bestD); found && c.d < bestD {
			best, bestD, ok = c, c.d, true
		}
	}
	return best.id, ok
}

type stationHit struct {
	id int
	d  float64
}

// nearestDist wie nearest, aber mit Entfernung.
func (idx *stationIndex) nearestDist(x, y, r float64) (stationHit, bool) {
	best := stationHit{d: r}
	found := false
	c := int32(math.Ceil(r / idx.cell))
	cx, cy := int32(math.Floor(x/idx.cell)), int32(math.Floor(y/idx.cell))
	for i := cx - c; i <= cx+c; i++ {
		for j := cy - c; j <= cy+c; j++ {
			for _, sp := range idx.cells[[2]int32{i, j}] {
				if d := math.Hypot(sp.x-x, sp.y-y); d <= best.d {
					best, found = stationHit{sp.station, d}, true
				}
			}
		}
	}
	return best, found
}

// parseOSMID liest "@id" aus dem GeoJSON-Export (Zahl oder Text).
func parseOSMID(v any) int64 {
	switch x := v.(type) {
	case float64:
		return int64(x)
	case string:
		n, _ := strconv.ParseInt(strings.TrimSpace(x), 10, 64)
		return n
	}
	return 0
}
