package game

import (
	"errors"
	"fmt"
	"math"
	"slices"

	"trainsimulator/internal/network"
)

// Train ist ein zusammengestellter Zug: Einheiten in Reihenfolge (vorne → hinten).
type Train struct {
	Units []UnitType
	Gauge string // Spurweite des Zuges (fest für Eisenbahn, sonst von der Basis)
	// PushStart: Der Zug beginnt geschoben (Lok hinten) – so stand er nach dem vorigen Zuglauf
	// (z. B. in ein Anschlussgleis hineingeschoben). Siehe push.go.
	PushStart bool
	// Flipped: Zug mit Führerstand an beiden Enden (Triebzug, Wendezug) steht umgekehrt – das hintere
	// Ende (Steuerwagen) fährt vorn, z. B. nach dem Wenden am Ende des vorigen Zuglaufs. Nur Darstellung.
	Flipped bool
}

// Höchstlänge je Verkehrsart (m) – längere Züge passen in kaum einen Bahnhof.
var maxTrainLength = map[string]float64{ModeRail: 740, ModeTram: 75, ModeNarrowGauge: 200}

const (
	adhesion      = 0.25  // Haftreibungsbeiwert Rad/Schiene für die Anfahrzugkraft
	gravity       = 9.81  // m/s²
	maxAccel      = 1.3   // m/s², Komfortgrenze
	minPowerSpeed = 3.0   // m/s, unterhalb begrenzt nur die Haftreibung
	tractionEff   = 0.85  // Wirkungsgrad Leistung → Zugkraft am Rad
	turnaroundCab = 120.0 // s, Wenden mit Führerstand am anderen Ende (Lokführer wechselt)
	runAround     = 480.0 // s, Lok umsetzen
)

// NewTrain baut einen Zug aus Einheiten-IDs und prüft die Grundregeln.
func NewTrain(ids []string, gauge string) (Train, error) {
	if len(ids) == 0 {
		return Train{}, errors.New("ein Zug braucht mindestens ein Fahrzeug")
	}
	t := Train{Gauge: gauge}
	for _, id := range ExpandLegacy(ids) {
		u, ok := UnitByID(id)
		if !ok {
			return Train{}, fmt.Errorf("unbekanntes Fahrzeug %q", id)
		}
		if len(t.Units) > 0 && u.Mode != t.Units[0].Mode {
			return Train{}, errors.New("Fahrzeuge verschiedener Verkehrsarten lassen sich nicht kuppeln")
		}
		t.Units = append(t.Units, u)
	}
	if !slices.ContainsFunc(t.Units, UnitType.Powered) {
		return Train{}, errors.New("der Zug braucht eine Lok oder einen Triebwagen")
	}
	if err := checkCoupling(t.Units); err != nil {
		return Train{}, err
	}
	if l, limit := t.Length(), maxTrainLength[t.Mode()]; l > limit {
		return Train{}, fmt.Errorf("Zug ist mit %.0f m zu lang (höchstens %.0f m)", l, limit)
	}
	if t.Gauge == "" {
		t.Gauge = t.Units[0].Gauge
	}
	return t, nil
}

func (t Train) Mode() string { return t.Units[0].Mode }

func (t Train) IDs() []string {
	ids := make([]string, len(t.Units))
	for i, u := range t.Units {
		ids[i] = u.ID
	}
	return ids
}

func (t Train) Length() float64 { return t.sum(func(u UnitType) float64 { return u.LengthM }) }
func (t Train) MassT() float64  { return t.sum(func(u UnitType) float64 { return u.MassT }) }
func (t Train) PowerKW() float64 {
	return t.sum(func(u UnitType) float64 { return u.PowerKW })
}

func (t Train) sum(f func(UnitType) float64) float64 {
	total := 0.0
	for _, u := range t.Units {
		total += f(u)
	}
	return total
}

// VmaxKmh: Der langsamste Wagen bestimmt die Höchstgeschwindigkeit.
func (t Train) VmaxKmh() float64 {
	v := math.Inf(1)
	for _, u := range t.Units {
		v = math.Min(v, u.VmaxKmh)
	}
	return v
}

