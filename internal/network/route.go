package network

import (
	"errors"
	"fmt"
	"slices"
)

// Step ist ein Pfad, den der Zug in einer Richtung befährt:
// Dir +1 = von From nach To, -1 = von To nach From.
type Step struct {
	Path int `json:"path"`
	Dir  int `json:"dir"`
}

// Route ist ein Zuglauf in Form der aktuellen Importversion.
//
// Positionen: Position 0 ist der Startknoten, Position i (1 ≤ i ≤ len(Steps)) der
// Knoten am Ende von Steps[i-1]. Halts enthält die Positionen, an denen der Zug hält.
//
// AnyTrack enthält die Halt-Positionen (innerhalb von Zonen), an denen das Gleis
// nicht fest ist: Der Betrieb darf jedes Bahnsteiggleis derselben Station wählen.
// Steps enthält dann den Weg über das bei der Planung vorgeschlagene Gleis.
//
// OpHalts: Betriebshalte – Halte (auch in Halts enthalten) ohne Fahrgast- und Güterwechsel, ohne
// Stationsentgelt und ohne Haltezeit, nur zum Warten (Kreuzung, Überholung). Nur in Bahnhofsbereichen,
// auch an Gleisen ohne Bahnsteig (Überholgleis); nie Start oder Ziel.
//
// AnyPass enthält die Einfahrtspositionen von Durchfahrten durch einen Bahnhofsbereich (ohne Halt),
// bei denen das Gleis nicht fest ist: Der Betrieb nimmt das freie (Überholgleis oder Bahnsteiggleis).
//
// Holds sind planmäßige Wartezeiten (Taktplanung im Umlauf): Der Zug steht an einem Halt
// länger als die Haltezeit. Sie gehören zum Fahrplan, nicht zur Trassenbuchung.
type Route struct {
	Steps    []Step `json:"steps"`
	Halts    []int  `json:"halts"`
	AnyTrack []int  `json:"any_track,omitempty"`
	AnyPass  []int  `json:"any_pass,omitempty"`
	OpHalts  []int  `json:"op_halts,omitempty"`
	Holds    []Hold `json:"holds,omitempty"`
}

// remap: derselbe Zuglauf mit anderen Schritten (z. B. über ein anderes Gleis); alle Positionsangaben –
// Halte, beliebiges Gleis, Durchfahrten, Betriebshalte – rechnet f um. Neue Positionsfelder hier ergänzen.
func (r Route) remap(steps []Step, f func(pos int) int) Route {
	conv := func(list []int) []int {
		var out []int
		for _, h := range list {
			out = append(out, f(h))
		}
		return out
	}
	return Route{Steps: steps, Halts: conv(r.Halts), AnyTrack: conv(r.AnyTrack), AnyPass: conv(r.AnyPass),
		OpHalts: conv(r.OpHalts), Holds: r.Holds}
}

// Hold: planmäßige Wartezeit am Halt Nummer K (Index in Halts, nicht Start und Ziel).
type Hold struct {
	K int     `json:"k"`
	S float64 `json:"s"` // Spielsekunden
}

// zonePass beschreibt einen Abschnitt des Zuglaufs innerhalb einer Zone.
type zonePass struct {
	zone      *Zone
	from, to  int  // Positionen: Einfahrt (bzw. Start) und Ausfahrtsknoten (bzw. Ende)
	exitStep  int  // Index des Ausfahrtsschritts, -1 = Zuglauf endet in der Zone
	startHere bool // Zuglauf beginnt in der Zone
}

// zonePasses zerlegt einen Zuglauf in seine Zonenabschnitte.
func (g *Graph) zonePasses(r Route) []zonePass {
	var out []zonePass
	pos := 0
	for pos <= len(r.Steps) {
		node := g.NodeAt(r, pos)
		z := g.ZoneOf(node)
		entering := z != nil && (pos == 0 || !z.Internal(r.Steps[pos-1]))
		if !entering {
			pos++
			continue
		}
		k := pos
		for k < len(r.Steps) && z.Internal(r.Steps[k]) {
			k++
		}
		zp := zonePass{zone: z, from: pos, to: k, exitStep: k, startHere: pos == 0}
		if k == len(r.Steps) {
			zp.exitStep = -1
		}
		out = append(out, zp)
		pos = k + 1
	}
	return out
}

// Entry liefert den Knoten, an dem der Zug in den Pfad einfährt.
func (g *Graph) Entry(s Step) int64 {
	p := g.Paths[s.Path]
	if s.Dir > 0 {
		return p.From
	}
	return p.To
}

