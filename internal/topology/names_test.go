package topology

import (
	"testing"

	"trainsimulator/internal/osmdata"
)

func TestStripStationWords(t *testing.T) {
	for in, want := range map[string]string{
		"Hp. Freital-Deuben":          "Freital-Deuben",
		"Bhf. Tharandt":               "Tharandt",
		"Bf. Dresden Mitte":           "Dresden Mitte",
		"Hp Salzgitter-Thiede":        "Salzgitter-Thiede",
		"Haltepunkt Kinderwaldstätte": "Kinderwaldstätte",
		"Bahnhof Norddeich Mole":      "Norddeich Mole",
		"Cloppenburg, Bahnhof":        "Cloppenburg",
		"Wurzen Bahnhof":              "Wurzen",
		"Erkner, S-Bahnhof":           "Erkner",
		"Rülzheim Bf":                 "Rülzheim",
		"Bahnhof":                     "Bahnhof", // bleibt: sonst kein Name
		"Hauptbahnhof":                "Hauptbahnhof",
		"Bahnhofstraße":               "Bahnhofstraße",
		"Wolkenstein, Bahnhof/B101":   "Wolkenstein, Bahnhof/B101",
	} {
		if got := stripStationWords(in); got != want {
			t.Errorf("stripStationWords(%q) = %q, erwartet %q", in, got, want)
		}
	}
}

func stationNamed(net *Network, name string) *Station {
	for _, s := range net.Stations {
		if s.Name == name {
			return s
		}
	}
	return nil
}

// Nachbau Norddeich Mole: Die stop_area heißt „Bahnhof Norddeich Mole“, das Bahnhofsobjekt
// „Norddeich Mole“. Der Name des Bahnhofsobjekts gilt.
func TestStationNameFromStationElement(t *testing.T) {
	td := newTestData()
	td.node(1, 10.990, 51.0)
	td.node(2, 11.000, 51.0, "public_transport", "stop_position", "train", "yes")
	td.node(3, 11.010, 51.0)
	td.way(10, []int64{1, 2, 3}, "railway", "rail")
	td.node(40, 11.000, 51.0002, "railway", "halt", "public_transport", "station", "train", "yes", "name", "Norddeich Mole")
	td.d.Relations[50] = &osmdata.Relation{ID: 50,
		Tags:    map[string]string{"public_transport": "stop_area", "name": "Bahnhof Norddeich Mole"},
		Members: []osmdata.Member{{Type: "node", Ref: 2, Role: "stop"}, {Type: "node", Ref: 40}},
	}
	net := build(t, td)
	if len(net.Stations) != 1 || net.Stations[0].Name != "Norddeich Mole" {
		t.Errorf("Stationen %+v – erwartet „Norddeich Mole“", net.Stations)
	}
}

// Nachbau VVO: Ohne Bahnhofsobjekt kommt der Name von der Halteposition, sonst bereinigt aus der
// stop_area („Hp. Freital-Deuben“ → „Freital-Deuben“).
func TestStationNameFallbacks(t *testing.T) {
	td := newTestData()
	td.node(1, 10.990, 51.0)
	td.node(2, 11.000, 51.0, "public_transport", "stop_position", "train", "yes", "name", "Salzgitter-Thiede")
	td.node(3, 11.010, 51.0)
	td.node(4, 11.020, 51.0, "public_transport", "stop_position", "train", "yes")
	td.node(5, 11.030, 51.0)
	td.way(10, []int64{1, 2, 3, 4, 5}, "railway", "rail")
	td.d.Relations[50] = &osmdata.Relation{ID: 50,
		Tags:    map[string]string{"public_transport": "stop_area", "name": "Hp Salzgitter-Thiede"},
		Members: []osmdata.Member{{Type: "node", Ref: 2, Role: "stop"}},
	}
	td.d.Relations[51] = &osmdata.Relation{ID: 51,
		Tags:    map[string]string{"public_transport": "stop_area", "name": "Hp. Freital-Deuben"},
		Members: []osmdata.Member{{Type: "node", Ref: 4, Role: "stop"}},
	}
	net := build(t, td)
	for _, name := range []string{"Salzgitter-Thiede", "Freital-Deuben"} {
		if stationNamed(net, name) == nil {
			t.Errorf("keine Station %q: %+v", name, net.Stations)
		}
	}
}

