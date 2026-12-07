package demand

// Bahnhofsgruppen: Große Knoten sind in OSM oft in mehrere Stationen zerlegt (München Hbf: Haupthalle,
// „Gleis 27-36“, „Gleis 5-10“, S-Bahn „Hauptbahnhof (tief)“). Jede bekommt nur einen Teil des Umlands,
// keine wird groß genug. Für die Größenklasse rechnen sie deshalb gemeinsam: Die Klasse kommt aus der
// Summe der Gruppe. Einwohner, Arbeitsplätze und Freizeit behält jede Station für sich – die nutzt das
// Fahrgastmodell, und sie dürfen nicht mehrfach zählen.
//
// Zusätzlich gilt die DB-Preisklasse (railway:station_category) als Untergrenze: Ein Bahnhof ist höchstens
// eine Klasse kleiner als seine Preisklasse. Die Bedeutung als Umsteige- und Fernverkehrsknoten folgt nicht
// aus den Gebäuden ringsum – in dichten S-Bahn-Netzen teilen sich viele Stationen die Stadt.

import (
	"math"
	"strings"
	"unicode"

	"trainsimulator/internal/geo"
)

// groupRadius: So nah müssen Stationen einer Gruppe beieinanderliegen (Meter, Haltepositionen).
const groupRadius = 400.0

// nameNoise: Wörter, die für den Vergleich der Namen nicht zählen.
var nameNoise = map[string]bool{
	"bahnhof": true, "bf": true, "station": true, "s": true, "u": true,
	"sbahn": true, "ubahn": true, "gleis": true, "gleise": true, "tief": true, "oben": true, "unten": true,
	"bahnsteig": true, "bahnsteige": true,
}

// nameTokens: Kennwörter eines Stationsnamens (klein, ohne Klammerzusätze, Füllwörter und Zahlen).
// „München Hauptbahnhof Gleis 27-36“ → [münchen hauptbahnhof], „Hauptbahnhof (tief)“ → [hauptbahnhof];
// „Hbf“ zählt als „Hauptbahnhof“. Nur Füllwörter („Bahnhof“): das erste bleibt, damit der Name nicht leer ist.
func nameTokens(name string) []string {
	var b strings.Builder
	depth := 0
	for _, r := range strings.ToLower(name) {
		switch {
		case r == '(':
			depth++
		case r == ')':
			if depth > 0 {
				depth--
			}
		case depth > 0:
		case unicode.IsLetter(r):
			b.WriteRune(r)
		case r == '-' || r == '/' || r == ',' || r == '.' || unicode.IsSpace(r) || unicode.IsDigit(r):
			b.WriteRune(' ')
		}
	}
	words := strings.Fields(strings.NewReplacer("s bahn", "sbahn", "u bahn", "ubahn").Replace(b.String()))
	var out []string
	for _, w := range words {
		if w == "hbf" {
			w = "hauptbahnhof"
		}
		if !nameNoise[w] {
			out = append(out, w)
		}
	}
	if len(out) == 0 && len(words) > 0 {
		out = words[:1]
	}
	return out
}

// sameName: Gehören zwei Namen zum selben Knoten? Ja, wenn die Kennwörter des einen alle im anderen
// stehen („Hauptbahnhof (tief)“ ⊂ „München Hauptbahnhof“; „Berlin, S Friedrichstraße (Stadtbahn)“ ⊂
// „Berlin Friedrichstraße, Bahnhof“).
func sameName(a, b string) bool {
	ta, tb := nameTokens(a), nameTokens(b)
	if len(ta) == 0 || len(tb) == 0 {
		return false
	}
	if len(ta) > len(tb) {
		ta, tb = tb, ta
	}
	set := map[string]bool{}
	for _, t := range tb {
		set[t] = true
	}
	for _, t := range ta {
		if !set[t] {
			return false
		}
	}
	return true
}

// groups bildet Bahnhofsgruppen: Stationen derselben Verkehrsart, deren Haltepositionen höchstens
// groupRadius auseinanderliegen und die denselben Bahnhofsbereich teilen oder gleich heißen.
// Ergebnis: Index in stations → Index des Gruppenvertreters.
func groups(stations []Station, proj geo.Projection) []int {
	parent := make([]int, len(stations))
	for i := range parent {
		parent[i] = i
	}
	var find func(int) int
	find = func(i int) int {
		for parent[i] != i {
			parent[i] = parent[parent[i]]
			i = parent[i]
		}
		return i
	}
	type pt struct {
		x, y float64
		i    int
	}
	cells := map[[2]int32][]pt{}
	cellOf := func(x, y float64) [2]int32 {
		return [2]int32{int32(math.Floor(x / groupRadius)), int32(math.Floor(y / groupRadius))}
	}
	for i, s := range stations {
		for _, p := range s.Points {
			x, y := proj.ToXY(p)
			cells[cellOf(x, y)] = append(cells[cellOf(x, y)], pt{x, y, i})
		}
	}
	related := func(a, b Station) bool {
		if a.Mode != b.Mode {
			return false
		}
		for _, za := range a.Zones {
			for _, zb := range b.Zones {
				if za == zb {
					return true
				}
			}
		}
		return sameName(a.Name, b.Name)
	}
	checked := map[[2]int]bool{}
	for k, list := range cells {
		for dx := int32(-1); dx <= 1; dx++ {
			for dy := int32(-1); dy <= 1; dy++ {
				for _, p := range list {
					for _, q := range cells[[2]int32{k[0] + dx, k[1] + dy}] {
						if p.i >= q.i || find(p.i) == find(q.i) || checked[[2]int{p.i, q.i}] {
							continue
						}
						if math.Hypot(p.x-q.x, p.y-q.y) > groupRadius {
							continue
						}
						checked[[2]int{p.i, q.i}] = true
						if related(stations[p.i], stations[q.i]) {
							parent[find(q.i)] = find(p.i)
						}
					}
				}
			}
		}
	}
	out := make([]int, len(stations))
	for i := range out {
		out[i] = find(i)
	}
	return out
}

// applyGroups setzt die Klasse jeder Station aus der Summe ihrer Gruppe und der DB-Preisklasse als
// Untergrenze (höchstens eine Klasse kleiner). Liefert die Zahl der Stationen in Gruppen (≥ 2).
func applyGroups(stations []Station, results map[int]*Result, proj geo.Projection) (grouped int) {
	rep := groups(stations, proj)
	sum := map[int]float64{}
	size := map[int]int{}
	for i, s := range stations {
		sum[rep[i]] += results[s.ID].Score
		size[rep[i]]++
	}
	for i, s := range stations {
		r := results[s.ID]
		r.Class = classOf(sum[rep[i]], s.Mode)
		if s.Category > 0 && r.Class > s.Category+1 {
			r.Class = s.Category + 1
		}
		if size[rep[i]] > 1 {
			grouped++
		}
	}
	return grouped
}
