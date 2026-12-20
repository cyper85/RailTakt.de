package main

import (
	"context"
	"encoding/json"
	"fmt"
	"log"
	"math"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/jackc/pgx/v5"

	"trainsimulator/internal/game"
	"trainsimulator/internal/msg"
	"trainsimulator/internal/network"
	"trainsimulator/internal/store"
)

// Betrieb zur Laufzeit: Störungen auslösen, liegengebliebene Züge abschleppen und die übrigen
// Fahrten neu planen, wenn ein Zug unerwartet länger einen Abschnitt belegt (oder früher frei gibt).
// Läuft im Takt des Fahrgastmodells; Buchungen sind dabei gesperrt (bookMu).

// breakdownWait: so lange (Spielsekunden) steht ein liegengebliebener Zug höchstens – danach
// wird er abgeschleppt. Für die Planung der anderen Züge gilt er so lange als im Weg.
var breakdownWait = game.BreakdownDuration.Seconds() * game.GameSpeed

// activeRun ist eine laufende Fahrt mit allem, was zur Neuplanung nötig ist.
type activeRun struct {
	run    *store.Run
	train  game.Train
	revs   []game.Reversal
	prof   game.Profile
	start  float64 // Abfahrt, absolute Spielzeit
	dirty  bool
	waited float64           // Wartezeit laut Datenbank – Änderungen zählen als Verspätung (Statistik)
	free   []game.Occupation // Belegungen ohne Wartehalte (game.ReplanCache.Free), einmal je Fahrt
}

// activeCache: Zug, Wenden und Profil je laufender Fahrt über die Takte hinweg – solange sich Fahrweg,
// Abfahrt und Wartehalte nicht ändern, ist die Fahrtberechnung dieselbe (spart je Takt eine
// Fahrtberechnung für jede laufende Fahrt).
var activeCache = struct {
	sync.Mutex
	m map[int]activeEntry
}{m: map[int]activeEntry{}}

type activeEntry struct {
	key   string
	train game.Train
	revs  []game.Reversal
	prof  game.Profile
	free  []game.Occupation
}

func activeKey(g *network.Graph, r *store.Run) string {
	return fmt.Sprint(g.Version, r.DepartedAt.UnixNano(), r.Composition, r.VehicleType, r.PushStart, etcsAllowed(r.PlayerID),
		r.Waits)
}

func loadActive(g *network.Graph, runs []*store.Run) []*activeRun {
	var out []*activeRun
	activeCache.Lock()
	defer activeCache.Unlock()
	seen := map[int]bool{}
	for _, r := range runs {
		if r.NetworkVersion != g.Version {
			continue
		}
		seen[r.ID] = true
		key := activeKey(g, r)
		if c, ok := activeCache.m[r.ID]; ok && c.key == key {
			out = append(out, &activeRun{run: r, train: c.train, revs: c.revs, prof: c.prof, free: c.free,
				start: game.GameTime(r.DepartedAt), waited: waitTotal(r.Waits)})
			continue
		}
		comp := r.Composition
		if len(comp) == 0 {
			comp = game.LegacyComposition(r.VehicleType)
		}
		train, err := game.NewTrain(comp, "")
		if err != nil {
			continue
		}
		train.ETCS = etcsAllowed(r.PlayerID)
		train.PushStart = r.PushStart
		var flip struct {
			FlipStart bool `json:"flip_start"`
		}
		_ = json.Unmarshal(r.Profile, &flip)
		train.Flipped = flip.FlipStart // Wendezug umgedreht – bleibt bei jeder Neuplanung
		revs, err := train.Check(g, r.Route)
		if err != nil {
			continue
		}
		a := &activeRun{run: r, train: train, revs: revs, start: game.GameTime(r.DepartedAt), waited: waitTotal(r.Waits)}
		a.prof = game.ComputeWithWaits(g, r.Route, train, revs, r.Waits)
		activeCache.m[r.ID] = activeEntry{key: key, train: train, revs: revs, prof: a.prof}
		out = append(out, a)
	}
	if len(runs) > 1 { // nur beim Laden aller Fahrten aufräumen (fixRun lädt eine einzelne)
		for id := range activeCache.m {
			if !seen[id] {
				delete(activeCache.m, id)
			}
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].run.ID < out[j].run.ID })
	return out
}

// rememberFree: Belegungen ohne Wartehalte einer Fahrt für spätere Takte merken.
func rememberFree(a *activeRun) {
	activeCache.Lock()
	defer activeCache.Unlock()
	if c, ok := activeCache.m[a.run.ID]; ok && c.free == nil {
		c.free = a.free
		activeCache.m[a.run.ID] = c
	}
}

