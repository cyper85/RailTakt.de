// Package busfeed schätzt, wie viele Fahrgäste mit dem Bus zu einer Bahn- oder Straßenbahnstation
// kommen: die Zahl der „Zubringer-Busse“ je Tag.
//
// Als Zubringer zählt eine Busfahrt, die in der Nähe der Station hält (CatchRadius) und mindestens
// zwei Haltestellen abseits jeder Schienenstation (weiter als FarRadius, bis Reach entfernt) anfährt –
// also Gebiet erschließt, das die Schiene nicht erreicht. Stadt- und Parallelbusse, die nur zwischen
// Bahnhöfen pendeln, zählen so kaum.
//
// Zwei Quellen:
//   - GTFS-Fahrplan (z. B. VMT, ganz Thüringen ohne DB): echte Fahrten an einem Stichtag.
//   - OSM-Buslinien (route=bus): überall, aber lückenhaft gepflegt und ohne Fahrtenzahl – die
//     Zubringer-Linien werden mit OSMBusesPerLine in Busse je Tag umgerechnet.
//
// Wo der GTFS-Feed eine Station abdeckt, gilt sein Wert, sonst der aus OSM.
//
// Fähren zählen wie Busse (GTFS: Fährfahrten, OSM: Fährlinien aus internal/ferry). Weil sie selten
// mehr als zwei Anleger haben, reicht ihnen ein abseitiger Anleger. Ausgenommen sind die Fähren zu
// Inseln mit Fährhafen – deren Fahrgäste zählt der Fährhafen selbst (Ferries.Skip).
package busfeed

import (
	"math"

	"trainsimulator/internal/geo"
)

var (
	CatchRadius = 300.0   // m: Bushalt so nah an der Station gilt als Umstieg
	FarRadius   = 1500.0  // m: Bushalt so weit von jeder Schienenstation erschließt neues Gebiet
	Reach       = 15000.0 // m: abseitige Halte bis zu dieser Entfernung zählen
	CoverRadius = 1500.0  // m: Station liegt im Gebiet eines GTFS-Feeds, wenn dort eine Haltestelle ist
	// OSMBusesPerLine: Busse je Tag und Zubringer-Linie (abgeglichen an Thüringen, wo beide
	// Quellen vorliegen – cmd/busstats gibt den aktuellen Wert aus).
	OSMBusesPerLine = 22.0
)

// Station ist eine Bahn- oder Straßenbahnstation (alle – auch für den „abseits“-Test).
type Station struct {
	ID       int
	Lon, Lat float64
}

// Result: Busanbindung einer Station.
type Result struct {
	Lines       int     // Buslinien in der Nähe
	FeederLines int     // davon Zubringer
	Buses       float64 // Busfahrten je Tag in der Nähe (nur GTFS)
	Feeders     float64 // Zubringer-Busse je Tag (OSM: geschätzt)
	Covered     bool    // GTFS: Station liegt im Gebiet des Feeds
}

// Ferries: Fähren als Zubringer. Lines: Anleger je OSM-Fährlinie; Skip: Anleger, deren Fähren nicht
// zählen (Inseln mit Fährhafen, siehe internal/ferry). Beides darf leer sein.
type Ferries struct {
	Lines [][]geo.Point
	Skip  func(geo.Point) bool
}

func (f Ferries) skip(p geo.Point) bool { return f.Skip != nil && f.Skip(p) }

// trip ist eine Busfahrt (GTFS) bzw. eine Linienvariante (OSM) als Folge von Haltestellen.
type trip struct {
	line  string
	stops []int
	ferry bool // Fähre: ein abseitiger Anleger genügt
}

type stop struct {
	x, y float64
	far  bool
}

// index: Haltestellen, Fahrten und Stationen in lokaler Projektion.
type index struct {
	proj     geo.Projection
	stations []Station
	sx, sy   []float64
	sgrid    *grid
	stops    []stop
	stgrid   *grid
	tripsAt  map[int][]*trip
}

func newIndex(stations []Station) *index {
	ix := &index{proj: geo.NewProjection(11.0, 50.9), stations: stations, sgrid: newGrid(1000)}
	for i, s := range stations {
		x, y := ix.proj.ToXY(geo.Point{Lon: s.Lon, Lat: s.Lat})
		ix.sx, ix.sy = append(ix.sx, x), append(ix.sy, y)
		ix.sgrid.add(i, x, y)
	}
	return ix
}

func (ix *index) addStop(p geo.Point) int {
	x, y := ix.proj.ToXY(p)
	far := true
	ix.sgrid.near(x, y, FarRadius, func(j int) {
		if math.Hypot(ix.sx[j]-x, ix.sy[j]-y) <= FarRadius {
			far = false
		}
	})
	ix.stops = append(ix.stops, stop{x, y, far})
	return len(ix.stops) - 1
}

