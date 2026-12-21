package main

import (
	"os"
	"path/filepath"
	"testing"

	"trainsimulator/internal/geo"
	"trainsimulator/internal/topology"
	"trainsimulator/internal/world"
)

func TestMatchCategories(t *testing.T) {
	st := func(id int, name, mode string, lon, lat float64) *topology.Station {
		return &topology.Station{ID: id, Name: name, Mode: mode, Point: geo.Point{Lon: lon, Lat: lat}}
	}
	stations := []*topology.Station{
		st(1, "Bruxelles-Nord - Brussel-Noord", "rail", 4.3605, 50.8603),
		st(2, "Mechelen", "rail", 4.4830, 51.0175),
		st(3, "Mechelen-Nekkerspoel", "rail", 4.4900, 51.0300),
		st(4, "Luxembourg", "rail", 6.1340, 49.5998),
		st(5, "Bruxelles-Luxembourg - Brussel-Luxemburg", "rail", 4.3730, 50.8390),
		st(6, "Bruxelles-Nord", "tram", 4.3600, 50.8600),
		st(7, "Amsterdam Centraal", "rail", 4.9003, 52.3789),
	}
	known := append(world.KnownStations("benelux"),
		world.KnownStation{Names: []string{"Amsterdam Centraal", "Amsterdam C."}, Lon: 4.9002, Lat: 52.3791, Category: 1})
	set, missing := matchCategories(stations, known)
	want := map[int]int{1: 1, 2: 2, 3: 0, 4: 1, 5: 3, 6: 0, 7: 1}
	for _, s := range stations {
		if s.Category != want[s.ID] {
			t.Errorf("%s (%s): Kategorie %d, erwartet %d", s.Name, s.Mode, s.Category, want[s.ID])
		}
	}
	if set != 5 || len(missing) != len(known)-5 {
		t.Errorf("gesetzt %d, nicht gefunden %d", set, len(missing))
	}
}

func TestReadNSStations(t *testing.T) {
	path := filepath.Join(t.TempDir(), "ns.csv")
	csv := "id,code,uic,name_short,name_medium,name_long,slug,country,type,geo_lat,geo_lng\n" +
		`266,HT,8400319,"Den Bosch",'s-Hertogenbosch,'s-Hertogenbosch,s-hertogenbosch,NL,knooppuntIntercitystation,51.69048,5.29362` + "\n" +
		`1,AC,8400047,Abcoude,Abcoude,Abcoude,abcoude,NL,stoptreinstation,52.2785,4.977` + "\n" +
		`2,KD,8000001,Köln,Köln,Köln Hbf,koln,D,megastation,50.94,6.95` + "\n"
	if err := os.WriteFile(path, []byte(csv), 0o600); err != nil {
		t.Fatal(err)
	}
	got, err := readNSStations(path)
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 2 {
		t.Fatalf("%d Bahnhöfe, erwartet 2 (nur NL): %+v", len(got), got)
	}
	if got[0].Category != 2 || got[0].Names[0] != "'s-Hertogenbosch" || len(got[0].Names) != 2 || got[1].Category != 6 {
		t.Errorf("%+v", got)
	}
}
