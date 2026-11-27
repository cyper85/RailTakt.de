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
	if g.ZoneOf(node) != nil && (ahead == nil || !ahead()) {
		return Reversal{RunAround: true}, nil // im Bahnhof umsetzen
	}
	return Reversal{PushAfter: true}, nil // Kopf machen: ab hier geschoben
}

// turns: Richtungswechsel, Umsetzen und Schiebeabschnitte eines Zuglaufs.
func (t Train) turns(g *network.Graph, r network.Route) ([]Reversal, error) {
	var revs []Reversal
	pushing, pushed := t.PushStart && !t.CabBothEnds(), 0.0
	for i, s := range r.Steps {
		if i > 0 && isTurn(r.Steps[i-1], s) {
			rest := r.Steps[i:]
			rev, err := t.Turn(g, g.Exit(r.Steps[i-1]), pushing, func() bool { return canPushAhead(g, rest) })
			if err != nil {
				return nil, err
			}
			rev.Pos = i
			revs = append(revs, rev)
			pushing, pushed = rev.PushAfter, 0
		}
		if !pushing {
			continue
		}
		if !pushable(g, s) {
			// Auf die Strecke nur gezogen: im Bahnhofsbereich davor setzt die Lok um.
			if g.ZoneOf(g.Entry(s)) == nil {
				where := g.Paths[s.Path].Name
				if st := g.StopAt(g.Entry(s)); st != nil {
					where = st.Name
				}
				if where == "" {
					where = "der Strecke"
				}
				return nil, fmt.Errorf("Schiebefahrt bei %s: Geschoben darf der Zug nur auf Nebengleisen und in Bahnhöfen fahren – "+
					"plane davor eine Wende in einem Bahnhof ein (dort setzt die Lok um) oder nimm einen Steuerwagen", where)
			}
			revs = append(revs, Reversal{Pos: i, RunAround: true, InPlace: true})
			pushing, pushed = false, 0
			continue
		}
		if pushed += g.Paths[s.Path].Length; pushed > pushMaxM {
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
