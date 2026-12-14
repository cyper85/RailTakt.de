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
	"slices"
	"sort"
	"sync"

	"trainsimulator/internal/geo"

	"trainsimulator/internal/uf"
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

// Übergabepunkte (Übergabebahnhöfe mit Güterverkehr, cmd/server) und Umschlagplätze (9b, nodes.go).
var (
	GatewayMax       = 10.0  // Wagen je Tag je Ware höchstens ohne Korridor (Customer.Max; wächst mit der Bedienung)
	GatewayOutsideKm = 100.0 // Weg außerhalb ohne Korridor
	GatewayBaseShare = 0.05  // Grundangebot ohne Bedienung (statt BaseShare)
	GatewayWeight    = 4.0   // Gewicht als Ziel eines Kunden (wie ein mittlerer Kunde, ohne Entfernungsabschlag)
	GatewayDests     = 2     // zusätzliche Ziele je Quelle: Übergabepunkte (Fernverkehrsgüter; sonst 1)
	OutsideShare     = 0.3   // Übergabezuschlag: Anteil des Kilometersatzes für den Weg außerhalb
	TransitMax       = 20.0  // Transit zwischen zwei Übergabepunkten mit Korridor: Wagen je Tag höchstens
	TransitMinKm     = 100.0 // … nur über größere Entfernungen
	TransitDests     = 3     // … zu so vielen anderen Übergabepunkten je Ware
	TransitGoods     = []string{"container", "autos", "chemie", "stahl"}
	HubFactor        = 0.6                 // über einen Umschlagplatz nur, wenn er höchstens so nah am Ziel liegt (Anteil)
	HubMinKm         = 5.0                 // … und mindestens so weit vom Ladeort entfernt ist
	HubDelay         = 1800.0              // s Spielzeit Umschlag, bis die Ladung weiter kann
	HubKeep          = 2 * 86400.0         // s Spielzeit: so lange wartet umgeschlagene Ladung höchstens
	TransferDelay    = 3600.0              // s Spielzeit Umladen zwischen zwei Spurweiten
	TransferFee      = 40.0 * FreightScale // Euro je Wagen fürs Umladen (zieht der Abschnitt bis zur Umladestelle ab)
	LiftDelay        = 1800.0              // s Spielzeit: Wagen auf der Güterbühne einer Standseilbahn
)

// Arten von Kunden.
const (
	KindGateway  = "gateway"  // Übergabepunkt: Quelle und Senke für alles außerhalb des Spielgebiets
	KindHub      = "hub"      // Umschlagplatz: abgelieferte Ladung geht von dort weiter zum Ziel
	KindTransfer = "transfer" // Umladestelle zwischen zwei Spurweiten (Gleisnetzen), siehe Link
)

// Link: Von einer Umladestelle kommt Ladung auf die Station Key im Güternetz Net (dieselbe Station
// mit Gleisen zweier Spurweiten oder ein Nachbarbahnhof der anderen Spurweite).
type Link struct {
	Key  string
	Net  int
	Lift bool // Standseilbahn mit Güterbühne: der Wagen fährt mit – kürzer und ohne Umladegebühr
}

// Customer ist ein Güterkunde aus Sicht des Modells.
type Customer struct {
	Key       string
	Name      string
	Category  string
	Lon, Lat  float64
	AreaHa    float64
	Kind      string   // "" (Kunde), KindGateway oder KindHub
	OutsideKm float64  // Übergabepunkt: Weg außerhalb des Spielgebiets (für den Zuschlag)
	Goods     []string // Übergabepunkt: Waren (leer = alle)
	Max       float64  // Übergabepunkt: Wagen je Tag je Ware höchstens (0 = GatewayMax)
	Transit   bool     // Übergabepunkt eines Korridors: Transit zu anderen solchen
	// Nets: Güternetze, an denen der Kunde liegt (leer = unbekannt, gilt als überall erreichbar).
	// Ziele gibt es nur im selben Netz oder in einem, das über Umladestellen erreichbar ist.
	Nets []int
	// Links: Umladestelle (auch an einem Umschlagplatz möglich) – wohin die Ladung umgeladen wird.
	Links []Link
}

