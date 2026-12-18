package main

import (
	"strings"
	"testing"

	"trainsimulator/internal/network"
)

func TestRouteNotes(t *testing.T) {
	nodes := []*network.Node{{ID: 1}, {ID: 2}, {ID: 3}}
	g := network.New("t", nodes, []*network.Path{
		{ID: 1, From: 1, To: 2, Length: 5000, Railway: "rail", Maxspeed: 160, Signals: network.SigPZB},
		{ID: 2, From: 2, To: 3, Length: 9000, Railway: "rail", Maxspeed: 300, Signals: network.SigETCS, Name: "Schnellfahrstrecke Nürnberg-Erfurt"},
	}, nil, nil, nil)
	plain := routeNotes(g, network.Route{Steps: []network.Step{{Path: 1, Dir: 1}}})
	if len(plain) != 0 {
		t.Fatalf("Hinweise ohne Schnellfahrstrecke: %v", plain)
	}
	notes := routeNotes(g, network.Route{Steps: []network.Step{{Path: 1, Dir: 1}, {Path: 2, Dir: 1}}})
	if len(notes) != 2 || !strings.Contains(notes[0].Error(), "Nürnberg-Erfurt") || notes[1].Code != "route.noteHighSpeed" || notes[1].Params["min"] != 120 {
		t.Fatalf("Hinweise: %v", notes)
	}
}
