// Package ferry erkennt Fährhäfen (docs/spielkonzept.md 11h): Bahnhöfe am Anleger einer Fähre zu
// einer Insel ohne Gleisverbindung zum Festland. Die Einwohner der Insel und ihre Gäste kommen mit
// der Fähre und fahren mit der Bahn weiter. Wer zur Insel will, steigt dort in die Fähre um.
//
// Fähren ohne Insel (Hafenfähren, Bodensee, Flussfähren) zählen wie Buslinien als Zubringer
// (internal/busfeed). Dafür liefert Lines ihre Anleger.
//
// Quelle: data/ferry-<REGION>.geojsonseq (scripts/prepare-bus.sh osm) mit Fährlinien (route=ferry),
// Inseln (place=island als Fläche) und Orten (place=city/town/village/hamlet).
package ferry

import (
	"bufio"
	"container/heap"
	"math"
	"os"
	"sort"
	"strconv"
	"strings"
	"unicode"

	"github.com/paulmach/orb"
	"github.com/paulmach/orb/geojson"
	"github.com/paulmach/orb/planar"

	"trainsimulator/internal/geo"
)

var (
	// PortRadius: So weit darf der Anleger vom Bahnhof entfernt sein (Fußweg mit Gepäck).
	PortRadius = 800.0 // m
	// MaxLineKm: längere Fährlinien gehen ins Ausland (Kiel–Oslo) und zählen nicht.
	MaxLineKm = 120.0
	// MinSeaKm: Inseln näher am Fährhafen (Reichenau – Allensbach) haben eine Binnenfähre; sie zählt
	// als Zubringer wie ein Bus (internal/busfeed).
	MinSeaKm = 3.0
	// MaxSeaKm: so weit darf der Seeweg von der Insel zum Fährhafen höchstens sein (samt Zuschlägen).
	MaxSeaKm = 120.0
	// LegKm: Zuschlag je Abschnitt der Fährroute (OSM-Way). Im Wattenmeer verbinden die Fahrwasser
	// fast alles mit allem; die durchgehende Linie (Emden–Borkum) soll gegen einen aus vielen
	// Fahrwassern zusammengesetzten Weg (Borkum–Norddeich) gewinnen.
	LegKm = 10.0
	// TransferKm: Umsteigen auf einer anderen Insel zählt wie so viel Seeweg – die direkte Fähre ist
	// besser (Borkum nach Emden, nicht über Juist nach Norddeich), Amrum fährt trotzdem über Föhr.
	TransferKm = 50.0
	// pierCluster: Anleger so nah beieinander gelten als einer (Hin- und Rückweg, mehrere Brücken).
	pierCluster = 300.0 // m
	// pierShore: Ein Anleger so nah an einer Insel gehört zu ihr – Fährlinien enden im Hafenbecken,
	// und das liegt außerhalb der Inselfläche (die Küstenlinie läuft um das Becken).
	pierShore = 300.0 // m

	// ResidentShare: Anteil der Inselbewohner, die als Einwohner des Fährhafens zählen – der Weg
	// über die Fähre kostet Zeit, nicht jede Fahrt geht weiter mit der Bahn.
	ResidentShare = 0.5
	// Guests: Gäste je Einwohner im Jahresmittel (Übernachtungs- und Tagesgäste). Die Nordseeinseln
	// haben ein Vielfaches ihrer Einwohner zu Gast.
	Guests = 4.0
	// GuestLeisure: Freizeitwert je Gast – wie viele am Tag an- und abreisen (Aufenthalt im Mittel
	// einige Tage, dazu Tagesgäste).
	GuestLeisure = 0.4
)

// Line ist eine Fährlinie (ein OSM-Way route=ferry) mit ihren beiden Anlegern.
type Line struct {
	ID     int64
	A, B   geo.Point
	Length float64 // m
}

// Island ist eine Insel mit ihren Orten.
type Island struct {
	ID         string // OSM-Objekt, z. B. "way/123"
	Name       string
	Population float64
	geom       orb.Geometry
	bound      orb.Bound
}

// Contains: Liegt der Punkt auf der Insel?
func (is *Island) Contains(p geo.Point) bool {
	pt := orb.Point{p.Lon, p.Lat}
	if !is.bound.Contains(pt) {
		return false
	}
	switch g := is.geom.(type) {
	case orb.Polygon:
		return planar.PolygonContains(g, pt)
	case orb.MultiPolygon:
		return planar.MultiPolygonContains(g, pt)
	}
	return false
}

