// Package demand schätzt die Größe von Stationen aus OSM-Daten: Einwohner (aus der
// Geschossfläche der Wohngebäude), Arbeitsplätze (Geschossfläche von Gewerbe, Büros,
// Handel, Industrie) und Freizeitwert (Freizeitziele in der Nähe).
//
// Jedes Gebäude bzw. Ziel gehört zur nächstgelegenen Station derselben Verkehrsart im
// Umkreis – so wird niemand doppelt gezählt, und benachbarte Stationen teilen sich ihr
// Umland. Bahn und Straßenbahn werden getrennt gerechnet (sie bedienen dieselben Menschen).
package demand

import (
	"math"

	"trainsimulator/internal/geo"
)

// Verkehrsarten, für die getrennt gerechnet wird.
const (
	ModeRail   = "rail"
	ModeTram   = "tram"
	ModeSubway = "subway"
	// ModeMonorail: Schwebebahn – Einzugsgebiet und Schwellen wie die Straßenbahn
	ModeMonorail = "monorail"
)

// Station ist eine Station mit ihren Haltepositionen (an diesen wird gemessen).
type Station struct {
	ID     int
	Mode   string
	Points []geo.Point // Haltepositionen; ohne (z. B. U-Bahnhof ohne Gleis im Netz) zählt die Station nicht
	// Für Bahnhofsgruppen und die Untergrenze der Klasse (groups.go):
	Name     string
	Zones    []int // Bahnhofsbereiche der Haltepositionen
	Category int   // DB-Preisklasse (0 = unbekannt)
}

// Result ist die geschätzte Größe einer Station.
type Result struct {
	Residents  float64 // Einwohner im Einzugsgebiet
	Jobs       float64 // Arbeitsplätze und Ausbildungsplätze
	Leisure    float64 // Freizeitwert (in „Besuchern pro Tag“, grob)
	TopLeisure string  // wichtigstes Freizeitziel
	Venues     []Venue // Veranstaltungsorte (Messe, Halle, Stadion) für den Veranstaltungskalender
	Score      float64
	Class      int // 1 (sehr groß) … 7 (sehr klein), angelehnt an die DB-Preisklassen
}

// Parameter – bewusst an einer Stelle, damit man sie beim Kalibrieren findet.
var (
	catchment        = map[string]float64{ModeRail: 1500, ModeTram: 500, ModeSubway: 600, ModeMonorail: 500} // m
	leisureCatchment = map[string]float64{ModeRail: 800, ModeTram: 300, ModeSubway: 400, ModeMonorail: 300}
	peakCatchment    = 300.0     // Gipfel zählen nur direkt am Halt (Brocken)
	defaultDensity   = 1.0 / 55  // Einwohner je m² Geschossfläche ohne Ortsangabe
	minDensity       = 1.0 / 200 // Grenzen für die aus Ortsangaben errechnete Dichte
	maxDensity       = 1.0 / 25
	jobWeight        = 0.8 // Arbeitsplätze zählen etwas weniger als Einwohner
	// Score-Schwellen für Klasse 1 … 6 je Verkehrsart.
	// Bahn: kalibriert an den DB-Preisklassen der Thüringer Bahnhöfe – gleiche Verteilung
	// (z. B. 32 % Kategorie 7 ↔ 32 % unserer Klasse 7).
	// Straßenbahn: kleines Einzugsgebiet und dichte Haltestellenfolge – mit den Bahn-Schwellen
	// wäre fast alles Klasse 6–7. Deshalb eigene Schwellen, so gewählt, dass sich die
	// Haltestellen genauso auf die Klassen verteilen wie die Bahnhöfe.
	classThresholds = map[string][]float64{
		ModeRail: {80000, 57000, 33000, 24000, 14500, 3200},
		ModeTram: {19000, 11500, 8300, 6900, 5100, 2000},
		// U-Bahn: etwas größeres Einzugsgebiet als die Straßenbahn (Fläche × 1,44), nur in Großstädten.
		// Vorläufig hochgerechnet aus den Straßenbahn-Schwellen – kalibrieren, sobald Daten vorliegen.
		ModeSubway:   {30000, 19000, 13000, 10000, 7500, 3000},
		ModeMonorail: {19000, 11500, 8300, 6900, 5100, 2000},
	}
)

