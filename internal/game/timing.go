package game

import (
	"math"
	"slices"

	"trainsimulator/internal/network"
)

// Fahrzeitrechnung mit einfacher Physik:
//   - Anfahren mit a(v) = min(Haftreibung, Leistung / (Masse · v))  → siehe Train.Accel
//   - Bremsen mit konstanter Verzögerung                           → Train.Decel
//   - Höchstgeschwindigkeit = min(Strecke, langsamstes Fahrzeug)
//
// Die Strecke wird in kurze Zellen (ca. 10 m) zerlegt. Zwischen zwei Stopps (Halt oder
// Richtungswechsel) rechnen wir
//  1. vorwärts:  so schnell wie erlaubt beschleunigen  v² ≤ v₀² + 2·a(v₀)·Δs
//  2. rückwärts: rechtzeitig bremsen                   v² ≤ v₁² + 2·b·Δs
// Das Minimum beider Durchläufe ist das Geschwindigkeitsprofil, daraus folgt die Zeit.
// Bezugspunkt ist die Zugmitte: Sie fährt von Halteposition zu Halteposition, damit der Zug
// an jedem Halt mittig am Bahnsteig steht. Vereinfachung: Geschwindigkeitsgrenzen gelten an der
// Position der Zugmitte (nicht ab Zugspitze bis Zugende).

const cellLength = 10.0 // m

// Defaults, wenn OSM keine maxspeed kennt (km/h).
func defaultMaxspeed(p *network.Path) float64 {
	switch {
	case p.Railway == "tram":
		return 40
	case p.Railway == "narrow_gauge":
		return 30
	case p.Service != "" && p.Service != "crossover":
		return 25
	case p.Railway == "light_rail":
		return 60
	default:
		return 100
	}
}

// Point ist ein Stützpunkt des Fahrtverlaufs: nach D Metern ist der Zug bei T Spielsekunden.
type Point struct {
	D float64 `json:"d"`
	T float64 `json:"t"`
}

// HaltTime: Ankunft und Abfahrt an einem Halt (Spielsekunden ab Abfahrt).
type HaltTime struct {
	Pos int     `json:"pos"`
	D   float64 `json:"d"`
	Arr float64 `json:"arr"`
	Dep float64 `json:"dep"`
}

// Profile ist das Ergebnis der Fahrzeitrechnung.
type Profile struct {
	Points   []Point    `json:"points"`
	Halts    []HaltTime `json:"halts"`
	Length   float64    `json:"length"`
	Duration float64    `json:"duration"` // Spielsekunden
	// Positionen (in Metern ab Start), an denen der Zug die Richtung wechselt – die
	// Karte dreht dort die Zeichnung des Zuges um.
	Reversals []float64 `json:"reversals,omitempty"`
}

type cell struct {
	dx   float64
	vlim float64 // m/s
}

// Compute rechnet den Fahrtverlauf eines Zuglaufs für einen Zug.
func Compute(g *network.Graph, r network.Route, t Train, revs []Reversal) Profile {
	vmax := t.VmaxKmh() / 3.6

	// Zellen je Schritt; stepStart[i] = Index der ersten Zelle von Schritt i.
	var cells []cell
	stepStart := make([]int, len(r.Steps)+1)
	for i, s := range r.Steps {
		stepStart[i] = len(cells)
		p := g.Paths[s.Path]
		limit := p.Maxspeed
		if limit <= 0 {
			limit = defaultMaxspeed(p)
		}
		v := math.Min(vmax, limit/3.6)
		n := max(1, int(math.Ceil(p.Length/cellLength)))
		for range n {
			cells = append(cells, cell{dx: p.Length / float64(n), vlim: v})
		}
	}
	stepStart[len(r.Steps)] = len(cells)
	isStepEnd := make(map[int]bool, len(stepStart))
	for _, s := range stepStart {
		isStepEnd[s] = true
	}

	// Stopps: alle Halte und alle Richtungswechsel – an beiden steht der Zug.
	revAt := make(map[int]Reversal, len(revs))
	stops := slices.Clone(r.Halts)
	for _, rv := range revs {
		revAt[rv.Pos] = rv
		if !slices.Contains(stops, rv.Pos) {
			stops = append(stops, rv.Pos)
		}
	}
	slices.Sort(stops)
	isHalt := make(map[int]bool, len(r.Halts))
	for _, h := range r.Halts {
		isHalt[h] = true
	}

	prof := Profile{Points: []Point{{0, 0}}, Halts: []HaltTime{{Pos: r.Halts[0]}}}
	time, dist := 0.0, 0.0
	for k := 0; k+1 < len(stops); k++ {
		if k > 0 {
			// Aufenthalt am Stopp: Haltezeit und/oder Wenden
			pos := stops[k]
			wait := 0.0
			if isHalt[pos] {
				wait += t.Dwell()
			}
			if rv, ok := revAt[pos]; ok {
				prof.Reversals = append(prof.Reversals, round1(dist))
				if rv.RunAround {
					wait = math.Max(wait, runAround)
				} else {
					wait = math.Max(wait, turnaroundCab)
				}
			}
			if isHalt[pos] {
				prof.Halts[len(prof.Halts)-1].Dep = round1(time + wait)
			}
			time += wait
			prof.Points = append(prof.Points, Point{round1(dist), round1(time)})
		}
		from, to := stepStart[stops[k]], stepStart[stops[k+1]]
		v := speedProfile(cells[from:to], t)
		for i, c := range cells[from:to] {
			time += 2 * c.dx / math.Max(v[i]+v[i+1], 1e-6)
			dist += c.dx
			// Stützpunkte etwa alle 50 m und am Ende jedes Schritts
			if (from+i+1)%5 == 0 || isStepEnd[from+i+1] {
				prof.Points = append(prof.Points, Point{round1(dist), round1(time)})
			}
		}
		if isHalt[stops[k+1]] {
			prof.Halts = append(prof.Halts, HaltTime{Pos: stops[k+1], D: round1(dist), Arr: round1(time), Dep: round1(time)})
		}
	}
	prof.Length = round1(dist)
	prof.Duration = round1(time)
	return prof
}

// speedProfile liefert die Geschwindigkeit an den Zellgrenzen (len(cells)+1 Werte),
// Start und Ende mit v = 0.
func speedProfile(cells []cell, t Train) []float64 {
	n := len(cells)
	v := make([]float64, n+1)
	for i := 0; i < n; i++ { // vorwärts: beschleunigen
		lim := cells[i].vlim
		if i+1 < n {
			lim = math.Min(lim, cells[i+1].vlim) // an der Grenze gilt die strengere Grenze
		}
		v[i+1] = math.Min(lim, math.Sqrt(v[i]*v[i]+2*t.Accel(v[i])*cells[i].dx))
	}
	v[n] = 0
	decel := t.Decel()
	for i := n - 1; i >= 0; i-- { // rückwärts: bremsen
		v[i] = math.Min(v[i], math.Sqrt(v[i+1]*v[i+1]+2*decel*cells[i].dx))
	}
	return v
}

func round1(x float64) float64 { return math.Round(x*10) / 10 }
