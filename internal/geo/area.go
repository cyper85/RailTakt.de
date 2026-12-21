package geo

// Area: Kerngebiet einer Spielwelt (z. B. die Staatsgrenze Deutschlands) als Polygon mit vielen
// tausend Ecken. Für Millionen Abfragen (liegt der Punkt drin? wie weit ist es bis zur Grenze?) sind
// die Kanten nach Breitenstreifen einsortiert – eine Abfrage prüft nur die Kanten ihres Streifens.

import (
	"bufio"
	"encoding/json"
	"fmt"
	"math"
	"os"
	"strconv"
	"strings"
)

const areaBand = 0.01 // Streifenhöhe in Grad (≈ 1,1 km)

type areaEdge struct{ a, b Point }

type Area struct {
	minLat float64
	bands  [][]areaEdge // Kanten je Streifen (eine Kante steht in allen Streifen, die sie berührt)
	Bounds [4]float64   // minLon, minLat, maxLon, maxLat

	near       map[[2]int32]bool // Within je Zelle (nicht nebenläufig nutzbar)
	nearMargin float64
}

// NewArea baut das Gebiet aus Ringen (äußere Ringe und Löcher, Gerade-Ungerade-Regel).
func NewArea(rings [][]Point) (*Area, error) {
	a := &Area{Bounds: [4]float64{math.Inf(1), math.Inf(1), math.Inf(-1), math.Inf(-1)}}
	n := 0
	for _, r := range rings {
		for _, p := range r {
			a.Bounds[0], a.Bounds[1] = min(a.Bounds[0], p.Lon), min(a.Bounds[1], p.Lat)
			a.Bounds[2], a.Bounds[3] = max(a.Bounds[2], p.Lon), max(a.Bounds[3], p.Lat)
			n++
		}
	}
	if n < 3 {
		return nil, fmt.Errorf("Gebiet ohne Fläche")
	}
	a.minLat = a.Bounds[1]
	a.bands = make([][]areaEdge, int((a.Bounds[3]-a.minLat)/areaBand)+1) // vor band(): das begrenzt auf len(bands)
	for _, r := range rings {
		for i := range r {
			e := areaEdge{r[i], r[(i+1)%len(r)]}
			if e.a == e.b {
				continue
			}
			lo, hi := a.band(min(e.a.Lat, e.b.Lat)), a.band(max(e.a.Lat, e.b.Lat))
			for k := lo; k <= hi; k++ {
				a.bands[k] = append(a.bands[k], e)
			}
		}
	}
	return a, nil
}

func (a *Area) band(lat float64) int {
	k := int((lat - a.minLat) / areaBand)
	return max(0, min(k, len(a.bands)-1))
}

// Contains: liegt p im Gebiet?
func (a *Area) Contains(p Point) bool {
	if p.Lon < a.Bounds[0] || p.Lon > a.Bounds[2] || p.Lat < a.Bounds[1] || p.Lat > a.Bounds[3] {
		return false
	}
	in := false
	for _, e := range a.bands[a.band(p.Lat)] {
		if (e.a.Lat > p.Lat) != (e.b.Lat > p.Lat) {
			x := e.a.Lon + (p.Lat-e.a.Lat)/(e.b.Lat-e.a.Lat)*(e.b.Lon-e.a.Lon)
			if x > p.Lon {
				in = !in
			}
		}
	}
	return in
}

// EdgeDistance: Abstand von p zur Gebietsgrenze in Metern – nur bis limit genau, darüber limit.
func (a *Area) EdgeDistance(p Point, limit float64) float64 {
	dLat := limit / 111_320
	kx := 111_320 * math.Cos(rad(p.Lat)) // Meter je Grad Länge
	best := limit
	for k := a.band(p.Lat - dLat); k <= a.band(p.Lat+dLat); k++ {
		for _, e := range a.bands[k] { // Kanten über mehrere Streifen werden mehrfach geprüft – schadet nicht
			ax, ay := (e.a.Lon-p.Lon)*kx, (e.a.Lat-p.Lat)*111_320
			bx, by := (e.b.Lon-p.Lon)*kx, (e.b.Lat-p.Lat)*111_320
			_, d := ProjectOnSegment(0, 0, ax, ay, bx, by)
			best = min(best, d)
		}
	}
	return best
}

// Within: im Gebiet oder höchstens margin Meter davor. Der Abstand wird je Zelle von 0,005° (≈ 350 m)
// einmal für deren Mitte berechnet – für einen Rand von Kilometern genau genug und bei Millionen
// Knoten nötig (eine Abstandsabfrage prüft Tausende Grenzkanten).
func (a *Area) Within(p Point, margin float64) bool {
	if a.Contains(p) {
		return true
	}
	if a.near == nil || a.nearMargin != margin {
		a.near, a.nearMargin = make(map[[2]int32]bool), margin
	}
	cell := [2]int32{int32(math.Floor(p.Lon / nearCell)), int32(math.Floor(p.Lat / nearCell))}
	if v, ok := a.near[cell]; ok {
		return v
	}
	c := Point{(float64(cell[0]) + 0.5) * nearCell, (float64(cell[1]) + 0.5) * nearCell}
	v := a.within(c, margin)
	a.near[cell] = v
	return v
}

const nearCell = 0.005

func (a *Area) within(p Point, margin float64) bool {
	if a.Contains(p) {
		return true
	}
	dLat := margin / 111_320
	dLon := dLat / math.Cos(rad(p.Lat))
	if p.Lon < a.Bounds[0]-dLon || p.Lon > a.Bounds[2]+dLon || p.Lat < a.Bounds[1]-dLat || p.Lat > a.Bounds[3]+dLat {
		return false
	}
	return a.EdgeDistance(p, margin) < margin
}