func (a *activeRun) occupy(g *network.Graph) []game.Occupation {
	return game.Occupy(g, a.run.Route, a.prof, a.train.Length(), a.start, a.train.Mode() == game.ModeTram, a.run.ID)
}

// operations: ein Durchlauf (im Takt).
func (e *economy) operations(ctx context.Context) error {
	bookMu.Lock()
	defer bookMu.Unlock()
	g, err := e.cache.get(ctx)
	if err != nil {
		return err
	}
	if err := store.SettleRuns(ctx, e.pool); err != nil {
		return err
	}
	runs, err := store.ListActiveRuns(ctx, e.pool)
	if err != nil {
		return err
	}
	now := time.Now()
	replan, towed, full := false, false, false
	var kept []*store.Run
	for _, r := range runs {
		// Abschleppen: zu lange liegengeblieben
		if r.BrokenSince != nil && now.Sub(*r.BrokenSince) >= game.BreakdownDuration {
			if err := store.FailRun(ctx, e.pool, r.ID); err != nil {
				return err
			}
			log.Printf("Fahrt %d (%s): abgeschleppt", r.ID, r.VehicleName)
			towed = true
			continue
		}
		kept = append(kept, r)
	}
	active := loadActive(g, kept)
	if !e.relaxed {
		// Einmal nach dem Start: Wartehalte zurücknehmen und neu planen – räumt auf, was eine frühere
		// Neuplanung unnötig gestapelt hat (Züge, die im Kreis aufeinander warteten).
		relaxWaits(g, active, now)
		replan, e.relaxed, full = true, true, true
	}
	// Wartehalte, deren Grund weg ist (die Fahrt, auf die gewartet wird, ist angekommen, abgeschleppt
	// oder entstört; die Takttrasse ist verbraucht oder verfallen): diesen Zug neu planen – und in einer
	// Kette die, die auf ihn warten (relaxStale). Bis Dez. 2026 nahmen Abschleppen und Entstören die
	// Wartehalte aller Fahrten zurück und planten Dutzende Züge neu (3–6 s unter bookMu).
	freed := e.freed
	e.freed = nil
	for _, a := range active {
		if freed[a.run.ID] {
			a.dirty = true // entstört: fährt jetzt früher – gegen die anderen neu planen
			replan = true
		}
	}
	if open, err := store.OpenReservations(ctx, e.pool, 0); err == nil {
		running, reserved := map[int]bool{}, map[int]bool{}
		for _, a := range active {
			running[a.run.ID] = true
		}
		for _, r := range open {
			reserved[r.ID] = true
		}
		gone := func(by int) bool { return (by > 0 && (!running[by] || freed[by])) || (by < 0 && !reserved[-by]) }
		if relaxStale(g, active, now, gone) {
			replan = true
		}
	}
	for _, a := range active {
		r := a.run
		if r.BreakdownD == nil || r.BrokenSince != nil {
			continue
		}
		t := now.Sub(r.DepartedAt).Seconds() * game.GameSpeed
		if a.prof.EnterTime(*r.BreakdownD) > t {
			continue
		}
		// Störung: Der Zug bremst und bleibt stehen.
		d, v := a.prof.Position(t)
		stop := d + v*v/(2*a.train.Decel()) + 1
		r.Waits = append(r.Waits, game.Wait{D: stop, Seconds: breakdownWait})
		a.prof = game.ComputeWithWaits(g, r.Route, a.train, a.revs, r.Waits)
		a.dirty = true
		// Störung und neuer Fahrtverlauf gemeinsam: Sonst meldet der Status die Störung, während die
		// Karte den Zug nach dem alten Verlauf weiterfahren lässt – und ihn später zurückspringen.
		arrives := r.DepartedAt.Add(time.Duration(math.Ceil(a.prof.Duration/game.GameSpeed)) * time.Second)
		if err := inTx(ctx, e.pool, func(tx pgx.Tx) error {
			if err := store.MarkBroken(ctx, tx, r.ID, now, stop); err != nil {
				return err
			}
			return store.UpdateRunPlan(ctx, tx, r.ID, a.prof, r.Waits, arrives)
		}); err != nil {
			return err
		}
		if err := store.AddRouteStat(ctx, e.pool, store.RouteStat{PlayerID: r.PlayerID, RouteID: routeIDOf(r), Hour: statHour(now),
			RouteName: r.RouteName, Breakdowns: 1}); err != nil {
			return err
		}
		log.Printf("Fahrt %d (%s): Störung bei %.0f m", r.ID, r.VehicleName, stop)
		replan = true
	}
	if towed {
		// Die Strecke ist frei: Wer auf den abgeschleppten Zug wartete, ist schon oben zurückgenommen
		// (relaxStale – er fährt nicht mehr); die Neuplanung setzt Wartehalte wieder, wo noch etwas im Weg ist.
		replan = true
	}
	if replan {
		// Neu planen müssen nur die geänderten Fahrten (Störung, Wartehalt zurückgenommen) und, was sich
		// davon weiter auswirkt (replanRuns). Alle Fahrten: nach dem Start und alle fullReplanEvery.
		var seeds map[*activeRun]bool
		if !full && time.Since(e.lastFullReplan) < fullReplanEvery {
			seeds = map[*activeRun]bool{}
			for _, a := range active {
				if a.dirty {
					seeds[a] = true
				}
			}
		}
		if seeds == nil {
			e.lastFullReplan = now
		}
		e.replanAll(ctx, g, active, now, seeds)
	}
	return e.saveDirty(ctx, active)
}

