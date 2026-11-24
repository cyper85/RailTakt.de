package freight

// Gütermodell – nach dem Muster der Fahrgäste (internal/traffic), aber in Wagenladungen:
//
//   - Ein Kunde, der eine Ware versendet, bietet Chargen zu einigen festen Zielen an (Kunden, die
//     diese Ware empfangen; gewichtet nach Größe und Entfernung).
//   - Je Relation (Quelle → Ziel, Ware) wartet ein Bestand W an Wagenladungen. Er wächst mit der
//     Rate r und verfällt mit τ (deutlich langsamer als Fahrgäste):
//     W(t) = W₀ · e^(−Δt/τ) + r · τ · (1 − e^(−Δt/τ)).
//   - Wird eine Relation bedient, wächst ihre Rate: r = min(rMax, rBase + Wachstum · bedient/M),
//     „bedient“ ist die gleitende Summe abgeholter Wagen über die Zeit M. Wer alles abholt, lässt
//     die Relation bis zur Obergrenze wachsen; wer sie liegen lässt, fällt auf das Grundangebot zurück.
//   - Ein Zug lädt an einer Ladestelle nur Chargen zu Zielen, die er später noch anfährt – und nur in
//     passende Wagen (Schüttgut in Schüttgutwagen usw.). Abgerechnet wird beim Entladen.
//
// Chargen gibt es für alle Relationen, nicht nur für die, die ein Zuglauf verbindet: Der Spieler
// soll sehen, was angeboten wird, und daraus seine Güterlinien bauen.

import (
	"math"
	"sort"
	"sync"
)

// Parameter – an einer Stelle, damit man sie beim Abstimmen findet.
var (
	Tau          = 86400.0     // s Spielzeit (1 Spieltag = 6 echte Stunden): so lange warten Chargen im Mittel
	Memory       = 3 * 86400.0 // s Spielzeit: so lange wirken abgeholte Wagen auf das Angebot nach
	Growth       = 1.3         // > 1: Wer alles abholt, lässt die Relation wachsen
	BaseShare    = 0.15        // Grundangebot ohne Bedienung: Anteil an der Obergrenze …
	BaseMin      = 1.0         // … aber mindestens so viele Wagen je Tag
	MaxDests     = 4           // Ziele je Quelle und Ware
	MinKm, MaxKm = 5.0, 250.0  // Luftlinie zwischen Quelle und Ziel
)

// Customer ist ein Güterkunde aus Sicht des Modells.
type Customer struct {
	Key      string
	Name     string
	Category string
	Lon, Lat float64
	AreaHa   float64
}

// capacity: Wagen je Tag, die ein Kunde je Ware höchstens versendet bzw. gewichtet empfängt.
func (c *Customer) capacity() float64 {
	v := math.Min(50, 2+0.4*c.AreaHa)
	if c.Category == Generic {
		v = math.Min(8, 0.4*v)
	}
	return v
}

func (c *Customer) cat() *Category {
	if cat := CategoryByID(c.Category); cat != nil {
		return cat
	}
	return CategoryByID(Generic)
}

type relKey struct{ From, To, Good string }

type relation struct {
	key    relKey
	from   *Customer
	to     *Customer
	good   *Good
	km     float64
	max    float64 // Wagen je Tag bei voller Bedienung
	base   float64 // Wagen je Tag ohne Bedienung
	served float64 // gleitende Summe abgeholter Wagen
	servT  float64
	W, T   float64 // wartende Wagenladungen, Stand
}

// Engine hält den Zustand des Gütermodells. Alle Methoden sind threadsicher.
type Engine struct {
	mu        sync.Mutex
	customers map[string]*Customer
	from      map[string][]*relation // Quelle → Relationen
	rels      map[relKey]*relation
}

func NewEngine() *Engine {
	return &Engine{customers: map[string]*Customer{}, from: map[string][]*relation{}, rels: map[relKey]*relation{}}
}

