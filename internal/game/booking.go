package game

import (
	"math"
	"slices"
	"sort"
	"trainsimulator/internal/msg"

	"trainsimulator/internal/network"
)

// Trassenbuchung: Beim Losschicken wird geprüft, welche Blöcke und Konfliktpunkte (Weichen,
// Kreuzungen) der Zug wann belegt – vom Erreichen durch die Zugspitze bis zur Räumung durch das
// Zugende. Überschneidet sich das mit einer schon gebuchten Fahrt, wartet der neue Zug vor dem
// belegten Abschnitt (an einer Weiche oder einem Halt davor) oder fährt später ab.
// Wer zuerst bucht, hat Vorrang; gebuchte Fahrten ändern sich nicht – so gibt es keine Deadlocks.
//
// Regeln:
//   - Eisenbahn: höchstens ein Zug je Block.
//   - Straßenbahn fährt auf Sicht: mehrere Züge in derselben Richtung dürfen sich einen Block
//     teilen (in Reihenfolge, mit Abstand), entgegenkommende nicht.
//   - Weichen und Kreuzungen: immer nur ein Zug zur Zeit.

const (
	railBuffer   = 30.0      // s Spielzeit zwischen zwei Zügen im selben Block
	tramBuffer   = 10.0      // s Spielzeit bei Gegenrichtung bzw. an Weichen (Straßenbahn)
	tramHeadway  = 20.0      // s Spielzeit Mindestabstand hintereinander fahrender Straßenbahnen
	tramSight    = 100.0     // m: Straßenbahn-Blöcke sind für Folgezüge in Sichtabschnitte dieser Länge geteilt
	maxDelay     = 2 * 3600. // s Spielzeit: länger warten wir nicht – dann ist die Strecke dicht
	waitMargin   = 10.0      // m Abstand der Zugspitze vor dem belegten Abschnitt
	maxBookSteps = 2000
	// Grenzzeichen: So weit vor und hinter dem Weichenknoten liegen die Gleise noch so dicht
	// beieinander, dass sich Fahrzeuge berühren würden. Die Weiche ist belegt, solange ein Zug
	// in diesem Bereich steht; Wartende halten davor.
	railFouling = 40.0 // m
	tramFouling = 10.0 // m
)

// tramRules: Gelten auf diesem Gleis die Straßenbahnregeln (Fahren auf Sicht, kurzer Abstand an
// Weichen)? Nur für Straßenbahnen auf Straßen- und Stadtbahngleisen – eine Stadtbahn (Tram-Train)
// fährt auf Eisenbahn- und Schmalspurgleisen im Blockabstand wie ein Zug.
func tramRules(tram bool, p *network.Path) bool {
	return tram && p.Railway != "rail" && p.Railway != "narrow_gauge"
}

func fouling(tram bool) float64 {
	if tram {
		return tramFouling
	}
	return railFouling
}

// Resource ist ein Block oder ein Konfliktpunkt (genau eins von beiden gesetzt).
type Resource struct {
	Block int   `json:"b,omitempty"`
	Sub   int   `json:"s,omitempty"` // Unterblock (1, 2, …) bei geteilten Blöcken, 0 = ganzer Block
	Node  int64 `json:"n,omitempty"`
}

// Occupation ist die Belegung einer Ressource durch eine Fahrt (absolute Spielzeit).
type Occupation struct {
	Res      Resource
	Dir      int // Fahrtrichtung im Block (+1/−1), 0 bei Konfliktpunkten
	From, To float64
	Tram     bool
	RunID    int
	D        float64 // Strecke ab Start, an der die Zugspitze die Ressource erreicht
	Split    bool    // Block ist in Unterblöcke geteilt (Folgezüge sichern die Unterblöcke)
}

// timeline beantwortet: Wann erreicht / verlässt die Zugmitte eine Stelle?
type timeline struct{ pts []Point }