// Data: Inhalt der Fährdatei.
type Data struct {
	Lines   []Line
	Islands []*Island
}

type place struct {
	pt  geo.Point
	pop float64
}

// Load liest die Fährdatei.
func Load(path string) (*Data, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	d := &Data{}
	var places []place
	sc := bufio.NewScanner(f)
	sc.Buffer(make([]byte, 1<<20), 256<<20) // große Inseln (Küstenlinie) sind lange Zeilen
	for sc.Scan() {
		line := sc.Bytes()
		if len(line) == 0 {
			continue
		}
		feat, err := geojson.UnmarshalFeature(line)
		if err != nil {
			continue
		}
		str := func(k string) string { s, _ := feat.Properties[k].(string); return s }
		switch g := feat.Geometry.(type) {
		case orb.LineString:
			if str("route") != "ferry" || len(g) < 2 {
				continue
			}
			l := Line{ID: osmID(feat.Properties["@id"]), A: pt(g[0]), B: pt(g[len(g)-1])}
			for i := 1; i < len(g); i++ {
				l.Length += geo.Distance(pt(g[i-1]), pt(g[i]))
			}
			d.Lines = append(d.Lines, l)
		case orb.Polygon, orb.MultiPolygon:
			if str("place") != "island" {
				continue
			}
			d.Islands = append(d.Islands, &Island{ID: str("@type") + "/" + strconv.FormatInt(osmID(feat.Properties["@id"]), 10),
				Name: str("name"), geom: g, bound: g.Bound()})
		case orb.Point:
			if p := population(str("place"), str("population")); p > 0 {
				places = append(places, place{pt(g), p})
			}
		}
	}
	if err := sc.Err(); err != nil {
		return nil, err
	}
	for _, p := range places {
		if k := d.islandAt(p.pt); k >= 0 {
			d.Islands[k].Population += p.pop
		}
	}
	return d, nil
}

// islandAt: die Insel, auf der der Punkt liegt (bei Inseln in Inselseen die kleinste), sonst -1.
func (d *Data) islandAt(p geo.Point) int {
	best, bestA := -1, math.Inf(1)
	for k, is := range d.Islands {
		if a := is.area(); a < bestA && is.Contains(p) {
			best, bestA = k, a
		}
	}
	return best
}

// pierIsland: die Insel eines Anlegers – auf ihr oder bis pierShore vor ihrer Küste, sonst -1.
func (d *Data) pierIsland(p geo.Point) int {
	if k := d.islandAt(p); k >= 0 {
		return k
	}
	best, bestM := -1, pierShore
	for k, is := range d.Islands {
		if m := is.shoreDistance(p, bestM); m < bestM {
			best, bestM = k, m
		}
	}
	return best
}

func (is *Island) area() float64 {
	return (is.bound.Max[0] - is.bound.Min[0]) * (is.bound.Max[1] - is.bound.Min[1])
}

// shoreDistance: Abstand (m) zur Küste der Insel; limit, wenn er nicht kleiner ist.
func (is *Island) shoreDistance(p geo.Point, limit float64) float64 {
	dLat := limit / 111000
	dLon := dLat / math.Cos(p.Lat*math.Pi/180)
	b := is.bound
	if p.Lon < b.Min[0]-dLon || p.Lon > b.Max[0]+dLon || p.Lat < b.Min[1]-dLat || p.Lat > b.Max[1]+dLat {
		return limit
	}
	proj := geo.NewProjection(p.Lon, p.Lat)
	best := limit
	ring := func(r orb.Ring) {
		for i := 1; i < len(r); i++ {
			ax, ay := proj.ToXY(pt(r[i-1]))
			bx, by := proj.ToXY(pt(r[i]))
			if _, m := geo.ProjectOnSegment(0, 0, ax, ay, bx, by); m < best {
				best = m
			}
		}
	}
	switch g := is.geom.(type) {
	case orb.Polygon:
		for _, r := range g {
			ring(r)
		}
	case orb.MultiPolygon:
		for _, poly := range g {
			for _, r := range poly {
				ring(r)
			}
		}
	}
	return best
}

func pt(p orb.Point) geo.Point { return geo.Point{Lon: p[0], Lat: p[1]} }

func osmID(v any) int64 {
	switch x := v.(type) {
	case float64:
		return int64(x)
	case string:
		n, _ := strconv.ParseInt(strings.TrimSpace(x), 10, 64)
		return n
	}
	return 0
}

