package main

import (
	"fmt"
	"math"
	"strconv"
	"strings"

	"trainsimulator/internal/demand"
	"trainsimulator/internal/geo"
	"trainsimulator/internal/osmdata"
	"trainsimulator/internal/topology"
)

// Einzugsgebiet der Übergabebahnhöfe (docs/spielkonzept.md 11a-2, Stufe 2): Ein Übergabebahnhof steht
// für das Land dahinter. Seine Größe kommt aus den Orten jenseits der Grenze (place=city/town/village
// aus den Nachbarauszügen): Jeder Ort zählt für den nächsten Übergabebahnhof derselben Verkehrsart,
// mit der Entfernung abnehmend. Fernreisende aus dem weiteren Hinterland kommen über die Korridore
// (internal/world), nicht von hier.

// handoverCatch: Reichweite und Abfall (km) des Einzugsgebiets je Verkehrsart.
var handoverCatch = map[string]struct{ maxKm, decayKm float64 }{
	"rail": {60, 15},
	"tram": {10, 3},
}

const (
	// handoverShare: Anteil der gewichteten Einwohner, der als Einwohner des Übergabebahnhofs zählt –
	// nicht jeder fährt über die Grenze. Abgestimmt so, dass Basel und Salzburg etwa Größenklasse 1–2
	// erreichen, kleine Grenzübergänge Klasse 6–7.
	handoverShare = 0.3
	handoverJobs  = 0.5  // Arbeitsplätze je Einwohner (wie im Mittel der Bahnhöfe im Inland)
	handoverLeis  = 0.05 // Freizeit je Einwohner
	// handoverPreferKm: So viel weiter darf ein Übergabebahnhof für alles (Handover "all") liegen und
	// bekommt den Ort trotzdem statt eines näheren reinen Personenbahnhofs.
	handoverPreferKm = 2.0
)

// placePopulation: Einwohner eines Ortes – aus population, sonst nach Ortsart.
func placePopulation(t map[string]string) float64 {
	if v := strings.NewReplacer(" ", "", ".", "", ",", "", "'", "").Replace(t["population"]); v != "" {
		if n, err := strconv.ParseFloat(v, 64); err == nil && n > 0 {
			return n
		}
	}
	return map[string]float64{"city": 50000, "town": 8000, "village": 800}[t["place"]]
}

// handoverSizes setzt Einwohner, Arbeitsplätze, Freizeit und Größenklasse der Übergabebahnhöfe.
func handoverSizes(net *topology.Network, core *geo.Area, path string) error {
	if path == "" {
		return fmt.Errorf("keine Ortsdatei (-places)")
	}
	data, err := osmdata.Load(path)
	if err != nil {
		return err
	}
	byMode := map[string][]*topology.Station{}
	for _, st := range net.Stations {
		if st.Kind == "handover" {
			byMode[st.Mode] = append(byMode[st.Mode], st)
		}
	}
	weighted := map[*topology.Station]float64{}
	used := 0
	for _, n := range data.Nodes {
		pop := placePopulation(n.Tags)
		if pop <= 0 || core.Contains(n.Point) {
			continue
		}
		for mode, c := range handoverCatch {
			var best *topology.Station
			bestKm := c.maxKm
			for _, st := range byMode[mode] {
				if km := geo.Distance(n.Point, st.Point) / 1000; km < bestKm {
					best, bestKm = st, km
				}
			}
			if best != nil && best.Handover != "all" {
				// Liegen zwei Übergabebahnhöfe fast beieinander (Salzburg Hbf und seine S-Bahn-Station),
				// bekommt der mit Güter- und Fernverkehr das Einzugsgebiet.
				near := bestKm + handoverPreferKm
				for _, st := range byMode[mode] {
					if km := geo.Distance(n.Point, st.Point) / 1000; st.Handover == "all" && km < near {
						best, near = st, km
					}
				}
			}
			if best != nil {
				weighted[best] += pop * math.Exp(-bestKm/c.decayKm)
				used++
			}
		}
	}
	for _, sts := range byMode {
		for _, st := range sts {
			setHandoverSize(st, weighted[st])
		}
	}
	net.Stats["world.handover_places"] = used
	return nil
}

// setHandoverSize: Größe eines Übergabebahnhofs aus seinen gewichteten Einwohnern jenseits der Grenze.
func setHandoverSize(st *topology.Station, weighted float64) {
	r := math.Round(handoverShare * weighted)
	st.Residents, st.Jobs, st.Leisure = r, math.Round(handoverJobs*r), math.Round(handoverLeis*r)
	st.SizeScore = demand.Score(st.Residents, st.Jobs, st.Leisure)
	st.SizeClass = demand.ClassOf(st.SizeScore, st.Mode)
}
