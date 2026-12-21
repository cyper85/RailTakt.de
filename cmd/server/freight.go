package main

import (
	"log"
	"math"
	"net/http"
	"slices"
	"sort"
	"strings"
	"sync"

	"trainsimulator/internal/freight"
	"trainsimulator/internal/network"
)

// Güterverkehr: Kunden für die Karte (Ladestellen mit Angebot).
func registerFreightAPI(mux *http.ServeMux, cache *graphCache, econ *economy) {
	registerFlowAPI(mux, econ)
	mux.HandleFunc("GET /api/freight/customers", func(w http.ResponseWriter, r *http.Request) {
		g, err := cache.get(r.Context())
		if err != nil {
			serverError(w, err)
			return
		}
		waiting := econ.cargo.WaitingTotals(gameNow(), 0)
		byGood := econ.cargo.WaitingByGood(gameNow())
		// ganze Wagenladungen je Ware (nur ab einer), für den Warenfilter
		goodsWaiting := func(key string) map[string]float64 {
			out := map[string]float64{}
			for g, n := range byGood[key] {
				if n >= 1 {
					out[g] = math.Floor(n)
				}
			}
			return out
		}
		type customer struct {
			Key      string   `json:"key"`
			Name     string   `json:"name"`
			Category string   `json:"category"` // Art der Ladestelle (Bezeichnung in der Spielersprache: fcat.<id>)
			Label    string   `json:"label"`
			Produces []string `json:"produces"`
			Consumes []string `json:"consumes"`
			Waiting  float64  `json:"waiting"`
			Lon      float64  `json:"lon"` // erste Ladestelle
			Lat      float64  `json:"lat"`
			Stops    []int64  `json:"stops"`
			Kind     string   `json:"kind,omitempty"` // gateway (Übergabepunkt) | hub (Umschlagplatz)
			// wartende Wagenladungen je Ware (Warenfilter der Karte)
			WaitingGoods map[string]float64 `json:"waiting_goods,omitempty"`
		}
		byStation := map[int]*customer{}
		for _, s := range g.Stops {
			st := g.Stations[s.Station]
			if !st.Freight() || st.Isolated {
				continue
			}
			c := byStation[st.ID]
			if c == nil {
				cat := freight.CategoryByID(st.FreightCat)
				if cat == nil {
					cat = freight.CategoryByID(freight.Generic)
				}
				c = &customer{Key: st.Key, Name: st.Name, Category: cat.ID, Label: cat.Label, Produces: nonNilSlice(cat.Produces),
					Consumes: nonNilSlice(cat.Consumes), Waiting: math.Floor(waiting[st.Key]), Lon: s.Lon, Lat: s.Lat}
				byStation[st.ID] = c
			}
			c.Stops = append(c.Stops, s.Node)
		}
		// Übergabepunkte, Umschlagplätze und Umladestellen (an Personenbahnhöfen)
		for id, t := range freightTransfers(g) {
			info, _ := econ.cargo.InfoAt(t.Key, gameNow())
			c := &customer{Key: t.Key, Name: t.Name, Category: info.Category, Label: info.Label, Produces: []string{}, Consumes: []string{},
				Waiting: math.Floor(waiting[t.Key]), Lon: t.Lon, Lat: t.Lat, Kind: freight.KindTransfer}
			for _, s := range g.Stops {
				if s.Station == id {
					c.Stops = append(c.Stops, s.Node)
				}
			}
			byStation[id] = c
		}
		for _, n := range freightNodes(g) {
			cu := nodeCustomer(g, n)
			info, _ := econ.cargo.InfoAt(cu.Key, gameNow())
			c := &customer{Key: cu.Key, Name: cu.Name, Category: info.Category, Label: info.Label, Produces: nonNilSlice(info.Produces),
				Consumes: nonNilSlice(info.Consumes), Waiting: math.Floor(waiting[cu.Key]), Lon: n.station.Lon, Lat: n.station.Lat, Kind: cu.Kind}
			for _, s := range g.Stops {
				if s.Station == n.station.ID {
					if len(c.Stops) == 0 {
						c.Lon, c.Lat = s.Lon, s.Lat
					}
					c.Stops = append(c.Stops, s.Node)
				}
			}
			byStation[n.station.ID] = c
		}
		out := make([]*customer, 0, len(byStation))
		for _, c := range byStation {
			c.WaitingGoods = goodsWaiting(c.Key)
			out = append(out, c)
		}
		sort.Slice(out, func(i, j int) bool { return out[i].Key < out[j].Key })
		writeJSON(w, http.StatusOK, out)
	})
}