// Kilometers: Luftlinie zwischen zwei Punkten.
func Kilometers(lon1, lat1, lon2, lat2 float64) float64 {
	const r = 6371.0
	la1, la2 := lat1*math.Pi/180, lat2*math.Pi/180
	dla, dlo := la2-la1, (lon2-lon1)*math.Pi/180
	h := math.Sin(dla/2)*math.Sin(dla/2) + math.Cos(la1)*math.Cos(la2)*math.Sin(dlo/2)*math.Sin(dlo/2)
	return 2 * r * math.Asin(math.Sqrt(h))
}

// distanceFactor: Kurze Wege fährt man mit dem Lkw, sehr lange werden seltener.
func distanceFactor(km float64) float64 { return (1 - math.Exp(-km/15)) * math.Exp(-km/120) }

// SetCustomers übernimmt die Kunden (nach einem Import) und legt die Relationen an.
// Bestehende Relationen behalten ihren Stand.
func (e *Engine) SetCustomers(now float64, customers []Customer) {
	e.mu.Lock()
	defer e.mu.Unlock()
	cs := make(map[string]*Customer, len(customers))
	list := make([]*Customer, 0, len(customers))
	for i := range customers {
		c := &customers[i]
		if _, dup := cs[c.Key]; dup {
			continue
		}
		cs[c.Key] = c
		list = append(list, c)
	}
	sort.Slice(list, func(i, j int) bool { return list[i].Key < list[j].Key })
	consumers := map[string][]*Customer{}
	for _, c := range list {
		for _, g := range c.cat().Consumes {
			consumers[g] = append(consumers[g], c)
		}
	}

	from := map[string][]*relation{}
	rels := map[relKey]*relation{}
	for _, a := range list {
		for _, gid := range a.cat().Produces {
			good := GoodByID(gid)
			if good == nil {
				continue
			}
			type cand struct {
				d      *Customer
				km, wt float64
			}
			var cands []cand
			for _, d := range consumers[gid] {
				if d == a {
					continue
				}
				km := Kilometers(a.Lon, a.Lat, d.Lon, d.Lat)
				if km < MinKm || km > MaxKm {
					continue
				}
				cands = append(cands, cand{d, km, d.capacity() * distanceFactor(km)})
			}
			sort.Slice(cands, func(i, j int) bool {
				if cands[i].wt != cands[j].wt {
					return cands[i].wt > cands[j].wt
				}
				return cands[i].d.Key < cands[j].d.Key
			})
			if len(cands) > MaxDests {
				cands = cands[:MaxDests]
			}
			total := 0.0
			for _, c := range cands {
				total += c.wt
			}
			for _, c := range cands {
				k := relKey{a.Key, c.d.Key, gid}
				r := e.rels[k]
				fresh := r == nil
				if fresh {
					r = &relation{key: k, T: now, servT: now}
				}
				r.from, r.to, r.good, r.km = a, c.d, good, c.km
				r.max = a.capacity() * c.wt / total
				r.base = math.Max(BaseMin, BaseShare*r.max)
				r.max = math.Max(r.max, r.base)
				if fresh {
					r.W = r.base * Tau / 86400 // neue Relation: gleich mit dem Grundangebot starten
				}
				rels[k] = r
				from[a.Key] = append(from[a.Key], r)
			}
		}
	}
	e.customers, e.from, e.rels = cs, from, rels
}

// rate: Wagen je Sekunde Spielzeit.
func (r *relation) rate(t float64) float64 {
	served := r.served * math.Exp(-(t-r.servT)/Memory)
	perDay := math.Min(r.max, r.base+Growth*served*86400/Memory)
	return math.Max(r.base, perDay) / 86400
}

func (r *relation) advance(t float64) {
	if t <= r.T {
		return
	}
	// Die Rate ändert sich langsam (Tage) – in Tagesschritten rechnen genügt.
	for r.T < t {
		end := math.Min(t, r.T+86400)
		x := math.Exp(-(end - r.T) / Tau)
		r.W = r.W*x + r.rate(r.T)*Tau*(1-x)
		r.T = end
	}
}

func (r *relation) serve(n int, t float64) {
	r.served = r.served*math.Exp(-(t-r.servT)/Memory) + float64(n)
	r.servT = t
}

// Lot sind Wagenladungen im Zug mit gleicher Quelle, gleichem Ziel und gleicher Ware.
type Lot struct {
	From string `json:"f"`
	To   string `json:"t"`
	Good string `json:"g"`
	N    int    `json:"n"`
}