// capacity: Wagen je Tag, die ein Kunde je Ware höchstens versendet bzw. gewichtet empfängt.
func (c *Customer) capacity() float64 {
	if c.Kind == KindGateway {
		if c.Max > 0 {
			return c.Max
		}
		return GatewayMax
	}
	v := math.Min(50, 2+0.4*c.AreaHa)
	if c.Category == Generic {
		v = math.Min(8, 0.4*v)
	}
	return v
}

func (c *Customer) cat() *Category {
	switch c.Kind {
	case KindGateway:
		goods := c.Goods
		if len(goods) == 0 {
			for _, g := range Goods {
				goods = append(goods, g.ID)
			}
		}
		return &Category{ID: "uebergabe", Label: "Übergabepunkt", Produces: goods, Consumes: goods}
	case KindHub:
		return &Category{ID: "umschlag", Label: "Umschlagplatz"}
	case KindTransfer:
		return &Category{ID: "umladen", Label: "Umladestelle (Spurwechsel)"}
	}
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
	// cap: Obergrenze, solange die Relation bedient wird und andere Ziele derselben Quelle und Ware nicht –
	// sie übernimmt deren Anteil (siehe updateCaps); 0 = max.
	cap  float64
	W, T float64 // wartende Wagenladungen, Stand
}

// Engine hält den Zustand des Gütermodells. Alle Methoden sind threadsicher.
type Engine struct {
	mu        sync.Mutex
	customers map[string]*Customer
	from      map[string][]*relation // Quelle → Relationen
	rels      map[relKey]*relation
	stock     map[string][]*batch // Umschlagplatz → umgeschlagene Ladung
	group     map[int]int         // Güternetz → Verbund (über Umladestellen verbundene Netze)
}

func NewEngine() *Engine {
	return &Engine{customers: map[string]*Customer{}, from: map[string][]*relation{}, rels: map[relKey]*relation{},
		stock: map[string][]*batch{}}
}

// Kilometers: Luftlinie zwischen zwei Punkten.
func Kilometers(lon1, lat1, lon2, lat2 float64) float64 {
	return geo.Meters(lon1, lat1, lon2, lat2) / 1000
}

// reachable: Liegen beide Kunden im selben Güternetz oder in Netzen, die Umladestellen verbinden?
// Ohne Netzangabe gilt ein Kunde als erreichbar (Tests, ältere Aufrufer).
func (e *Engine) reachable(a, b *Customer) bool {
	if len(a.Nets) == 0 || len(b.Nets) == 0 {
		return true
	}
	for _, x := range a.Nets {
		for _, y := range b.Nets {
			if e.groupOf(x) == e.groupOf(y) {
				return true
			}
		}
	}
	return false
}

func (e *Engine) groupOf(net int) int {
	if g, ok := e.group[net]; ok {
		return g
	}
	return net
}

// onNet: Liegt der Kunde am Güternetz net (unbekannt = ja)?
func onNet(c *Customer, net int) bool {
	return net == 0 || len(c.Nets) == 0 || slices.Contains(c.Nets, net)
}

