package freight

import (
	"bufio"
	"fmt"
	"math"
	"os"

	"github.com/paulmach/orb"
	"github.com/paulmach/orb/geojson"
	"github.com/paulmach/orb/planar"

	"trainsimulator/internal/geo"
)

// Site ist eine Fläche, die ein Güterkunde sein kann (Industriegebiet, Werk, Steinbruch, Silo …).
// Ob sie einer wird, entscheidet der Import: Nur Flächen an einem Anschlussgleis-Ende zählen.
type Site struct {
	OSMType  string
	OSMID    int64
	Name     string // leer, wenn unbenannt
	Category *Category
	Rank     int // Vorrang, wenn mehrere Flächen an einem Gleisende liegen: 0 zuerst
	AreaHa   float64
	Center   geo.Point
	Bound    orb.Bound // Grad
	Place    string    // nächster Ort (für Namen unbenannter Kunden)

	geom orb.Geometry // in Metern (Projektion proj)
	proj geo.Projection
}

// Dist: Abstand eines Punktes von der Fläche in Metern (0 innerhalb).
func (s *Site) Dist(p geo.Point) float64 {
	x, y := s.proj.ToXY(p)
	pt := orb.Point{x, y}
	switch g := s.geom.(type) {
	case orb.Polygon:
		if planar.PolygonContains(g, pt) {
			return 0
		}
	case orb.MultiPolygon:
		if planar.MultiPolygonContains(g, pt) {
			return 0
		}
	}
	return planar.DistanceFrom(s.geom, pt)
}

// DisplayName: Name aus OSM, sonst Kundenart und Ort (z. B. „Steinbruch Kahla“).
func (s *Site) DisplayName() string {
	if s.Name != "" {
		return s.Name
	}
	if s.Place != "" {
		return s.Category.Label + " " + s.Place
	}
	return s.Category.Label
}

// Override ist eine Korrektur aus custom.freight_override.
type Override struct {
	OSMType  string
	OSMID    int64
	Category string // leer = automatisch
	Name     string // leer = aus OSM
	Exclude  bool   // kein Güterkunde
}

// LoadSites liest die Flächen (scripts/prepare-freight.sh) und benennt unbenannte nach dem
// nächsten Ort (aus den Umgebungsdaten). Korrekturen werden gleich angewendet.
func LoadSites(path, contextPath string, proj geo.Projection, overrides []Override) ([]*Site, error) {
	places, err := loadPlaces(contextPath)
	if err != nil {
		return nil, err
	}
	ov := map[string]Override{}
	for _, o := range overrides {
		ov[fmt.Sprintf("%s/%d", o.OSMType, o.OSMID)] = o
	}
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	var out []*Site
	sc := bufio.NewScanner(f)
	sc.Buffer(make([]byte, 1<<20), 64<<20)
	for sc.Scan() {
		line := sc.Bytes()
		if len(line) == 0 {
			continue
		}
		feat, err := geojson.UnmarshalFeature(line)
		if err != nil {
			continue
		}
		var g orb.Geometry
		switch geom := feat.Geometry.(type) {
		case orb.Polygon, orb.MultiPolygon:
			g = geom
		default:
			continue
		}
		tags := map[string]string{}
		for k, v := range feat.Properties {
			if s, ok := v.(string); ok {
				tags[k] = s
			}
		}
		if tags["landuse"] == "railway" {
			continue
		}
		s := &Site{OSMType: tags["@type"], Name: tags["name"], Bound: g.Bound(), proj: proj}
		if id, ok := feat.Properties["@id"].(float64); ok {
			s.OSMID = int64(id)
		}
		o, hasOverride := ov[fmt.Sprintf("%s/%d", s.OSMType, s.OSMID)]
		if hasOverride && o.Exclude {
			continue
		}
		cat, ok := Classify(tags)
		if hasOverride && o.Category != "" {
			if c := CategoryByID(o.Category); c != nil {
				cat, ok = c, true
			}
		}
		if !ok {
			continue
		}
		if hasOverride && o.Name != "" {
			s.Name = o.Name
		}
		s.Category = cat
		s.geom = projectGeom(g, proj)
		s.AreaHa = planar.Area(s.geom) / 10000
		c, _ := planar.CentroidArea(g)
		s.Center = geo.Point{Lon: c[0], Lat: c[1]}
		small := tags["man_made"] == "silo" || tags["man_made"] == "storage_tank"
		switch {
		case hasOverride && o.Category != "":
			s.Rank = -1 // von Hand festgelegt: immer zuerst
		case cat.ID != Generic && !small:
			s.Rank = 0
		case cat.ID != Generic:
			s.Rank = 1 // Silo oder Tank: sagt etwas über die Ware, ist aber meist Teil eines Werks
		case s.Name != "":
			s.Rank = 2
		default:
			s.Rank = 3
		}
		s.Place = places.nearest(s.Center, 6000)
		out = append(out, s)
	}
	return out, sc.Err()
}