// enter: erster Zeitpunkt, an dem die Zugmitte mindestens bei x ist.
func (tl timeline) enter(x float64) float64 {
	pts := tl.pts
	if x <= pts[0].D {
		return pts[0].T
	}
	i := sort.Search(len(pts), func(i int) bool { return pts[i].D >= x })
	if i >= len(pts) {
		return pts[len(pts)-1].T
	}
	a, b := pts[i-1], pts[i]
	if b.D == a.D {
		return a.T
	}
	return a.T + (b.T-a.T)*(x-a.D)/(b.D-a.D)
}

// leave: letzter Zeitpunkt, an dem die Zugmitte höchstens bei x ist.
func (tl timeline) leave(x float64) float64 {
	pts := tl.pts
	n := len(pts)
	if x >= pts[n-1].D {
		return pts[n-1].T
	}
	i := sort.Search(n, func(i int) bool { return pts[i].D > x }) // erster Punkt hinter x
	if i == 0 {
		return pts[0].T
	}
	a, b := pts[i-1], pts[i]
	return a.T + (b.T-a.T)*(x-a.D)/(b.D-a.D)
}

// Occupy berechnet die Belegungen einer Fahrt. start ist die Abfahrt in absoluter Spielzeit.
// tramTrain: Fährt eine Straßenbahn? Ihre Regeln gelten je Gleis (tramRules).
func Occupy(g *network.Graph, r network.Route, prof Profile, length, start float64, tramTrain bool, runID int) []Occupation {
	if len(prof.Points) == 0 {
		return nil
	}
	tl := timeline{prof.Points}
	half := length / 2
	var out []Occupation
	d := 0.0
	for i, s := range r.Steps {
		p := g.Paths[s.Path]
		if p == nil {
			continue
		}
		tram := tramRules(tramTrain, p)
		// Konfliktpunkt am Beginn des Schritts (nicht am Start – dort steht der Zug am Bahnsteig)
		if i > 0 {
			node := g.Entry(s)
			if g.IsConflictNode(node) {
				foul := fouling(tram)
				out = append(out, Occupation{Res: Resource{Node: node}, From: start + tl.enter(d-foul-half),
					To: start + tl.leave(d+foul+half), Tram: tram, RunID: runID, D: d - foul})
			}
		}
		ref := g.BlockOf(s.Path)
		dir := s.Dir * ref.Sign
		sub := subBlockLength(g, ref.Block)
		if tram {
			sub = tramSightLength(g, ref.Block)
		}
		o := Occupation{Res: Resource{Block: ref.Block}, Dir: dir, From: start + tl.enter(d-half),
			To: start + tl.leave(d+p.Length+half), Tram: tram, RunID: runID, D: d, Split: sub > 0}
		add := func(o Occupation) {
			// Aufeinanderfolgende Stücke derselben Ressource zusammenfassen
			// (rückwärts suchen, solange wir im selben Block in derselben Richtung sind)
			for i := len(out) - 1; i >= 0 && out[i].Res.Node == 0 && out[i].Res.Block == o.Res.Block && out[i].Dir == o.Dir; i-- {
				if out[i].Res == o.Res {
					out[i].To = math.Max(out[i].To, o.To)
					return
				}
			}
			out = append(out, o)
		}
		add(o)
		if sub > 0 {
			// Unterblöcke (selbsttätiger Streckenblock), die dieser Pfad berührt – in Fahrtrichtung
			first, last := int(ref.Offset/sub), int(math.Ceil((ref.Offset+p.Length)/sub))-1
			for i := 0; i <= last-first; i++ {
				k := first + i
				if dir < 0 {
					k = last - i
				}
				x0, x1 := math.Max(float64(k)*sub, ref.Offset), math.Min(float64(k+1)*sub, ref.Offset+p.Length)
				if x1-x0 < 0.5 {
					continue
				}
				a, b := d+x0-ref.Offset, d+x1-ref.Offset // Strecke ab Start
				if dir < 0 {
					a, b = d+ref.Offset+p.Length-x1, d+ref.Offset+p.Length-x0
				}
				add(Occupation{Res: Resource{Block: ref.Block, Sub: k + 1}, Dir: dir, From: start + tl.enter(a-half),
					To: start + tl.leave(b+half), Tram: tram, RunID: runID, D: a, Split: true})
			}
		}
		d += p.Length
	}
	return out
}