// fullReplanEvery: so oft werden zur Sicherheit alle laufenden Fahrten neu geplant, nicht nur die von
// einer Änderung betroffenen.
const fullReplanEvery = 10 * time.Minute

// replanAll plant alle Fahrten gegeneinander nach, bis keine Konflikte mehr bleiben. Wartehalte
// kommen nur hinzu – was schon gefahren ist, ändert sich nicht.
// seeds: die geänderten Fahrten, von denen aus neu geplant wird (nil = alle).
func (e *economy) replanAll(ctx context.Context, g *network.Graph, active []*activeRun, now time.Time, seeds map[*activeRun]bool) {
	t0 := time.Now()
	defer func() {
		if d := time.Since(t0); d > slowPhase {
			n := "alle"
			if seeds != nil {
				n = fmt.Sprint(len(seeds), " geänderte")
			}
			log.Printf("Langsam: Neuplanung von %d Fahrten (%s) %v", len(active), n, d.Round(time.Millisecond))
		}
	}()
	if seeds != nil && len(seeds) == 0 {
		return
	}
	nowGame := game.GameTime(now)
	reserved := e.reservedFor(ctx, g, active)
	var trace replanLog
	replanTrace = trace.add
	failed, ok := replanRuns(g, active, nowGame, reserved, seeds)
	replanTrace = nil
	if !ok {
		log.Printf("Neuplanung: nach 6 Durchläufen noch nicht ganz konfliktfrei – %s", trace.summary())
	}
	e.resolveBlocked(ctx, g, active, now, failed)
}

// reservedFor: je laufender Fahrt die Belegungen der Takttrassen, gegen die sie neu geplant wird.
func (e *economy) reservedFor(ctx context.Context, g *network.Graph, active []*activeRun) map[int][]game.Occupation {
	// Reservierte Takttrassen gelten als belegt (sie wurden vorher gebucht) – außer denen der eigenen
	// Taktfahrt (weitere Zugläufe desselben Zuges).
	reservations, err := openWithProfiles(ctx, e.pool, g)
	if err != nil {
		log.Printf("Neuplanung: Takttrassen nicht geladen: %v", err)
	}
	slotOf := map[int]*slotRef{}
	if schedules, err := store.ListSchedules(ctx, e.pool, 0); err == nil {
		for _, s := range schedules {
			for _, v := range s.Vehicles {
				if v.Slot != nil {
					slotOf[v.VehicleID] = &slotRef{s.ID, *v.Slot}
				}
			}
		}
	}
	// Je Fahrt nur die Takttrassen auf Abschnitten, die sie selbst befährt – nur dort kann sie in
	// Konflikt geraten (game.book sucht Konflikte je Abschnitt). Früher bekam jede Fahrt alle
	// Takttrassen des ganzen Netzes: bei vielen Fahrten quadratisch viel Arbeit (17 s je Takt).
	type resOcc struct {
		o     game.Occupation
		sched int
		slot  int64
	}
	byRes := map[game.Resource][]resOcc{}
	for _, r := range reservations {
		for _, o := range reservationOcc(g, r) {
			byRes[o.Res] = append(byRes[o.Res], resOcc{o, r.ScheduleID, r.Slot})
		}
	}
	reserved := map[int][]game.Occupation{}
	for _, a := range active {
		if a.free == nil {
			a.free = game.Occupy(g, a.run.Route, game.ComputeWithWaits(g, a.run.Route, a.train, a.revs, nil),
				a.train.Length(), 0, a.train.Mode() == game.ModeTram, 0)
			rememberFree(a)
		}
		own := slotOf[a.run.VehicleID]
		var list []game.Occupation
		for _, res := range sortedResources(resourcesOf(a.free)) {
			for _, x := range byRes[res] {
				if own == nil || x.sched != own.sched || x.slot != own.slot {
					list = append(list, x.o)
				}
			}
		}
		reserved[a.run.ID] = list
	}
	return reserved
}

