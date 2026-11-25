package demand

import (
	"bufio"
	"context"
	"math"
	"os"
	"runtime"
	"strconv"
	"strings"
	"unicode"

	"github.com/paulmach/orb"
	orbgeo "github.com/paulmach/orb/geo"
	"github.com/paulmach/orb/geojson"
	"github.com/paulmach/orb/planar"
	"github.com/paulmach/osm"
	"github.com/paulmach/osm/osmpbf"

	"trainsimulator/internal/geo"
)

// ── Umgebungsdaten (GeoJSON-Zeilen aus osmium export) ────────────────────────

type landusePoly struct {
	kind  string
	geom  orb.Geometry // Polygon oder MultiPolygon (Grad)
	bound orb.Bound
}

type place struct {
	kind       string
	population float64
	x, y       float64
	name       string
}

type poi struct {
	key   string   // Einrichtungen mit Arbeitsplätzen: z. B. "hospital"
	keys  []string // Freizeitziele: alle passenden Tags, z. B. ["leisure=park", "tourism=attraction"]
	name  string
	known bool // hat Wikidata-Eintrag
	x, y  float64
	pt    geo.Point
	// Freizeitziele als Fläche: Eckpunkte des Randes (lokale Meter, ausgedünnt) und Größe
	edge     [][2]float64
	areaHa   float64
	osmType  string
	osmID    int64
	capacity string
}

const maxEdgePoints = 400 // Randpunkte je Fläche (für die Entfernung zur Station)

type context_ struct {
	landuse []landusePoly
	luIndex map[[2]int32][]int // Raster 0,01° → landuse-Indizes
	places  []place
	pois    []poi
	amenity []poi
}

const luCell = 0.01 // Grad

func luKey(lon, lat float64) [2]int32 {
	return [2]int32{int32(math.Floor(lon / luCell)), int32(math.Floor(lat / luCell))}
}

func loadContext(path string, proj geo.Projection) (*context_, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	c := &context_{luIndex: make(map[[2]int32][]int)}
	sc := bufio.NewScanner(f)
	sc.Buffer(make([]byte, 1<<20), 64<<20) // einzelne Multipolygone können groß sein
	for sc.Scan() {
		line := sc.Bytes()
		if len(line) == 0 {
			continue
		}
		feat, err := geojson.UnmarshalFeature(line)
		if err != nil {
			continue
		}
		tags := feat.Properties
		str := func(k string) string { s, _ := tags[k].(string); return s }
		center := feat.Geometry.Bound().Center()
		switch g := feat.Geometry.(type) {
		case orb.Polygon, orb.MultiPolygon:
			if lu := str("landuse"); lu != "" {
				c.addLanduse(lu, g)
				continue
			}
			if poly, ok := g.(orb.Polygon); ok {
				center, _ = planar.CentroidArea(poly)
			}
		}
		pt := geo.Point{Lon: center[0], Lat: center[1]}
		x, y := proj.ToXY(pt)
		if p := str("place"); p != "" {
			// Auch Orte ohne Einwohnerzahl: Ihre Gebäude sollen nicht dem nächsten Ort MIT Angabe
			// zugeschlagen werden (sie bekommen dann die Standarddichte).
			c.places = append(c.places, place{kind: p, population: parsePopulation(str("population")), x: x, y: y, name: str("name")})
			continue
		}
		if a := str("amenity"); amenityJobs[a] > 0 {
			c.amenity = append(c.amenity, poi{key: a, name: str("name"), x: x, y: y, pt: pt})
			continue
		}
		var keys []string
		for _, k := range []string{"tourism", "leisure", "natural", "amenity"} {
			if v := str(k); v != "" {
				if key := k + "=" + v; hasLeisureWeight(key) {
					keys = append(keys, key)
				}
			}
		}
		if len(keys) == 0 {
			continue
		}
		p := poi{keys: keys, name: str("name"), known: str("wikidata") != "", x: x, y: y, pt: pt,
			osmType: str("@type"), osmID: parseOSMID(tags["@id"]), capacity: str("capacity")}
		if rings := outerRings(feat.Geometry); len(rings) > 0 {
			p.edge = edgePoints(proj, rings)
			p.areaHa = orbgeo.Area(feat.Geometry) / 10000
		}
		c.pois = append(c.pois, p)
	}
	return c, sc.Err()
}

func hasLeisureWeight(key string) bool { _, ok := leisureWeights[key]; return ok }

// outerRings: äußere Ringe eines Polygons bzw. Multipolygons (sonst nil).
func outerRings(g orb.Geometry) []orb.Ring {
	switch x := g.(type) {
	case orb.Polygon:
		if len(x) > 0 {
			return []orb.Ring{x[0]}
		}
	case orb.MultiPolygon:
		var out []orb.Ring
		for _, p := range x {
			if len(p) > 0 {
				out = append(out, p[0])
			}
		}
		return out
	}
	return nil
}

// edgePoints: Randpunkte in lokalen Metern, auf höchstens maxEdgePoints ausgedünnt.
func edgePoints(proj geo.Projection, rings []orb.Ring) [][2]float64 {
	n := 0
	for _, r := range rings {
		n += len(r)
	}
	step := max(1, (n+maxEdgePoints-1)/maxEdgePoints)
	var out [][2]float64
	i := 0
	for _, r := range rings {
		for _, pt := range r {
			if i%step == 0 {
				x, y := proj.ToXY(geo.Point{Lon: pt[0], Lat: pt[1]})
				out = append(out, [2]float64{x, y})
			}
			i++
		}
	}
	return out
}