// Selbsttätiger Streckenblock: Lange Blöcke werden für Folgezüge der Eisenbahn in Unterblöcke
// geteilt – so lang wie etwa 1,5 Bremswege bei der mittleren erlaubten Geschwindigkeit,
// mindestens 1 km. Die Richtungssperre gilt weiter für den ganzen Block.
const (
	subBlockDecel  = 0.7
	subBlockFactor = 1.5
	minSubBlock    = 1000.0
)

// subBlockLength liefert die Länge der Unterblöcke eines Blocks (0 = nicht geteilt).
func subBlockLength(g *network.Graph, block int) float64 {
	info := g.Block(block)
	kmh := 100.0
	if info.SpeedLength > 0 {
		kmh = info.SpeedSum / info.SpeedLength
	}
	v := kmh / 3.6
	l := math.Max(minSubBlock, subBlockFactor*v*v/(2*subBlockDecel))
	n := math.Floor(info.Length / l)
	if n < 2 {
		return 0
	}
	return info.Length / n
}

// shift: Um wie viel Spielsekunden muss o später kommen, damit es mit b verträglich ist?
func shift(o, b Occupation) float64 {
	if o.Res != b.Res {
		return 0
	}
	if o.Res.Node == 0 && o.Res.Sub == 0 && o.Split && b.Split && o.Tram == b.Tram && o.Dir == b.Dir {
		return 0 // geteilter Block, gleiche Richtung: die Unter- bzw. Sichtabschnitte sichern den Abstand
	}
	if o.Res.Node == 0 && o.Res.Sub == 0 && o.Tram && b.Tram && o.Dir == b.Dir {
		// Straßenbahn in gleicher Richtung: auf Sicht hintereinander, Reihenfolge bleibt.
		if o.From+tramHeadway <= b.From && o.To+tramHeadway <= b.To {
			return 0 // wir fahren vorweg und halten den Folgezug nicht auf
		}
		return math.Max(0, math.Max(b.From+tramHeadway-o.From, b.To+tramHeadway-o.To))
	}
	buf := railBuffer
	if o.Tram && b.Tram {
		buf = tramBuffer
	}
	if o.From < b.To+buf && b.From < o.To+buf {
		return b.To + buf - o.From
	}
	return 0
}

// Booking ist das Ergebnis der Trassenbuchung.
type Booking struct {
	Profile  Profile
	Delay    float64 // spätere Abfahrt (Spielsekunden)
	DelayBy  int     // Fahrt, wegen der die Abfahrt später ist
	Waits    []Wait
	Occupied []Occupation
	// Conflicts: Stellen (m ab Start, Zugspitze), an denen eine belegte Ressource beginnt, auf die die
	// Buchung gestoßen ist – aufsteigend. Auch die, deren Wartehalt später gestrichen wurde: Steht der Zug
	// wegen eines Konflikts im Bahnhof auf der eingleisigen Strecke davor, verschiebt sich die Abfahrt, und
	// der Bahnhof bleibt die Ursache. Der Gleiswechsel probiert nur Bereiche, in denen einer davon liegt
	// (cmd/server/trackswitch.go).
	Conflicts []float64
}

// ConflictPositions: Booking.Conflicts (für den Gleiswechsel, cmd/server/trackswitch.go).
func (b Booking) ConflictPositions() []float64 { return b.Conflicts }