// replanTrace: Messhaken – je Fahrt, die in einem Durchlauf von replanRuns Wartezeit dazubekommt, mit
// den Wartehalten vorher und nachher. replanAll setzt ihn (unter bookMu) für die Logzeile, wenn die
// Neuplanung nicht zur Ruhe kommt; replantrace_test.go misst damit an der lokalen Datenbank.
var replanTrace func(pass int, a *activeRun, before, after []game.Wait)

// replanLog sammelt die Änderungen einer Neuplanung für die Logzeile.
type replanLog struct {
	perPass []int
	runs    map[int]*replanRunLog
	order   []int
}

type replanRunLog struct {
	name   string
	passes int
	added  float64
	by     map[int]bool
}

func (l *replanLog) add(pass int, a *activeRun, before, after []game.Wait) {
	for len(l.perPass) <= pass {
		l.perPass = append(l.perPass, 0)
	}
	l.perPass[pass]++
	if l.runs == nil {
		l.runs = map[int]*replanRunLog{}
	}
	r := l.runs[a.run.ID]
	if r == nil {
		r = &replanRunLog{name: a.run.VehicleName, by: map[int]bool{}}
		l.runs[a.run.ID] = r
		l.order = append(l.order, a.run.ID)
	}
	r.passes++
	had := map[int]bool{}
	for _, w := range before {
		r.added -= w.Seconds
		had[w.By] = true
	}
	for _, w := range after {
		r.added += w.Seconds
		if !had[w.By] {
			r.by[w.By] = true
		}
	}
}

// summary: Änderungen je Durchlauf und die Fahrten, die sich in jedem Durchlauf änderten – mit
// Zuwachs an Wartezeit und auf wen sie neu warten (negativ: Takttrasse; „später“: nach ihr gebucht,
// also liegengeblieben oder schon im Abschnitt).
func (l *replanLog) summary() string {
	var b strings.Builder
	b.WriteString("je Durchlauf geändert ")
	for i, n := range l.perPass {
		if i > 0 {
			b.WriteByte('/')
		}
		fmt.Fprint(&b, n)
	}
	shown := 0
	for _, id := range l.order {
		r := l.runs[id]
		if r.passes < len(l.perPass) {
			continue
		}
		if shown == 8 {
			b.WriteString("; …")
			break
		}
		by := make([]int, 0, len(r.by))
		for x := range r.by {
			by = append(by, x)
		}
		sort.Ints(by)
		parts := make([]string, len(by))
		for i, x := range by {
			parts[i] = fmt.Sprint(x)
			if x > id {
				parts[i] += " später"
			}
		}
		sep := "; dauernd: "
		if shown > 0 {
			sep = "; "
		}
		fmt.Fprintf(&b, "%sFahrt %d (%s) +%.0f s, wartet neu auf %s", sep, id, r.name, r.added, strings.Join(parts, ", "))
		shown++
	}
	return b.String()
}