// Accel liefert die Anfahrbeschleunigung bei Geschwindigkeit v (m/s):
// begrenzt durch Haftreibung der angetriebenen Achsen und durch Leistung/(Masse·v).
func (t Train) Accel(v float64) float64 {
	mass := t.MassT() * 1000
	powered := 0.0
	for _, u := range t.Units {
		switch u.Kind {
		case KindLoco:
			powered += u.MassT * 1000
		case KindMU:
			powered += u.MassT * 1000 * 0.5 // etwa die Hälfte der Achsen angetrieben
		}
	}
	aAdh := adhesion * gravity * powered / mass
	aPow := t.PowerKW() * 1000 * tractionEff / (mass * math.Max(v, minPowerSpeed))
	return math.Min(maxAccel, math.Min(aAdh, aPow))
}

// Decel: Betriebsbremsung – Triebzüge bremsen etwas kräftiger als lokbespannte Züge.
func (t Train) Decel() float64 {
	if slices.ContainsFunc(t.Units, func(u UnitType) bool { return u.Kind == KindLoco || u.Kind == KindCar || u.Kind == KindControl }) {
		return 0.7
	}
	return 0.9
}

// Dwell: Haltezeit an Zwischenhalten (Spielsekunden).
func (t Train) Dwell() float64 {
	switch {
	case t.Mode() == ModeTram:
		return 20
	case len(vehicleSpans(t.Units)) == 1:
		return 30
	default:
		return 30 + 5*float64(len(vehicleSpans(t.Units)))
	}
}

// LeadOffset: Straßenbahnen halten mit der Mitte des ersten Wagens über der Halteposition – bei
// Gelenkwagen des Kopfteils. So weit (m) steht die Zugmitte dahinter. Eisenbahn: 0 (Zugmitte am Halt).
func (t Train) LeadOffset() float64 {
	if t.Mode() != ModeTram || len(t.Units) < 2 {
		return 0
	}
	return (t.Length() - t.Units[0].LengthM) / 2
}

// CabBothEnds: Führerstand vorne und hinten → wenden ohne Umsetzen (Wendezug, Triebwagen).
func (t Train) CabBothEnds() bool { return t.Units[0].FrontCab() && t.Units[len(t.Units)-1].RearCab() }

// NeedsCatenary: Alle Antriebe sind elektrisch → nur unter Fahrdraht.
func (t Train) NeedsCatenary() bool {
	for _, u := range t.Units {
		if u.Powered() && u.Traction != "electric" {
			return false
		}
	}
	return true
}

func (t Train) Seats() int {
	n := 0
	for _, u := range t.Units {
		n += u.Seats
	}
	return n
}

// Capacity: Sitz- und Stehplätze zusammen – so viele Fahrgäste passen hinein.
func (t Train) Capacity() int {
	n := 0
	for _, u := range t.Units {
		n += u.Seats + u.Standing
	}
	return n
}

// CargoCapacity: Güterwagen je Ladegattung (nil, wenn der Zug keine hat).
func (t Train) CargoCapacity() map[string]int {
	var out map[string]int
	for _, u := range t.Units {
		if u.Cargo == "" {
			continue
		}
		if out == nil {
			out = map[string]int{}
		}
		out[u.Cargo]++
	}
	return out
}

// Price: Neupreis aller Fahrzeuge in Euro.
func (t Train) Price() int {
	n := 0
	for _, u := range t.Units {
		n += u.Price
	}
	return n
}

// Summary beschreibt die Zusammenstellung kurz, z. B. "E-Lok (Fernverkehr) + 8× Reisezugwagen".
func (t Train) Summary() string { return vehicleList(t.Units, false) }

// Reversal beschreibt einen Richtungswechsel im Zuglauf – oder (InPlace) ein Umsetzen der Lok ohne
// Richtungswechsel (siehe push.go).
type Reversal struct {
	Pos       int  // Position im Zuglauf
	RunAround bool // Lok setzt um (8 min)
	InPlace   bool // nur Umsetzen, kein Richtungswechsel: geschobener Zug vor der Ausfahrt auf die Strecke
	PushAfter bool // danach läuft der Zug geschoben (Lok hinten, Rangierfahrt)
}