// TotalWait: gesamte Wartezeit (Abfahrt später + unterwegs) in Spielsekunden.
func (b Booking) TotalWait() float64 {
	w := b.Delay
	for _, x := range b.Waits {
		w += x.Seconds
	}
	return w
}

// ErrTrackBlocked: keine freie Trasse in absehbarer Zeit.
var ErrTrackBlocked = msg.New("err.trackBlocked")

// Book plant eine Fahrt gegen die schon gebuchten Belegungen. now ist die gewünschte
// Abfahrt in absoluter Spielzeit.
func Book(g *network.Graph, r network.Route, t Train, revs []Reversal, now float64, booked []Occupation) (Booking, error) {
	return book(g, r, t, revs, booked, bookParams{start: now, allowDelay: true})
}

// Replan plant den Rest einer laufenden Fahrt neu (z. B. weil ein Zug vor ihr liegen geblieben
// ist). Bisherige Wartehalte bleiben; neue kommen nur dazu, wo der Zug von seiner jetzigen
// Position aus noch halten kann – so ändert sich am bisherigen Verlauf nichts. Kann er einem
// Konflikt nicht mehr ausweichen (er steckt schon drin), muss der andere Zug warten.
// Liefert added = false, wenn nichts zu ändern war.
func Replan(g *network.Graph, r network.Route, t Train, revs []Reversal, waits []Wait, start, now float64,
	booked []Occupation, runID int) (b Booking, added bool, err error) {
	return ReplanCached(g, r, t, revs, waits, start, now, booked, runID, nil)
}

// ReplanCache: Zwischenergebnisse einer Fahrt für wiederholtes Replan (Neuplanung vieler Fahrten in
// mehreren Durchläufen). Cur: Profil mit den bisherigen Wartehalten (ComputeWithWaits mit waits) –
// muss zu den übergebenen waits passen. Free: Belegungen ohne Wartehalte ab 0 (Unterblockgrenzen),
// wird beim ersten Aufruf gefüllt.
type ReplanCache struct {
	Cur  *Profile
	Free []Occupation
}

// ReplanCached: wie Replan, mit Zwischenergebnissen aus c (nil = ohne).
func ReplanCached(g *network.Graph, r network.Route, t Train, revs []Reversal, waits []Wait, start, now float64,
	booked []Occupation, runID int, c *ReplanCache) (b Booking, added bool, err error) {
	var prof Profile
	if c != nil && c.Cur != nil {
		prof = *c.Cur
	} else {
		prof = ComputeWithWaits(g, r, t, revs, waits)
	}
	tl := timeline{prof.Points}
	minCenter := 0.0
	if now > start {
		d, v := tl.at(now - start)
		minCenter = d + v*v/(2*t.Decel()) + 1
	}
	p := bookParams{start: start, fixed: waits, minCenter: minCenter, after: now, runID: runID}
	if c != nil {
		if c.Free == nil {
			c.Free = freeOccupations(g, r, t, revs)
		}
		p.free, p.cur = c.Free, c.Cur
	}
	b, err = book(g, r, t, revs, booked, p)
	return b, err == nil && b.TotalWait() > totalSeconds(waits)+0.5, err
}

// freeOccupations: Belegungen ohne Wartehalte ab 0 – book braucht daraus die Unterblockgrenzen.
func freeOccupations(g *network.Graph, r network.Route, t Train, revs []Reversal) []Occupation {
	return Occupy(g, r, ComputeWithWaits(g, r, t, revs, nil), t.Length(), 0, t.Mode() == ModeTram, 0)
}

func totalSeconds(ws []Wait) float64 {
	s := 0.0
	for _, w := range ws {
		s += w.Seconds
	}
	return s
}

