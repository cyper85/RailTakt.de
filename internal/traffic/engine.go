package traffic

import (
	"math"
	"slices"
	"sort"
	"sync"
)

// minGroup: Kleinere Bruchteile von Fahrgästen steigen nicht ein (hält die Daten klein).
const minGroup = 0.01

// Group sind Fahrgäste im Zug mit gleicher Teilstrecke.
type Group struct {
	From  string  `json:"f"` // Einstiegsstation (Beginn der Teilstrecke)
	To    string  `json:"t"` // Ziel
	Level int     `json:"l"` // 0 = frisch, 1 = einmal umgestiegen, …
	N     float64 `json:"n"`
}

type poolKey struct {
	From, To string
	Level    int
}

// pool: Wartende an einer Station mit gleichem Ziel.
type pool struct {
	W  float64 // Wartende
	T  float64 // Spielzeit der letzten Berechnung
	Th float64 // davon Durchfahrende: am Ende eines Zuglaufs übergeben, sie fahren im selben Zug weiter
}

// service: Abfahrten (gleitende Summe) – je Relation für den Takt (takt.go).
type service struct {
	D float64
	T float64
	P map[int]float64 // je Spieler (gleitend wie D) – für die Kundenzufriedenheit
}

// Engine hält den Zustand des Fahrgastmodells. Alle Methoden sind threadsicher.
type Engine struct {
	mu           sync.Mutex
	nodes        map[string]*node
	clusters     map[int][]*node
	reach        map[string]map[string]*pair // A → D → Nachfrage
	pools        map[string]map[poolKey]*pool
	service      map[string]*service
	relService   map[relKey]*service // direkte Abfahrten je Relation (Takt, siehe takt.go)
	relHistoric  map[relKey]*service // davon mit historischen Zügen (Ausflügler, excursion.go)
	satisfaction map[int]float64     // Nachfragefaktor je Spieler (Kundenzufriedenheit)
	boost        map[string]float64  // Nachfrage-Ereignisse je Station (Stadtfest u. Ä.)
	quality      map[string]*quality
}

func NewEngine() *Engine {
	return &Engine{
		nodes: map[string]*node{}, clusters: map[int][]*node{}, reach: map[string]map[string]*pair{},
		pools: map[string]map[poolKey]*pool{}, quality: map[string]*quality{},
		relService: map[relKey]*service{}, relHistoric: map[relKey]*service{},
	}
}

// SetStations übernimmt die Stationen (nach einem Import). Danach SetRoutes aufrufen.
func (e *Engine) SetStations(stations []Station) {
	nodes, clusters := buildNodes(stations)
	e.mu.Lock()
	defer e.mu.Unlock()
	e.nodes, e.clusters = nodes, clusters
	e.reach = map[string]map[string]*pair{}
}

// SetRoutes legt fest, welche Relationen verbunden sind: Jeder Zuglauf (Liste der
// Stationsschlüssel seiner Halte) verbindet jeden Halt mit allen späteren.
// Neue Relationen beginnen mit null Wartenden.
func (e *Engine) SetRoutes(now float64, routes [][]string) {
	e.mu.Lock()
	defer e.mu.Unlock()
	reach := map[string]map[string]*pair{}
	for _, halts := range routes {
		for i, ak := range halts {
			a := e.nodes[ak]
			if a == nil {
				continue
			}
			for _, dk := range e.destinations(halts, i) {
				d := e.nodes[dk]
				if reach[ak] == nil {
					reach[ak] = map[string]*pair{}
				}
				if reach[ak][dk] == nil {
					if old := e.reach[ak][dk]; old != nil {
						reach[ak][dk] = old
					} else {
						reach[ak][dk] = newPair(a, d)
					}
				}
			}
		}
	}
	e.reach = reach
	// Wartende für Relationen, die es nicht mehr gibt, verfallen mit der Zeit von selbst
	// (Rate 0). Für neue Relationen einen Startstand anlegen.
	for ak, ds := range reach {
		for dk := range ds {
			k := poolKey{ak, dk, 0}
			if e.poolOf(k) == nil {
				e.setPool(k, &pool{T: now})
			}
		}
	}
}

