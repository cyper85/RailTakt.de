package main

// Gleiswechsel bei Konflikten (Dez. 2026): An Halten und Durchfahrten in Bahnhofsbereichen darf der
// Betrieb auf ein anderes Gleis ausweichen (network.SwitchPositions) – gleiche Einfahrt, gleiche
// Ausfahrt, keine zusätzliche Wende.
//   - „Gleis egal“: jeder Gewinn zählt (bei Gleichstand das geplante Gleis).
//   - Festes Gleis bzw. fester Weg: nur, wenn das andere Gleis mindestens fixedSwitchGain früher ankommt;
//     an Halten kostet das Ansehen (Abzug „Gleiswechsel“ auf die Zufriedenheit, game.TrackChangeMalus).
//   - Probiert wird eine Stelle nur, wenn ein Konflikt, wegen dem der Zug wartet, in ihrem Bereich liegt
//     (bis switchConflictMargin davor oder dahinter). Ein anderes Gleis weit weg vom Wartepunkt hilft
//     kaum; vorher wurde bei einem 1 267 Abschnitte langen Fernzug jede der 77 Stellen gebucht (71 s).

import "trainsimulator/internal/network"

const (
	fixedSwitchGain      = 120.0 // Spielsekunden Gewinn, ab dem ein festes Gleis wechselt
	freeSwitchGain       = 0.5   // „Gleis egal“: jeder Gewinn
	switchConflictMargin = 150.0 // m: so weit vor bzw. hinter dem geänderten Weg zählt ein Konflikt
)

// conflictPositioned: Ergebnis einer Buchung, das sagt, wo der Zug auf andere wartet (m ab Start,
// game.Booking.Conflicts). Ohne diese Angabe probiert pickTracks jede Stelle.
type conflictPositioned interface{ ConflictPositions() []float64 }

// changedRange: Bereich des Wegs r (m ab Start), in dem sich der Weg v von ihm unterscheidet.
func changedRange(g *network.Graph, r, v network.Route) (from, to float64) {
	p := 0
	for p < len(r.Steps) && p < len(v.Steps) && r.Steps[p] == v.Steps[p] {
		p++
	}
	s := 0
	for s < len(r.Steps)-p && s < len(v.Steps)-p && r.Steps[len(r.Steps)-1-s] == v.Steps[len(v.Steps)-1-s] {
		s++
	}
	d := 0.0
	for i, st := range r.Steps[:len(r.Steps)-s] {
		if i == p {
			from = d
		}
		d += g.Paths[st.Path].Length
	}
	if p >= len(r.Steps)-s {
		from = d
	}
	return from, d
}

// nearConflict: Liegt ein Konflikt im Bereich, den eine der Varianten ändert?
func nearConflict(g *network.Graph, r network.Route, vs []network.TrackVariant, conflicts []float64) bool {
	for _, tv := range vs[1:] {
		from, to := changedRange(g, r, tv.Route)
		for _, c := range conflicts {
			if c >= from-switchConflictMargin && c <= to+switchConflictMargin {
				return true
			}
		}
	}
	return false
}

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
		// Nur wo der Zug wartet – außer bei freeAlways (dort zählt auch ein Gewinn ohne Wartezeit, etwa
		// der kürzere Weg oder der Wunschbahnsteig am Ziel).
		if c, ok := any(cur).(conflictPositioned); ok && err == nil && !o.freeAlways &&
			!nearConflict(g, r, vs, c.ConflictPositions()) {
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
