package traffic

import (
	"math"
	"sort"
)

// Takt je Relation: Die Nachfrage A → D hängt daran, wie oft ein Zug direkt von A nach D fährt
// (gleitende Zahl direkter Abfahrten, klingt über ServiceMemory ab). Ein gespeicherter Zuglauf,
// der kaum fährt, erzeugt kaum Fahrgäste; ein dichter Takt bringt mehr als „voll“ – bis +50 %.
// Der Bonus wirkt nur auf die Menge der Fahrgäste, nicht auf den Fahrpreis.
//
// Stützpunkte (direkte Abfahrten je Spieltag → Faktor), dazwischen linear; Betriebstag ≈ 16 h:
//
//	Eisenbahn:   0 → 10 %,  8 (2-h-Takt) → 100 %, 16 (60 min) → 130 %, 32 (30 min) → 150 %
//	Straßenbahn: 0 → 10 %, 16 (60 min)   → 100 %, 48 (20 min) → 130 %, 96 (10 min) → 150 %
//	U-Bahn:      0 → 10 %, 32 (30 min)   → 100 %, 96 (10 min) → 130 %, 192 (5 min) → 150 %
//	Schwebebahn: wie U-Bahn (Wuppertal fährt alle 3–6 min)
var taktCurve = map[string][][2]float64{
	"rail":     {{0, ServiceMin}, {8, 1}, {16, 1.3}, {32, 1.5}},
	"tram":     {{0, ServiceMin}, {16, 1}, {48, 1.3}, {96, 1.5}},
	"subway":   {{0, ServiceMin}, {32, 1}, {96, 1.3}, {192, 1.5}},
	"monorail": {{0, ServiceMin}, {32, 1}, {96, 1.3}, {192, 1.5}},
}

type relKey struct{ From, To string }

// taktLevel: Faktor für d direkte Abfahrten je Spieltag.
func taktLevel(mode string, d float64) float64 {
	pts, ok := taktCurve[mode]
	if !ok {
		pts = taktCurve["rail"]
	}
	if d <= 0 {
		return pts[0][1]
	}
	for i := 1; i < len(pts); i++ {
		if d <= pts[i][0] {
			a, b := pts[i-1], pts[i]
			return a[1] + (b[1]-a[1])*(d-a[0])/(b[0]-a[0])
		}
	}
	return pts[len(pts)-1][1]
}

// relDepartures: direkte Abfahrten A → D (gleitend, etwa „je Spieltag“).
func (e *Engine) relDepartures(from, to string, t float64) float64 {
	s := e.relService[relKey{from, to}]
	if s == nil {
		return 0
	}
	return s.D * math.Exp(-(t-s.T)/ServiceMemory)
}

// relLevel: Takt-Faktor der Relation A → D (Verkehrsart der Startstation).
func (e *Engine) relLevel(from, to string, t float64) float64 {
	mode := "rail"
	if n := e.nodes[from]; n != nil {
		mode = n.Mode
	}
	return taktLevel(mode, e.relDepartures(from, to, t))
}

func (e *Engine) addRelDeparture(from, to string, t float64, player int) {
	k := relKey{from, to}
	s := e.relService[k]
	if s == nil {
		s = &service{T: t}
		e.relService[k] = s
	}
	if s.P == nil {
		s.P = map[int]float64{}
	}
	if t < s.T { // nachgetragene ältere Abfahrt (SeedDeparture): schon abgeklungen zählen
		x := math.Exp(-(s.T - t) / ServiceMemory)
		s.D += x
		s.P[player] += x
		return
	}
	x := math.Exp(-(t - s.T) / ServiceMemory)
	s.D = s.D*x + 1
	for p := range s.P {
		s.P[p] *= x
	}
	s.P[player]++
	s.T = t
}

// SetSatisfaction übernimmt die Nachfragefaktoren der Spieler aus ihrer Kundenzufriedenheit
// (game.SatisfactionFactor; fehlt ein Spieler, gilt 1).
func (e *Engine) SetSatisfaction(factors map[int]float64) {
	e.mu.Lock()
	defer e.mu.Unlock()
	e.satisfaction = factors
}

// satFactor: Zufriedenheit der Spieler, die die Relation bedienen – gewichtet nach ihren
// direkten Abfahrten (ohne Abfahrten: 1).
func (e *Engine) satFactor(from, to string) float64 {
	s := e.relService[relKey{from, to}]
	if s == nil {
		return 1
	}
	sum, w := 0.0, 0.0
	for p, n := range s.P {
		f, ok := e.satisfaction[p]
		if !ok {
			f = 1
		}
		sum += f * n
		w += n
	}
	if w <= 0 {
		return 1
	}
	return sum / w
}

// RelationInfo: Takt einer Verbindung (für das Stationsfenster).
type RelationInfo struct {
	Key    string  `json:"key"`
	Name   string  `json:"name"`
	PerDay float64 `json:"per_day"` // direkte Abfahrten im letzten Spieltag (gleitend)
	Level  float64 `json:"level"`   // Takt-Faktor 0,1 … 1,5
	Demand float64 `json:"demand"`  // neue Fahrgäste je Tag auf dieser Verbindung
}

// relations: alle verbundenen Ziele einer Station mit Takt, nach Nachfrage sortiert.
func (e *Engine) relations(key string, t float64) []RelationInfo {
	station := e.demandFactor(key, t)
	var out []RelationInfo
	for dk, pr := range e.reach[key] {
		lvl := e.relLevel(key, dk, t)
		daily := pr.total()
		name := dk
		if d := e.nodes[dk]; d != nil {
			name = d.Name
		}
		out = append(out, RelationInfo{Key: dk, Name: name, PerDay: e.relDepartures(key, dk, t), Level: lvl,
			Demand: daily * station * lvl * e.satFactor(key, dk)})
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].Demand != out[j].Demand {
			return out[i].Demand > out[j].Demand
		}
		return out[i].Key < out[j].Key
	})
	return out
}

type SnapRelation struct {
	From string          `json:"f"`
	To   string          `json:"t"`
	D    float64         `json:"d"`
	T    float64         `json:"ts"`
	P    map[int]float64 `json:"p,omitempty"`
}

// HasRelationService: Gibt es schon Takt-Daten je Relation? (Sonst nach einem Update aus den
// letzten Fahrten nachtragen, siehe SeedDeparture.)
func (e *Engine) HasRelationService() bool {
	e.mu.Lock()
	defer e.mu.Unlock()
	return len(e.relService) > 0
}

// SeedDeparture trägt eine vergangene Abfahrt nach (Halt index einer Fahrt zur Spielzeit t) –
// nur für den Takt je Relation, ohne Fahrgäste.
func (e *Engine) SeedDeparture(halts []string, index int, t float64) {
	e.mu.Lock()
	defer e.mu.Unlock()
	if index+1 >= len(halts) {
		return
	}
	for _, d := range e.destinations(halts, index) {
		e.addRelDeparture(halts[index], d, t, 0)
	}
}

// SetBoost übernimmt Nachfrage-Ereignisse (Stadtfest u. Ä.): Faktor je Station.
func (e *Engine) SetBoost(boost map[string]float64) {
	e.mu.Lock()
	defer e.mu.Unlock()
	e.boost = boost
}

// boostFactor: Ereignis an Start oder Ziel der Relation – der größere Faktor zählt.
func (e *Engine) boostFactor(from, to string) float64 {
	f := 1.0
	if b, ok := e.boost[from]; ok && b > f {
		f = b
	}
	if b, ok := e.boost[to]; ok && b > f {
		f = b
	}
	return f
}