// Exit liefert den Knoten, an dem der Zug den Pfad verlässt.
func (g *Graph) Exit(s Step) int64 {
	p := g.Paths[s.Path]
	if s.Dir > 0 {
		return p.To
	}
	return p.From
}

// stepFromEnd: wer an einem Pfad-Ende einfährt, fährt zum anderen Ende.
func stepFromEnd(e End) Step {
	if e.End == 0 {
		return Step{Path: e.Path, Dir: +1}
	}
	return Step{Path: e.Path, Dir: -1}
}

// Continuations liefert die Pfade, in die der Zug am Ende von s weiterfahren darf
// (ohne Richtungswechsel).
func (g *Graph) Continuations(s Step) []Step {
	exitEnd := 0
	if s.Dir > 0 {
		exitEnd = 1
	}
	var out []Step
	for _, e := range g.trans[End{s.Path, exitEnd}] {
		out = append(out, stepFromEnd(e))
	}
	return out
}

// Departures liefert alle Pfade, über die man einen Knoten verlassen kann.
func (g *Graph) Departures(node int64) []Step {
	var out []Step
	for _, e := range g.nodeEnds[node] {
		out = append(out, stepFromEnd(e))
	}
	return out
}

// CanReverse: Ist an diesem Knoten ein Richtungswechsel erlaubt?
func (g *Graph) CanReverse(node int64) bool {
	n, ok := g.Nodes[node]
	return ok && n.CanReverse
}

// CanShunt: Darf hier ein selbst geplanter Richtungswechsel (Rangierwende) stattfinden? Außer an
// Haltepositionen und Gleisenden an jedem Knoten eines Bahnhofsbereichs – Rangierfahrten nur in
// Bahnhofsgleisen, wie in der Wirklichkeit (z. B. Sägefahrt in ein rückwärts abzweigendes Ladegleis).
// Außerdem überall, wo nur Nebengleise zusammenkommen – Rangier-, Abstell- und Anschlussgleise
// (service=yard, siding, spur), auch außerhalb des Bereichs: Gütergleise am Rand erfasst er nicht immer,
// und Anschlussbahnen (z. B. ein Werksgleis mit eigenen Weichen) werden ohnehin rangiert. Nie an einem
// Knoten mit Streckengleis. Automatische Wegsuchen wenden weiterhin nur dort, wo CanReverse gilt.
func (g *Graph) CanShunt(node int64) bool {
	if g.CanReverse(node) || g.ZoneOf(node) != nil {
		return true
	}
	ends := g.nodeEnds[node]
	for _, e := range ends {
		if s := g.Paths[e.Path].Service; s != "yard" && s != "siding" && s != "spur" {
			return false
		}
	}
	return len(ends) > 0
}

// CanRunAround: Kann die Lok hier ans andere Zugende umsetzen? Im Bahnhofsbereich und in einer
// Gleisharfe außerhalb davon – einer Weiche, an der nur Nebengleise (Rangier-, Abstell-, Anschlussgleise)
// zusammenkommen; das Nachbargleis dient als Umfahrgleis (z. B. Ebeleben: Gütergleise ohne Personenbahnhof).
func (g *Graph) CanRunAround(node int64) bool {
	if g.ZoneOf(node) != nil {
		return true
	}
	ends := g.nodeEnds[node]
	if len(ends) < 3 {
		return false
	}
	for _, e := range ends {
		if s := g.Paths[e.Path].Service; s != "yard" && s != "siding" && s != "spur" {
			return false
		}
	}
	return true
}

func isReversal(cur, next Step) bool { return cur.Path == next.Path && cur.Dir == -next.Dir }

// NodeAt liefert den Knoten an Position pos des Zuglaufs.
func (g *Graph) NodeAt(r Route, pos int) int64 {
	if pos == 0 {
		return g.Entry(r.Steps[0])
	}
	return g.Exit(r.Steps[pos-1])
}

// Length liefert die Länge des Zuglaufs in Metern.
func (g *Graph) Length(r Route) float64 {
	total := 0.0
	for _, s := range r.Steps {
		total += g.Paths[s.Path].Length
	}
	return total
}