// placeRadius: Bis zu dieser Entfernung (m) gehört ein Gebäude zu einem Ort dieser Art.
var placeRadius = map[string]float64{"city": 12000, "town": 5000, "village": 2500, "hamlet": 1000}

// Wohngebäude: Standard-Geschosse, wenn building:levels fehlt.
var residentialLevels = map[string]float64{
	"apartments": 4, "residential": 3, "house": 2, "detached": 1.5, "semidetached_house": 2,
	"terrace": 2, "bungalow": 1, "farm": 1.5, "dormitory": 4,
}

// Arbeitsstätten: Standard-Geschosse und Geschossfläche je Arbeitsplatz (m²).
var jobBuildings = map[string]struct{ levels, m2PerJob float64 }{
	"office": {4, 25}, "commercial": {2, 35}, "retail": {1, 45}, "supermarket": {1, 60},
	"industrial": {1, 100}, "warehouse": {1, 200}, "hospital": {4, 40}, "university": {3, 30},
	"school": {2, 40}, "college": {3, 30}, "public": {2, 30}, "civic": {2, 30}, "government": {3, 25},
	"hotel": {4, 60}, "train_station": {2, 80},
}

// Unbestimmte Gebäude (building=yes) bekommen ihre Art von der Fläche, in der sie stehen.
var landuseAsBuilding = map[string]string{"residential": "residential", "commercial": "commercial", "retail": "retail", "industrial": "industrial"}

// Feste Zuschläge auf Arbeits-/Ausbildungsplätze für Einrichtungen, deren Gebäude oft
// nicht entsprechend getaggt sind.
var amenityJobs = map[string]float64{"hospital": 800, "university": 2000, "college": 500}

// Score: Bewertung einer Station aus Einwohnern, Arbeitsplätzen und Freizeit (wie Compute).
func Score(residents, jobs, leisure float64) float64 { return residents + jobWeight*jobs + leisure }

// ClassOf: Größenklasse 1 … 7 zu einer Bewertung (Einwohner + 0,8 · Arbeitsplätze + Freizeit).
func ClassOf(score float64, mode string) int { return classOf(score, mode) }

func classOf(score float64, mode string) int {
	thresholds, ok := classThresholds[mode]
	if !ok {
		thresholds = classThresholds[ModeRail]
	}
	for i, t := range thresholds {
		if score >= t {
			return i + 1
		}
	}
	return len(thresholds) + 1
}

// stationIndex findet die nächste Station einer Verkehrsart (Raster über Haltepositionen).
type stationIndex struct {
	proj  geo.Projection
	cell  float64
	cells map[[2]int32][]stationPoint
}

type stationPoint struct {
	x, y    float64
	station int
}

func newStationIndex(proj geo.Projection, stations []Station, mode string, cell float64) *stationIndex {
	idx := &stationIndex{proj: proj, cell: cell, cells: make(map[[2]int32][]stationPoint)}
	for _, s := range stations {
		if s.Mode != mode {
			continue
		}
		for _, p := range s.Points {
			x, y := proj.ToXY(p)
			k := [2]int32{int32(math.Floor(x / cell)), int32(math.Floor(y / cell))}
			idx.cells[k] = append(idx.cells[k], stationPoint{x, y, s.ID})
		}
	}
	return idx
}

// nearest liefert die nächste Station im Umkreis r (0, false wenn keine).
func (idx *stationIndex) nearest(x, y, r float64) (int, bool) {
	best, bestD := 0, r
	found := false
	c := int32(math.Ceil(r / idx.cell))
	cx, cy := int32(math.Floor(x/idx.cell)), int32(math.Floor(y/idx.cell))
	for i := cx - c; i <= cx+c; i++ {
		for j := cy - c; j <= cy+c; j++ {
			for _, p := range idx.cells[[2]int32{i, j}] {
				if d := math.Hypot(p.x-x, p.y-y); d <= bestD {
					best, bestD, found = p.station, d, true
				}
			}
		}
	}
	return best, found
}