func (e *Engine) poolOf(k poolKey) *pool { return e.pools[k.From][k] }

func (e *Engine) setPool(k poolKey, p *pool) {
	if e.pools[k.From] == nil {
		e.pools[k.From] = map[poolKey]*pool{}
	}
	e.pools[k.From][k] = p
}

// advance führt einen Pool bis t nach. Frische Fahrgäste entstehen nur auf Level 0 und nur,
// solange die Relation verbunden ist.
func (e *Engine) advance(k poolKey, p *pool, t float64) {
	if t <= p.T {
		return
	}
	var pr *pair
	if k.Level == 0 || k.Level == excursionLevel {
		pr = e.reach[k.From][k.To]
	}
	tau := Tau
	if pr != nil && k.Level == 0 && pr.tau > 0 {
		tau = pr.tau // Fernreisende warten länger
	}
	p.Th *= math.Exp(-(t - p.T) / tau) // Durchfahrende verfallen wie alle Wartenden
	if pr == nil {
		p.W *= math.Exp(-(t - p.T) / tau)
		p.T = t
		return
	}
	if t-p.T > 16*tau { // lange nichts passiert: was vorher war, ist längst verfallen
		p.W, p.T = 0, t-16*tau
	}
	excursion := k.Level == excursionLevel
	level := e.relLevel(k.From, k.To, t)
	if excursion {
		level = e.historicLevel(k.From, k.To, t)
	}
	svc := e.demandFactor(k.From, t) * level * e.satFactor(k.From, k.To) * e.boostFactor(k.From, k.To)
	for p.T < t {
		end := math.Min(t, (math.Floor(p.T/3600)+1)*3600)
		dt := end - p.T
		r := pr.ratePerSecond(p.T) * svc
		if excursion {
			r = pr.excursionRatePerSecond(p.T) * svc
		}
		x := math.Exp(-dt / tau)
		p.W = p.W*x + r*tau*(1-x)
		p.T = end
	}
}

// HaltInput beschreibt einen Halt einer Fahrt.
type HaltInput struct {
	Now      float64  // Spielzeit
	Halts    []string // Stationsschlüssel aller Halte der Fahrt (leer = unbekannt)
	Index    int      // dieser Halt
	Player   int      // Spieler des Zuges (Kundenzufriedenheit je Relation)
	Load     []Group  // Fahrgäste im Zug vor dem Halt
	Capacity int
	Historic bool // historischer Zug: nimmt auch Ausflügler mit (excursion.go)
	// Ahead: Halte, die derselbe Zug nach dem Ende dieser Fahrt anfährt (Umlauf, durchgehende Verbindungen),
	// je Weiterfahrt eine Liste – beim Flügelzug eine je Zugteil. Wer dorthin will, steigt schon hier ein
	// und wird am Endhalt an die Weiterfahrt übergeben (Through).
	Ahead [][]string
}

// HaltResult ist das Ergebnis eines Halts.
type HaltResult struct {
	Load        []Group
	Alighted    float64
	Boarded     float64 // alle Einsteiger, auch durchfahrende (ThroughIn)
	Transferred float64 // davon steigen hier um
	Left        float64 // wollten mit, passten aber nicht mehr hinein (Zug voll)
	Revenue     float64 // Euro für die Fahrgäste, die hier ausgestiegen sind (bzw. übergeben wurden)
	ThroughOut  float64 // Endhalt: an die Weiterfahrt übergeben (nicht ausgestiegen)
	ThroughIn   float64 // davon eingestiegen, die schon im Zug saßen (aus der vorigen Fahrt übergeben)
}

// FareBase: Grundpreis eines Fahrscheins (Euro). Durchfahrende zahlen ihn nur einmal.
const FareBase = 2.5