// HaltInput beschreibt einen Halt einer Fahrt.
type HaltInput struct {
	Now      float64
	Halts    []string // Stationsschlüssel aller Halte der Fahrt
	Index    int
	Load     []Lot
	Capacity map[string]int // Güterwagen je Ladegattung
}

// HaltResult ist das Ergebnis eines Halts.
type HaltResult struct {
	Load     []Lot
	Unloaded int
	Loaded   int
	Revenue  float64 // Euro für die hier entladenen Wagen
}

// Halt: Entladen (und Abrechnen), dann Beladen.
func (e *Engine) Halt(in HaltInput) HaltResult {
	e.mu.Lock()
	defer e.mu.Unlock()
	res := HaltResult{}
	key := ""
	if in.Index < len(in.Halts) {
		key = in.Halts[in.Index]
	}
	here := e.customers[key]
	var load []Lot
	for _, l := range in.Load {
		if l.To != key || key == "" {
			load = append(load, l)
			continue
		}
		res.Unloaded += l.N
		if g, from := GoodByID(l.Good), e.customers[l.From]; g != nil && from != nil && here != nil {
			res.Revenue += float64(l.N) * g.Freight(Kilometers(from.Lon, from.Lat, here.Lon, here.Lat))
		}
	}
	if here == nil || len(in.Capacity) == 0 || in.Index+1 >= len(in.Halts) {
		res.Load = load
		return res
	}

	// Ziele bis zur Wiederkehr dieser Ladestelle (sonst fährt die Charge erst in die Gegenrichtung)
	later := map[string]bool{}
	for _, h := range in.Halts[in.Index+1:] {
		if h == key {
			break
		}
		later[h] = true
	}
	free := map[Cargo]int{}
	for c, n := range in.Capacity {
		free[Cargo(c)] += n
	}
	for _, l := range load {
		if g := GoodByID(l.Good); g != nil {
			free[g.Cargo] -= l.N
		}
	}
	var cands []*relation
	for _, r := range e.from[key] {
		if later[r.key.To] && free[r.good.Cargo] > 0 {
			r.advance(in.Now)
			if r.W >= 1 {
				cands = append(cands, r)
			}
		}
	}
	sort.Slice(cands, func(i, j int) bool { return lessRel(cands[i].key, cands[j].key) })
	taken := map[*relation]int{}
	// Wagen für Wagen an die Relation mit den meisten Wartenden – so wird bei knappem Platz
	// gerecht aufgeteilt.
	for {
		var best *relation
		for _, r := range cands {
			left := r.W - float64(taken[r])
			if free[r.good.Cargo] > 0 && left >= 1 && (best == nil || left > best.W-float64(taken[best])) {
				best = r
			}
		}
		if best == nil {
			break
		}
		taken[best]++
		free[best.good.Cargo]--
	}
	for _, r := range cands {
		n := taken[r]
		if n == 0 {
			continue
		}
		r.W -= float64(n)
		r.serve(n, in.Now)
		res.Loaded += n
		load = addLot(load, Lot{From: r.key.From, To: r.key.To, Good: r.key.Good, N: n})
	}
	res.Load = load
	return res
}

func addLot(ls []Lot, l Lot) []Lot {
	for i := range ls {
		if ls[i].From == l.From && ls[i].To == l.To && ls[i].Good == l.Good {
			ls[i].N += l.N
			return ls
		}
	}
	return append(ls, l)
}

func lessRel(a, b relKey) bool {
	if a.To != b.To {
		return a.To < b.To
	}
	return a.Good < b.Good
}

// ── Anzeige ──────────────────────────────────────────────────────────────────

// Offer ist eine angebotene Relation an einer Ladestelle.
type Offer struct {
	To     string  `json:"to"`
	ToName string  `json:"to_name"`
	Good   string  `json:"good"`
	Name   string  `json:"good_name"`
	Cargo  Cargo   `json:"cargo"`
	Km     float64 `json:"km"`
	Wagons float64 `json:"wagons"`  // wartende Wagenladungen
	PerDay float64 `json:"per_day"` // heutiges Angebot je Spieltag
	Max    float64 `json:"max"`     // Obergrenze je Spieltag
	Pay    float64 `json:"pay"`     // Fracht je Wagen in Euro
}

