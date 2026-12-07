package demand

import (
	"testing"

	"trainsimulator/internal/geo"
)

func TestSameName(t *testing.T) {
	cases := []struct {
		a, b string
		want bool
	}{
		{"München Hauptbahnhof", "Hauptbahnhof (tief)", true},
		{"München Hauptbahnhof", "München Hauptbahnhof Gleis 27-36", true},
		{"München Hbf", "München Hauptbahnhof Gleis 5-10", true},
		{"Berlin Hauptbahnhof", "Berlin Hauptbahnhof (Tief)", true},
		{"Hamburg Hauptbahnhof", "Hamburg Hauptbahnhof (S-Bahn)", true},
		{"Berlin Friedrichstraße, Bahnhof", "Berlin, S Friedrichstraße (Stadtbahn)", true},
		{"Berlin Ostbahnhof", "Berlin, S Ostbahnhof", true},
		{"München Hauptbahnhof", "Hackerbrücke", false},
		{"Nürnberg Hauptbahnhof", "Nürnberg-Steinbühl", false},
		{"Erfurt Hbf", "Erfurt Nord", false},
	}
	for _, c := range cases {
		if got := sameName(c.a, c.b); got != c.want {
			t.Errorf("sameName(%q, %q) = %v, erwartet %v (%v / %v)", c.a, c.b, got, c.want, nameTokens(c.a), nameTokens(c.b))
		}
	}
}

// München Hbf in Teilen: Die Klasse kommt aus der Summe; die Hackerbrücke (anderer Name, 640 m) bleibt
// für sich; die DB-Preisklasse hebt einen zu klein geschätzten Bahnhof auf höchstens eine Klasse darunter.
func TestApplyGroups(t *testing.T) {
	proj := geo.NewProjection(11.56, 48.14)
	pt := func(lon, lat float64) []geo.Point { return []geo.Point{{Lon: lon, Lat: lat}} }
	stations := []Station{
		{ID: 1, Mode: ModeRail, Name: "München Hauptbahnhof", Points: pt(11.5600, 48.1402)},
		{ID: 2, Mode: ModeRail, Name: "München Hauptbahnhof Gleis 27-36", Points: pt(11.5585, 48.1410)},
		{ID: 3, Mode: ModeRail, Name: "Hauptbahnhof (tief)", Points: pt(11.5610, 48.1420)},
		{ID: 4, Mode: ModeRail, Name: "Hackerbrücke", Points: pt(11.5480, 48.1420)},
		{ID: 5, Mode: ModeTram, Name: "Hauptbahnhof", Points: pt(11.5605, 48.1405)},        // andere Verkehrsart
		{ID: 6, Mode: ModeRail, Name: "Kleinstadt", Category: 2, Points: pt(11.70, 48.20)}, // Preisklasse 2
	}
	results := map[int]*Result{
		1: {Score: 20000}, 2: {Score: 15000}, 3: {Score: 30000}, 4: {Score: 20000}, 5: {Score: 3000}, 6: {Score: 1000},
	}
	if n := applyGroups(stations, results, proj); n != 3 {
		t.Errorf("%d Stationen in Gruppen, erwartet 3", n)
	}
	for _, id := range []int{1, 2, 3} {
		if c := results[id].Class; c != classOf(65000, ModeRail) {
			t.Errorf("Station %d: Klasse %d, erwartet die der Gruppe (%d)", id, c, classOf(65000, ModeRail))
		}
		if results[id].Score == 65000 {
			t.Errorf("Station %d: Punktzahl der Gruppe übernommen – Einwohner zählten mehrfach", id)
		}
	}
	if c := results[4].Class; c != classOf(20000, ModeRail) {
		t.Errorf("Hackerbrücke: Klasse %d, erwartet %d", c, classOf(20000, ModeRail))
	}
	if c := results[6].Class; c != 3 {
		t.Errorf("Preisklasse 2 als Untergrenze: Klasse %d, erwartet 3", c)
	}
}
