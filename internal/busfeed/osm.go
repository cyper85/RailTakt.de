package busfeed

import (
	"math"
	"strconv"
	"strings"

	"trainsimulator/internal/geo"
	"trainsimulator/internal/osmdata"
)

// FromOSM wertet OSM-Buslinien aus (route=bus/trolleybus mit ihren Haltestellen, vorgefiltert
// mit scripts/prepare-bus.sh) und die Fährlinien aus fe. Jede Linienvariante zählt wie eine Fahrt;
// Feeders bleibt leer, maßgeblich ist FeederLines. path leer: nur Fähren.
func FromOSM(path string, fe Ferries, stations []Station) (map[int]Result, error) {
	d := &osmdata.Data{}
	if path != "" {
		var err error
		if d, err = osmdata.Load(path); err != nil {
			return nil, err
		}
	}
	ix := newIndex(stations)
	point := func(m osmdata.Member) (geo.Point, bool) {
		switch m.Type {
		case "node":
			if n := d.Nodes[m.Ref]; n != nil {
				return n.Point, true
			}
		case "way":
			if w := d.Ways[m.Ref]; w != nil {
				if pts := d.WayPoints(w); len(pts) > 0 {
					return pts[0], true
				}
			}
		}
		return geo.Point{}, false
	}
	// Haltestellen auf ~50 m zusammenfassen (Haltepunkt und Bussteig derselben Stelle)
	stopIdx := map[[2]int]int{}
	stopOf := func(p geo.Point) int {
		x, y := ix.proj.ToXY(p)
		k := [2]int{int(math.Round(x / 50)), int(math.Round(y / 50))}
		if i, ok := stopIdx[k]; ok {
			return i
		}
		i := ix.addStop(p)
		stopIdx[k] = i
		return i
	}
	var trips []*trip
	for _, r := range d.Relations {
		if rt := r.Tags["route"]; rt != "bus" && rt != "trolleybus" {
			continue
		}
		line := r.Tags["network"] + "|" + r.Tags["ref"]
		if r.Tags["ref"] == "" {
			line = "name|" + r.Tags["name"]
		}
		var stopM, platM []osmdata.Member
		for _, m := range r.Members {
			switch {
			case strings.HasPrefix(m.Role, "stop"):
				stopM = append(stopM, m)
			case strings.HasPrefix(m.Role, "platform"):
				platM = append(platM, m)
			}
		}
		if len(stopM) == 0 {
			stopM = platM
		}
		t := &trip{line: line}
		for _, m := range stopM {
			if p, ok := point(m); ok {
				t.stops = append(t.stops, stopOf(p))
			}
		}
		trips = append(trips, t)
	}
	for i, l := range fe.Lines {
		t := &trip{line: "ferry|" + strconv.Itoa(i), ferry: true}
		for _, p := range l {
			t.stops = append(t.stops, stopOf(p))
		}
		trips = append(trips, t)
	}
	ix.finish(trips)
	res := ix.analyse()
	for id, r := range res {
		r.Buses, r.Feeders, r.Covered = 0, 0, false // ohne Fahrplan keine Fahrtenzahl
		res[id] = r
	}
	return res, nil
}