// buildGroups verbindet die Güternetze über die Umladestellen zu Verbünden.
func buildGroups(list []*Customer) map[int]int {
	sets := uf.NewOrdered(func(a, b int) bool { return a < b })
	for _, c := range list {
		for _, n := range c.Nets {
			sets.Add(n)
			for _, l := range c.Links {
				sets.Union(n, l.Net)
			}
		}
	}
	out := map[int]int{}
	for _, n := range sets.Elements() {
		out[n] = sets.Find(n)
	}
	return out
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
	e.group = buildGroups(list)
	consumers := map[string][]*Customer{}
	for _, c := range list {
		for _, g := range c.cat().Consumes {
			consumers[g] = append(consumers[g], c)
		}
	}

	from := map[string][]*relation{}
	rels := map[relKey]*relation{}
	// add legt eine Relation an bzw. übernimmt ihren Stand; max = Wagen je Tag bei voller Bedienung.
	add := func(a, d *Customer, good *Good, km, max float64) {
		k := relKey{a.Key, d.Key, good.ID}
		r := e.rels[k]
		fresh := r == nil
		if fresh {
			r = &relation{key: k, T: now, servT: now}
		}
		r.from, r.to, r.good, r.km = a, d, good, tripKm(a, d, km)
		share := BaseShare
		if a.Kind == KindGateway || d.Kind == KindGateway {
			share = GatewayBaseShare
		}
		r.max = max
		r.base = math.Max(BaseMin, share*r.max)
		r.max = math.Max(r.max, r.base)
		if fresh {
			r.W = r.base * Tau / 86400 // neue Relation: gleich mit dem Grundangebot starten
		}
		rels[k] = r
		from[a.Key] = append(from[a.Key], r)
	}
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
			var cands, gws []cand // Ziele im Gebiet bzw. Übergabepunkte (eigene Plätze)
			far := slices.Contains(TransitGoods, gid)
			for _, d := range consumers[gid] {
				if d == a || (a.Kind == KindGateway && d.Kind == KindGateway) || !e.reachable(a, d) { // Transit: siehe unten
					continue
				}
				km := Kilometers(a.Lon, a.Lat, d.Lon, d.Lat)
				if km < MinKm || km > MaxKm {
					continue
				}
				if d.Kind == KindGateway { // Ziel außerhalb: ohne Entfernungsabschlag
					wt := GatewayWeight
					if far { // Fernverkehrsgüter gehen vor allem in die Ferne (Seehäfen)
						wt *= 3
					}
					gws = append(gws, cand{d, km, wt})
					continue
				}
				wt := d.capacity() * distanceFactor(km)
				if a.Kind == KindGateway { // von außerhalb: der Weg im Gebiet ist nur ein Teil
					wt = d.capacity() * 0.5
				}
				cands = append(cands, cand{d, km, wt})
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
			// Übergabepunkte: Fernverkehrsgüter zu denen mit dem längsten Weg nach draußen (Seehäfen),
			// andere Waren zum nächsten
			sort.Slice(gws, func(i, j int) bool {
				a, b := gws[i], gws[j]
				if far && a.d.OutsideKm != b.d.OutsideKm {
					return a.d.OutsideKm > b.d.OutsideKm
				}
				if a.km != b.km {
					return a.km < b.km
				}
				return a.d.Key < b.d.Key
			})
			n := 1
			if far {
				n = GatewayDests
			}
			cands = append(cands, gws[:min(n, len(gws))]...)
			total := 0.0
			for _, c := range cands {
				total += c.wt
			}
			for _, c := range cands {
				add(a, c.d, good, c.km, a.capacity()*c.wt/total)
			}
		}
	}
	// Transit zwischen Übergabepunkten mit Korridor: begrenzt, nur Fernverkehrsgüter über größere Entfernungen
	for _, a := range list {
		if a.Kind != KindGateway || !a.Transit {
			continue
		}
		for _, gid := range TransitGoods {
			good := GoodByID(gid)
			if good == nil || !slices.Contains(a.cat().Produces, gid) {
				continue
			}
			var dests []*Customer
			for _, d := range consumers[gid] {
				if d != a && d.Kind == KindGateway && d.Transit && e.reachable(a, d) && Kilometers(a.Lon, a.Lat, d.Lon, d.Lat) >= TransitMinKm {
					dests = append(dests, d)
				}
			}
			sort.Slice(dests, func(i, j int) bool { // die weitesten zuerst – Transit lohnt über lange Wege
				ki, kj := Kilometers(a.Lon, a.Lat, dests[i].Lon, dests[i].Lat), Kilometers(a.Lon, a.Lat, dests[j].Lon, dests[j].Lat)
				if ki != kj {
					return ki > kj
				}
				return dests[i].Key < dests[j].Key
			})
			if len(dests) > TransitDests {
				dests = dests[:TransitDests]
			}
			for _, d := range dests {
				add(a, d, good, Kilometers(a.Lon, a.Lat, d.Lon, d.Lat), TransitMax)
			}
		}
	}
	e.customers, e.from, e.rels = cs, from, rels
}