// Info beschreibt einen Kunden für die Anzeige.
type Info struct {
	Key      string   `json:"key"`
	Name     string   `json:"name"`
	Category string   `json:"category"`
	Label    string   `json:"label"`
	Produces []string `json:"produces"`
	Consumes []string `json:"consumes"`
	Offers   []Offer  `json:"offers"`
	Waiting  float64  `json:"waiting"` // wartende Wagenladungen insgesamt
}

// InfoAt liefert Angebot und Bedarf eines Kunden (ok = false, wenn es ihn nicht gibt).
func (e *Engine) InfoAt(key string, now float64) (Info, bool) {
	e.mu.Lock()
	defer e.mu.Unlock()
	c := e.customers[key]
	if c == nil {
		return Info{}, false
	}
	cat := c.cat()
	info := Info{Key: c.Key, Name: c.Name, Category: cat.ID, Label: cat.Label,
		Produces: nonNil(cat.Produces), Consumes: nonNil(cat.Consumes), Offers: []Offer{}}
	for _, r := range e.from[key] {
		r.advance(now)
		info.Waiting += r.W
		info.Offers = append(info.Offers, Offer{
			To: r.key.To, ToName: r.to.Name, Good: r.good.ID, Name: r.good.Name, Cargo: r.good.Cargo,
			Km: math.Round(r.km), Wagons: math.Floor(r.W*10) / 10, PerDay: r.rate(now) * 86400, Max: r.max,
			Pay: math.Round(r.good.Freight(r.km)),
		})
	}
	sort.Slice(info.Offers, func(i, j int) bool { return info.Offers[i].Wagons > info.Offers[j].Wagons })
	return info, true
}

// WaitingTotals: wartende Wagenladungen je Kunde (nur ab min).
func (e *Engine) WaitingTotals(now, min float64) map[string]float64 {
	e.mu.Lock()
	defer e.mu.Unlock()
	out := map[string]float64{}
	for key, rs := range e.from {
		total := 0.0
		for _, r := range rs {
			r.advance(now)
			total += r.W
		}
		if total >= min {
			out[key] = total
		}
	}
	return out
}

// NameOf liefert den Namen eines Kunden (oder den Schlüssel).
func (e *Engine) NameOf(key string) string {
	e.mu.Lock()
	defer e.mu.Unlock()
	if c := e.customers[key]; c != nil {
		return c.Name
	}
	return key
}

func nonNil(s []string) []string {
	if s == nil {
		return []string{}
	}
	return s
}

// ── Speichern und Laden ──────────────────────────────────────────────────────

type Snapshot struct {
	Rels []SnapRel `json:"rels"`
}

type SnapRel struct {
	From   string  `json:"f"`
	To     string  `json:"t"`
	Good   string  `json:"g"`
	W      float64 `json:"w"`
	T      float64 `json:"ts"`
	Served float64 `json:"s"`
	ServT  float64 `json:"st"`
}

// Snapshot liefert den Zustand zum Speichern.
func (e *Engine) Snapshot() Snapshot {
	e.mu.Lock()
	defer e.mu.Unlock()
	s := Snapshot{Rels: []SnapRel{}}
	for k, r := range e.rels {
		s.Rels = append(s.Rels, SnapRel{k.From, k.To, k.Good, r.W, r.T, r.served, r.servT})
	}
	sort.Slice(s.Rels, func(i, j int) bool {
		a, b := s.Rels[i], s.Rels[j]
		if a.From != b.From {
			return a.From < b.From
		}
		return lessRel(relKey{a.From, a.To, a.Good}, relKey{b.From, b.To, b.Good})
	})
	return s
}

// Restore übernimmt einen gespeicherten Zustand (vor SetCustomers aufrufen).
func (e *Engine) Restore(s Snapshot) {
	e.mu.Lock()
	defer e.mu.Unlock()
	for _, r := range s.Rels {
		k := relKey{r.From, r.To, r.Good}
		e.rels[k] = &relation{key: k, W: r.W, T: r.T, served: r.Served, servT: r.ServT}
	}
}