// replanRuns plant die laufenden Fahrten (nach Buchung sortiert) gegeneinander und gegen die
// Takttrassen (reserved je Fahrt) nach. Ergebnis: Fahrten ohne Lösung (Blockade) und ob die
// Neuplanung zur Ruhe kam. Ohne Datenbank – testbar.
// seeds: Fahrten, die sich schon geändert haben – geplant werden sie und alle, die Abschnitte mit ihnen
// teilen; ändert sich dabei eine, im nächsten Durchlauf ihre Nachbarn. nil = alle Fahrten.
func replanRuns(g *network.Graph, active []*activeRun, nowGame float64, reserved map[int][]game.Occupation, seeds map[*activeRun]bool) (failed []*activeRun, ok bool) {
	occ := make(map[int][]game.Occupation, len(active))
	for _, a := range active {
		occ[a.run.ID] = a.occupy(g)
	}
	// Abschnitte je Fahrt (hängen nur am Fahrweg, nicht an den Wartehalten) und die Fahrten, die
	// mindestens einen Abschnitt mit ihr teilen: Nur deren Belegungen auf diesen Abschnitten können
	// Konflikte sein. Reihenfolge wie in active.
	uses := make(map[*activeRun]map[game.Resource]bool, len(active))
	runsOn := map[game.Resource][]*activeRun{}
	for _, a := range active {
		uses[a] = resourcesOf(occ[a.run.ID])
		for res := range uses[a] {
			runsOn[res] = append(runsOn[res], a)
		}
	}
	neighbors := make(map[*activeRun][]*activeRun, len(active))
	for _, a := range active {
		near := map[*activeRun]bool{}
		for res := range uses[a] {
			for _, b := range runsOn[res] {
				if b != a {
					near[b] = true
				}
			}
		}
		for _, b := range active {
			if near[b] {
				neighbors[a] = append(neighbors[a], b)
			}
		}
	}
	changes := map[*activeRun]int{} // in wie vielen Durchläufen sich eine Fahrt verändert hat
	// todo: in diesem Durchlauf zu planen (nil = alle)
	var todo map[*activeRun]bool
	if seeds != nil {
		todo = map[*activeRun]bool{}
		for a := range seeds {
			todo[a] = true
			for _, b := range neighbors[a] {
				todo[b] = true
			}
		}
	}
	const passes = 6
	for pass := 0; pass < passes; pass++ {
		changed := false
		failed = nil
		next := map[*activeRun]bool{}
		for _, a := range active {
			if todo != nil && !todo[a] {
				continue
			}
			res := passableReservations(occ[a.run.ID], reserved[a.run.ID], nowGame)
			others := res
			for _, b := range neighbors[a] {
				all := precedes(b, a, occ, nowGame)
				for _, o := range occ[b.run.ID] {
					if uses[a][o.Res] && (all || o.From <= nowGame) {
						others = append(others, o)
					}
				}
			}
			cache := &game.ReplanCache{Cur: &a.prof, Free: a.free}
			b, added, err := game.ReplanCached(g, a.run.Route, a.train, a.revs, a.run.Waits, a.start, nowGame, others, a.run.ID, cache)
			if err != nil {
				// Notfall: Ein Zug, der schon unterwegs ist, geht vor reservierten Takttrassen
				b, added, err = game.ReplanCached(g, a.run.Route, a.train, a.revs, a.run.Waits, a.start, nowGame,
					others[len(res):], a.run.ID, cache)
			}
			a.free = cache.Free
			if err != nil && a.run.BrokenSince == nil {
				failed = append(failed, a) // auch gegen die laufenden Züge keine Lösung: Blockade
			}
			if err != nil || !added {
				continue
			}
			if replanTrace != nil {
				replanTrace(pass, a, a.run.Waits, b.Waits)
			}
			a.run.Waits, a.prof, a.dirty = b.Waits, b.Profile, true
			occ[a.run.ID] = b.Occupied
			changed = true
			for _, n := range neighbors[a] {
				next[n] = true
			}
			if a.run.BrokenSince == nil {
				changes[a]++
			}
		}
		if !changed {
			return failed, true
		}
		if todo != nil {
			todo = next
		}
	}
	// Nicht zur Ruhe gekommen: Züge, die sich in jedem Durchlauf verändert haben, schieben sich
	// gegenseitig Wartezeit zu (z. B. einer wartet im eingleisigen Abschnitt, den der andere braucht).
	for _, a := range active {
		if changes[a] == passes {
			failed = append(failed, a)
		}
	}
	return failed, false
}

// precedes: Hat Fahrt b Vorrang vor a – richtet sich a nach allen Belegungen von b statt nur nach
// denen, die schon begonnen haben (dort steht b und kann nicht mehr weichen)? Entschieden je Zugpaar,
// für beide Seiten gleich:
//   - Ein liegengebliebener Zug geht immer vor.
//   - Steht nur einer schon in einem Abschnitt, den der andere noch braucht, geht er vor – auf allen
//     gemeinsamen Abschnitten. Sonst wartete der Gegenzug auf ihn, während er seinerseits weiter vorn
//     dem früher gebuchten Gegenzug Vorrang ließe: Beide schöben sich in jedem Durchlauf Wartezeit zu
//     (eingleisige Strecke, gemessen mit TestReplanTrace).
//   - Sonst (keiner steht im Weg des anderen, oder beide – dann ist es festgefahren und wird als
//     Blockade erkannt) geht der früher gebuchte vor.
func precedes(b, a *activeRun, occ map[int][]game.Occupation, nowGame float64) bool {
	if b.run.BrokenSince != nil {
		return true
	}
	if a.run.BrokenSince != nil {
		return false
	}
	bHolds := holds(occ[b.run.ID], occ[a.run.ID], nowGame)
	aHolds := holds(occ[a.run.ID], occ[b.run.ID], nowGame)
	if bHolds != aHolds {
		return bHolds
	}
	return b.run.ID < a.run.ID
}

// holds: Belegt x schon (begonnen, nicht beendet) einen Abschnitt, den y noch braucht? Blöcke, die
// sich beide in gleicher Richtung teilen dürfen (game.Shareable), zählen nicht – sonst stünden sich zwei
// Straßenbahnen, die auf Sicht hintereinander fahren, gegenseitig im Weg.
func holds(x, y []game.Occupation, nowGame float64) bool {
	var now map[game.Resource][]game.Occupation
	for _, o := range x {
		if o.From <= nowGame && o.To > nowGame {
			if now == nil {
				now = map[game.Resource][]game.Occupation{}
			}
			now[o.Res] = append(now[o.Res], o)
		}
	}
	if now == nil {
		return false
	}
	for _, q := range y {
		if q.To <= nowGame {
			continue
		}
		for _, o := range now[q.Res] {
			if !game.Shareable(o, q) {
				return true
			}
		}
	}
	return false
}