// tripKm: Entfernung für die Fracht – Luftlinie im Spielgebiet plus der Übergabezuschlag für den
// Weg außerhalb (Anteil OutsideShare an den Kilometern hinter einem Übergabepunkt).
func tripKm(a, b *Customer, km float64) float64 {
	return km + OutsideShare*(a.OutsideKm+b.OutsideKm)
}

// rate: Wagen je Sekunde Spielzeit.
func (r *relation) rate(t float64) float64 {
	served := r.served * math.Exp(-(t-r.servT)/Memory)
	perDay := math.Min(math.Max(r.max, r.cap), r.base+Growth*served*86400/Memory)
	return math.Max(r.base, perDay) / 86400
}

// advance führt die wartende Ladung bis t nach. Eine angefangene Wagenladung verfällt nicht – sie wächst,
// bis der Wagen voll ist und abgeholt werden kann; verfallen (Zeitkonstante Tau) kann nur, was darüber
// hinaus bereitsteht. Sonst käme eine Relation mit weniger als einem Wagen je Tau nie auf einen ganzen
// Wagen (Gleichgewicht W = Rate · Tau < 1) und würde nach dem ersten Abholen nie wieder bedient.
func (r *relation) advance(t float64) {
	if t <= r.T {
		return
	}
	// Die Rate ändert sich langsam (Tage) – in Tagesschritten rechnen genügt.
	for r.T < t {
		end := math.Min(t, r.T+86400)
		rate := r.rate(r.T)
		if r.W < 1 { // bis zur ersten vollen Wagenladung: kein Verfall
			if rate <= 0 {
				r.T = end
				continue
			}
			if full := r.T + (1-r.W)/rate; full < end {
				r.W, r.T = 1, full
				continue
			}
			r.W += rate * (end - r.T)
			r.T = end
			continue
		}
		x := math.Exp(-(end - r.T) / Tau)
		r.W = 1 + (r.W-1)*x + rate*Tau*(1-x)
		r.T = end
	}
}

// isServed: zuletzt abgeholt (abklingend gezählt, siehe servedMin)?
func (r *relation) isServed(t float64) bool {
	return r.served*math.Exp(-(t-r.servT)/Memory) >= servedMin
}

// updateCaps: Bedienung bündelt die Ware. Eine Quelle verteilt ihre Liefermenge je Ware auf mehrere Ziele
// (max je Relation). Werden nur einige davon bedient, übernehmen diese – anteilig nach ihrem max – den
// Anteil der übrigen: Wer zuverlässig abholt, bekommt mehr Aufträge. Insgesamt bleibt es bei der
// Liefermenge der Quelle. Vor dem Rechnen mit den Relationen einer Quelle aufrufen.
func (e *Engine) updateCaps(src string, t float64) {
	type sums struct{ served, unserved float64 }
	byGood := map[string]*sums{}
	for _, r := range e.from[src] {
		s := byGood[r.key.Good]
		if s == nil {
			s = &sums{}
			byGood[r.key.Good] = s
		}
		if r.isServed(t) {
			s.served += r.max
		} else {
			s.unserved += r.max
		}
	}
	for _, r := range e.from[src] {
		s := byGood[r.key.Good]
		r.cap = 0
		if r.isServed(t) && s.served > 0 {
			r.cap = r.max + s.unserved*r.max/s.served
		}
	}
}

func (r *relation) serve(n int, t float64) {
	r.served = r.served*math.Exp(-(t-r.servT)/Memory) + float64(n)
	r.servT = t
}

