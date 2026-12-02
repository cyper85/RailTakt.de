package game

import (
	"fmt"

	"trainsimulator/internal/network"
)

// Wenden, Umsetzen und Schiebefahrt (nur Eisenbahn).
//
// Ein Zug ohne Führerstand am Zugende (Lok + Wagen) kann auf drei Arten die Richtung wechseln:
//   - Umsetzen: Die Lok fährt ans andere Ende (8 min) – nur in einem Bahnhofsbereich, dort gibt es
//     ein Umfahrgleis.
//   - Schieben: Die Lok bleibt, wo sie ist, und schiebt die Wagen (Rangierfahrt, vorn ein Rangierer):
//     höchstens pushVmax km/h, nur auf Nebengleisen (Anschluss-, Abstell-, Rangiergleise) und in
//     Bahnhofsbereichen, höchstens pushMaxM am Stück. So werden Anschlussgleise (Stichgleise)
//     bedient.
//   - Ziehen: Ein geschobener Zug wendet und wird wieder gezogen (Lok vorn).
//
// Muss ein geschobener Zug auf die Strecke, setzt die Lok im Bahnhofsbereich davor um (InPlace).
// Straßenbahnen schieben nicht (nur im Notbetrieb) – ohne Führerstand hinten wenden sie nur in
// Schleifen. Der Zustand „Lok hinten“ gilt über Zugläufe hinweg (Train.PushStart).

const (
	pushVmax = 25.0   // km/h
	pushMaxM = 3000.0 // m am Stück
)

// pushable: Darf ein geschobener Zug diesen Schritt fahren?
func pushable(g *network.Graph, s network.Step) bool {
	switch g.Paths[s.Path].Service {
	case "spur", "siding", "yard", "crossover":
		return true
	}
	z := g.ZoneOf(g.Entry(s))
	return z != nil && z.Internal(s)
}

// canPushAhead: Käme der Zug ab hier geschoben bis zur nächsten Wende bzw. zum Ende, ohne auf die
// Strecke zu müssen und ohne die Höchstlänge?
func canPushAhead(g *network.Graph, steps []network.Step) bool {
	d := 0.0
	for i, s := range steps {
		if i > 0 && isTurn(steps[i-1], s) {
			return true
		}
		if !pushable(g, s) {
			return false
		}
		if d += g.Paths[s.Path].Length; d > pushMaxM {
			return false
		}
	}
	return true
}

func isTurn(cur, next network.Step) bool { return cur.Path == next.Path && cur.Dir == -next.Dir }

// shuntRoom: Bei einer Rangierwende (Knoten ohne Halteposition und ohne Gleisende, siehe
// network.CanShunt) muss der ganze Zug hinter der Weiche stehen, an der er nach dem Wenden abbiegt –
// sonst stünde er beim Zurückdrücken noch auf ihr. Gemessen wird die Strecke von dieser Weiche bis zum
// Wendepunkt. Fährt er nach dem Wenden nur denselben Weg zurück, gibt es keine solche Weiche.
func (t Train) shuntRoom(g *network.Graph, steps []network.Step, i int) error {
	node := g.Exit(steps[i-1])
	if g.CanReverse(node) {
		return nil // Halteposition oder Gleisende: wie bisher
	}
	room := 0.0
	m := 0
	for ; i+m < len(steps) && i-1-m >= 0 && isTurn(steps[i-1-m], steps[i+m]); m++ {
		room += g.Paths[steps[i-1-m].Path].Length
	}
	if i+m >= len(steps) {
		return nil // Zuglauf endet auf dem Rückweg
	}
	if length := t.Length(); room < length {
		where := "im Bahnhof"
		if z := g.ZoneOf(node); z != nil {
			where = "in " + z.Name
		}
		return fmt.Errorf("Rangierwende %s: Der Zug (%.0f m) passt nicht hinter die Weiche – dort sind nur %.0f m Platz; "+
			"wende weiter hinten oder kürze den Zug", where, length, room)
	}
	return nil
}