// population: Einwohner eines Ortes – aus population, sonst nach Ortsart. Inselorte sind klein: halb
// so viel wie bei den Übergabebahnhöfen (cmd/importer/handover.go), Föhr kommt so auf etwa 8.000.
func population(kind, tag string) float64 {
	var digits strings.Builder
	for _, r := range tag {
		if unicode.IsDigit(r) {
			digits.WriteRune(r)
		} else if r == ';' {
			break
		}
	}
	if v, _ := strconv.ParseFloat(digits.String(), 64); v > 0 {
		return v
	}
	return map[string]float64{"city": 50000, "town": 4000, "village": 400}[kind]
}

// Station: Bahnhof, der Fährhafen sein kann. Component: Gleisnetz-Teil, zu dem er gehört (Stationen
// mit gleicher Nummer sind durch Gleise verbunden).
type Station struct {
	ID        int
	Point     geo.Point
	Component int
}

// Port: Insel, deren Fährgäste an einem Bahnhof umsteigen.
type Port struct {
	Island     string
	Population float64
	SeaKm      float64 // Seeweg (ohne Zuschläge)
}

// Ports ordnet jede Insel ohne Gleisverbindung zum Festland dem Bahnhof zu, den man von ihr mit der
// Fähre am schnellsten erreicht (kürzester Seeweg, auch über andere Inseln wie Amrum über Föhr).
// Inseln mit Gleisverbindung (Rügen, Sylt) zählen wie Festland: Wer dort anlegt, nimmt den Zug.
// Liefert die Inseln je Bahnhof.
func (d *Data) Ports(stations []Station) map[int][]Port {
	linked := d.railLinked(stations)
	nodes, edges := d.graph()
	near := func(p geo.Point) *Station { // nächster Bahnhof am Anleger
		var best *Station
		bestD := PortRadius
		for i := range stations {
			if m := geo.Distance(p, stations[i].Point); m <= bestD {
				best, bestD = &stations[i], m
			}
		}
		return best
	}
	onIsland := make([]int, len(nodes)) // Insel-Index je Anleger, -1 = Festland
	for i, n := range nodes {
		if k := d.pierIsland(n); k >= 0 && !linked[k] {
			onIsland[i] = k
		} else {
			onIsland[i] = -1
		}
	}
	// Anleger je Insel – auf derselben Insel geht es über Land weiter
	piers := map[int][]int{}
	for i, k := range onIsland {
		if k >= 0 {
			piers[k] = append(piers[k], i)
		}
	}
	out := map[int][]Port{}
	for k, is := range d.Islands {
		if len(piers[k]) == 0 || is.Population <= 0 || is.Name == "" {
			continue
		}
		st, m := d.nearestPort(k, nodes, edges, onIsland, piers, near)
		if st == nil {
			continue
		}
		out[st.ID] = append(out[st.ID], Port{Island: is.Name, Population: is.Population, SeaKm: m / 1000})
	}
	for _, ps := range out {
		sort.Slice(ps, func(i, j int) bool { return ps[i].Population > ps[j].Population })
	}
	return out
}

// railLinked: Inseln mit einem Bahnhof, der über Gleise mit dem Festland verbunden ist (Rügen, Sylt,
// Usedom). Eine eigene Inselbahn (Borkum, Wangerooge) zählt nicht.
func (d *Data) railLinked(stations []Station) map[int]bool {
	at := make([]int, len(stations))
	mainland := map[int]bool{}
	for i, s := range stations {
		if at[i] = d.islandAt(s.Point); at[i] < 0 {
			mainland[s.Component] = true
		}
	}
	out := map[int]bool{}
	for i, s := range stations {
		if at[i] >= 0 && mainland[s.Component] {
			out[at[i]] = true
		}
	}
	return out
}

type edge struct {
	to     int
	length float64
}

// graph: Anleger (zusammengefasst) und Fährlinien dazwischen.
func (d *Data) graph() ([]geo.Point, [][]edge) {
	var nodes []geo.Point
	nodeOf := func(p geo.Point) int {
		for i, n := range nodes {
			if geo.Distance(p, n) <= pierCluster {
				return i
			}
		}
		nodes = append(nodes, p)
		return len(nodes) - 1
	}
	type link struct {
		a, b int
		m    float64
	}
	var links []link
	for _, l := range d.Lines {
		if l.Length > MaxLineKm*1000 {
			continue
		}
		links = append(links, link{nodeOf(l.A), nodeOf(l.B), l.Length})
	}
	edges := make([][]edge, len(nodes))
	for _, l := range links {
		if l.a == l.b {
			continue
		}
		edges[l.a] = append(edges[l.a], edge{l.b, l.m})
		edges[l.b] = append(edges[l.b], edge{l.a, l.m})
	}
	return nodes, edges
}

