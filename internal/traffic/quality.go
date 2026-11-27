package traffic

import "math"

// Zwei weitere Faktoren für die Nachfrage an einer Station (neben der Versorgung durch den Takt):
//
//   - Anbindung (Bonus): Wie viele Ziele erreicht man von hier direkt, und ist ein größerer
//     Bahnhof dabei? Was „genug“ ist, hängt von der eigenen Größenklasse ab – ein Dorfhalt ist mit
//     Anschluss an einen Klasse-3-Bahnhof und zehn Zielen zufrieden, ein Großbahnhof will andere
//     Großbahnhöfe. Nachfrage × (1 + ConnectBonus · Anbindung).
//   - Kapazität (Abzug): Bleiben Fahrgäste stehen, weil der Zug voll ist, spricht sich das herum:
//     Nachfrage × (1 − CapacityPenalty · Anteil der Zurückgelassenen). Wirkt wie die Versorgung
//     etwa einen Spieltag nach und erholt sich, wenn wieder alle mitkommen.
//
// Als Ziel zählt ein Umsteigeknoten (mehrere Bahnsteige am selben Platz zählen einmal), und nur,
// wenn ihn im letzten Spieltag ein Zug von hier aus direkt angefahren hat.

var (
	ConnectBonus    = 0.5 // volle Anbindung: +50 % Nachfrage
	CapacityPenalty = 0.6 // alle zurückgelassen: −60 % Nachfrage
	ConnectMemory   = 86400.0
	connectRecalc   = 600.0 // s Spielzeit: so lange gilt ein berechneter Anbindungswert
)

// need: so viele Ziele bis zur Größenklasse MaxClass (oder besser) sollen erreichbar sein.
type need struct{ MaxClass, Count int }

// connectTargets je eigener Größenklasse: Anschluss an größere Bahnhöfe und Zahl der Ziele.
var connectTargets = map[int]struct {
	Hubs  []need
	Dests int
}{
	1: {[]need{{1, 2}}, 50},
	2: {[]need{{1, 1}, {2, 3}}, 40},
	3: {[]need{{2, 2}}, 30},
	4: {[]need{{2, 1}}, 25},
	5: {[]need{{2, 1}}, 20},
	6: {[]need{{3, 1}}, 15},
	7: {[]need{{3, 1}}, 10},
}

// quality: Anbindung und Kapazität einer Station.
type quality struct {
	served   map[string]float64 // Ziel → letzte direkte Fahrt dorthin
	boarded  float64            // gleitende Summe Eingestiegener
	left     float64            // gleitende Summe Zurückgelassener
	t        float64            // Stand von boarded/left
	conn     Connectivity       // zuletzt berechnete Anbindung
	connT    float64
	connRead bool
}

// Connectivity beschreibt die Anbindung einer Station (für die Anzeige).
type Connectivity struct {
	Value    float64   `json:"value"`    // 0 … 1
	Dests    int       `json:"dests"`    // direkt erreichte Umsteigeknoten
	Need     int       `json:"need"`     // Ziele für volle Breite
	Hubs     []HubNeed `json:"hubs"`     // geforderter Anschluss
	Capacity float64   `json:"capacity"` // Kapazitätsfaktor 1 − Abzug
	LeftPct  float64   `json:"left_pct"` // Anteil Zurückgelassener (gleitend)
}

type HubNeed struct {
	MaxClass int      `json:"max_class"`
	Count    int      `json:"count"`
	Have     int      `json:"have"`
	Names    []string `json:"names,omitempty"`
}

func (e *Engine) qualityOf(key string) *quality {
	q := e.quality[key]
	if q == nil {
		q = &quality{served: map[string]float64{}}
		e.quality[key] = q
	}
	return q
}

// noteServed merkt sich die direkten Ziele einer Abfahrt.
func (e *Engine) noteServed(key string, dests []string, t float64) {
	q := e.qualityOf(key)
	for _, d := range dests {
		q.served[d] = t
	}
	q.connRead = false
}

// noteBoarding führt Ein- und Stehengebliebene nach.
func (e *Engine) noteBoarding(key string, boarded, left, t float64) {
	q := e.qualityOf(key)
	q.decay(t)
	q.boarded += boarded
	q.left += left
}

func (q *quality) decay(t float64) {
	if t > q.t {
		x := math.Exp(-(t - q.t) / ServiceMemory)
		q.boarded *= x
		q.left *= x
		q.t = t
	}
}