// Turn: Wie wendet der Zug an diesem Knoten? pushing: läuft er gerade geschoben? ahead (optional):
// könnte er ab hier geschoben weiterfahren – dann schiebt er im Bahnhof lieber, statt umzusetzen.
func (t Train) Turn(g *network.Graph, node int64, pushing bool, ahead func() bool) (Reversal, error) {
	if t.CabBothEnds() {
		return Reversal{}, nil
	}
	name := "freier Strecke"
	if s := g.StopAt(node); s != nil {
		name = s.Name
	}
	if t.Mode() == ModeTram {
		return Reversal{}, fmt.Errorf("Wenden in %s nicht möglich: Die Straßenbahn hat hinten keinen Führerstand (Beiwagen oder "+
			"Einrichtungswagen) – sie wendet nur in einer Wendeschleife; oder hänge hinten einen Zweirichtungs-Triebwagen an", name)
	}
	if pushing {
		return Reversal{}, nil // die Lok zieht wieder
	}
	if g.CanRunAround(node) && (ahead == nil || !ahead()) {
		return Reversal{RunAround: true}, nil // im Bahnhof bzw. in der Gleisharfe umsetzen
	}
	return Reversal{PushAfter: true}, nil // Kopf machen: ab hier geschoben
}

// turns: Richtungswechsel, Umsetzen und Schiebeabschnitte eines Zuglaufs.
func (t Train) turns(g *network.Graph, r network.Route) ([]Reversal, error) {
	var revs []Reversal
	pushing, pushed := t.PushStart && !t.CabBothEnds(), 0.0
	harp := false // seit Beginn der Schiebefahrt eine Stelle zum Umsetzen passiert (Gleisharfe, Bahnhof)
	for i, s := range r.Steps {
		if i > 0 && isTurn(r.Steps[i-1], s) {
			if err := t.shuntRoom(g, r.Steps, i); err != nil {
				return nil, err
			}
			rest := r.Steps[i:]
			rev, err := t.Turn(g, g.Exit(r.Steps[i-1]), pushing, func() bool { return canPushAhead(g, rest) })
			if err != nil {
				return nil, err
			}
			rev.Pos = i
			revs = append(revs, rev)
			pushing, pushed, harp = rev.PushAfter, 0, false
		}
		if !pushing {
			continue
		}
		if g.CanRunAround(g.Entry(s)) {
			harp = true
		}
		if !pushable(g, s) {
			// Auf die Strecke nur gezogen: im Bahnhofsbereich bzw. in der Gleisharfe davor setzt die Lok um.
			if !harp {
				where := g.Paths[s.Path].Name
				if st := g.StopAt(g.Entry(s)); st != nil {
					where = st.Name
				}
				if where == "" {
					where = "der Strecke"
				}
				return nil, fmt.Errorf("Schiebefahrt bei %s: Geschoben darf der Zug nur auf Nebengleisen und in Bahnhöfen fahren – "+
					"unterwegs gibt es keine Stelle zum Umsetzen (Bahnhof oder Gleisharfe); plane dort eine Wende ein oder nimm einen Steuerwagen", where)
			}
			revs = append(revs, Reversal{Pos: i, RunAround: true, InPlace: true})
			pushing, pushed, harp = false, 0, false
			continue
		}
		if pushed += g.Paths[s.Path].Length; pushed > pushMaxM {
			if harp { // zu weit geschoben: in der passierten Gleisharfe umsetzen
				revs = append(revs, Reversal{Pos: i, RunAround: true, InPlace: true})
				pushing, pushed, harp = false, 0, false
				continue
			}
			return nil, fmt.Errorf("Schiebefahrt länger als %.0f km – so weit schiebt keine Lok; setze unterwegs in einem Bahnhof um", pushMaxM/1000)
		}
	}
	return revs, nil
}

// EndPushing: Läuft der Zug am Ende des Zuglaufs geschoben (Lok hinten)?
func (t Train) EndPushing(revs []Reversal) bool {
	pushing := t.PushStart && !t.CabBothEnds()
	for _, r := range revs {
		pushing = r.PushAfter
	}
	return pushing
}

// pushedSteps: je Schritt, ob der Zug dort geschoben fährt (für die Geschwindigkeit).
func (t Train) pushedSteps(n int, revs []Reversal) []bool {
	out := make([]bool, n)
	pushing := t.PushStart && !t.CabBothEnds()
	k := 0
	for i := range out {
		for k < len(revs) && revs[k].Pos <= i {
			pushing = revs[k].PushAfter
			k++
		}
		out[i] = pushing
	}
	return out
}