// registerFlowAPI: Güterströme eines Kunden (Abnehmer, Lieferanten, Umlade- und Umschlagpunkte).
func registerFlowAPI(mux *http.ServeMux, econ *economy) {
	mux.HandleFunc("GET /api/freight/flows", func(w http.ResponseWriter, r *http.Request) {
		out, in, ok := econ.cargo.Flows(r.URL.Query().Get("key"), gameNow())
		if !ok {
			http.NotFound(w, r)
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{"out": nonNilSlice(out), "in": nonNilSlice(in)})
	})
}

// cargoLine ist eine Zeile der Ladung eines Zuges (für die Anzeige).
type cargoLine struct {
	To     string `json:"to"`
	ToName string `json:"to_name"`
	Via    string `json:"via,omitempty"` // Umschlagplatz, bis zu dem die Ladung fährt
	ViaNam string `json:"via_name,omitempty"`
	Good   string `json:"good"`
	Name   string `json:"good_name"`
	N      int    `json:"n"`
}

func cargoView(e *freight.Engine, lots []freight.Lot) []cargoLine {
	out := []cargoLine{}
	for _, l := range lots {
		name := l.Good
		if g := freight.GoodByID(l.Good); g != nil {
			name = g.Name
		}
		cl := cargoLine{To: l.To, ToName: e.NameOf(l.To), Good: l.Good, Name: name, N: l.N}
		if l.Via != "" {
			cl.Via, cl.ViaNam = l.Via, e.NameOf(l.Via)
		}
		out = append(out, cl)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].N > out[j].N })
	return out
}

// freightNode: Übergabepunkt bzw. Umschlagplatz aus der gepflegten Liste, aufgelöst auf einen Bahnhof.
type freightNode struct {
	def     freight.NodeDef
	station *network.Station
}

// freightNodes: Umschlagplätze – die gepflegte Liste (Bahnhof mit diesem Namen im Umkreis von 3 km)
// und die automatisch erkannten großen Rangierbahnhöfe (hubs.go).
// Nicht gefundene werden gemeldet und übergangen. Die Liste gilt für Deutschland; andere Gebiete
// (Benelux) haben nur die automatisch erkannten.
func freightNodes(g *network.Graph) []freightNode {
	var out []freightNode
	nodes := freight.Nodes
	if g.Region != "" && g.Region != "germany" && g.Region != "thueringen" { // leer: Testnetz
		nodes = nil
	}
	for _, def := range nodes {
		var best *network.Station
		bestKm := 3.0
		for _, st := range g.Stations {
			if st == nil || st.Name != def.Station {
				continue
			}
			if km := freight.Kilometers(st.Lon, st.Lat, def.Lon, def.Lat); km <= bestKm {
				best, bestKm = st, km
			}
		}
		if best == nil {
			missingNode(def.Station)
			continue
		}
		out = append(out, freightNode{def, best})
	}
	return append(out, autoHubs(g, out)...)
}

var missingLogged sync.Map

func missingNode(name string) {
	if _, seen := missingLogged.LoadOrStore(name, true); !seen {
		log.Printf("Güterverkehr: Bahnhof „%s“ (Umschlagplatz) nicht gefunden", name)
	}
}

// nodeCustomer: Übergabepunkt bzw. Umschlagplatz als Kunde des Gütermodells.
func nodeCustomer(g *network.Graph, n freightNode) freight.Customer {
	name := n.def.Name
	if name == "" {
		name = n.station.Name
	}
	return freight.Customer{Key: n.station.Key, Name: name, Kind: n.def.Kind, Lon: n.station.Lon, Lat: n.station.Lat,
		OutsideKm: n.def.OutsideKm, Goods: n.def.Goods, Nets: usableNets(g, g.StationNets(n.station.ID))}
}

// ── Umladestellen zwischen zwei Spurweiten ───────────────────────────────────

// transferMaxM: Haltepositionen zweier Güternetze verschiedener Spurweite höchstens so weit auseinander
// (oder am selben Bahnhof) → Umladestelle. Nordhausen Nord (HSB) – Nordhausen: 62 m.
const transferMaxM = 300.0

// transferMinStops: So viele Fahrgast-Haltepositionen braucht ein Netz, um als richtiges Netz zu
// gelten (keine Werks- oder Museumsbahn mit einem Gleis).
const transferMinStops = 3

// usableNets: die Güternetze, die ein richtiges Netz sind (Spurklasse bekannt und spielbar, genug Halte).
func usableNets(g *network.Graph, nets []int) []int {
	var out []int
	for _, n := range nets {
		if c := g.NetClass(n); c != "" && c != network.GaugeField && g.NetStops(n) >= transferMinStops {
			out = append(out, n)
		}
	}
	return out
}