// LoadArea liest ein Gebiet aus GeoJSON (Polygon/MultiPolygon, auch als Feature bzw. FeatureCollection
// oder Zeilen-GeoJSON wie von osmium export) oder aus einer .poly-Datei (Osmosis-Format, Geofabrik).
// Mehrere Features: Tragen sie OSM-Attribute (osmium export --attributes=type,id), zählen alle
// Relationen zusammen (Spielwelt aus mehreren Ländern, scripts/prepare-data.sh). Sonst – ältere
// Exporte, neben der Grenzrelation u. U. geschlossene Mitglieds-Ways – zählt das mit den meisten Ecken.
func LoadArea(path string) (*Area, error) {
	raw, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	var rings [][]Point
	if strings.HasSuffix(path, ".poly") {
		rings, err = parsePoly(string(raw))
	} else {
		rings, err = parseGeoJSONRings(raw)
	}
	if err != nil {
		return nil, fmt.Errorf("%s: %w", path, err)
	}
	return NewArea(rings)
}

func parseGeoJSONRings(raw []byte) ([][]Point, error) {
	var features [][][]Point
	var relations [][]Point // Ringe aller Features mit "@type": "relation"
	var rings [][]Point
	var walk func(v map[string]json.RawMessage) error
	walk = func(v map[string]json.RawMessage) error {
		var typ string
		_ = json.Unmarshal(v["type"], &typ)
		switch typ {
		case "FeatureCollection":
			var fs []map[string]json.RawMessage
			if err := json.Unmarshal(v["features"], &fs); err != nil {
				return err
			}
			for _, f := range fs {
				if err := walk(f); err != nil {
					return err
				}
			}
		case "Feature":
			var g map[string]json.RawMessage
			if err := json.Unmarshal(v["geometry"], &g); err != nil {
				return err
			}
			rings = nil
			if err := walk(g); err != nil {
				return err
			}
			features = append(features, rings)
			var props struct {
				Type string `json:"@type"`
			}
			if json.Unmarshal(v["properties"], &props) == nil && props.Type == "relation" {
				relations = append(relations, rings...)
			}
			rings = nil
		case "Polygon":
			var c [][][2]float64
			if err := json.Unmarshal(v["coordinates"], &c); err != nil {
				return err
			}
			rings = append(rings, toRings(c)...)
		case "MultiPolygon":
			var c [][][][2]float64
			if err := json.Unmarshal(v["coordinates"], &c); err != nil {
				return err
			}
			for _, poly := range c {
				rings = append(rings, toRings(poly)...)
			}
		}
		return nil
	}
	// eine Zeile je Objekt (geojsonseq, ggf. mit Trennzeichen \x1e) oder ein einziges Objekt
	for _, line := range strings.Split(string(raw), "\n") {
		line = strings.Trim(line, "\x1e \r\t")
		if line == "" {
			continue
		}
		var v map[string]json.RawMessage
		if err := json.Unmarshal([]byte(line), &v); err != nil {
			// kein Zeilenformat: alles auf einmal
			if err := json.Unmarshal(raw, &v); err != nil {
				return nil, err
			}
			features, relations, rings = nil, nil, nil
			if err := walk(v); err != nil {
				return nil, err
			}
			break
		}
		if err := walk(v); err != nil {
			return nil, err
		}
	}
	if len(rings) > 0 { // Geometrie ohne Feature
		features = append(features, rings)
	}
	if len(relations) > 0 {
		return relations, nil
	}
	best, bestN := [][]Point(nil), -1
	for _, f := range features {
		n := 0
		for _, r := range f {
			n += len(r)
		}
		if n > bestN {
			best, bestN = f, n
		}
	}
	if best == nil {
		return nil, fmt.Errorf("keine Fläche gefunden")
	}
	return best, nil
}

func toRings(c [][][2]float64) [][]Point {
	out := make([][]Point, 0, len(c))
	for _, r := range c {
		pts := make([]Point, len(r))
		for i, xy := range r {
			pts[i] = Point{xy[0], xy[1]}
		}
		out = append(out, pts)
	}
	return out
}

// parsePoly: Name, dann Abschnitte (Name, Koordinatenzeilen, END), am Ende END. Löcher („!…“)
// zählen über die Gerade-Ungerade-Regel von selbst.
func parsePoly(s string) ([][]Point, error) {
	sc := bufio.NewScanner(strings.NewReader(s))
	sc.Buffer(make([]byte, 1<<20), 1<<20)
	var rings [][]Point
	var cur []Point
	inRing := false
	first := true
	for sc.Scan() {
		line := strings.TrimSpace(sc.Text())
		if line == "" {
			continue
		}
		if first {
			first = false
			continue
		}
		if line == "END" {
			if inRing {
				rings = append(rings, cur)
				cur, inRing = nil, false
			}
			continue
		}
		f := strings.Fields(line)
		if len(f) == 2 && inRing {
			x, err1 := strconv.ParseFloat(f[0], 64)
			y, err2 := strconv.ParseFloat(f[1], 64)
			if err1 != nil || err2 != nil {
				return nil, fmt.Errorf("Zeile %q", line)
			}
			cur = append(cur, Point{x, y})
			continue
		}
		inRing = true // Abschnittsname
	}
	return rings, sc.Err()
}
