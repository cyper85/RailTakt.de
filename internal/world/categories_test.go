package world

import (
	"slices"
	"testing"
)

func TestBoardingsCategory(t *testing.T) {
	for _, c := range []struct{ n, want int }{
		{61362, 1}, {35000, 1}, {23621, 2}, {15000, 2}, {9923, 3}, {5000, 3}, {3341, 4}, {500, 5}, {99, 7}, {0, 0},
	} {
		if got := BoardingsCategory(c.n); got != c.want {
			t.Errorf("%d Einsteiger: Kategorie %d, erwartet %d", c.n, got, c.want)
		}
	}
}

func TestNSCategory(t *testing.T) {
	if NSCategory("megastation") != 1 || NSCategory("knooppuntIntercitystation") != 2 ||
		NSCategory("stoptreinstation") != 6 || NSCategory("unbekannt") != 0 {
		t.Error("NS-Stationstypen falsch zugeordnet")
	}
}

func TestNameParts(t *testing.T) {
	p := NameParts("Bruxelles-Nord - Brussel-Noord")
	for _, want := range []string{"bruxelles nord", "brussel noord"} {
		if !slices.Contains(p, want) {
			t.Errorf("%q fehlt in %q", want, p)
		}
	}
	if p := NameParts("Liège-Guillemins"); !slices.Equal(p, []string{"liege guillemins"}) {
		t.Errorf("Akzente: %q", p)
	}
	// Abkürzungen der NS-Liste gegen die Namen in OSM
	for nsName, osm := range map[string]string{
		"Alphen a/d Rijn":     "Alphen aan den Rijn",
		"Den Haag Laan v NOI": "Den Haag Laan van NOI",
		"Houthem-St. Gerlach": "Houthem-Sint Gerlach",
		"Maastricht Randwyck": "Maastricht Randwijck",
		"Boven-Hardinxveld":   "Boven Hardinxveld",
	} {
		if !slices.Contains(NameParts(osm), NormName(nsName)) {
			t.Errorf("%q passt nicht zu %q (%q)", nsName, osm, NameParts(osm))
		}
	}
	if slices.Contains(NameParts("Mechelen-Nekkerspoel"), "mechelen") {
		t.Error("Mechelen-Nekkerspoel darf nicht als Mechelen gelten")
	}
}

// Gepflegte Listen: jede Kategorie gültig, kein Name doppelt.
func TestKnownStations(t *testing.T) {
	seen := map[string]bool{}
	for _, k := range KnownStations("benelux") {
		if c := k.Cat(); c < 1 || c > 7 {
			t.Errorf("%s: Kategorie %d", k.Names[0], c)
		}
		if seen[k.Names[0]] {
			t.Errorf("%s doppelt", k.Names[0])
		}
		seen[k.Names[0]] = true
	}
	if len(KnownStations("germany")) != 0 {
		t.Error("Deutschland: Kategorie kommt aus OSM")
	}
}

func TestCorridorsByRegion(t *testing.T) {
	if len(Corridors("germany")) == 0 || len(Corridors("benelux")) == 0 || Corridors("thueringen") != nil {
		t.Error("Korridore je Gebiet")
	}
}
