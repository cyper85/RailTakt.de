package network

import (
	"errors"
	"fmt"
	"slices"
)

// WithHalts liefert Plan und Zuglauf mit anderen Halten auf demselben Fahrweg (Bearbeiten eines
// gespeicherten Zuglaufs). halts sind Positionen in r; Start und Ziel kommen immer dazu, Halte
// mit „beliebigem Gleis“ behalten diese Wahl.
//
// Der Weg durch Bahnhofsbereiche wird wie nach einem Neuimport aus dem Plan neu bestimmt – mit
// Halt führt er zum gewählten Gleis, ohne Halt den kürzesten Weg zur selben Ausfahrt. Je
// Durchfahrt durch einen Bereich ist nur ein Halt möglich; das prüfen wir am Ergebnis.
func (g *Graph) WithHalts(r Route, halts []int) (Plan, Route, error) {
	if len(r.Steps) == 0 {
		return Plan{}, Route{}, errors.New("Zuglauf ist leer")
	}
	set := map[int]bool{0: true, len(r.Steps): true}
	for _, h := range halts {
		if h < 0 || h > len(r.Steps) {
			return Plan{}, Route{}, fmt.Errorf("Halt an ungültiger Position %d", h)
		}
		if g.StopAt(g.NodeAt(r, h)) == nil {
			return Plan{}, Route{}, fmt.Errorf("an Position %d gibt es keine Halteposition", h)
		}
		set[h] = true
	}
	edited := Route{Steps: r.Steps}
	for h := range set {
		edited.Halts = append(edited.Halts, h)
	}
	slices.Sort(edited.Halts)
	for _, h := range r.AnyTrack {
		if set[h] {
			edited.AnyTrack = append(edited.AnyTrack, h)
		}
	}
	edited.AnyPass = r.AnyPass // wird zur Durchfahrt mit Halt, gilt es dort nicht mehr (PlanFor)

	plan, err := g.PlanFor(edited)
	if err != nil {
		return Plan{}, Route{}, err
	}
	got, err := g.Resolve(plan)
	if err != nil {
		return Plan{}, Route{}, fmt.Errorf("Zuglauf lässt sich so nicht nachbauen: %w", err)
	}
	if want, have := g.haltNames(edited), g.haltNames(got); !slices.Equal(want, have) {
		return Plan{}, Route{}, fmt.Errorf("in einem Bahnhofsbereich ist je Durchfahrt nur ein Halt möglich "+
			"(gewünscht: %d Halte, möglich: %d)", len(want), len(have))
	}
	plan.Length = g.Length(got)
	return plan, got, nil
}

func (g *Graph) haltNames(r Route) []string {
	out := make([]string, len(r.Halts))
	for i, h := range r.Halts {
		if s := g.StopAt(g.NodeAt(r, h)); s != nil {
			out[i] = s.Name
		}
	}
	return out
}