// resourcesOf: die Abschnitte (Blöcke, Unterblöcke, Konfliktpunkte) einer Belegung.
func resourcesOf(occ []game.Occupation) map[game.Resource]bool {
	out := make(map[game.Resource]bool, len(occ))
	for _, o := range occ {
		out[o.Res] = true
	}
	return out
}

// sortedResources: feste Reihenfolge (reproduzierbare Neuplanung).
func sortedResources(set map[game.Resource]bool) []game.Resource {
	out := make([]game.Resource, 0, len(set))
	for r := range set {
		out = append(out, r)
	}
	sort.Slice(out, func(i, j int) bool {
		a, b := out[i], out[j]
		if a.Block != b.Block {
			return a.Block < b.Block
		}
		if a.Sub != b.Sub {
			return a.Sub < b.Sub
		}
		return a.Node < b.Node
	})
	return out
}

// passableReservations: die Takttrassen, auf die ein laufender Zug Rücksicht nehmen muss. Ohne die, die
// einen Abschnitt brauchen, in dem der Zug gerade steht oder fährt, während er noch darin ist: Deren Zug
// kommt erst hinter ihm hindurch. Würde der laufende Zug für sie warten, stünde er im Weg des Zuges, dem
// er Platz machen soll – der kommt nicht los, bis seine Trasse verfällt, und im dichten Takt wartet der
// erste dann auf die nächste Trasse und so fort (Lobeda-Ost im 2-min-Takt: 15 min Stillstand).
func passableReservations(own, reserved []game.Occupation, now float64) []game.Occupation {
	held := map[game.Resource]float64{} // Abschnitt, in dem der Zug jetzt ist → bis wann
	for _, o := range own {
		if o.From <= now && now < o.To {
			held[o.Res] = math.Max(held[o.Res], o.To)
		}
	}
	if len(held) == 0 || len(reserved) == 0 {
		return append([]game.Occupation(nil), reserved...)
	}
	behind := map[int]bool{} // Reservierungen (RunID < 0), die durch den Abschnitt des Zuges müssen
	for _, o := range reserved {
		if until, ok := held[o.Res]; ok && o.RunID < 0 && o.From < until {
			behind[o.RunID] = true
		}
	}
	out := make([]game.Occupation, 0, len(reserved))
	for _, o := range reserved {
		if !behind[o.RunID] {
			out = append(out, o)
		}
	}
	return out
}

// withoutReservationsBehindStart: wie passableReservations für einen Zug, der jetzt (now) am Start
// seines Zuglaufs steht und abfahren soll – Takttrassen, die durch sein Startgleis müssen, kommen erst
// nach ihm und halten seine Abfahrt nicht auf. Laufende Fahrten (RunID > 0) bleiben.
func withoutReservationsBehindStart(g *network.Graph, rt network.Route, train game.Train, booked []game.Occupation, now float64) []game.Occupation {
	revs, err := train.Check(g, rt)
	if err != nil {
		return booked
	}
	prof := game.Compute(g, rt, train, revs)
	var standing []game.Occupation // die Abschnitte, in denen er beim Start steht
	for _, o := range game.Occupy(g, rt, prof, train.Length(), now, train.Mode() == game.ModeTram, 0) {
		if o.From <= now {
			o.From = now - 1 // „steht schon drin“
			standing = append(standing, o)
		}
	}
	return passableReservations(standing, booked, now)
}

func (e *economy) saveDirty(ctx context.Context, active []*activeRun) error {
	for _, a := range active {
		if !a.dirty {
			continue
		}
		arrives := a.run.DepartedAt.Add(time.Duration(math.Ceil(a.prof.Duration/game.GameSpeed)) * time.Second)
		if err := store.UpdateRunPlan(ctx, e.pool, a.run.ID, a.prof, a.run.Waits, arrives); err != nil {
			return err
		}
		if delta := waitTotal(a.run.Waits) - a.waited; math.Abs(delta) > 0.5 {
			if err := store.AddRouteStat(ctx, e.pool, store.RouteStat{PlayerID: a.run.PlayerID, RouteID: routeIDOf(a.run),
				Hour: statHour(time.Now()), RouteName: a.run.RouteName, DelayS: delta}); err != nil {
				return err
			}
			a.waited += delta
		}
	}
	return nil
}