// Lot sind Wagenladungen im Zug mit gleicher Quelle, gleichem Ziel und gleicher Ware. Via: Sie
// fahren nur bis zu diesem Umschlagplatz und gehen dort weiter; Leg: wo dieser Abschnitt begann
// (leer = an der Quelle).
type Lot struct {
	From string `json:"f"`
	To   string `json:"t"`
	Good string `json:"g"`
	N    int    `json:"n"`
	Via  string `json:"v,omitempty"`
	Leg  string `json:"l,omitempty"`
}

// legStart: Anfang des Abschnitts, den die Ladung gerade fährt.
func (l Lot) legStart() string {
	if l.Leg != "" {
		return l.Leg
	}
	return l.From
}

// batch: umgeschlagene Wagenladungen, die an einem Umschlagplatz auf die Weiterfahrt warten.
type batch struct {
	From, To, Good string
	N              int
	Ready, Expire  float64 // ab wann sie weiter können, bis wann sie warten
	Net            int     // Güternetz, auf dem sie weiterfährt (0 = jedes, z. B. am Umschlagplatz)
}

// HaltInput beschreibt einen Halt einer Fahrt.
type HaltInput struct {
	Now      float64
	Halts    []string // Stationsschlüssel aller Halte der Fahrt
	Index    int
	Load     []Lot
	Capacity map[string]int // Güterwagen je Ladegattung
	Net      int            // Güternetz, auf dem der Zug fährt (0 = unbekannt)
}

// HaltResult ist das Ergebnis eines Halts.
type HaltResult struct {
	Load     []Lot
	Unloaded int
	Loaded   int
	Revenue  float64 // Euro für die hier entladenen Wagen
}

// legPay: Fracht für einen Abschnitt; den Grundbetrag fürs Be- und Entladen gibt es nur einmal je
// Ladung (im ersten Abschnitt) – Umschlagen soll nicht mehr einbringen als die direkte Fahrt.
func (e *Engine) legPay(l Lot, here *Customer) float64 {
	g, start := GoodByID(l.Good), e.customers[l.legStart()]
	if g == nil || start == nil || here == nil {
		return 0
	}
	pay := g.Freight(tripKm(start, here, Kilometers(start.Lon, start.Lat, here.Lon, here.Lat)))
	if l.Leg != "" && l.Leg != l.From {
		pay -= FreightScale * freightBase
	}
	return float64(l.N) * pay
}

// hubFor: der Umschlagplatz unter den späteren Halten, über den eine Ladung von here zum Ziel to
// deutlich näher kommt (höchstens HubFactor der Luftlinie, mindestens HubMinKm entfernt) – der
// nächste am Ziel; "" = keiner.
func (e *Engine) hubFor(here *Customer, to string, later map[string]bool) string {
	dest := e.customers[to]
	if dest == nil || here == nil {
		return ""
	}
	direct := Kilometers(here.Lon, here.Lat, dest.Lon, dest.Lat)
	best, bestKm := "", math.Inf(1)
	for k := range later {
		h := e.customers[k]
		if h == nil || h.Kind != KindHub || h == here {
			continue
		}
		rest := Kilometers(h.Lon, h.Lat, dest.Lon, dest.Lat)
		if rest > HubFactor*direct || Kilometers(here.Lon, here.Lat, h.Lon, h.Lat) < HubMinKm {
			continue
		}
		if rest < bestKm || (rest == bestKm && k < best) {
			best, bestKm = k, rest
		}
	}
	return best
}