// freightTransfers erkennt Umladestellen automatisch: ein Bahnhof mit Gleisen zweier Spurweiten
// (Quedlinburg) oder zwei Nachbarbahnhöfe verschiedener Spurweite bis transferMaxM (Nordhausen Nord –
// Nordhausen). Ergänzt um die gepflegte Liste freight.Transfers. Ergebnis je Station.
func freightTransfers(g *network.Graph) map[int]*freight.Customer {
	type entry struct {
		st       *network.Station
		net      int
		lon, lat float64
	}
	var entries []entry
	for _, s := range g.Stops {
		st := g.Stations[s.Station]
		if st == nil || st.Freight() || st.Mode == "tram" || st.Mode == "subway" || st.Mode == "monorail" || st.Isolated || st.Name == "" {
			continue
		}
		for _, n := range usableNets(g, g.NetsAt(s.Node)) {
			entries = append(entries, entry{st, n, s.Lon, s.Lat})
		}
	}
	out := map[int]*freight.Customer{}
	partners := map[int][]string{}
	link := func(a *network.Station, aNet int, b *network.Station, bNet int, lift bool) {
		c := out[a.ID]
		if c == nil {
			c = &freight.Customer{Key: a.Key, Kind: freight.KindTransfer, Lon: a.Lon, Lat: a.Lat}
			out[a.ID] = c
		}
		if !slices.Contains(c.Nets, aNet) {
			c.Nets = append(c.Nets, aNet)
		}
		l := freight.Link{Key: b.Key, Net: bNet, Lift: lift}
		if !slices.Contains(c.Links, l) {
			c.Links = append(c.Links, l)
		}
		if b.ID != a.ID && !slices.Contains(partners[a.ID], b.Name) {
			partners[a.ID] = append(partners[a.ID], b.Name)
		}
	}
	// Nur Halte der selteneren Spurweiten (alles außer Regelspur) mit allen anderen vergleichen –
	// sonst wäre das auf einer großen Karte quadratisch in allen Halten.
	class := map[int]string{}
	for _, e := range entries {
		class[e.net] = g.NetClass(e.net)
	}
	for _, a := range entries {
		if class[a.net] == network.GaugeStandard {
			continue
		}
		for _, b := range entries {
			if a.net == b.net || class[a.net] == class[b.net] || (class[b.net] != network.GaugeStandard && a.net > b.net) {
				continue // gleiche Klasse – oder zwei Schmalspurnetze: nur einmal je Paar
			}
			if math.Abs(a.lat-b.lat) > 0.01 {
				continue
			}
			if a.st.ID != b.st.ID && freight.Kilometers(a.lon, a.lat, b.lon, b.lat)*1000 > transferMaxM {
				continue
			}
			link(a.st, a.net, b.st, b.net, false)
			link(b.st, b.net, a.st, a.net, false)
		}
	}
	for _, def := range freight.Transfers { // gepflegte Ergänzungen
		a, b := stationNear(g, def.Station, def.Lon, def.Lat), stationNear(g, def.Partner, def.Lon, def.Lat)
		if a == nil || b == nil {
			missingNode(def.Station + " / " + def.Partner)
			continue
		}
		for _, an := range usableNets(g, g.StationNets(a.ID)) {
			for _, bn := range usableNets(g, g.StationNets(b.ID)) {
				if an != bn {
					link(a, an, b, bn, false)
					link(b, bn, a, an, false)
				}
			}
		}
	}
	// Standseilbahnen mit Güterbühne (Oberweißbacher Bergbahn): verbinden Netze derselben Spurweite
	lifts := map[int]string{}
	for _, fl := range g.FunicularLinks() {
		a, b := g.Stations[fl.A], g.Stations[fl.B]
		if a == nil || b == nil {
			continue
		}
		for _, an := range usableNets(g, g.StationNets(a.ID)) {
			for _, bn := range usableNets(g, g.StationNets(b.ID)) {
				if an != bn && g.NetClass(an) == g.NetClass(bn) {
					link(a, an, b, bn, true)
					link(b, bn, a, an, true)
					lifts[a.ID], lifts[b.ID] = fl.Name, fl.Name
				}
			}
		}
	}
	for id, c := range out {
		st := g.Stations[id]
		c.Name = "Umladen " + st.Name
		if lift := lifts[id]; lift != "" {
			c.Name = lift + ": " + st.Name
		}
		if p := partners[id]; len(p) > 0 {
			c.Name += " ↔ " + strings.Join(p, ", ")
		}
	}
	return out
}

// stationNear: Station mit diesem Namen im Umkreis von 3 km (nil = keine).
func stationNear(g *network.Graph, name string, lon, lat float64) *network.Station {
	var best *network.Station
	bestKm := 3.0
	for _, st := range g.Stations {
		if st != nil && st.Name == name {
			if km := freight.Kilometers(st.Lon, st.Lat, lon, lat); km <= bestKm {
				best, bestKm = st, km
			}
		}
	}
	return best
}