// capacityFactor: 1 − CapacityPenalty · Anteil der Zurückgelassenen.
func (q *quality) capacityFactor() (factor, leftShare float64) {
	if q == nil || q.boarded+q.left < 1 {
		return 1, 0
	}
	share := q.left / (q.boarded + q.left)
	return 1 - CapacityPenalty*share, share
}

// connectivity berechnet (zwischengespeichert) die Anbindung einer Station.
func (e *Engine) connectivity(key string, t float64) Connectivity {
	q := e.quality[key]
	if q == nil {
		c := e.computeConnectivity(key, &quality{}, t)
		c.Capacity = 1
		return c
	}
	if q.connRead && t-q.connT < connectRecalc && t >= q.connT {
		return q.conn
	}
	q.decay(t)
	c := e.computeConnectivity(key, q, t)
	c.Capacity, c.LeftPct = q.capacityFactor()
	q.conn, q.connT, q.connRead = c, t, true
	return c
}

func (e *Engine) computeConnectivity(key string, q *quality, t float64) Connectivity {
	here := e.nodes[key]
	if here == nil {
		return Connectivity{}
	}
	target, ok := connectTargets[classOf(here)]
	if !ok {
		target = connectTargets[7]
	}
	// erreichte Umsteigeknoten mit ihrer besten Größenklasse
	type hit struct {
		class int
		name  string
	}
	reached := map[int]hit{}
	for dk, ts := range q.served {
		if t-ts > ConnectMemory {
			delete(q.served, dk)
			continue
		}
		d := e.nodes[dk]
		if d == nil || d.cluster == here.cluster {
			continue
		}
		if _, seen := reached[d.cluster]; seen {
			continue
		}
		best := hit{class: 99}
		for _, n := range e.clusters[d.cluster] {
			if c := classOf(n); c < best.class {
				best = hit{c, n.Name}
			}
		}
		reached[d.cluster] = best
	}
	c := Connectivity{Dests: len(reached), Need: target.Dests}
	hubScore := 0.0
	for _, h := range target.Hubs {
		hn := HubNeed{MaxClass: h.MaxClass, Count: h.Count}
		for _, r := range reached {
			if r.class <= h.MaxClass {
				hn.Have++
				if len(hn.Names) < 3 {
					hn.Names = append(hn.Names, r.name)
				}
			}
		}
		hubScore += math.Min(1, float64(hn.Have)/float64(h.Count))
		c.Hubs = append(c.Hubs, hn)
	}
	hubScore /= float64(len(target.Hubs))
	breadth := math.Min(1, float64(c.Dests)/float64(target.Dests))
	c.Value = 0.5*hubScore + 0.5*breadth
	return c
}

func classOf(n *node) int {
	if n.Class < 1 || n.Class > 7 {
		return 7
	}
	return n.Class
}

// demandFactor: Faktor der Station – Anbindungsbonus × Kapazitätsabzug. Der Takt wirkt je
// Relation (relLevel in takt.go), nicht mehr je Station.
func (e *Engine) demandFactor(key string, t float64) float64 {
	c := e.connectivity(key, t)
	return (1 + ConnectBonus*c.Value) * c.Capacity
}

// ── Speichern ────────────────────────────────────────────────────────────────

type SnapQuality struct {
	Key     string             `json:"k"`
	Served  map[string]float64 `json:"s,omitempty"`
	Boarded float64            `json:"b"`
	Left    float64            `json:"l"`
	T       float64            `json:"ts"`
}

// ── Bus-Zubringer ────────────────────────────────────────────────────────────

// busTargets je Größenklasse: höchster Bonus und ab wie vielen Zubringer-Bussen je Tag er voll
// gilt. Kleine Halte bekommen wenig – dort fahren meist nur Parallelbusse.
var busTargets = map[int]struct{ Max, Full float64 }{
	1: {0.40, 300}, 2: {0.40, 300},
	3: {0.25, 200}, 4: {0.25, 200},
	5: {0.15, 100},
	6: {0.15, 50},
	7: {0.05, 25},
}

// BusBonus: Mehrnachfrage durch Bus-Zubringer (0 … 0,4), fest je Station aus dem Import
// (internal/busfeed). Wirkt auf Quelle und Ziel – Fahrgäste kommen mit dem Bus und fahren mit ihm weiter.
func BusBonus(class int, feeders float64) float64 {
	t, ok := busTargets[class]
	if !ok {
		t = busTargets[7]
	}
	return t.Max * math.Min(1, feeders/t.Full)
}