// Halt: Aussteigen (und Bezahlen), Umsteigen, Einsteigen.
func (e *Engine) Halt(in HaltInput) HaltResult {
	e.mu.Lock()
	defer e.mu.Unlock()
	res := HaltResult{}
	key := ""
	if in.Index < len(in.Halts) {
		key = in.Halts[in.Index]
	}
	here := e.nodes[key]

	// 1. Aussteigen
	var stay []Group
	var arrived []Group
	for _, g := range in.Load {
		if g.To == key {
			arrived = append(arrived, g)
			continue
		}
		stay = append(stay, g)
	}
	for _, g := range arrived {
		res.Alighted += g.N
		if from := e.nodes[g.From]; from != nil && here != nil {
			res.Revenue += g.N * Fare(Kilometers(from.Station, here.Station)) * fareFactor(from, here, g.Level)
		}
	}

	// 2. Umsteigen: ein Teil der Angekommenen fährt von hier (oder einer nahen Station,
	// auch einer anderen Verkehrsart) weiter – aber nicht zu Halten dieser Fahrt.
	if here != nil {
		exclude := map[string]bool{}
		for _, h := range in.Halts {
			exclude[h] = true
		}
		for _, l := range in.Ahead { // auch nicht dorthin, wohin derselbe Zug weiterfährt
			for _, h := range l {
				exclude[h] = true
			}
		}
		for _, g := range arrived {
			if g.Level >= MaxLevel {
				continue
			}
			res.Transferred += e.transfer(here, g, exclude, in.Now)
		}
	}

	// 3. Einsteigen: Wartende zu späteren Halten dieser Fahrt
	load := stay
	if here != nil && in.Index+1 < len(in.Halts) {
		// Nur Ziele bis zur nächsten Wiederkehr dieser Station (bzw. ihres Umsteigeknotens):
		// Wer weiter will, fährt nicht erst in die Gegenrichtung, sondern steigt beim nächsten
		// Durchgang ein.
		dests := e.boardingDests(in)
		later := map[string]bool{}
		for _, h := range dests {
			later[h] = true
		}
		type cand struct {
			k poolKey
			p *pool
		}
		if in.Historic { // Ausflügler-Pools anlegen, damit sie von nun an entstehen
			for _, d := range dests {
				k := poolKey{key, d, excursionLevel}
				if e.reach[key][d] != nil && e.poolOf(k) == nil {
					e.setPool(k, &pool{T: in.Now})
				}
			}
		}
		var cands []cand
		waiting := 0.0
		for k, p := range e.pools[key] {
			if !later[k.To] || (k.Level == excursionLevel && !in.Historic) {
				continue
			}
			e.advance(k, p, in.Now)
			if p.W >= minGroup {
				cands = append(cands, cand{k, p})
				waiting += p.W
			}
		}
		free := float64(in.Capacity) - sum(load)
		share := 1.0
		if waiting > free {
			share = math.Max(0, free) / waiting
		}
		sort.Slice(cands, func(i, j int) bool { return lessKey(cands[i].k, cands[j].k) })
		for _, c := range cands {
			n := c.p.W * share
			if n < minGroup {
				continue
			}
			if c.p.Th > 0 { // Durchfahrende steigen anteilig mit ein
				th := math.Min(c.p.Th, c.p.Th*share)
				c.p.Th -= th
				res.ThroughIn += th
			}
			c.p.W -= n
			res.Boarded += n
			load = addGroup(load, Group{From: c.k.From, To: c.k.To, Level: c.k.Level, N: n})
		}
		boarded := res.Boarded
		res.Left = math.Max(0, waiting-boarded)
		e.noteBoarding(key, boarded, res.Left, in.Now)
		e.noteServed(key, dests, in.Now)
		for _, d := range dests {
			e.addRelDeparture(key, d, in.Now, in.Player)
			if in.Historic {
				e.addHistoricDeparture(key, d, in.Now)
			}
		}
	}
	// 4. Endhalt: Wer noch im Zug sitzt, fährt mit der Weiterfahrt desselben Zuges (Umlauf, Flügelzug)
	// weiter. Er wartet so lange am Halt; der Grundpreis ist schon bezahlt, berechnet wird nur die
	// Strecke bis hier.
	if here != nil && in.Index == len(in.Halts)-1 {
		for _, g := range load {
			k := poolKey{key, g.To, g.Level}
			p := e.poolOf(k)
			if p == nil {
				p = &pool{T: in.Now}
				e.setPool(k, p)
			}
			e.advance(k, p, in.Now)
			p.W += g.N
			p.Th += g.N
			res.ThroughOut += g.N
			if from := e.nodes[g.From]; from != nil {
				res.Revenue += g.N * (Fare(Kilometers(from.Station, here.Station)) - FareBase) * fareFactor(from, here, g.Level)
			}
		}
		load = nil
	}
	res.Load = load
	return res
}

