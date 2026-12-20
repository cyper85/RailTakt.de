package game

import (
	"math"
	"slices"
	"sort"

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
// Bezugspunkt der Rechnung ist die Stelle, die über der Halteposition halten soll:
//   - Eisenbahn: die Zugmitte – Haltepositionen liegen meist in Bahnsteigmitte.
//   - Straßenbahn: die Mitte des ersten Fahrzeugs – Haltepositionen liegen am Haltestellenschild,
//     der Rest des Zuges steht dahinter. Ausnahme: Zugläufe mit Richtungswechsel (dort wechselt
//     das erste Fahrzeug), die halten weiter mit der Zugmitte.
// Der fertige Fahrtverlauf (Points, Halts, Waits) beschreibt immer die ZUGMITTE: Er wird dazu um
// Profile.Offset nach hinten verschoben (vor dem Start steht der Zug teils hinter dem Startgleis).
// Vereinfachung: Geschwindigkeitsgrenzen gelten am Bezugspunkt (nicht ab Zugspitze bis Zugende).

const cellLength = 10.0 // m

// Defaults, wenn OSM keine maxspeed kennt (km/h).
func defaultMaxspeed(p *network.Path) float64 {
	switch {
	case p.Railway == "tram":
		return 40
	case p.Railway == "subway":
		return 60
	case p.Railway == "monorail":
		return 50
	case p.Railway == "narrow_gauge":
		return 30
	case p.Service != "" && p.Service != "crossover":
		return 25
	case p.Railway == "light_rail":
		return 60
	}
	// Eisenbahn ohne Angabe: nach Streckenart (Nov. 2026; vorher pauschal 100 km/h)
	switch p.Usage {
	case "main":
		return 120
	case "branch":
		return 80
	case "tourism":
		return 50
	case "industrial", "military", "test":
		return 40
	default:
		return 100
	}
}

// TrackSpeed: mittlere Höchstgeschwindigkeit (km/h) eines Gleisstücks in Fahrtrichtung dir – so, dass
// Länge / TrackSpeed die Fahrzeit bei ausgefahrener Höchstgeschwindigkeit ist (wie in Compute, ohne
// Weichen und Zug). Für den Planer (Durchschnittsgeschwindigkeit je Weg, cmd/server/graphbin.go).
func TrackSpeed(p *network.Path, dir int) float64 {
	limit := func(v float64) float64 {
		if v <= 0 {
			return defaultMaxspeed(p)
		}
		return v
	}
	if len(p.Speeds) == 0 || p.Length <= 0 {
		return limit(p.Maxspeed)
	}
	hours := 0.0
	for i, s := range p.Speeds {
		from, to := max(0, s.From), p.Length
		if i+1 < len(p.Speeds) {
			to = min(p.Length, p.Speeds[i+1].From)
		}
		if i == 0 {
			from = 0
		}
		if to <= from {
			continue
		}
		v := s.Fwd
		if dir < 0 {
			v = s.Bwd
		}
		hours += (to - from) / limit(v)
	}
	if hours <= 0 {
		return limit(p.Maxspeed)
	}
	return p.Length / hours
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
	// Arounds: Stellen (m ab Start), an denen die Lok ans andere Zugende umsetzt (mit oder ohne
	// Richtungswechsel); PushStart: der Zug beginnt geschoben (Lok hinten). Für die Zeichnung.
	Arounds   []float64 `json:"arounds"` // ohne omitempty: fehlt das Feld, ist das Profil älter (Wende = Umsetzen)
	PushStart bool      `json:"push_start,omitempty"`
	// FlipStart: Zug mit Führerstand an beiden Enden beginnt umgedreht (Train.Flipped) – für die Zeichnung.
	FlipStart bool `json:"flip_start,omitempty"`
	// Wartehalte unterwegs (Trassenkonflikt)
	Waits []WaitTime `json:"waits,omitempty"`
	// Offset: so weit (m) steht die Zugmitte hinter dem Bezugspunkt der Halte (Straßenbahn: Mitte des
	// ersten Fahrzeugs über der Halteposition). Points, Halts und Waits sind schon verschoben.
	Offset float64 `json:"offset,omitempty"`
	// DelayBy: Fahrt, wegen der die Abfahrt später ist (Anzeige des Grundes)
	DelayBy int `json:"delay_by,omitempty"`
}

type cell struct {
	dx   float64
	vlim float64 // m/s
}

// Wait ist ein zusätzlicher Halt (z. B. vor einer belegten Weiche): Die Zugmitte steht bei
// D Metern ab Start für Seconds Spielsekunden. Liegt D an einem Halt, verlängert sich dort
// die Haltezeit.
type Wait struct {
	D       float64 `json:"d"`
	Seconds float64 `json:"s"`
	By      int     `json:"by,omitempty"` // Fahrt, auf die gewartet wird (Anzeige des Grundes)
}

// WaitTime: wann und wo der Zug unterwegs warten muss (für die Anzeige).
type WaitTime struct {
	D   float64 `json:"d"`
	Arr float64 `json:"arr"`
	Dur float64 `json:"dur"`
	By  int     `json:"by,omitempty"` // Fahrt, auf die gewartet wird
}

// Compute rechnet den Fahrtverlauf eines Zuglaufs für einen Zug.
func Compute(g *network.Graph, r network.Route, t Train, revs []Reversal) Profile {
	return ComputeWithWaits(g, r, t, revs, nil)
}

// opHaltClear: Am Betriebshalt steht die Zugspitze so weit vor dem Knoten (meist der Ausfahrweiche des
// Überholgleises) – mehr als der Sicherheitsabstand an Weichen (railFouling).
const opHaltClear = 50.0

// stopInfo: was an einer Zellgrenze passiert, an der der Zug steht.
type stopInfo struct {
	halt    bool
	haltPos int
	rev     *Reversal
	wait    float64
	by      int
	hold    float64 // planmäßige Wartezeit am Halt
	op      bool    // Betriebshalt: ohne Haltezeit
}

// ComputeWithWaits rechnet den Fahrtverlauf mit zusätzlichen Wartehalten.
func ComputeWithWaits(g *network.Graph, r network.Route, t Train, revs []Reversal, waits []Wait) Profile {
	return newProfileBase(g, r, t, revs).compute(waits)
}

// profileBase: der Teil der Fahrzeitrechnung, der nicht von den Wartehalten abhängt – die Zellen mit
// ihren Geschwindigkeitsgrenzen – und die Geschwindigkeiten je Abschnitt zwischen zwei Stopps. Die
// Trassenbuchung rechnet einen Zuglauf mit immer neuen Wartehalten durch (bis zu maxBookSteps Mal);
// vorher entstanden dabei jedes Mal alle Zellen neu (bei Fernzügen Zehntausende, Dez. 2026 der
// größte Teil von Rechenzeit und Speicherbereinigung beim Reservieren der Takttrassen).
// Nicht nebenläufig benutzen (speeds wird gefüllt).
type profileBase struct {
	r         network.Route
	t         Train
	revs      []Reversal
	off       float64
	cells     []cell
	stepStart []int     // Index der ersten Zelle von Schritt i
	bound     []float64 // Strecke an den Zellgrenzen
	isStepEnd []bool    // Zellgrenze am Anfang bzw. Ende eines Schritts
	speeds    map[[2]int][]float64
}

func newProfileBase(g *network.Graph, r network.Route, t Train, revs []Reversal) *profileBase {
	vmax := t.VmaxKmh() / 3.6
	off := haltOffset(t, revs)

	// Zellen je Schritt; stepStart[i] = Index der ersten Zelle von Schritt i.
	total := 0
	for _, s := range r.Steps {
		total += max(1, int(math.Ceil(g.Paths[s.Path].Length/cellLength)))
	}
	cells := make([]cell, 0, total)
	stepStart := make([]int, len(r.Steps)+1)
	pushed := t.pushedSteps(len(r.Steps), revs) // geschoben: Rangiergeschwindigkeit
	// Weichen: Fährt der Zug in den bzw. aus dem abzweigenden Strang, gilt dort die Weichengeschwindigkeit
	// (network.Graph.SwitchKmh: eigene Angabe des Nebengleises, sonst 40 km/h).
	switchKmh := make([]float64, len(r.Steps)+1) // [i]: Übergang am Anfang von Schritt i, 0 = gerade
	for i := 1; i < len(r.Steps); i++ {
		switchKmh[i] = g.SwitchKmh(exitEnd(r.Steps[i-1]), entryEnd(r.Steps[i]))
	}
	for i, s := range r.Steps {
		stepStart[i] = len(cells)
		p := g.Paths[s.Path]
		n := max(1, int(math.Ceil(p.Length/cellLength)))
		dx := p.Length / float64(n)
		cab := t.CabSignalled(p) // LZB/ETCS: über 160 km/h erlaubt
		for k := range n {
			at := (float64(k) + 0.5) * dx // Mitte der Zelle in Fahrtrichtung
			pathAt := at
			if s.Dir < 0 {
				pathAt = p.Length - at
			}
			limit := p.LimitAt(pathAt, s.Dir)
			if limit <= 0 {
				limit = defaultMaxspeed(p)
			}
			if pushed[i] {
				limit = math.Min(limit, pushVmax)
			}
			if !cab {
				limit = math.Min(limit, network.PZBMaxKmh)
			}
			if switchKmh[i] > 0 && at < switchZone {
				limit = math.Min(limit, switchKmh[i])
			}
			if switchKmh[i+1] > 0 && p.Length-at < switchZone {
				limit = math.Min(limit, switchKmh[i+1])
			}
			cells = append(cells, cell{dx: dx, vlim: math.Min(vmax, limit/3.6)})
		}
	}
	stepStart[len(r.Steps)] = len(cells)
	isStepEnd := make([]bool, len(cells)+1)
	for _, s := range stepStart {
		isStepEnd[s] = true
	}
	bound := make([]float64, len(cells)+1) // Strecke an den Zellgrenzen
	for i, c := range cells {
		bound[i+1] = bound[i] + c.dx
	}
	lengthLimits(cells, bound, t.Length(), off)
	return &profileBase{r: r, t: t, revs: revs, off: off, cells: cells, stepStart: stepStart, bound: bound,
		isStepEnd: isStepEnd, speeds: map[[2]int][]float64{}}
}

// speed: Geschwindigkeiten an den Zellgrenzen zwischen den Stopps an from und to (speedProfile),
// einmal je Abschnitt gerechnet.
func (b *profileBase) speed(from, to int) []float64 {
	k := [2]int{from, to}
	v, ok := b.speeds[k]
	if !ok {
		v = speedProfile(b.cells[from:to], b.t)
		b.speeds[k] = v
	}
	return v
}

// compute: Fahrtverlauf mit den Wartehalten waits (wie ComputeWithWaits).
func (b *profileBase) compute(waits []Wait) Profile {
	r, t, revs, off := b.r, b.t, b.revs, b.off
	cells, stepStart, bound, isStepEnd := b.cells, b.stepStart, b.bound, b.isStepEnd

	// Stopps: Halte, Richtungswechsel und Wartehalte – an allen steht der Zug.
	stops := map[int]*stopInfo{}
	at := func(ci int) *stopInfo {
		if stops[ci] == nil {
			stops[ci] = &stopInfo{}
		}
		return stops[ci]
	}
	// haltCell: Zellgrenze, an der der Zug für den Halt an Position h steht. Am Betriebshalt liegt der
	// Knoten meist an der Ausfahrweiche (Überholgleis ohne Zwischenknoten): Dort hält der Zug davor, die
	// Spitze opHaltClear vor dem Knoten – so bleibt die Weiche frei (höchstens bis zum Anfang des Gleises).
	haltCell := func(h int) int {
		ci := stepStart[h]
		if h == 0 || !slices.Contains(r.OpHalts, h) {
			return ci
		}
		x := bound[ci] - opHaltClear - t.Length()/2 + off
		k := sort.SearchFloat64s(bound, x)
		if k > 0 && (k >= len(bound) || bound[k] > x) {
			k-- // abrunden: lieber etwas weiter vor der Weiche
		}
		return max(stepStart[h-1], 1, min(ci, k))
	}
	for _, h := range r.Halts {
		s := at(haltCell(h))
		s.halt, s.haltPos = true, h
		s.op = slices.Contains(r.OpHalts, h) // Betriebshalt: anhalten, aber keine Haltezeit
	}
	for _, h := range r.Holds { // planmäßige Wartezeit (nicht am Start und Ziel)
		if h.K > 0 && h.K < len(r.Halts)-1 && h.S > 0 {
			at(haltCell(r.Halts[h.K])).hold += h.S
		}
	}
	for i := range revs {
		at(stepStart[revs[i].Pos]).rev = &revs[i]
	}
	for _, w := range waits {
		wd := w.D + off // Wartehalte kommen in Zugmitte-Koordinaten
		ci := sort.SearchFloat64s(bound, wd)
		if ci > 0 && ci < len(bound) && wd-bound[ci-1] < bound[ci]-wd {
			ci--
		}
		ci = max(1, min(len(cells)-1, ci)) // nicht am Start oder Ziel
		if ci > 0 {
			at(ci).wait += w.Seconds
			if w.By != 0 {
				at(ci).by = w.By
			}
		}
	}
	idx := make([]int, 0, len(stops)+2)
	for ci := range stops {
		idx = append(idx, ci)
	}
	if stops[0] == nil {
		idx = append(idx, 0)
	}
	if stops[len(cells)] == nil {
		idx = append(idx, len(cells))
	}
	slices.Sort(idx)

	points := make([]Point, 1, len(cells)/5+len(r.Steps)+2*len(idx)+1) // Stützpunkte etwa alle 50 m
	prof := Profile{Points: points, Halts: []HaltTime{{Pos: r.Halts[0]}}, PushStart: t.PushStart && !t.CabBothEnds(),
		FlipStart: t.Flipped && t.CabBothEnds()}
	time, dist := 0.0, 0.0
	for k := 0; k+1 < len(idx); k++ {
		if k > 0 {
			// Aufenthalt am Stopp: Haltezeit, Wenden, Warten
			s := stops[idx[k]]
			wait := 0.0
			if s.halt && !s.op {
				wait += t.Dwell()
			}
			if s.rev != nil {
				if !s.rev.InPlace {
					prof.Reversals = append(prof.Reversals, round1(dist))
				}
				if s.rev.RunAround {
					prof.Arounds = append(prof.Arounds, round1(dist))
					wait = math.Max(wait, runAround)
				} else {
					wait = math.Max(wait, turnaroundCab)
				}
			}
			wait += s.hold
			if s.wait > 0 {
				prof.Waits = append(prof.Waits, WaitTime{D: round1(dist), Arr: round1(time + wait), Dur: round1(s.wait), By: s.by})
				wait += s.wait
			}
			if s.halt {
				prof.Halts[len(prof.Halts)-1].Dep = round1(time + wait)
			}
			time += wait
			prof.Points = append(prof.Points, Point{round1(dist), round1(time)})
		}
		from, to := idx[k], idx[k+1]
		v := b.speed(from, to)
		for i, c := range cells[from:to] {
			time += cellTime(c.dx, v[i], v[i+1], t)
			dist += c.dx
			// Stützpunkte etwa alle 50 m und am Ende jedes Schritts
			if (from+i+1)%5 == 0 || isStepEnd[from+i+1] || from+i+1 == to {
				prof.Points = append(prof.Points, Point{round1(dist), round1(time)})
			}
		}
		if s := stops[to]; s != nil && s.halt {
			prof.Halts = append(prof.Halts, HaltTime{Pos: s.haltPos, D: round1(dist), Arr: round1(time), Dep: round1(time)})
		}
	}
	prof.Length = round1(dist)
	prof.Duration = round1(time)
	if off > 0 {
		prof.Offset = round1(off)
		for i := range prof.Points {
			prof.Points[i].D = round1(prof.Points[i].D - off)
		}
		for i := range prof.Halts {
			prof.Halts[i].D = round1(prof.Halts[i].D - off)
		}
		for i := range prof.Waits {
			prof.Waits[i].D = round1(prof.Waits[i].D - off)
		}
	}
	return prof
}

// speedProfile liefert die Geschwindigkeit an den Zellgrenzen (len(cells)+1 Werte),
// Start und Ende mit v = 0.
func speedProfile(cells []cell, t Train) []float64 {
	n := len(cells)
	v := make([]float64, n+1)
	acc := t.traction()      // Summen über die Fahrzeuge einmal, nicht je Zelle
	for i := 0; i < n; i++ { // vorwärts: beschleunigen
		lim := cells[i].vlim
		if i+1 < n {
			lim = math.Min(lim, cells[i+1].vlim) // an der Grenze gilt die strengere Grenze
		}
		v[i+1] = math.Min(lim, math.Sqrt(v[i]*v[i]+2*acc.accel(v[i])*cells[i].dx))
	}
	v[n] = 0
	decel := t.Decel()
	for i := n - 1; i >= 0; i-- { // rückwärts: bremsen
		v[i] = math.Min(v[i], math.Sqrt(v[i+1]*v[i+1]+2*decel*cells[i].dx))
	}
	return v
}

func round1(x float64) float64 { return math.Round(x*10) / 10 }

// haltOffset: So weit (m) steht die Zugmitte am Halt hinter der Halteposition – Straßenbahnen
// halten mit dem ersten Fahrzeug dort, außer der Zuglauf wendet (dann wechselt das erste Fahrzeug).
func haltOffset(t Train, revs []Reversal) float64 {
	if len(revs) > 0 {
		return 0
	}
	return t.LeadOffset()
}

// cellTime: Fahrzeit über eine Zelle der Länge dx mit den Geschwindigkeiten v0 und v1 an ihren
// Grenzen (mittlere Geschwindigkeit). Stehen beide Grenzen auf null – zwei Stopps nur eine Zelle
// auseinander, z. B. ein Wartehalt direkt vor einem Halt –, fährt der Zug an und bremst gleich
// wieder: Spitze bei v = √(2·a·b·dx / (a+b)), Zeit v/a + v/b. (Früher ergab das eine Division
// durch fast null und Fahrzeiten von Millionen Sekunden.)
func cellTime(dx, v0, v1 float64, t Train) float64 {
	if v0+v1 > 0.5 {
		return 2 * dx / (v0 + v1)
	}
	a, b := math.Max(t.Accel(0), 0.05), t.Decel()
	vp := math.Sqrt(2 * a * b * dx / (a + b))
	return vp/a + vp/b
}

const (
	switchZone = 25.0 // m vor bzw. hinter dem Weichenknoten, in denen die Weichengeschwindigkeit gilt
)

func exitEnd(s network.Step) network.End {
	if s.Dir > 0 {
		return network.End{Path: s.Path, End: 1}
	}
	return network.End{Path: s.Path, End: 0}
}

func entryEnd(s network.Step) network.End {
	if s.Dir > 0 {
		return network.End{Path: s.Path, End: 0}
	}
	return network.End{Path: s.Path, End: 1}
}

// lengthLimits: Eine Beschränkung gilt, bis das Zugende sie hinter sich hat – und schon, bevor die
// Zugspitze sie erreicht. Je Zelle (Bezugspunkt) also das Minimum über alle Zellen, die der Zug dort
// bedeckt: von der Spitze (Mitte + Länge/2) bis zum Ende (Mitte − Länge/2); die Zugmitte steht off
// hinter dem Bezugspunkt (Straßenbahn: Mitte des ersten Fahrzeugs). Vorher galt die Beschränkung nur
// für den Bezugspunkt – ein langer Zug beschleunigte schon mitten im Langsamfahrabschnitt.
func lengthLimits(cells []cell, bound []float64, length, off float64) {
	if length <= 0 || len(cells) == 0 {
		return
	}
	orig := make([]float64, len(cells))
	for i, c := range cells {
		orig[i] = c.vlim
	}
	// Das Fenster [lo, hi) wandert nur vorwärts: gleitendes Minimum über eine Warteschlange von
	// Zellen mit steigender Grenze (vorher je Zelle das ganze Fenster neu – bei langen Zügen und
	// Fernzügen ein Viertel der Fahrprofil-Rechnung).
	lo, hi := 0, 0 // erste Zelle, die noch in das Fenster reicht; erste, die nicht mehr hineinreicht
	q := make([]int, 0, 64)
	for i := range cells {
		mid := (bound[i] + bound[i+1]) / 2
		rear, front := mid-off-length/2, mid-off+length/2
		for lo < len(cells) && bound[lo+1] <= rear {
			lo++
		}
		hi = max(hi, lo)
		for hi < len(cells) && bound[hi] < front {
			for len(q) > 0 && orig[q[len(q)-1]] >= orig[hi] {
				q = q[:len(q)-1]
			}
			q = append(q, hi)
			hi++
		}
		for len(q) > 0 && q[0] < lo {
			q = q[1:]
		}
		v := orig[i]
		if len(q) > 0 {
			v = math.Min(v, orig[q[0]])
		}
		cells[i].vlim = v
	}
}