// Nachbau Chemnitz Hbf: Die stop_area „Hauptbahnhof“ nennt zuerst einen Straßenbahnhalt, dann die
// Bahnsteiggleise; das Bahnhofsobjekt heißt „Chemnitz Hauptbahnhof“. Erwartet: ein Bahnhof
// (Eisenbahn) mit dem Namen des Bahnhofsobjekts und eine eigene Straßenbahnhaltestelle.
func TestMixedStopAreaSplitsByMode(t *testing.T) {
	td := newTestData()
	td.node(1, 10.990, 51.0)
	td.node(2, 11.000, 51.0, "public_transport", "stop_position", "train", "yes", "local_ref", "1")
	td.node(3, 11.010, 51.0)
	td.way(10, []int64{1, 2, 3}, "railway", "rail")
	td.node(11, 10.999, 51.001)
	td.node(12, 11.000, 51.001, "public_transport", "stop_position", "railway", "tram_stop", "tram", "yes", "name", "Hauptbahnhof")
	td.node(13, 11.001, 51.001)
	td.way(20, []int64{11, 12, 13}, "railway", "tram")
	td.node(40, 11.000, 51.0003, "railway", "station", "public_transport", "station", "station", "train",
		"train", "yes", "name", "Chemnitz Hauptbahnhof")
	td.d.Relations[50] = &osmdata.Relation{ID: 50,
		Tags: map[string]string{"public_transport": "stop_area", "name": "Hauptbahnhof"},
		Members: []osmdata.Member{{Type: "node", Ref: 12, Role: "stop"}, {Type: "node", Ref: 2, Role: "stop"},
			{Type: "node", Ref: 40}},
	}
	net := build(t, td)
	rail, tram := stationNamed(net, "Chemnitz Hauptbahnhof"), stationNamed(net, "Hauptbahnhof")
	if rail == nil || rail.Mode != "rail" || rail.OSMID != 40 {
		t.Errorf("Bahnhof %+v – erwartet Eisenbahn, Bahnhofsobjekt 40", rail)
	}
	if tram == nil || tram.Mode != "tram" {
		t.Errorf("Straßenbahnhalt %+v – erwartet eigene Station", tram)
	}
	for _, sp := range net.Stops {
		if want := map[int64]*Station{2: rail, 12: tram}[sp.Node]; want != nil && sp.Station != want.ID {
			t.Errorf("Halteposition %d an Station %d, erwartet %d", sp.Node, sp.Station, want.ID)
		}
	}
}

// „Hp Gitterseer Straße“ am Bahnhofsobjekt selbst: Der Name bleibt, der Inspektor meldet ihn.
func TestStationNameMarkerIssue(t *testing.T) {
	td := newTestData()
	td.node(1, 10.990, 51.0)
	td.node(2, 11.000, 51.0)
	td.node(3, 11.010, 51.0)
	td.way(10, []int64{1, 2, 3}, "railway", "rail")
	td.node(40, 11.000, 51.0002, "railway", "halt", "name", "Hp Gitterseer Straße")
	net := build(t, td)
	if stationNamed(net, "Hp Gitterseer Straße") == nil {
		t.Errorf("Stationen %+v – Name des Bahnhofsobjekts bleibt", net.Stations)
	}
	found := false
	for _, is := range net.Issues {
		found = found || is.Kind == "station_name_marker" && is.OSMID == 40
	}
	if !found {
		t.Errorf("keine Auffälligkeit station_name_marker: %+v", net.Issues)
	}
}

// Stadtbahnstation mit tram=yes: Straßenbahn nur, wenn auch eine Halteposition es sagt (Bonn, Köln);
// mit Haltepositionen nur light_rail=yes richtet sie sich nach dem Gleis (Stuttgart Hölderlinplatz).
func TestLightRailStationTramTag(t *testing.T) {
	for _, c := range []struct {
		stopTags []string
		want     string
	}{
		{[]string{"light_rail", "yes"}, "rail"},
		{[]string{"tram", "yes", "light_rail", "yes"}, "tram"},
	} {
		td := newTestData()
		td.node(1, 10.990, 51.0)
		td.node(2, 11.000, 51.0, append([]string{"public_transport", "stop_position", "railway", "stop", "name", "Hölderlinplatz"}, c.stopTags...)...)
		td.node(3, 11.010, 51.0)
		td.way(10, []int64{1, 2, 3}, "railway", "light_rail")
		td.node(40, 11.000, 51.0001, "railway", "halt", "public_transport", "station", "station", "light_rail",
			"light_rail", "yes", "tram", "yes", "name", "Hölderlinplatz")
		td.d.Relations[50] = &osmdata.Relation{ID: 50,
			Tags:    map[string]string{"public_transport": "stop_area", "name": "Hölderlinplatz"},
			Members: []osmdata.Member{{Type: "node", Ref: 2, Role: "stop"}, {Type: "node", Ref: 40}},
		}
		net := build(t, td)
		if st := stationNamed(net, "Hölderlinplatz"); st == nil || st.Mode != c.want {
			t.Errorf("Haltepositionen %v: Station %+v, erwartet %s", c.stopTags, st, c.want)
		}
	}
}
