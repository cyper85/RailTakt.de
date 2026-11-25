package demand

import (
	"testing"

	"trainsimulator/internal/geo"
)

func TestLeisureOf(t *testing.T) {
	// egapark: Park (36 ha) und Sehenswürdigkeit – der höhere Wert zählt
	ega := &poi{keys: []string{"leisure=park", "tourism=attraction"}, known: true, areaHa: 36, name: "egapark"}
	if w, v := leisureOf(ega, nil); w != 36*parkPerHa || v != nil {
		t.Errorf("egapark: %.0f, Venue %v", w, v)
	}
	// unbekannter Park und unbekannte Halle zählen nicht
	if w, _ := leisureOf(&poi{keys: []string{"leisure=park"}, areaHa: 50}, nil); w != 0 {
		t.Errorf("unbekannter Park: %.0f", w)
	}
	if w, v := leisureOf(&poi{keys: []string{"amenity=events_venue"}}, nil); w != 0 || v != nil {
		t.Errorf("unbekannte Halle: %.0f %v", w, v)
	}
	// bekannte Messe: Alltagswert und Veranstaltungsort; Kapazität aus OSM
	messe := &poi{keys: []string{"amenity=exhibition_centre"}, known: true, osmType: "way", osmID: 1, name: "Messe", capacity: "12 000"}
	w, v := leisureOf(messe, nil)
	if w != 500 || v == nil || v.Kind != VenueFair || v.Visitors != 12000 {
		t.Errorf("Messe: %.0f %+v", w, v)
	}
	// Korrektur: Freizeitwert und Veranstaltungsart überschreiben
	visitors, kind := 2500.0, VenueHall
	w, v = leisureOf(&poi{keys: []string{"tourism=attraction"}, known: true, osmType: "way", osmID: 2, name: "X"},
		&Override{Visitors: &visitors, EventKind: &kind})
	if w != 2500 || v == nil || v.Kind != VenueHall {
		t.Errorf("Korrektur: %.0f %+v", w, v)
	}
}

// Große Fläche: Die Station am Rand zählt, auch wenn der Schwerpunkt weit weg ist.
func TestNearestToShape(t *testing.T) {
	proj := geo.NewProjection(11, 51)
	stations := []Station{{ID: 1, Mode: ModeTram, Points: []geo.Point{proj.ToPoint(0, 0)}}}
	idx := newStationIndex(proj, stations, ModeTram, 250)
	p := &poi{x: 600, y: 0, edge: [][2]float64{{40, -200}, {40, 200}, {1200, 200}, {1200, -200}}}
	if id, ok := idx.nearestToShape(p, 300); !ok || id != 1 {
		t.Errorf("Station am Rand nicht gefunden (%d, %v)", id, ok)
	}
	if _, ok := idx.nearestToShape(&poi{x: 600, y: 0}, 300); ok {
		t.Error("ohne Rand dürfte der Schwerpunkt (600 m) nicht reichen")
	}
}