func projectGeom(g orb.Geometry, proj geo.Projection) orb.Geometry {
	ring := func(r orb.Ring) orb.Ring {
		out := make(orb.Ring, len(r))
		for i, p := range r {
			x, y := proj.ToXY(geo.Point{Lon: p[0], Lat: p[1]})
			out[i] = orb.Point{x, y}
		}
		return out
	}
	poly := func(p orb.Polygon) orb.Polygon {
		out := make(orb.Polygon, len(p))
		for i, r := range p {
			out[i] = ring(r)
		}
		return out
	}
	switch g := g.(type) {
	case orb.Polygon:
		return poly(g)
	case orb.MultiPolygon:
		out := make(orb.MultiPolygon, len(g))
		for i, p := range g {
			out[i] = poly(p)
		}
		return out
	}
	return g
}

// ── Orte für die Namen ───────────────────────────────────────────────────────

type placeIndex struct {
	cells map[[2]int][]namedPoint
}

type namedPoint struct {
	name string
	pt   geo.Point
	rank int // city/town vor village vor suburb
}

const placeCell = 0.1 // Grad

func loadPlaces(path string) (*placeIndex, error) {
	idx := &placeIndex{cells: map[[2]int][]namedPoint{}}
	if path == "" {
		return idx, nil
	}
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	sc := bufio.NewScanner(f)
	sc.Buffer(make([]byte, 1<<20), 64<<20)
	rank := map[string]int{"city": 0, "town": 0, "village": 1, "suburb": 2}
	for sc.Scan() {
		feat, err := geojson.UnmarshalFeature(sc.Bytes())
		if err != nil {
			continue
		}
		p, ok := feat.Geometry.(orb.Point)
		if !ok {
			continue
		}
		kind, _ := feat.Properties["place"].(string)
		name, _ := feat.Properties["name"].(string)
		r, known := rank[kind]
		if !known || name == "" {
			continue
		}
		k := [2]int{int(math.Floor(p[0] / placeCell)), int(math.Floor(p[1] / placeCell))}
		idx.cells[k] = append(idx.cells[k], namedPoint{name, geo.Point{Lon: p[0], Lat: p[1]}, r})
	}
	return idx, sc.Err()
}

// nearest: der nächste Ort innerhalb von maxM Metern; Ortsteile nur, wenn sie deutlich näher sind.
func (idx *placeIndex) nearest(p geo.Point, maxM float64) string {
	best, bestD := "", math.Inf(1)
	cx, cy := int(math.Floor(p.Lon/placeCell)), int(math.Floor(p.Lat/placeCell))
	for dx := -1; dx <= 1; dx++ {
		for dy := -1; dy <= 1; dy++ {
			for _, c := range idx.cells[[2]int{cx + dx, cy + dy}] {
				d := geo.Distance(p, c.pt) * (1 + 0.5*float64(c.rank))
				if d < bestD && d <= maxM {
					best, bestD = c.name, d
				}
			}
		}
	}
	return best
}