// transferFor: die Umladestelle unter den späteren Halten, über die eine Ladung aus dem Netz net zum
// Ziel to kommt (ein Link in ein anderes Netz desselben Verbunds) – die mit dem kürzesten Rest; "" = keine.
func (e *Engine) transferFor(net int, to string, later map[string]bool) string {
	dest := e.customers[to]
	if dest == nil {
		return ""
	}
	best, bestKm := "", math.Inf(1)
	for k := range later {
		c := e.customers[k]
		if c == nil || !onNet(c, net) {
			continue
		}
		if l, ok := e.linkTo(c, net, dest); ok {
			far := e.customers[l.Key]
			if far == nil {
				continue
			}
			rest := Kilometers(far.Lon, far.Lat, dest.Lon, dest.Lat)
			if rest < bestKm || (rest == bestKm && k < best) {
				best, bestKm = k, rest
			}
		}
	}
	return best
}

// linkTo: der Link der Umladestelle c aus dem Netz net in ein anderes Netz, über das dest erreichbar
// ist – bevorzugt direkt in ein Netz des Ziels.
func (e *Engine) linkTo(c *Customer, net int, dest *Customer) (Link, bool) {
	var found Link
	ok := false
	for _, l := range c.Links {
		if l.Net == net || e.groupOf(l.Net) != e.groupOf(destGroupNet(dest, l.Net)) {
			continue
		}
		if slices.Contains(dest.Nets, l.Net) {
			return l, true
		}
		if !ok {
			found, ok = l, true
		}
	}
	return found, ok
}

// destGroupNet: ein Netz des Ziels (für den Verbundvergleich) – möglichst net selbst.
func destGroupNet(dest *Customer, net int) int {
	if len(dest.Nets) == 0 || slices.Contains(dest.Nets, net) {
		return net
	}
	return dest.Nets[0]
}

// Halt: Entladen (und Abrechnen), am Umschlagplatz Umschlagen, dann Beladen.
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
		switch {
		case key != "" && l.To == key: // am Ziel
			res.Unloaded += l.N
			res.Revenue += e.legPay(l, here)
		case key != "" && l.Via == key && here != nil && len(here.Links) > 0 && e.customers[l.To] != nil && !onNet(e.customers[l.To], in.Net):
			// umladen auf die andere Spurweite: weiter ab der Station des Links
			lk, ok := e.linkTo(here, in.Net, e.customers[l.To])
			if !ok {
				load = append(load, l)
				continue
			}
			delay, fee := TransferDelay, TransferFee
			if lk.Lift {
				delay, fee = LiftDelay, 0
			}
			res.Unloaded += l.N
			res.Revenue += math.Max(0, e.legPay(l, here)-fee*float64(l.N))
			e.stock[lk.Key] = append(e.stock[lk.Key], &batch{From: l.From, To: l.To, Good: l.Good, N: l.N,
				Ready: in.Now + delay, Expire: in.Now + delay + HubKeep, Net: lk.Net})
		case key != "" && l.Via == key && here != nil && here.Kind == KindHub: // umschlagen
			res.Unloaded += l.N
			res.Revenue += e.legPay(l, here)
			e.stock[key] = append(e.stock[key], &batch{From: l.From, To: l.To, Good: l.Good, N: l.N,
				Ready: in.Now + HubDelay, Expire: in.Now + HubDelay + HubKeep, Net: in.Net})
		default:
			load = append(load, l)
		}
	}
	if here == nil || len(in.Capacity) == 0 || in.Index+1 >= len(in.Halts) {
		res.Load = load
		return res
	}
	e.updateCaps(key, in.Now)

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

	// Kandidaten: Relationen dieser Ladestelle und am Umschlagplatz die umgeschlagene Ladung – jeweils
	// direkt zum Ziel oder über einen späteren Umschlagplatz.
	type cand struct {
		rel            *relation
		b              *batch
		from, to, good string
		via            string
		cargo          Cargo
		avail          float64
	}
	var cands []*cand
	route := func(to string) (via string, ok bool) {
		dest := e.customers[to]
		if dest != nil && !onNet(dest, in.Net) { // anderes Netz: nur über eine Umladestelle
			via = e.transferFor(in.Net, to, later)
			return via, via != ""
		}
		if later[to] {
			return "", true
		}
		via = e.hubFor(here, to, later)
		return via, via != ""
	}
	for _, r := range e.from[key] {
		if free[r.good.Cargo] <= 0 {
			continue
		}
		via, ok := route(r.key.To)
		if !ok {
			continue
		}
		r.advance(in.Now)
		if r.W >= 1 {
			cands = append(cands, &cand{rel: r, from: r.key.From, to: r.key.To, good: r.key.Good, via: via,
				cargo: r.good.Cargo, avail: math.Floor(r.W)})
		}
	}
	e.dropExpired(key, in.Now)
	for _, b := range e.stock[key] {
		g := GoodByID(b.Good)
		if g == nil || b.Ready > in.Now || free[g.Cargo] <= 0 || (b.Net != 0 && in.Net != 0 && b.Net != in.Net) {
			continue
		}
		if via, ok := route(b.To); ok {
			cands = append(cands, &cand{b: b, from: b.From, to: b.To, good: b.Good, via: via, cargo: g.Cargo, avail: float64(b.N)})
		}
	}
	sort.SliceStable(cands, func(i, j int) bool {
		a, b := cands[i], cands[j]
		if a.to != b.to {
			return a.to < b.to
		}
		if a.good != b.good {
			return a.good < b.good
		}
		return a.from < b.from
	})
	taken := map[*cand]int{}
	// Wagen für Wagen an die Kandidaten mit den meisten Wartenden – so wird bei knappem Platz
	// gerecht aufgeteilt.
	for {
		var best *cand
		for _, c := range cands {
			left := c.avail - float64(taken[c])
			if free[c.cargo] > 0 && left >= 1 && (best == nil || left > best.avail-float64(taken[best])) {
				best = c
			}
		}
		if best == nil {
			break
		}
		taken[best]++
		free[best.cargo]--
	}
	for _, c := range cands {
		n := taken[c]
		if n == 0 {
			continue
		}
		lot := Lot{From: c.from, To: c.to, Good: c.good, N: n, Via: c.via}
		if c.rel != nil {
			c.rel.W -= float64(n)
			c.rel.serve(n, in.Now)
		} else {
			c.b.N -= n
			lot.Leg = key // weiter ab dem Umschlagplatz
		}
		res.Loaded += n
		load = addLot(load, lot)
	}
	e.dropExpired(key, in.Now)
	res.Load = load
	return res
}

