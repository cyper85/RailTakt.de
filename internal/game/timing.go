package game

import (
	"math"

	"trainsimulator/internal/network"
)

// Fahrzeitrechnung mit einem einfachen Modell: konstante Anfahrbeschleunigung,
// konstante Bremsverzögerung, Höchstgeschwindigkeit = min(Strecke, Fahrzeug).
//
// Die Strecke wird in kurze Zellen (ca. 10 m) zerlegt. Zwischen zwei Halten rechnen wir
//  1. vorwärts:  so schnell wie erlaubt beschleunigen  v² ≤ v₀² + 2·a·Δs
//  2. rückwärts: rechtzeitig bremsen                   v² ≤ v₁² + 2·b·Δs
// Das Minimum beider Durchläufe ist das Geschwindigkeitsprofil, daraus folgt die Zeit.
// Vereinfachung: Langsamfahrstellen gelten nur, solange die Zugspitze darin ist.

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
}

type cell struct {
	dx   float64
	vlim float64 // m/s
}

// Compute rechnet den Fahrtverlauf eines Zuglaufs für einen Zugtyp.
func Compute(g *network.Graph, r network.Route, vt VehicleType) Profile {
	vmax := vt.VmaxKmh / 3.6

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

	prof := Profile{Points: []Point{{0, 0}}}
	t, d := 0.0, 0.0
	for h := 0; h+1 < len(r.Halts); h++ {
		from, to := stepStart[r.Halts[h]], stepStart[r.Halts[h+1]]
		if h > 0 {
			// Zwischenhalt: Haltezeit
			prof.Halts[len(prof.Halts)-1].Dep = t + vt.DwellS
			t += vt.DwellS
			prof.Points = append(prof.Points, Point{d, t})
		} else {
			prof.Halts = append(prof.Halts, HaltTime{Pos: r.Halts[0], D: 0, Arr: 0, Dep: 0})
		}
		v := speedProfile(cells[from:to], vt.Accel, vt.Decel)
		for i, c := range cells[from:to] {
			t += 2 * c.dx / math.Max(v[i]+v[i+1], 1e-6)
			d += c.dx
			// Stützpunkte etwa alle 50 m und am Ende jedes Schritts
			if (from+i+1)%5 == 0 || isStepEnd(stepStart, from+i+1) {
				prof.Points = append(prof.Points, Point{round1(d), round1(t)})
			}
		}
		prof.Halts = append(prof.Halts, HaltTime{Pos: r.Halts[h+1], D: round1(d), Arr: round1(t), Dep: round1(t)})
	}
	prof.Length = round1(d)
	prof.Duration = round1(t)
	return prof
}

// speedProfile liefert die Geschwindigkeit an den Zellgrenzen (len(cells)+1 Werte),
// Start und Ende mit v = 0.
func speedProfile(cells []cell, accel, decel float64) []float64 {
	n := len(cells)
	v := make([]float64, n+1)
	for i := 0; i < n; i++ { // vorwärts: beschleunigen
		lim := cells[i].vlim
		if i+1 < n {
			lim = math.Min(lim, cells[i+1].vlim) // an der Grenze gilt die strengere Grenze
		}
		v[i+1] = math.Min(lim, math.Sqrt(v[i]*v[i]+2*accel*cells[i].dx))
	}
	v[n] = 0
	for i := n - 1; i >= 0; i-- { // rückwärts: bremsen
		v[i] = math.Min(v[i], math.Sqrt(v[i+1]*v[i+1]+2*decel*cells[i].dx))
	}
	return v
}

func isStepEnd(stepStart []int, idx int) bool {
	for _, s := range stepStart {
		if s == idx {
			return true
		}
	}
	return false
}

func round1(x float64) float64 { return math.Round(x*10) / 10 }
