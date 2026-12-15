package main

// Gleiswechsel bei Konflikten (Dez. 2026): An Halten und Durchfahrten in Bahnhofsbereichen darf der
// Betrieb auf ein anderes Gleis ausweichen (network.SwitchPositions) – gleiche Einfahrt, gleiche
// Ausfahrt, keine zusätzliche Wende.
//   - „Gleis egal“: jeder Gewinn zählt (bei Gleichstand das geplante Gleis).
//   - Festes Gleis bzw. fester Weg: nur, wenn das andere Gleis mindestens fixedSwitchGain früher ankommt;
//     an Halten kostet das Ansehen (Abzug „Gleiswechsel“ auf die Zufriedenheit, game.TrackChangeMalus).

import "trainsimulator/internal/network"

const (
	fixedSwitchGain = 120.0 // Spielsekunden Gewinn, ab dem ein festes Gleis wechselt
	freeSwitchGain  = 0.5   // „Gleis egal“: jeder Gewinn
)

// switchOpts: Rahmen der Gleiswahl.
type switchOpts struct {
	skip       func(sp network.SwitchPos) bool                // Stelle nicht wechseln (Umlauf: Ziel)
	bonus      func(sp network.SwitchPos, node int64) float64 // Vorteil einer Variante (Spielsekunden)
	freeAlways bool                                           // „Gleis egal“ auch ohne Wartezeit probieren
}

// pickTracks geht die Wechselstellen vom Ziel her durch (die früheren Positionen bleiben dabei gültig)
// und nimmt je Stelle die beste Variante. try bucht eine Variante: Ergebnis, Wert (Wartezeit +
// Fahrzeit, kleiner ist besser) und Wartezeit wegen Konflikten. Feste Stellen werden nur probiert,
// wenn der Zug mindestens fixedSwitchGain wartet; ohne freeAlways freie Stellen nur bei Wartezeit.
func pickTracks[T any](g *network.Graph, r network.Route, o switchOpts,
	try func(network.Route) (T, float64, float64, error)) (network.Route, T, error) {
	cur, score, wait, err := try(r)
	for _, sp := range g.SwitchPositions(r) {
		if o.skip != nil && o.skip(sp) {
			continue
		}
		if err == nil && (sp.Fixed && wait < fixedSwitchGain || !sp.Fixed && !o.freeAlways && wait < freeSwitchGain) {
			continue
		}
		vs := g.SwitchVariants(r, sp)
		if len(vs) < 2 {
			continue
		}
		bonus := func(node int64) float64 {
			if o.bonus == nil {
				return 0
			}
			return o.bonus(sp, node)
		}
		need := freeSwitchGain
		if sp.Fixed {
			need = fixedSwitchGain
		}
		base := score - bonus(vs[0].Node)
		found := false
		var best T
		var bestRoute network.Route
		bestScore, bestRaw, bestWait := 0.0, 0.0, 0.0
		for _, tv := range vs[1:] {
			t, s, w, e := try(tv.Route)
			if e != nil {
				continue
			}
			if v := s - bonus(tv.Node); !found || v < bestScore-0.5 {
				found, best, bestRoute, bestScore, bestRaw, bestWait = true, t, tv.Route, v, s, w
			}
		}
		if found && (err != nil || bestScore < base-need) {
			r, cur, score, wait, err = bestRoute, best, bestRaw, bestWait, nil
		}
	}
	return r, cur, err
}