func (c *context_) addLanduse(kind string, g orb.Geometry) {
	i := len(c.landuse)
	b := g.Bound()
	c.landuse = append(c.landuse, landusePoly{kind: kind, geom: g, bound: b})
	k0, k1 := luKey(b.Min[0], b.Min[1]), luKey(b.Max[0], b.Max[1])
	for x := k0[0]; x <= k1[0]; x++ {
		for y := k0[1]; y <= k1[1]; y++ {
			c.luIndex[[2]int32{x, y}] = append(c.luIndex[[2]int32{x, y}], i)
		}
	}
}

// landuseAt liefert die Flächennutzung an einem Punkt (leer, wenn keine).
func (c *context_) landuseAt(lon, lat float64) string {
	p := orb.Point{lon, lat}
	for _, i := range c.luIndex[luKey(lon, lat)] {
		lu := c.landuse[i]
		if !lu.bound.Contains(p) {
			continue
		}
		switch g := lu.geom.(type) {
		case orb.Polygon:
			if planar.PolygonContains(g, p) {
				return lu.kind
			}
		case orb.MultiPolygon:
			if planar.MultiPolygonContains(g, p) {
				return lu.kind
			}
		}
	}
	return ""
}

// parsePopulation liest "12345", "12 345" oder "12.345"; Werte wie "ca. 300" ebenfalls.
func parsePopulation(s string) float64 {
	var digits strings.Builder
	for _, r := range s {
		if unicode.IsDigit(r) {
			digits.WriteRune(r)
		} else if r == ';' {
			break
		}
	}
	v, _ := strconv.ParseFloat(digits.String(), 64)
	return v
}

// ── Gebäude (PBF mit Koordinaten in den Ways) ────────────────────────────────

type building struct {
	x, y     float64
	floor    float64 // Geschossfläche m²
	resident bool    // Wohngebäude (sonst Arbeitsstätte)
	jobs     float64
}

// loadBuildings liest die Gebäude und ordnet sie Wohnen bzw. Arbeit zu.
func loadBuildings(path string, proj geo.Projection, ctx *context_, stats map[string]int) ([]building, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	sc := osmpbf.New(context.Background(), f, runtime.GOMAXPROCS(-1))
	sc.SkipNodes = true
	sc.SkipRelations = true
	defer sc.Close()

	var out []building
	for sc.Scan() {
		w, ok := sc.Object().(*osm.Way)
		if !ok || len(w.Nodes) < 4 || w.Nodes[0].ID != w.Nodes[len(w.Nodes)-1].ID {
			continue
		}
		if !hasLocations(w) {
			stats["buildings.missing_nodes"]++ // am Gebietsrand abgeschnitten
			continue
		}
		area, cx, cy := wayArea(proj, w)
		if area < 20 {
			continue // Schuppen, Garagen ohne Bedeutung
		}
		kind := w.Tags.Find("building")
		levels, hasLevels := parseLevels(w.Tags.Find("building:levels"))
		if kind == "yes" || kind == "" {
			center := proj.ToPoint(cx, cy)
			lu := ctx.landuseAt(center.Lon, center.Lat)
			kind = landuseAsBuilding[lu]
			if kind == "" {
				stats["buildings.unassigned"]++
				continue
			}
		}
		b := building{x: cx, y: cy}
		switch def, isJob := jobBuildings[kind]; {
		case residentialLevels[kind] > 0:
			if !hasLevels {
				levels = residentialLevels[kind]
			}
			b.resident = true
			b.floor = area * levels
			stats["buildings.residential"]++
		case isJob:
			if !hasLevels {
				levels = def.levels
			}
			b.floor = area * levels
			b.jobs = b.floor / def.m2PerJob
			stats["buildings.jobs"]++
		default:
			stats["buildings.other"]++
			continue
		}
		if hasLevels {
			stats["buildings.with_levels"]++
		}
		out = append(out, b)
	}
	return out, sc.Err()
}

func parseLevels(s string) (float64, bool) {
	v, err := strconv.ParseFloat(strings.TrimSpace(strings.Split(s, ";")[0]), 64)
	if err != nil || v <= 0 || v > 60 {
		return 0, false
	}
	return v, true
}

// wayArea liefert Fläche (m²) und Schwerpunkt (lokale Meter) eines geschlossenen Ways.
func wayArea(proj geo.Projection, w *osm.Way) (area, cx, cy float64) {
	var a, x, y float64
	for i := 0; i+1 < len(w.Nodes); i++ {
		x0, y0 := proj.ToXY(geo.Point{Lon: w.Nodes[i].Lon, Lat: w.Nodes[i].Lat})
		x1, y1 := proj.ToXY(geo.Point{Lon: w.Nodes[i+1].Lon, Lat: w.Nodes[i+1].Lat})
		c := x0*y1 - x1*y0
		a += c
		x += (x0 + x1) * c
		y += (y0 + y1) * c
	}
	if a == 0 {
		return 0, 0, 0
	}
	return math.Abs(a / 2), x / (3 * a), y / (3 * a)
}

// hasLocations: Haben alle Knoten des Ways Koordinaten? (Fehlen sie bei allen, wurde
// osmium add-locations-to-ways vermutlich nicht ausgeführt – das fällt dann in der
// Statistik "buildings.missing_nodes" auf.)
func hasLocations(w *osm.Way) bool {
	for _, n := range w.Nodes {
		if n.Lat == 0 && n.Lon == 0 {
			return false
		}
	}
	return true
}