// boardingDests: Ziele, zu denen man am Halt einsteigt – in dieser Fahrt und, bei Ahead, in der
// Weiterfahrt desselben Zuges (beim Flügelzug je Zugteil; zusammen).
func (e *Engine) boardingDests(in HaltInput) []string {
	if len(in.Ahead) == 0 {
		return e.destinations(in.Halts, in.Index)
	}
	var out []string
	seen := map[string]bool{}
	for _, l := range in.Ahead {
		halts := append(slices.Clip(in.Halts), l...)
		for _, d := range e.destinations(halts, in.Index) {
			if !seen[d] {
				seen[d] = true
				out = append(out, d)
			}
		}
	}
	return out
}

// transfer verteilt Umsteiger einer angekommenen Gruppe auf die Ziele, die vom
// Umsteigeknoten aus verbunden sind. Liefert die Zahl der Umsteiger.
func (e *Engine) transfer(here *node, g Group, exclude map[string]bool, now float64) float64 {
	type target struct {
		from, to *node
		w        float64
	}
	var targets, long []target
	total, longTotal := 0.0, 0.0
	for _, s := range e.clusters[here.cluster] {
		for dk, pr := range e.reach[s.Key] {
			if exclude[dk] || dk == g.From || pr.to.cluster == here.cluster {
				continue
			}
			km := Kilometers(s.Station, pr.to.Station)
			if w := pr.to.mass * pairFactor(s, pr.to, km); w > 0 {
				targets = append(targets, target{s, pr.to, w})
				total += w
			}
			if w := pr.to.mass * longPart(s, pr.to, km); w > 0 {
				long = append(long, target{s, pr.to, w})
				longTotal += w
			}
		}
	}
	if total == 0 {
		return 0
	}
	// 50 % steigen um, wenn es nur ein Ziel gibt, bis 70 % bei zehn und mehr Zielen.
	share := 0.5 + 0.2*math.Min(1, float64(len(targets)-1)/9)
	n := g.N * share
	// Fährt hier Fernverkehr ab, nimmt ihn ein fester Teil der Umsteiger (LongTransferShare).
	nLong := 0.0
	if longTotal > 0 {
		nLong = n * LongTransferShare
	}
	add := func(t target, w float64) {
		k := poolKey{t.from.Key, t.to.Key, g.Level + 1}
		p := e.poolOf(k)
		if p == nil {
			p = &pool{T: now}
			e.setPool(k, p)
		}
		e.advance(k, p, now)
		p.W += w
	}
	for _, t := range targets {
		add(t, (n-nLong)*t.w/total)
	}
	for _, t := range long {
		add(t, nLong*t.w/longTotal)
	}
	return n
}

func sum(gs []Group) float64 {
	s := 0.0
	for _, g := range gs {
		s += g.N
	}
	return s
}

func addGroup(gs []Group, g Group) []Group {
	for i := range gs {
		if gs[i].From == g.From && gs[i].To == g.To && gs[i].Level == g.Level {
			gs[i].N += g.N
			return gs
		}
	}
	return append(gs, g)
}

func lessKey(a, b poolKey) bool {
	if a.To != b.To {
		return a.To < b.To
	}
	return a.Level < b.Level
}

// Waiting beschreibt die Wartenden an einer Station.
type Waiting struct {
	Service   float64        `json:"service"`   // Takt: Mittel der Relationen (0,1 … 1,5), gewichtet nach Nachfrage
	Relations []RelationInfo `json:"relations"` // Takt je Ziel
	Total     float64        `json:"total"`
	ByDest    []WaitingDest  `json:"by_destination"`
	PerDay    float64        `json:"per_day"`          // erwartete neue Fahrgäste je Tag bei heutiger Versorgung
	Connect   Connectivity   `json:"connect"`          // Anbindung und Kapazität
	Factor    float64        `json:"factor"`           // Nachfragefaktor gesamt (Versorgung × Bonus × Abzug)
	Events    []EventInfo    `json:"events,omitempty"` // Veranstaltungen der nächsten 7 Tage
	// Ausflugsverkehr (excursion.go): Ausflugsziel mit Erlebnistarif, wartende Ausflügler (in Total enthalten)
	ExcursionTarget bool    `json:"excursion_target,omitempty"`
	Excursionists   float64 `json:"excursionists,omitempty"`
}