// at: Position und Geschwindigkeit der Zugmitte zur Zeit t (Spielsekunden ab Abfahrt).
func (tl timeline) at(t float64) (d, v float64) {
	pts := tl.pts
	if t <= pts[0].T {
		return pts[0].D, 0
	}
	i := sort.Search(len(pts), func(i int) bool { return pts[i].T > t })
	if i >= len(pts) {
		return pts[len(pts)-1].D, 0
	}
	a, b := pts[i-1], pts[i]
	if b.T == a.T {
		return b.D, 0
	}
	v = (b.D - a.D) / (b.T - a.T)
	return a.D + v*(t-a.T), v
}

// EnterTime: wann die Zugmitte die Stelle x (m ab Start) erreicht (Spielsekunden ab Abfahrt).
func (p Profile) EnterTime(x float64) float64 { return timeline{p.Points}.enter(x) }

// LeaveTime: wann die Zugmitte die Stelle x zuletzt dort oder davor ist (Spielsekunden ab Abfahrt).
func (p Profile) LeaveTime(x float64) float64 { return timeline{p.Points}.leave(x) }

// Position liefert Position und Geschwindigkeit der Zugmitte (für Störungen).
func (p Profile) Position(t float64) (d, v float64) { return timeline{p.Points}.at(t) }

type bookParams struct {
	start      float64 // Abfahrt (absolute Spielzeit)
	fixed      []Wait  // Wartehalte, die bleiben
	minCenter  float64 // neue Wartehalte nur ab hier (Zugmitte, m ab Start)
	after      float64 // Belegungen, die vorher enden, zählen nicht (absolute Spielzeit)
	allowDelay bool    // darf die Abfahrt verschoben werden?
	runID      int
	free       []Occupation // vorab: freeOccupations (nil = hier rechnen)
	cur        *Profile     // vorab: Profil mit genau den Wartehalten fixed (nil = hier rechnen)
}