// fixRun entstört einen liegengebliebenen Zug: Er fährt sofort weiter (Störungshalt endet jetzt).
// Der nächste Betriebstakt plant ihn gegen die anderen nach (er wartet, falls inzwischen andere in
// seinem Weg gebucht sind) und nimmt die Wartehalte derer zurück, die auf ihn warteten (e.freed).
// Der Aufrufer hält bookMu.
func (e *economy) fixRun(ctx context.Context, db store.Querier, g *network.Graph, run *store.Run) error {
	active := loadActive(g, []*store.Run{run})
	if len(active) == 0 || run.BrokenSince == nil || run.BrokenAtD == nil {
		return store.MarkFixed(ctx, db, run.ID)
	}
	a, now := active[0], time.Now()
	elapsed := now.Sub(*run.BrokenSince).Seconds() * game.GameSpeed
	for i := range run.Waits {
		if run.Waits[i].D == *run.BrokenAtD && run.Waits[i].Seconds >= breakdownWait {
			run.Waits[i].Seconds = math.Max(1, run.Waits[i].Seconds-breakdownWait+elapsed)
			break
		}
	}
	a.prof = game.ComputeWithWaits(g, run.Route, a.train, a.revs, run.Waits)
	if err := store.MarkFixed(ctx, db, run.ID); err != nil {
		return err
	}
	arrives := run.DepartedAt.Add(time.Duration(math.Ceil(a.prof.Duration/game.GameSpeed)) * time.Second)
	if err := store.UpdateRunPlan(ctx, db, run.ID, a.prof, run.Waits, arrives); err != nil {
		return err
	}
	if e.freed == nil {
		e.freed = map[int]bool{}
	}
	e.freed[run.ID] = true
	return nil
}

// relaxWaits nimmt Wartehalte zurück, die noch vor dem Zug liegen oder gerade laufen – nach dem
// Abschleppen oder Entstören eines Zuges ist ihr Grund oft weg. Was schon gefahren ist, bleibt;
// eine laufende Wartezeit endet jetzt. Liegengebliebene Züge bleiben unberührt. Danach muss
// replanAll laufen: Sie setzt Wartehalte wieder, wo noch ein Konflikt besteht.
func relaxWaits(g *network.Graph, active []*activeRun, now time.Time) {
	nowGame := game.GameTime(now)
	for _, a := range active {
		r := a.run
		if r.BrokenSince != nil || len(r.Waits) == 0 {
			continue
		}
		t := nowGame - a.start
		var keep []game.Wait
		changed := false
		stacked := map[int]float64{} // mehrere Wartehalte an derselben Stelle laufen nacheinander ab
		for _, w := range r.Waits {
			// Ankunft am Wartehalt aus dem Profil (dort auf die Zellgrenze gerundet)
			arr, found := 0.0, false
			for i, pw := range a.prof.Waits {
				if math.Abs(pw.D-w.D) <= 15 {
					arr, found = pw.Arr+stacked[i], true
					stacked[i] += w.Seconds
					break
				}
			}
			switch {
			case !found || arr+w.Seconds <= t: // schon vorbei
				keep = append(keep, w)
			case arr > t: // noch nicht erreicht: weglassen
				changed = true
			default: // läuft gerade: endet jetzt
				keep = append(keep, game.Wait{D: w.D, Seconds: math.Max(1, t-arr), By: w.By})
				changed = true
			}
		}
		if !changed {
			continue
		}
		r.Waits = keep
		a.prof = game.ComputeWithWaits(g, r.Route, a.train, a.revs, r.Waits)
		a.dirty = true
	}
}

// relaxAndReplan: alle laufenden Fahrten neu planen (Wartezeiten zurücknehmen, Konflikte neu lösen).
func (e *economy) relaxAndReplan(ctx context.Context) error {
	bookMu.Lock()
	defer bookMu.Unlock()
	g, err := e.cache.get(ctx)
	if err != nil {
		return err
	}
	runs, err := store.ListActiveRuns(ctx, e.pool)
	if err != nil {
		return err
	}
	now := time.Now()
	active := loadActive(g, runs)
	relaxWaits(g, active, now)
	e.replanAll(ctx, g, active, now, nil)
	return e.saveDirty(ctx, active)
}

func waitTotal(ws []game.Wait) float64 {
	s := 0.0
	for _, w := range ws {
		s += w.Seconds
	}
	return s
}

func routeIDOf(r *store.Run) int {
	if r.RouteID == nil {
		return 0
	}
	return *r.RouteID
}