// nearestPort: kürzester Seeweg von der Insel k zu einem Anleger am Festland mit Bahnhof. Weiter geht
// es nur über Inseln; ein Anleger am Festland ohne Bahnhof ist eine Sackgasse (dort fährt der Bus).
func (d *Data) nearestPort(k int, nodes []geo.Point, edges [][]edge, onIsland []int, piers map[int][]int,
	near func(geo.Point) *Station) (*Station, float64) {
	dist := make([]float64, len(nodes)) // Seeweg samt Zuschlägen
	sea := make([]float64, len(nodes))  // Seeweg allein
	for i := range dist {
		dist[i] = math.Inf(1)
	}
	q := &queue{}
	for _, i := range piers[k] {
		dist[i] = 0
		heap.Push(q, item{i, 0})
	}
	for q.Len() > 0 {
		it := heap.Pop(q).(item)
		if it.d > dist[it.n] {
			continue
		}
		if onIsland[it.n] < 0 { // Festland oder ein Knick der Fährroute auf See
			if st := near(nodes[it.n]); st != nil {
				if sea[it.n] < MinSeaKm*1000 {
					return nil, 0 // Binnenfähre: zählt als Zubringer wie ein Bus
				}
				return st, sea[it.n]
			}
		}
		relax := func(to int, m, extra float64) {
			nd := it.d + m + extra
			if o := onIsland[to]; o >= 0 && o != k && o != onIsland[it.n] {
				nd += TransferKm * 1000
			}
			if nd > MaxSeaKm*1000 {
				return
			}
			if nd < dist[to] {
				dist[to], sea[to] = nd, sea[it.n]+m
				heap.Push(q, item{to, nd})
			}
		}
		for _, e := range edges[it.n] {
			relax(e.to, e.length, LegKm*1000)
		}
		if on := onIsland[it.n]; on >= 0 {
			for _, j := range piers[on] { // über Land zu den anderen Anlegern derselben Insel
				relax(j, geo.Distance(nodes[it.n], nodes[j]), 0)
			}
		}
	}
	return nil, 0
}

type item struct {
	n int
	d float64
}

type queue []item

func (q queue) Len() int           { return len(q) }
func (q queue) Less(i, j int) bool { return q[i].d < q[j].d }
func (q queue) Swap(i, j int)      { q[i], q[j] = q[j], q[i] }
func (q *queue) Push(x any)        { *q = append(*q, x.(item)) }
func (q *queue) Pop() any {
	old := *q
	it := old[len(old)-1]
	*q = old[:len(old)-1]
	return it
}

// Leisure: Freizeitwert der Gäste einer Insel mit so vielen Einwohnern.
func Leisure(population float64) float64 { return population * Guests * GuestLeisure }

// Residents: Inselbewohner, die als Einwohner des Fährhafens zählen.
func Residents(population float64) float64 { return population * ResidentShare }

// PortIslands: Inseln, deren Fähren schon über einen Fährhafen zählen (Namen aus dem Import) – ihre
// Fährlinien sind keine Bus-Zubringer.
func (d *Data) PortIslands(names map[string]bool) []*Island {
	var out []*Island
	for _, is := range d.Islands {
		if names[is.Name] {
			out = append(out, is)
		}
	}
	return out
}

// Feeders: Fährlinien als Zubringer wie Buslinien (internal/busfeed) – ohne die zu Inseln mit
// Fährhafen. Jede Linie ist die Folge ihrer Anleger.
func (d *Data) Feeders(ports []*Island) [][]geo.Point {
	var out [][]geo.Point
	for _, l := range d.Lines {
		if l.Length > MaxLineKm*1000 || OnAny(ports, l.A) || OnAny(ports, l.B) {
			continue
		}
		out = append(out, []geo.Point{l.A, l.B})
	}
	return out
}

// OnAny: Liegt der Punkt auf einer der Inseln oder in ihrem Hafen?
func OnAny(islands []*Island, p geo.Point) bool {
	for _, is := range islands {
		if is.Contains(p) || is.shoreDistance(p, pierShore) < pierShore {
			return true
		}
	}
	return false
}