type WaitingDest struct {
	Key  string  `json:"key"`
	Name string  `json:"name"`
	N    float64 `json:"n"`
}

// WaitingAt liefert die Wartenden an einer Station (sortiert nach Anzahl).
func (e *Engine) WaitingAt(key string, now float64) Waiting {
	e.mu.Lock()
	defer e.mu.Unlock()
	w := Waiting{Connect: e.connectivity(key, now)}
	// Takt je Relation; „Takt“ der Station = Mittel der Relationen, gewichtet nach ihrer Nachfrage
	w.Relations = e.relations(key, now)
	base, weighted := 0.0, 0.0
	for _, r := range w.Relations {
		if r.Level > 0 {
			base += r.Demand / r.Level
		}
		weighted += r.Demand
		w.PerDay += r.Demand
	}
	w.Service = ServiceMin
	if base > 0 {
		w.Service = weighted / base
	}
	w.Factor = e.demandFactor(key, now) * w.Service
	if n := e.nodes[key]; n != nil {
		w.Events = UpcomingEvents(n.Venues, now, 7)
	}
	by := map[string]float64{}
	for k, p := range e.pools[key] {
		e.advance(k, p, now)
		by[k.To] += p.W
		w.Total += p.W
		if k.Level == excursionLevel {
			w.Excursionists += p.W
		}
	}
	if n := e.nodes[key]; n != nil {
		w.ExcursionTarget = n.Excursion
	}
	for dk, n := range by {
		name := dk
		if d := e.nodes[dk]; d != nil {
			name = d.Name
		}
		if n >= 0.5 {
			w.ByDest = append(w.ByDest, WaitingDest{dk, name, n})
		}
	}
	sort.Slice(w.ByDest, func(i, j int) bool { return w.ByDest[i].N > w.ByDest[j].N })
	return w
}

// ── Speichern und Laden ──────────────────────────────────────────────────────

type Snapshot struct {
	Pools     []SnapPool     `json:"pools"`
	Relations []SnapRelation `json:"relations,omitempty"` // Takt je Relation (takt.go)
	Historic  []SnapRelation `json:"historic,omitempty"`  // davon historische Züge (excursion.go)
	Quality   []SnapQuality  `json:"quality,omitempty"`
}

type SnapPool struct {
	From  string  `json:"f"`
	To    string  `json:"t"`
	Level int     `json:"l"`
	W     float64 `json:"w"`
	T     float64 `json:"ts"`
	Th    float64 `json:"th,omitempty"` // davon Durchfahrende
}

// Snapshot liefert den Zustand zum Speichern. Fast leere Umsteiger-Pools fallen weg.
func (e *Engine) Snapshot(now float64) Snapshot {
	e.mu.Lock()
	defer e.mu.Unlock()
	var s Snapshot
	for from, ps := range e.pools {
		for k, p := range ps {
			if k.Level > 0 || e.reach[k.From][k.To] == nil {
				e.advance(k, p, now)
				if p.W < 0.05 {
					delete(ps, k)
					continue
				}
			}
			s.Pools = append(s.Pools, SnapPool{k.From, k.To, k.Level, p.W, p.T, p.Th})
		}
		if len(ps) == 0 {
			delete(e.pools, from)
		}
	}
	for k, v := range e.relService {
		if v.D*math.Exp(-(now-v.T)/ServiceMemory) < 0.01 {
			delete(e.relService, k)
			continue
		}
		s.Relations = append(s.Relations, SnapRelation{k.From, k.To, v.D, v.T, v.P})
	}
	for k, v := range e.relHistoric {
		if v.D*math.Exp(-(now-v.T)/ServiceMemory) < 0.01 {
			delete(e.relHistoric, k)
			continue
		}
		s.Historic = append(s.Historic, SnapRelation{k.From, k.To, v.D, v.T, nil})
	}
	for k, q := range e.quality {
		q.decay(now)
		served := map[string]float64{}
		for d, ts := range q.served {
			if now-ts <= ConnectMemory {
				served[d] = ts
			}
		}
		if len(served) == 0 && q.boarded+q.left < 0.5 {
			delete(e.quality, k)
			continue
		}
		s.Quality = append(s.Quality, SnapQuality{k, served, q.boarded, q.left, q.t})
	}
	return s
}