// Validate prüft, ob der Zuglauf auf diesem Netz fahrbar ist.
func (g *Graph) Validate(r Route) error {
	if len(r.Steps) == 0 {
		return errors.New("Zuglauf ist leer")
	}
	for i, s := range r.Steps {
		if _, ok := g.Paths[s.Path]; !ok {
			return fmt.Errorf("Schritt %d: Pfad %d existiert nicht", i, s.Path)
		}
		if s.Dir != 1 && s.Dir != -1 {
			return fmt.Errorf("Schritt %d: ungültige Richtung %d", i, s.Dir)
		}
	}
	for i := 1; i < len(r.Steps); i++ {
		cur, next := r.Steps[i-1], r.Steps[i]
		node := g.Exit(cur)
		if isReversal(cur, next) {
			if !g.CanShunt(node) {
				return fmt.Errorf("Schritt %d: Richtungswechsel an Knoten %d nicht erlaubt", i, node)
			}
			continue
		}
		if !slices.Contains(g.Continuations(cur), next) {
			return fmt.Errorf("Schritt %d: kein erlaubter Übergang von Pfad %d nach Pfad %d", i, cur.Path, next.Path)
		}
	}

	if len(r.Halts) < 2 {
		return errors.New("ein Zuglauf braucht mindestens Start- und Zielhalt")
	}
	for i := 1; i < len(r.Halts); i++ {
		if r.Halts[i] <= r.Halts[i-1] {
			return errors.New("Halte müssen streng aufsteigend sein")
		}
	}
	if r.Halts[0] != 0 || r.Halts[len(r.Halts)-1] != len(r.Steps) {
		return errors.New("der Zuglauf muss an einem Halt beginnen und enden")
	}
	for _, pos := range r.Halts {
		if pos < 0 || pos > len(r.Steps) {
			return fmt.Errorf("Halt an ungültiger Position %d", pos)
		}
		if g.StopAt(g.NodeAt(r, pos)) == nil && !slices.Contains(r.OpHalts, pos) {
			return fmt.Errorf("Halt an Position %d liegt nicht an einer Halteposition", pos)
		}
	}
	for _, pos := range r.AnyTrack {
		if !slices.Contains(r.Halts, pos) || g.ZoneOf(g.NodeAt(r, pos)) == nil {
			return fmt.Errorf("„beliebiges Gleis“ an Position %d ist kein Halt in einem Bahnhofsbereich", pos)
		}
	}
	for _, pos := range r.OpHalts {
		if !slices.Contains(r.Halts, pos) || pos == 0 || pos == len(r.Steps) {
			return fmt.Errorf("Betriebshalt an Position %d ist kein Halt unterwegs", pos)
		}
		if g.ZoneOf(g.NodeAt(r, pos)) == nil {
			return fmt.Errorf("Betriebshalt an Position %d liegt nicht in einem Bahnhofsbereich", pos)
		}
		if slices.Contains(r.AnyTrack, pos) {
			return fmt.Errorf("Betriebshalt an Position %d kann nicht „Gleis egal“ sein", pos)
		}
	}
	for _, pos := range r.AnyPass {
		ok := false
		for _, zp := range g.zonePasses(r) {
			if zp.from == pos && pos > 0 && zp.exitStep >= 0 {
				ok = true
			}
		}
		if !ok {
			return fmt.Errorf("„Gleis egal“ beim Durchfahren an Position %d ist keine Einfahrt in einen Bahnhofsbereich", pos)
		}
	}

	// In einer Zone: höchstens ein Halt (außer Start/Ziel) und Wenden nur dort.
	for _, zp := range g.zonePasses(r) {
		var inner []int
		for _, h := range r.Halts {
			if h >= zp.from && h <= zp.to && h != 0 {
				inner = append(inner, h)
			}
		}
		limit := 1
		if zp.startHere && zp.exitStep >= 0 {
			limit = 0 // der Start ist schon der Halt in dieser Zone
		}
		if len(inner) > limit {
			return fmt.Errorf("%s: höchstens ein Halt je Durchfahrt eines Bahnhofsbereichs", zp.zone.Name)
		}
		for i := zp.from + 1; i < zp.to; i++ {
			// An einer Halteposition wendet der Zug nur mit Halt; Rangierwenden an Weichen und anderen
			// Knoten (CanShunt) sind Betrieb, kein Halt.
			if isReversal(r.Steps[i-1], r.Steps[i]) && g.CanReverse(g.Exit(r.Steps[i-1])) && !slices.Contains(r.Halts, i) {
				return fmt.Errorf("%s: Wenden nur am Halt", zp.zone.Name)
			}
		}
	}
	return nil
}
