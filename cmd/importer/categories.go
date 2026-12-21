package main

import (
	"encoding/csv"
	"errors"
	"fmt"
	"io"
	"log"
	"os"
	"slices"
	"strconv"

	"trainsimulator/internal/geo"
	"trainsimulator/internal/topology"
	"trainsimulator/internal/world"
)

// applyCategories setzt die Stationskategorie außerhalb Deutschlands (internal/world/categories.go):
// aus der NS-Liste (Datei der Datenaufbereitung, optional) und den gepflegten Bahnhöfen des Gebiets.
// Eine Kategorie aus OSM (DB-Preisklasse, etwa an deutschen Übergabebahnhöfen) bleibt, wo es keine
// andere gibt.
func applyCategories(net *topology.Network, region, csvPath string) error {
	known := world.KnownStations(region)
	if csvPath != "" {
		ns, err := readNSStations(csvPath)
		switch {
		case errors.Is(err, os.ErrNotExist):
			log.Printf("Stationskategorien: %s fehlt (scripts/prepare-data.sh)", csvPath)
		case err != nil:
			return err
		default:
			known = append(known, ns...)
		}
	}
	if len(known) == 0 {
		return nil
	}
	set, missing := matchCategories(net.Stations, known)
	net.Stats["category.matched"] = set
	net.Stats["category.missing"] = len(missing)
	for _, m := range missing {
		log.Printf("Stationskategorie: kein Bahnhof %q in OSM (Kategorie %d)", m.Names[0], m.Cat())
	}
	return nil
}

// matchCategories ordnet jedem gepflegten Bahnhof den nächsten Bahnhof (Bahn, kein Güterkunde) im
// Umkreis von world.MatchKm zu, dessen Name passt. Liefert die Zahl der gesetzten und die nicht
// gefundenen Einträge.
func matchCategories(stations []*topology.Station, known []world.KnownStation) (int, []world.KnownStation) {
	parts := make(map[int][]string, len(stations))
	for _, st := range stations {
		if st.Mode == "rail" && st.Kind != "freight" {
			parts[st.ID] = world.NameParts(st.Name)
		}
	}
	var missing []world.KnownStation
	set := 0
	for _, k := range known {
		var names []string
		for _, n := range k.Names {
			names = append(names, world.NormName(n))
		}
		at := geo.Point{Lon: k.Lon, Lat: k.Lat}
		var best *topology.Station
		bestM := world.MatchKm * 1000
		for _, st := range stations {
			p, ok := parts[st.ID]
			if !ok || !slices.ContainsFunc(p, func(s string) bool { return slices.Contains(names, s) }) {
				continue
			}
			if m := geo.Distance(at, st.Point); m < bestM {
				best, bestM = st, m
			}
		}
		if best == nil {
			missing = append(missing, k)
			continue
		}
		best.Category = k.Cat()
		set++
	}
	return set, missing
}

// readNSStations liest die Stationsliste von Rijden de Treinen (CSV mit Kopfzeile: name_short,
// name_medium, name_long, country, type, geo_lat, geo_lng); nur Bahnhöfe in den Niederlanden.
func readNSStations(path string) ([]world.KnownStation, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	r := csv.NewReader(f)
	head, err := r.Read()
	if err != nil {
		return nil, fmt.Errorf("%s: %w", path, err)
	}
	col := map[string]int{}
	for i, h := range head {
		col[h] = i
	}
	for _, need := range []string{"name_long", "country", "type", "geo_lat", "geo_lng"} {
		if _, ok := col[need]; !ok {
			return nil, fmt.Errorf("%s: Spalte %s fehlt", path, need)
		}
	}
	get := func(rec []string, name string) string {
		if i, ok := col[name]; ok && i < len(rec) {
			return rec[i]
		}
		return ""
	}
	var out []world.KnownStation
	for {
		rec, err := r.Read()
		if err == io.EOF {
			break
		}
		if err != nil {
			return nil, fmt.Errorf("%s: %w", path, err)
		}
		cat := world.NSCategory(get(rec, "type"))
		lat, err1 := strconv.ParseFloat(get(rec, "geo_lat"), 64)
		lon, err2 := strconv.ParseFloat(get(rec, "geo_lng"), 64)
		if get(rec, "country") != "NL" || cat == 0 || err1 != nil || err2 != nil {
			continue
		}
		var names []string
		for _, c := range []string{"name_long", "name_medium", "name_short"} {
			if n := get(rec, c); n != "" && !slices.Contains(names, n) {
				names = append(names, n)
			}
		}
		out = append(out, world.KnownStation{Names: names, Lon: lon, Lat: lat, Category: cat})
	}
	return out, nil
}
