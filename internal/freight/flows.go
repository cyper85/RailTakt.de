package freight

import (
	"math"
	"slices"
	"sort"
)

// Güterströme eines Kunden für die Karte: seine Abnehmer (er versendet) und Lieferanten (er empfängt),
// je Relation mit Angebot, Wartenden und ob sie zuletzt bedient wurde – und die Stellen dazwischen,
// über die die Ladung läuft: Umladestellen (Wechsel in ein anderes Gleisnetz, zwingend) und
// Umschlagplätze, an denen gerade Ladung dieser Relation auf die Weiterfahrt wartet.

// servedMin: ab so vielen (abklingend gezählten) abgeholten Wagen gilt eine Relation als bedient.
const servedMin = 0.5

// FlowPoint: ein Kunde bzw. Zwischenpunkt eines Güterstroms.
type FlowPoint struct {
	Key  string  `json:"key"`
	Name string  `json:"name"`
	Kind string  `json:"kind,omitempty"` // gateway | hub | transfer
	Lon  float64 `json:"lon"`
	Lat  float64 `json:"lat"`
}

// Flow: eine Relation von From nach To mit den Zwischenpunkten (Via, in Fahrtrichtung).
type Flow struct {
	From     FlowPoint   `json:"from"`
	To       FlowPoint   `json:"to"`
	Via      []FlowPoint `json:"via,omitempty"`
	Good     string      `json:"good"`
	GoodName string      `json:"good_name"`
	PerDay   float64     `json:"per_day"` // heutiges Angebot je Spieltag
	Max      float64     `json:"max"`
	Waiting  float64     `json:"waiting"` // wartende Wagenladungen (am Versender und unterwegs)
	Served   bool        `json:"served"`  // zuletzt abgeholt
}

// Flows: Güterströme des Kunden key (Out: er versendet, In: er empfängt).
func (e *Engine) Flows(key string, now float64) (out, in []Flow, ok bool) {
	e.mu.Lock()
	defer e.mu.Unlock()
	if e.customers[key] == nil {
		return nil, nil, false
	}
	for src, rs := range e.from {
		e.updateCaps(src, now)
		for _, r := range rs {
			if r.key.From != key && r.key.To != key {
				continue
			}
			r.advance(now)
			f := Flow{From: e.point(r.from), To: e.point(r.to), Good: r.good.ID, GoodName: r.good.Name,
				PerDay: r.rate(now) * 86400, Max: math.Max(r.max, r.cap), Waiting: math.Floor(r.W),
				Served: r.isServed(now)}
			f.Via = e.flowVia(r, now)
			for _, v := range f.Via { // Ladung dieser Relation, die unterwegs wartet
				for _, b := range e.stock[v.Key] {
					if b.From == r.key.From && b.To == r.key.To && b.Good == r.key.Good && b.Expire > now {
						f.Waiting += float64(b.N)
					}
				}
			}
			if r.key.From == key {
				out = append(out, f)
			} else {
				in = append(in, f)
			}
		}
	}
	byOffer := func(list []Flow) {
		sort.Slice(list, func(i, j int) bool {
			if list[i].PerDay != list[j].PerDay {
				return list[i].PerDay > list[j].PerDay
			}
			return list[i].To.Key+list[i].From.Key < list[j].To.Key+list[j].From.Key
		})
	}
	byOffer(out)
	byOffer(in)
	return out, in, true
}

func (e *Engine) point(c *Customer) FlowPoint {
	return FlowPoint{Key: c.Key, Name: c.Name, Kind: c.Kind, Lon: c.Lon, Lat: c.Lat}
}

// flowVia: Zwischenpunkte einer Relation in Fahrtrichtung – Umschlagplätze mit wartender Ladung dieser
// Relation und, wenn Quelle und Ziel in verschiedenen Gleisnetzen liegen, die Umladestelle (beide
// Seiten), die den Weg am wenigsten verlängert.
func (e *Engine) flowVia(r *relation, now float64) []FlowPoint {
	var via []*Customer
	for key, list := range e.stock {
		c := e.customers[key]
		if c == nil {
			continue
		}
		for _, b := range list {
			if b.From == r.key.From && b.To == r.key.To && b.Good == r.key.Good && b.Expire > now && b.N > 0 {
				via = append(via, c)
				break
			}
		}
	}
	if !sharesNet(r.from, r.to) {
		var best []*Customer
		bestKm := math.Inf(1)
		for _, t := range e.customers {
			if len(t.Links) == 0 || !sharesNet(r.from, t) {
				continue
			}
			for _, l := range t.Links {
				far := e.customers[l.Key]
				if far == nil || !slices.Contains(r.to.Nets, l.Net) {
					continue
				}
				km := Kilometers(r.from.Lon, r.from.Lat, t.Lon, t.Lat) + Kilometers(far.Lon, far.Lat, r.to.Lon, r.to.Lat)
				if km < bestKm {
					bestKm = km
					best = []*Customer{t}
					if far != t {
						best = append(best, far)
					}
				}
			}
		}
		for _, c := range best {
			if !slices.Contains(via, c) {
				via = append(via, c)
			}
		}
	}
	// in Fahrtrichtung: nach Entfernung von der Quelle
	sort.SliceStable(via, func(i, j int) bool {
		return Kilometers(r.from.Lon, r.from.Lat, via[i].Lon, via[i].Lat) < Kilometers(r.from.Lon, r.from.Lat, via[j].Lon, via[j].Lat)
	})
	out := make([]FlowPoint, len(via))
	for i, c := range via {
		out[i] = e.point(c)
	}
	return out
}

// sharesNet: Liegen beide in einem gemeinsamen Gleisnetz (oder ist das unbekannt)?
func sharesNet(a, b *Customer) bool {
	if len(a.Nets) == 0 || len(b.Nets) == 0 {
		return true
	}
	for _, n := range a.Nets {
		if slices.Contains(b.Nets, n) {
			return true
		}
	}
	return false
}