// dropExpired entfernt leere und zu lange wartende umgeschlagene Ladung.
func (e *Engine) dropExpired(key string, now float64) {
	list := e.stock[key]
	if len(list) == 0 {
		return
	}
	keep := list[:0]
	for _, b := range list {
		if b.N > 0 && b.Expire > now {
			keep = append(keep, b)
		}
	}
	if len(keep) == 0 {
		delete(e.stock, key)
	} else {
		e.stock[key] = keep
	}
}

func addLot(ls []Lot, l Lot) []Lot {
	for i := range ls {
		if ls[i].From == l.From && ls[i].To == l.To && ls[i].Good == l.Good && ls[i].Via == l.Via && ls[i].Leg == l.Leg {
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
	Wagons float64 `json:"wagons"`             // wartende Wagenladungen
	PerDay float64 `json:"per_day"`            // heutiges Angebot je Spieltag
	Max    float64 `json:"max"`                // Obergrenze je Spieltag
	Pay    float64 `json:"pay"`                // Fracht je Wagen in Euro
	Via    bool    `json:"transfer,omitempty"` // umgeschlagene Ladung, die hier auf die Weiterfahrt wartet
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
	e.updateCaps(key, now)
	for _, r := range e.from[key] {
		r.advance(now)
		info.Waiting += r.W
		info.Offers = append(info.Offers, Offer{
			To: r.key.To, ToName: r.to.Name, Good: r.good.ID, Name: r.good.Name, Cargo: r.good.Cargo,
			Km: math.Round(r.km), Wagons: math.Floor(r.W*10) / 10, PerDay: r.rate(now) * 86400, Max: math.Max(r.max, r.cap),
			Pay: math.Round(r.good.Freight(r.km)),
		})
	}
	// Umschlagplatz: was hier auf die Weiterfahrt wartet (je Ziel und Ware)
	e.dropExpired(key, now)
	group := map[[2]string]*Offer{}
	for _, b := range e.stock[key] {
		g, dest := GoodByID(b.Good), e.customers[b.To]
		if g == nil || dest == nil {
			continue
		}
		o := group[[2]string{b.To, b.Good}]
		if o == nil {
			km := tripKm(c, dest, Kilometers(c.Lon, c.Lat, dest.Lon, dest.Lat))
			o = &Offer{To: b.To, ToName: dest.Name, Good: g.ID, Name: g.Name, Cargo: g.Cargo, Km: math.Round(km),
				Pay: math.Round(g.PerKm * km), Via: true}
			group[[2]string{b.To, b.Good}] = o
		}
		o.Wagons += float64(b.N)
		info.Waiting += float64(b.N)
	}
	for _, o := range group {
		info.Offers = append(info.Offers, *o)
	}
	sort.Slice(info.Offers, func(i, j int) bool { return info.Offers[i].Wagons > info.Offers[j].Wagons })
	return info, true
}

// WaitingTotals: wartende Wagenladungen je Kunde (nur ab min).
func (e *Engine) WaitingTotals(now, min float64) map[string]float64 {
	e.mu.Lock()
	defer e.mu.Unlock()
	totals := map[string]float64{}
	for key, rs := range e.from {
		for _, r := range rs {
			r.advance(now)
			totals[key] += r.W
		}
	}
	for key, list := range e.stock { // Umschlagplätze: Ladung, die auf die Weiterfahrt wartet
		for _, b := range list {
			if b.Expire > now {
				totals[key] += float64(b.N)
			}
		}
	}
	out := map[string]float64{}
	for key, total := range totals {
		if total >= min {
			out[key] = total
		}
	}
	return out
}

// WaitingByGood: wartende Wagenladungen je Kunde und Ware (Relationen und umgeschlagene Ladung),
// für den Warenfilter der Karte.
func (e *Engine) WaitingByGood(now float64) map[string]map[string]float64 {
	e.mu.Lock()
	defer e.mu.Unlock()
	out := map[string]map[string]float64{}
	add := func(key, good string, n float64) {
		if out[key] == nil {
			out[key] = map[string]float64{}
		}
		out[key][good] += n
	}
	for key, rs := range e.from {
		for _, r := range rs {
			r.advance(now)
			add(key, r.key.Good, r.W)
		}
	}
	for key, list := range e.stock {
		for _, b := range list {
			if b.Expire > now {
				add(key, b.Good, float64(b.N))
			}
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
	Rels  []SnapRel   `json:"rels"`
	Stock []SnapBatch `json:"stock,omitempty"`
}

// SnapBatch: umgeschlagene Ladung an einem Umschlagplatz.
type SnapBatch struct {
	Hub    string  `json:"h"`
	From   string  `json:"f"`
	To     string  `json:"t"`
	Good   string  `json:"g"`
	N      int     `json:"n"`
	Ready  float64 `json:"r"`
	Expire float64 `json:"e"`
	Net    int     `json:"net,omitempty"`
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
	for hub, list := range e.stock {
		for _, b := range list {
			s.Stock = append(s.Stock, SnapBatch{hub, b.From, b.To, b.Good, b.N, b.Ready, b.Expire, b.Net})
		}
	}
	sort.Slice(s.Stock, func(i, j int) bool {
		a, b := s.Stock[i], s.Stock[j]
		if a.Hub != b.Hub {
			return a.Hub < b.Hub
		}
		return a.Ready < b.Ready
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
	for _, b := range s.Stock {
		e.stock[b.Hub] = append(e.stock[b.Hub], &batch{From: b.From, To: b.To, Good: b.Good, N: b.N, Ready: b.Ready, Expire: b.Expire, Net: b.Net})
	}
}
