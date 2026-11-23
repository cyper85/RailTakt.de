package network

import (
	"errors"
	"fmt"
)

// Pläne im alten Format (Version 0, vor den Bahnhofsbereichen) enthalten jede
// Weichenentscheidung einzeln und die Halte mit "nach wie vielen Entscheidungen".
// ResolveLegacy baut daraus den Zuglauf nach; der Aufrufer erzeugt danach mit
// PlanFor einen Plan im aktuellen Format.

// legacyHalt ist ein Halt im alten Format. Das eingebettete HaltRef "vererbt" seine
// Felder – auch beim JSON-Dekodieren landen sie direkt in HaltRef.
type legacyHalt struct {
	HaltRef
	AfterDecisions int `json:"after_decisions"`
}

// IsLegacy: Plan im alten Format?
func (p Plan) IsLegacy() bool { return p.Version == 0 && len(p.LegacyHalts) > 0 }

func (g *Graph) ResolveLegacy(plan Plan) (Route, error) {
	if len(plan.LegacyHalts) < 2 || plan.Start == nil {
		return Route{}, errors.New("alter Plan ohne Start und Ziel")
	}
	haltNodes := make([]int64, len(plan.LegacyHalts))
	for i, h := range plan.LegacyHalts {
		node, ok := g.findStop(h.HaltRef)
		if !ok {
			return Route{}, fmt.Errorf("Halt %q nicht mehr gefunden", h.Name)
		}
		haltNodes[i] = node
	}

	first, ok := g.matchStep(g.Departures(haltNodes[0]), *plan.Start)
	if !ok {
		return Route{}, errors.New("Abfahrtsrichtung am Start nicht mehr gefunden")
	}
	route := Route{Steps: []Step{first}, Halts: []int{0}}
	dec := plan.LegacyDecisions
	hi, di := 1, 0

	for guard := 0; guard < 100000; guard++ {
		cur := route.Steps[len(route.Steps)-1]
		node := g.Exit(cur)
		if plan.LegacyHalts[hi].AfterDecisions == di && haltNodes[hi] == node {
			route.Halts = append(route.Halts, len(route.Steps))
			if hi++; hi == len(plan.LegacyHalts) {
				return route, nil
			}
		}
		options := g.Continuations(cur)
		atDecision := di < len(dec) && dec[di].Node != nil && g.nodeMatches(*dec[di].Node, node)
		var next Step
		switch {
		case atDecision && dec[di].Kind == "reverse":
			next = Step{Path: cur.Path, Dir: -cur.Dir}
			di++
		case atDecision:
			if next, ok = g.matchStep(options, *dec[di].Next); !ok {
				return Route{}, fmt.Errorf("gewähltes Gleis an Weiche %d nicht mehr vorhanden", node)
			}
			di++
		case len(options) == 1:
			next = options[0]
		default:
			return Route{}, fmt.Errorf("an Knoten %d fehlt eine Entscheidung", node)
		}
		route.Steps = append(route.Steps, next)
	}
	return Route{}, errors.New("alter Zuglauf lässt sich nicht nachbauen")
}