// resolveBlocked: Fand die Neuplanung für Züge keine Lösung (sie blockieren sich gegenseitig, z. B.
// Kopf an Kopf auf eingleisiger Strecke), wird der später gebuchte abgeschleppt – unbeschädigt an
// seine Basis – und der Rest neu geplant. So fährt kein Zug ungeplant in einen belegten Abschnitt.
func (e *economy) resolveBlocked(ctx context.Context, g *network.Graph, active []*activeRun, now time.Time, failed []*activeRun) {
	victim := blockadeVictim(failed)
	if victim == nil {
		return
	}
	if err := store.StopRun(ctx, e.pool, victim.run.ID); err != nil {
		log.Printf("Blockade: Fahrt %d nicht abgeschleppt: %v", victim.run.ID, err)
		return
	}
	log.Printf("Fahrt %d (%s): Blockade – abgeschleppt", victim.run.ID, victim.run.VehicleName)
	if sid, _, _ := store.ScheduleOf(ctx, e.pool, victim.run.VehicleID); sid != 0 {
		_ = store.LogSchedule(ctx, e.pool, sid, msg.New("slog.deadlock",
			"name", victim.run.VehicleName, "route", victim.run.RouteName), false)
	}
	// Neu planen: die festgefahrenen und alle, die Abschnitte mit dem abgeschleppten Zug teilten
	gone := resourcesOf(victim.occupy(g))
	var rest []*activeRun
	seeds := map[*activeRun]bool{}
	for _, a := range failed {
		if a != victim {
			seeds[a] = true
		}
	}
	for _, a := range active {
		if a == victim {
			continue
		}
		rest = append(rest, a)
		for _, o := range a.free {
			if gone[o.Res] {
				seeds[a] = true
				break
			}
		}
	}
	e.replanAll(ctx, g, rest, now, seeds) // bis keine Blockade mehr bleibt (je Runde ein Zug weniger)
}

// blockadeWait: Erst wenn ein beteiligter Zug schon so viel Wartezeit gesammelt hat (Spielsekunden),
// gilt eine Neuplanung ohne Lösung als Blockade. Sonst kann es auch ein dichter Takt sein, in dem sich
// Wartezeiten nur langsam weiterreichen – dann versucht es die nächste Neuplanung wieder.
const blockadeWait = 2 * 3600.0

// blockadeVictim: der am längsten festhängende der beteiligten Züge – nur bei echter Blockade (über
// blockadeWait gewartet; nil = keine). Bei Gleichstand der später gebuchte.
func blockadeVictim(involved []*activeRun) *activeRun {
	var victim *activeRun
	worst := blockadeWait
	for _, a := range involved {
		w := waitTotal(a.run.Waits)
		if w > worst || (w == worst && victim != nil && a.run.ID > victim.run.ID) {
			victim, worst = a, w
		}
	}
	return victim
}

// relaxStale nimmt die Wartehalte der Fahrten zurück, deren Grund weg ist (gone) – und in einer Kette
// auch die Wartehalte auf diese Fahrten: Fällt bei einem Zug eine Wartezeit weg, fährt er früher; wer
// auf ihn wartete, wartete sonst auf seine alte, spätere Planung (z. B. ein Zug steht in Arnstadt vor
// dem eingleisigen Abschnitt, obwohl der Gegenzug längst durch ist). Die anschließende Neuplanung setzt
// nur die Wartehalte neu, die noch nötig sind. Liefert, ob etwas zurückgenommen wurde.
func relaxStale(g *network.Graph, active []*activeRun, now time.Time, gone func(by int) bool) bool {
	nowGame := game.GameTime(now)
	relaxed := map[int]bool{}
	reason := func(by int) bool { return relaxed[by] || gone(by) }
	for {
		changed := false
		for _, a := range active {
			if relaxed[a.run.ID] || a.run.BrokenSince != nil || !staleWaitPending(a, nowGame, reason) {
				continue
			}
			relaxWaits(g, []*activeRun{a}, now)
			relaxed[a.run.ID], changed = true, true
		}
		if !changed {
			return len(relaxed) > 0
		}
	}
}

// staleWaitPending: Hat die Fahrt einen Wartehalt, der noch nicht abgewartet ist, dessen Grund aber
// weg ist (gone)? Mehrere Wartehalte an derselben Stelle laufen nacheinander ab (wie in relaxWaits).
func staleWaitPending(a *activeRun, nowGame float64, gone func(by int) bool) bool {
	t := nowGame - a.start
	stacked := map[int]float64{}
	for _, w := range a.run.Waits {
		arr, found := 0.0, false
		for i, pw := range a.prof.Waits {
			if math.Abs(pw.D-w.D) <= 15 {
				arr, found = pw.Arr+stacked[i], true
				stacked[i] += w.Seconds
				break
			}
		}
		if found && w.By != 0 && gone(w.By) && arr+w.Seconds > t {
			return true
		}
	}
	return false
}