func book(g *network.Graph, r network.Route, t Train, revs []Reversal, booked []Occupation, p bookParams) (Booking, error) {
	tram := t.Mode() == ModeTram
	half := t.Length() / 2
	off := haltOffset(t, revs) // am Halt steht die Zugmitte so weit hinter der Halteposition

	// Mögliche Wartepunkte: vor Konfliktpunkten (Zugspitze kurz davor) und an Halten.
	type point struct{ center, head float64 }
	var points []point
	d := 0.0
	haltAt := map[int]bool{}
	for _, h := range r.Halts {
		haltAt[h] = true
	}
	for i, s := range r.Steps {
		if i > 0 {
			if haltAt[i] {
				points = append(points, point{d - off, d - off + half})
			} else if w := d - fouling(tramRules(tram, g.Paths[s.Path])) - waitMargin; g.IsConflictNode(g.Entry(s)) && w-half > 1 {
				points = append(points, point{w - half, w})
			}
		}
		d += g.Paths[s.Path].Length
	}
	// … und an den Grenzen der Unterblöcke (Blocksignale des Streckenblocks)
	// Zellen und Geschwindigkeiten je Abschnitt einmal je Buchung – die Suche unten rechnet den Zuglauf
	// mit immer neuen Wartehalten durch.
	base := newProfileBase(g, r, t, revs)
	free := p.free
	var freeProf *Profile // Profil ohne Wartehalte (= erster Durchlauf, wenn keine festen da sind)
	if free == nil {
		fp := base.compute(nil)
		freeProf = &fp
		free = Occupy(g, r, fp, t.Length(), 0, tram, 0)
	}
	for _, o := range free {
		if o.Res.Sub > 0 && o.D-waitMargin-half > 1 {
			points = append(points, point{o.D - waitMargin - half, o.D - waitMargin})
		}
	}
	if p.minCenter > 0 {
		// Unterwegs: nur noch Punkte, an denen der Zug rechtzeitig halten kann – notfalls sofort
		kept := []point{{p.minCenter, p.minCenter + half}}
		for _, pt := range points {
			if pt.center >= p.minCenter {
				kept = append(kept, pt)
			}
		}
		points = kept
	}

	// Nur Belegungen auf Abschnitten dieses Fahrwegs können Konflikte sein. Welche das sind, hängt
	// nur am Fahrweg (free hat dieselben wie jedes spätere Occupy) – so wird nicht bei jeder Buchung
	// das ganze Netz einsortiert.
	uses := make(map[Resource]bool, len(free))
	for _, o := range free {
		uses[o.Res] = true
	}
	byRes := map[Resource][]Occupation{}
	for _, b := range booked {
		if uses[b.Res] {
			byRes[b.Res] = append(byRes[b.Res], b)
		}
	}
	waits := map[float64]float64{} // neu hinzugekommene Wartehalte
	waitBy := map[float64]int{}    // … und auf wen sie warten
	var conflictsAt []float64      // Booking.Conflicts
	var delay float64
	var delayBy int
	for range maxBookSteps {
		ws := append([]Wait(nil), p.fixed...)
		for c, s := range waits {
			ws = append(ws, Wait{D: c, Seconds: s, By: waitBy[c]})
		}
		sort.Slice(ws, func(i, j int) bool { return ws[i].D < ws[j].D })
		var prof Profile
		switch {
		case len(waits) == 0 && p.cur != nil:
			prof = *p.cur // noch nichts hinzugekommen: das bekannte Profil
		case len(ws) == 0 && freeProf != nil:
			prof = *freeProf // ohne Wartehalte: schon für free gerechnet
		default:
			prof = base.compute(ws)
		}
		occ := Occupy(g, r, prof, t.Length(), p.start+delay, tram, p.runID)

		// früheste Kollision suchen, die sich durch Warten lösen lässt
		sort.Slice(occ, func(i, j int) bool { return occ[i].From < occ[j].From })
		var conflict *Occupation
		need, best := 0.0, -1.0
		conflictBy := 0
		for i := range occ {
			if occ[i].To <= p.after {
				continue
			}
			need = 0
			blocker := 0
			var blockerOcc Occupation
			inside := p.minCenter > 0 && occ[i].From <= p.after // schon drin: Einfahrt nicht mehr änderbar
			for _, b := range byRes[occ[i].Res] {
				s := shift(occ[i], b)
				if inside && s > 0 {
					// Auf Sicht hinterher: nur noch die Ausfahrt zählt. Sonst lässt sich nichts tun.
					s = 0
					if occ[i].Tram && b.Tram && occ[i].Res.Node == 0 && occ[i].Dir == b.Dir {
						s = math.Max(0, b.To+tramHeadway-occ[i].To)
					}
				}
				if s > need {
					need, blocker, blockerOcc = s, b.RunID, b
				}
			}
			if need == 0 {
				continue
			}
			// Derselbe Zug blockiert meist auch die folgenden Abschnitte (Gegenzug auf
			// eingleisiger Strecke): gleich so lange warten, bis er überall durch ist.
			for _, o := range occ[i+1:] {
				more := 0.0
				for _, b := range byRes[o.Res] {
					if b.RunID == blocker {
						more = math.Max(more, shift(o, b))
					}
				}
				if more == 0 {
					break
				}
				need = math.Max(need, more)
			}
			// letzter Wartepunkt, an dem der ganze Zug vor dem belegten Abschnitt steht
			best = -1
			for _, pt := range points {
				if pt.head <= occ[i].D-1 && pt.center > best {
					best = pt.center
				}
			}
			// Straßenbahn auf Sicht: Steckt sie schon im Block hinter einem Zug derselben Richtung
			// (z. B. liegengeblieben), hält sie so bald wie möglich hinter ihm an.
			if best < 0 && p.minCenter > 0 && occ[i].Tram && blockerOcc.Tram && occ[i].Res.Node == 0 &&
				occ[i].Dir == blockerOcc.Dir {
				best = p.minCenter
			}
			if best < 0 && !p.allowDelay {
				continue // hier kommt der Zug nicht mehr vorbei – der andere muss warten
			}
			conflict, conflictBy = &occ[i], blocker
			break
		}
		if conflict == nil {
			prof.DelayBy = delayBy
			slices.Sort(conflictsAt)
			return Booking{Profile: prof, Delay: delay, DelayBy: delayBy, Waits: ws, Occupied: occ,
				Conflicts: slices.Compact(conflictsAt)}, nil
		}
		need = math.Ceil(need + 1)
		// Wartehalte zwischen dem neuen Wartepunkt und dem belegten Abschnitt werden dorthin
		// vorverlegt (sonst summieren sie sich beim Zurückweichen auf). Wartehalte hinter dem
		// Konflikt entfallen: Durch das frühere Warten kommt der Zug dort ohnehin später an;
		// sind sie noch nötig, findet die Suche sie wieder.
		// Lag ein vorverlegter Wartehalt schon im belegten Abschnitt (der Zug stand beim Warten mit
		// der Spitze darin, z. B. auf der Weiche davor), steckt er bereits in need: Die Belegung beginnt
		// vor ihm, also verschiebt ihn das Vorverlegen mit. Nur Wartehalte vor dem Einfahren kommen
		// obendrauf. (Fehler bis Nov. 2026: beide wurden addiert – doppelte Wartezeit.)
		entry := conflict.D - half // ab hier (Zugmitte) zählt die Belegung
		before, inside := 0.0, 0.0
		conflictsAt = append(conflictsAt, conflict.D)
		for c, s := range waits {
			if c > best && c < conflict.D {
				if c < entry {
					before += s
				} else {
					inside += s
				}
				delete(waits, c)
				delete(waitBy, c)
			} else if c >= conflict.D && c > best {
				delete(waits, c)
				delete(waitBy, c)
			}
		}
		add := before + math.Max(need, inside)
		if best < 0 {
			delay += add // am Startbahnhof warten: später abfahren
			delayBy = conflictBy
		} else {
			waits[best] += add
			waitBy[best] = conflictBy
		}
		total := delay
		for _, s := range waits {
			total += s
		}
		if total > maxDelay {
			return Booking{}, ErrTrackBlocked
		}
	}
	return Booking{}, ErrTrackBlocked
}

