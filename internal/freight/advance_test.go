package freight

import (
	"math"
	"testing"
)

// Kleine Relation (unter einem Wagen je Spieltag): Die angefangene Wagenladung verfällt nicht, nach gut
// einem Tag steht ein ganzer Wagen bereit. Vorher pendelte sie sich bei Rate · Tau < 1 ein und wurde nie
// wieder abgeholt (z. B. Getreide Silo Ebeleben → Nordbrand, 0,95 Wagen je Tag).
func TestSmallRelationReachesFullWagon(t *testing.T) {
	r := &relation{max: 0.95, base: 0.95}
	r.advance(86400)
	if math.Abs(r.W-0.95) > 1e-9 {
		t.Fatalf("nach einem Tag %.3f Wagen, erwartet 0,95", r.W)
	}
	r.advance(5 * 86400)
	if r.W < 1 {
		t.Fatalf("nach fünf Tagen nur %.3f Wagen – kommt nie auf einen ganzen", r.W)
	}
	if r.W > 1+0.95+1e-9 {
		t.Errorf("zu viel aufgelaufen: %.3f (höchstens 1 + Rate · Tau)", r.W)
	}
	// abgeholt: der nächste Wagen wächst wieder heran
	r.W -= 1
	r.advance(5*86400 + 86400)
	if r.W < 1 {
		t.Errorf("nach dem Abholen und einem weiteren Tag nur %.3f Wagen", r.W)
	}
}

// Große Relation: wie bisher Gleichgewicht um Rate · Tau (plus der eine bereitstehende Wagen).
func TestLargeRelationEquilibrium(t *testing.T) {
	r := &relation{max: 10, base: 10}
	r.advance(20 * 86400)
	if want := 1 + 10.0; math.Abs(r.W-want) > 0.01 {
		t.Errorf("Gleichgewicht %.2f Wagen, erwartet %.2f", r.W, want)
	}
}

// Bedienung bündelt die Ware: Von drei Zielen derselben Quelle wird nur eins bedient – es übernimmt den
// Anteil der beiden anderen; die Liefermenge der Quelle insgesamt bleibt gleich.
func TestServedRelationTakesShare(t *testing.T) {
	now := 10 * 86400.0
	mk := func(to string, max float64, served float64) *relation {
		return &relation{key: relKey{"silo", to, "getreide"}, max: max, base: 0.15 * max, served: served, servT: now}
	}
	a, b, c := mk("muehle", 1, 3), mk("hafen", 2, 0), mk("brennerei", 1, 0)
	other := &relation{key: relKey{"silo", "lager", "kali"}, max: 5} // andere Ware: zählt nicht mit
	e := &Engine{from: map[string][]*relation{"silo": {a, b, c, other}}}
	e.updateCaps("silo", now)
	if a.cap != 4 {
		t.Errorf("bediente Relation: Obergrenze %.2f, erwartet 4 (1 + 2 + 1)", a.cap)
	}
	if b.cap != 0 || c.cap != 0 || other.cap != 0 {
		t.Errorf("unbediente Relationen dürfen nicht wachsen: %v %v %v", b.cap, c.cap, other.cap)
	}
	// zwei bediente teilen sich den Rest nach ihrem Anteil
	c.served = 3
	e.updateCaps("silo", now)
	if a.cap != 2 || c.cap != 2 {
		t.Errorf("zwei bediente: %.2f und %.2f, erwartet je 2", a.cap, c.cap)
	}
	if got := a.rate(now) * 86400; got > a.cap+1e-9 {
		t.Errorf("Angebot %.2f über der Obergrenze %.2f", got, a.cap)
	}
}