func (ix *index) finish(trips []*trip) {
	ix.tripsAt = map[int][]*trip{}
	for _, t := range trips {
		seen := map[int]bool{}
		for _, si := range t.stops {
			if !seen[si] {
				ix.tripsAt[si] = append(ix.tripsAt[si], t)
				seen[si] = true
			}
		}
	}
	// nur bediente Haltestellen – unbediente (andere Verkehrsarten, andere Tage) zählen auch
	// nicht für die Abdeckung
	ix.stgrid = newGrid(500)
	for i, s := range ix.stops {
		if len(ix.tripsAt[i]) > 0 {
			ix.stgrid.add(i, s.x, s.y)
		}
	}
}

// analyse zählt für jede Station die Fahrten in der Nähe und die Zubringer darunter.
func (ix *index) analyse() map[int]Result {
	out := make(map[int]Result, len(ix.stations))
	for i, s := range ix.stations {
		x, y := ix.sx[i], ix.sy[i]
		var r Result
		near := map[*trip]bool{}
		ix.stgrid.near(x, y, math.Max(CatchRadius, CoverRadius), func(k int) {
			d := math.Hypot(ix.stops[k].x-x, ix.stops[k].y-y)
			if d <= CoverRadius {
				r.Covered = true
			}
			if d <= CatchRadius {
				for _, t := range ix.tripsAt[k] {
					near[t] = true
				}
			}
		})
		lines, feeders := map[string]bool{}, map[string]bool{}
		for t := range near {
			r.Buses++
			lines[t.line] = true
			n := 0
			for _, si := range t.stops {
				st := ix.stops[si]
				if st.far && math.Hypot(st.x-x, st.y-y) <= Reach {
					n++
				}
			}
			if n >= 2 || (t.ferry && n >= 1) {
				r.Feeders++
				feeders[t.line] = true
			}
		}
		r.Lines, r.FeederLines = len(lines), len(feeders)
		out[s.ID] = r
	}
	return out
}

// Combine: GTFS, wo der Feed die Station abdeckt, sonst OSM (Zubringer-Linien × OSMBusesPerLine).
// gtfs darf nil sein. Liefert je Station Zubringer-Busse/Tag, Linien und Quelle ("gtfs" | "osm").
func Combine(osm, gtfs map[int]Result) map[int]Combined {
	out := map[int]Combined{}
	for id, o := range osm {
		if g, ok := gtfs[id]; ok && g.Covered {
			out[id] = Combined{Feeders: g.Feeders, Lines: g.Lines, Source: "gtfs"}
			continue
		}
		out[id] = Combined{Feeders: float64(o.FeederLines) * OSMBusesPerLine, Lines: o.Lines, Source: "osm"}
	}
	for id, g := range gtfs {
		if _, ok := out[id]; !ok && g.Covered {
			out[id] = Combined{Feeders: g.Feeders, Lines: g.Lines, Source: "gtfs"}
		}
	}
	return out
}

// Merge: Ergebnisse mehrerer GTFS-Feeds zusammen (je Verkehrsbetrieb einer, z. B. in Belgien) – Linien
// und Fahrten an einer Station zählen zusammen, abgedeckt ist sie, wenn ein Feed sie abdeckt.
func Merge(a, b map[int]Result) map[int]Result {
	if a == nil {
		return b
	}
	for id, r := range b {
		m := a[id]
		m.Lines += r.Lines
		m.FeederLines += r.FeederLines
		m.Buses += r.Buses
		m.Feeders += r.Feeders
		m.Covered = m.Covered || r.Covered
		a[id] = m
	}
	return a
}

type Combined struct {
	Feeders float64
	Lines   int
	Source  string
}

// Calibrate: Busse je Zubringer-Linie aus Stationen, für die beide Quellen Werte haben.
func Calibrate(osm, gtfs map[int]Result) (perLine float64, n int) {
	var sumG, sumO float64
	for id, g := range gtfs {
		o, ok := osm[id]
		if !ok || !g.Covered || g.Feeders == 0 || o.FeederLines == 0 {
			continue
		}
		sumG += g.Feeders
		sumO += float64(o.FeederLines)
		n++
	}
	if sumO == 0 {
		return 0, 0
	}
	return sumG / sumO, n
}

// grid ist ein einfaches Raster für Umkreissuchen (Zellgröße in m).
type grid struct {
	size  float64
	cells map[[2]int][]int
}

func newGrid(size float64) *grid { return &grid{size, map[[2]int][]int{}} }
func (g *grid) key(x, y float64) [2]int {
	return [2]int{int(math.Floor(x / g.size)), int(math.Floor(y / g.size))}
}
func (g *grid) add(i int, x, y float64) { k := g.key(x, y); g.cells[k] = append(g.cells[k], i) }
func (g *grid) near(x, y, r float64, f func(int)) {
	n := int(math.Ceil(r / g.size))
	k := g.key(x, y)
	for dx := -n; dx <= n; dx++ {
		for dy := -n; dy <= n; dy++ {
			for _, i := range g.cells[[2]int{k[0] + dx, k[1] + dy}] {
				f(i)
			}
		}
	}
}