// Restore übernimmt einen gespeicherten Zustand (vor SetRoutes aufrufen).
func (e *Engine) Restore(s Snapshot) {
	e.mu.Lock()
	defer e.mu.Unlock()
	for _, p := range s.Pools {
		e.setPool(poolKey{p.From, p.To, p.Level}, &pool{W: p.W, T: p.T, Th: p.Th})
	}
	for _, v := range s.Relations {
		e.relService[relKey{v.From, v.To}] = &service{D: v.D, T: v.T, P: v.P}
	}
	for _, v := range s.Historic {
		e.relHistoric[relKey{v.From, v.To}] = &service{D: v.D, T: v.T}
	}
	for _, v := range s.Quality {
		served := v.Served
		if served == nil {
			served = map[string]float64{}
		}
		e.quality[v.Key] = &quality{served: served, boarded: v.Boarded, left: v.Left, t: v.T}
	}
}

// WaitingTotals liefert die Wartenden je Station (nur Stationen mit mindestens min Wartenden).
func (e *Engine) WaitingTotals(now, min float64) map[string]float64 {
	e.mu.Lock()
	defer e.mu.Unlock()
	out := map[string]float64{}
	for key, ps := range e.pools {
		total := 0.0
		for k, p := range ps {
			e.advance(k, p, now)
			total += p.W
		}
		if total >= min {
			out[key] = total
		}
	}
	return out
}

// LoadByDestination fasst Fahrgäste im Zug nach Ziel zusammen (sortiert nach Anzahl).
func (e *Engine) LoadByDestination(load []Group) []WaitingDest {
	e.mu.Lock()
	defer e.mu.Unlock()
	by := map[string]float64{}
	for _, g := range load {
		by[g.To] += g.N
	}
	out := []WaitingDest{}
	for k, n := range by {
		if n < 0.5 {
			continue
		}
		name := k
		if d := e.nodes[k]; d != nil {
			name = d.Name
		}
		out = append(out, WaitingDest{k, name, n})
	}
	sort.Slice(out, func(i, j int) bool { return out[i].N > out[j].N })
	return out
}

// destinations: Ziele, zu denen man am Halt i einsteigt – alle späteren Halte bis zur Wiederkehr
// dieser Station bzw. ihres Umsteigeknotens oder einer anderen schon angefahrenen Station (z. B.
// Rundfahrt, Wende im Umlauf: wer weiter will, fährt nicht erst in die Gegenrichtung oder einen Umweg,
// sondern steigt beim nächsten Durchgang ein bzw. um). Halte im selben Umsteigeknoten
// direkt danach (Wendeschleife neben der Endhaltestelle) zählen noch nicht als Wiederkehr – erst,
// wenn der Zug den Knoten zwischendurch verlassen hat. Ziele im eigenen Knoten gibt es nicht.
// Direkt aufeinanderfolgende Halte an derselben Station (zweite Halteposition, etwa „Brühler Garten“
// je Bahnsteigkante) sind ein Halt, keine Wiederkehr.
func (e *Engine) destinations(halts []string, i int) []string {
	if i >= len(halts) {
		return nil
	}
	key := halts[i]
	a := e.nodes[key]
	if a == nil {
		return nil
	}
	var out []string
	left := false
	seen := map[string]bool{}
	prev := key
	for _, h := range halts[i+1:] {
		if h == prev { // dieselbe Station gleich noch einmal
			continue
		}
		prev = h
		n := e.nodes[h]
		if h == key || (n != nil && n.cluster == a.cluster) {
			if left || h == key {
				break
			}
			continue
		}
		if seen[h] { // schon angefahren: wer dorthin will, fährt nicht erst den Umweg mit
			break
		}
		seen[h] = true
		left = true
		if n != nil {
			out = append(out, h)
		}
	}
	return out
}