// Check prüft, ob der Zug den Zuglauf fahren darf, und liefert die Richtungswechsel (samt
// Umsetzen und Schiebefahrten, siehe push.go). Beginnt der Zug geschoben, steht in t.PushStart.
func (t Train) Check(g *network.Graph, r network.Route) ([]Reversal, error) {
	electric := t.NeedsCatenary()
	for _, s := range r.Steps {
		p := g.Paths[s.Path]
		for _, u := range t.Units {
			if !slices.Contains(u.Railways, p.Railway) {
				return nil, fmt.Errorf("%s darf nicht auf Gleisart %q fahren", u.Name, p.Railway)
			}
		}
		if !network.GaugesCompatible(p.Gauge, t.Gauge) {
			return nil, fmt.Errorf("Spurweite passt nicht (Gleis %s mm, Zug %s mm)", p.Gauge, t.Gauge)
		}
		if electric && p.Electrified == "no" {
			where := p.Name
			if where == "" {
				where = "einem Abschnitt ohne Namen"
			}
			return nil, fmt.Errorf("Strecke ohne Fahrdraht (%s) – der Zug braucht eine Diesel- oder Dampflok", where)
		}
	}
	return t.turns(g, r)
}

// ReverseAt: Darf der Zug (Lok vorn) an diesem Knoten wenden, und wie? Für Übergänge zwischen
// Zugläufen; Pos bleibt leer. Siehe Turn.
func (t Train) ReverseAt(g *network.Graph, node int64) (Reversal, error) {
	return t.Turn(g, node, false, nil)
}

// TurnTime: So lange dauert ein Richtungswechsel (Spielsekunden): Führerstand wechseln
// (abrüsten, ans andere Ende gehen, aufrüsten) bzw. Lok umsetzen.
func (rev Reversal) TurnTime() float64 {
	if rev.RunAround {
		return runAround
	}
	return turnaroundCab
}

// couplingRules: Grenzen je Kupplungsfamilie. Gelenkfahrzeuge (modules.go) prüft
// checkArticulated – hier steht für sie nur, wie viele Beiwagen dazu dürfen.
var couplingRules = map[string]struct {
	MaxPowered, MaxCars int
}{
	"gotha57": {MaxPowered: 2, MaxCars: 2},
	"gotha62": {MaxPowered: 2, MaxCars: 2},
	"tatra4":  {MaxPowered: 2, MaxCars: 1}, // Großzug: 2 Triebwagen + 1 Beiwagen
	"tatra6":  {MaxPowered: 2, MaxCars: 1},
	"rs1":     {MaxPowered: 5},
	"vt209":   {MaxPowered: 2},
	"br641":   {MaxPowered: 3},
}

// checkCoupling: Fahrzeuge einer Kupplungsfamilie passen nur untereinander zusammen.
func checkCoupling(units []UnitType) error {
	family := ""
	for _, u := range units {
		if u.Coupling != "" {
			family = u.Coupling
			break
		}
	}
	if family == "" {
		return nil
	}
	powered, cars := 0, 0
	fam, articulated := familyByID(family)
	for _, u := range units {
		if u.Coupling != family && articulated && fam.Hauled && u.Kind == KindLoco && u.Coupling == "" {
			continue // Wagenzug (Talgo): eine gewöhnliche Lok zieht ihn
		}
		if u.Coupling != family {
			return fmt.Errorf("%s und %s lassen sich nicht kuppeln", units[0].Name, u.Name)
		}
		switch {
		case u.Part != "": // Teile eines Gelenkfahrzeugs zählt checkArticulated
		case u.Powered():
			powered++
		default:
			cars++
		}
	}
	rule := couplingRules[family]
	if articulated {
		if err := checkArticulated(fam, units); err != nil {
			return err
		}
	}
	if rule.MaxPowered > 0 && powered > rule.MaxPowered {
		return fmt.Errorf("höchstens %d Triebwagen in einem Zug", rule.MaxPowered)
	}
	if cars > rule.MaxCars {
		return fmt.Errorf("höchstens %d Beiwagen in einem Zug", rule.MaxCars)
	}
	return nil
}

// EndFlipped: Steht der Zug mit Führerstand an beiden Enden nach dem Zuglauf umgedreht? Jeder
// Richtungswechsel unterwegs (nicht nur Umsetzen) dreht ihn um.
func (t Train) EndFlipped(revs []Reversal) bool {
	if !t.CabBothEnds() {
		return false
	}
	f := t.Flipped
	for _, r := range revs {
		if !r.InPlace {
			f = !f
		}
	}
	return f
}
