package main

import "testing"

func TestParseMapStart(t *testing.T) {
	if m, err := parseMapStart(""); err != nil || m != defaultMapStart {
		t.Errorf("leer: %+v %v", m, err)
	}
	if m, err := parseMapStart("4.90, 51.40, 8"); err != nil || m != (mapStart{Lon: 4.9, Lat: 51.4, Zoom: 8}) {
		t.Errorf("Benelux: %+v %v", m, err)
	}
	for _, bad := range []string{"4.9,51.4", "x,51,8", "200,51,8", "4.9,51.4,30"} {
		if m, err := parseMapStart(bad); err == nil || m != defaultMapStart {
			t.Errorf("%q: %+v %v", bad, m, err)
		}
	}
}