// tramSightLength: Straßenbahnen fahren auf Sicht – mehrere in derselben Richtung dürfen sich einen
// Block teilen, aber nicht ineinander fahren. Dafür ist jeder Block in Sichtabschnitte von etwa
// tramSight Metern geteilt: In einen Abschnitt fährt eine Bahn erst ein, wenn das Ende der vorderen
// ihn geräumt hat (hält die vordere an einer Haltestelle, wartet die hintere davor).
// Gegenverkehr sperrt weiterhin den ganzen Block.
func tramSightLength(g *network.Graph, block int) float64 {
	l := g.Block(block).Length
	n := math.Max(1, math.Round(l/tramSight))
	return l / n
}

// Shareable: Dürfen sich zwei Belegungen desselben Blocks überlappen, weil sie in gleicher Richtung
// fahren und Unter- bzw. Sichtabschnitte den Abstand sichern (wie in shift)? Dann steht keiner dem
// anderen auf diesem Block im Weg – nur auf den Abschnitten.
func Shareable(a, b Occupation) bool {
	if a.Res != b.Res || a.Res.Node != 0 || a.Res.Sub != 0 || a.Dir != b.Dir {
		return false
	}
	return a.Split && b.Split && a.Tram == b.Tram || a.Tram && b.Tram
}

// Conflict: Vertragen sich zwei Belegungen derselben Ressource nicht (keine darf so fahren,
// ohne dass die andere warten müsste)? Für die Konfliktanzeige im Bildfahrplan.
func Conflict(a, b Occupation) bool {
	return a.Res == b.Res && shift(a, b) > 0 && shift(b, a) > 0
}
