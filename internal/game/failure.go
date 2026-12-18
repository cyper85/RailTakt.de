package game

import (
	"math"
	"math/rand/v2"
	"time"
)

// Verschleiß und Störungen.
//
// Jeder Zug hat einen Zustand von 1 (neu) bis 0. Er sinkt mit jedem gefahrenen Kilometer;
// Einsteigerfahrzeuge (alt) verschleißen schneller. Je schlechter der Zustand, desto eher bleibt
// ein Zug liegen. Ob und wo, wird beim Losschicken verdeckt ausgewürfelt.
//
// Fernverkehrszüge sind für große Laufleistungen gebaut: Verschleiß und Störungen je km sinken mit dem
// Laufleistungsfaktor (MileageFactor), die Wartung kostet dafür entsprechend mehr – je km gleich viel.

const (
	FixShare          = 0.05             // Entstören kostet diesen Anteil des Neupreises
	RepairShare       = 0.20             // Reparatur nach einem Ausfall
	RepairTime        = 30 * time.Minute // echte Zeit für eine Reparatur nach Ausfall (großer Zug)
	minRepairTime     = 2 * time.Minute
	BreakdownDuration = 10 * time.Minute // echte Zeit, bis ein liegengebliebener Zug abgeschleppt wird
)

// Verschleiß je Kilometer: alte Einsteigerfahrzeuge (und die Tatra-Bahnen, gleich behandelt) viermal so schnell.
var wearPerKm = map[string]float64{"ferkeltaxi": 0.002, "t57": 0.002, "b57": 0.002,
	"t4d": 0.002, "b4d": 0.002, "t6a2": 0.002, "b6a2": 0.002}

const defaultWearPerKm = 0.0005

// WearPerKm: Der am stärksten verschleißende Wagen bestimmt den Zug.
func (t Train) WearPerKm() float64 {
	w := defaultWearPerKm
	for _, u := range t.Units {
		if x, ok := wearPerKm[u.ID]; ok {
			w = math.Max(w, x)
		}
	}
	if t.Museum() {
		w *= historicWear
	}
	return w / t.MileageFactor()
}

// mileageBaseKmh: bis zu dieser Höchstgeschwindigkeit gilt der Verschleiß wie bisher (Faktor 1).
const mileageBaseKmh = 160.0

// MileageFactor: Laufleistungsfaktor k = (vmax / 160 km/h)³, mindestens 1 – nach der Höchstgeschwindigkeit
// des Zuges (der langsamsten Einheit; eine schnelle Lok vor Regionalwagen bekommt nichts). Railjet/IC
// mit 230 km/h ≈ 3, ICE mit 300 km/h ≈ 6,6, mit 320 km/h 8.
func (t Train) MileageFactor() float64 {
	v := t.VmaxKmh()
	if math.IsInf(v, 0) || v <= mileageBaseKmh {
		return 1
	}
	return math.Pow(v/mileageBaseKmh, 3)
}

// hazardPerKm: Störungen je Kilometer – auch neue Züge bleiben selten liegen. k: Laufleistungsfaktor.
func hazardPerKm(condition, k float64) float64 {
	worn := 1 - math.Max(0, math.Min(1, condition))
	return (0.0003 + 0.008*worn*worn) / math.Max(1, k)
}

// BreakdownChance: Wahrscheinlichkeit, auf einer Fahrt dieser Länge liegen zu bleiben (k: MileageFactor).
func BreakdownChance(condition, lengthM, k float64) float64 {
	return 1 - math.Exp(-hazardPerKm(condition, k)*lengthM/1000)
}

// DrawBreakdown würfelt aus, ob und nach wie vielen Metern der Zug liegen bleibt (k: MileageFactor).
func DrawBreakdown(condition, lengthM, k float64, rng *rand.Rand) (float64, bool) {
	d := rng.ExpFloat64() / hazardPerKm(condition, k) * 1000
	// nicht direkt beim Anfahren und nicht erst am Ziel
	if d < 200 || d > lengthM-100 {
		return 0, false
	}
	return d, true
}

// FixPrice: Entstören unterwegs.
func FixPrice(ids []string) Cents { return Cents(float64(UnitsPrice(ids)) * FixShare) }

// Dringlichkeit der Wartung (automatische Wartung, Anzeige am Fahrzeug): fällig ab MaintDueAt, dringend
// ab MaintUrgentAt oder nach einem Ausfall.
const (
	MaintDueAt = 0.8
	// MaintPlannedAt: In einem Wartungsfenster (planmäßiger Aufenthalt vor einem Zuglauf an einer eigenen
	// Basis, Automatische Wartung) geht der Zug schon ab diesem Zustand in die Werkstatt – so kommt er
	// auf langen Linien bei jedem Umlauf aufgefrischt zurück.
	MaintPlannedAt = 0.95
	MaintUrgentAt  = 0.6
)

const (
	MaintNone = iota
	MaintDue
	MaintUrgent
)

func MaintenanceUrgency(condition float64, broken bool) int {
	switch {
	case broken || condition <= MaintUrgentAt:
		return MaintUrgent
	case condition <= MaintDueAt:
		return MaintDue
	}
	return MaintNone
}

// RepairPrice und RepairDuration: Reparatur an der Basis.
//   - Wartung: anteilig zum Verschleiß, mal Laufleistungsfaktor – ein ICE verschleißt je km langsamer,
//     die Wartung kostet je km aber gleich viel.
//   - nach einem Ausfall: RepairShare des Neupreises, aber immer mindestens die Wartung im selben Zustand
//     plus die Hälfte davon als Zuschlag – sonst wäre Liegenbleiben bei schnellen, stark verschlissenen
//     Zügen billiger als Warten.
func RepairPrice(t Train, condition float64, broken bool) Cents {
	share := RepairShare * (1 - math.Max(0, math.Min(1, condition))) * t.MileageFactor()
	if broken {
		share = math.Max(RepairShare, share+RepairShare/2)
	}
	return Cents(float64(UnitsPrice(t.IDs())) * share)
}

// Die Dauer richtet sich nach der Größe des Zuges (Masse): Ein Zweiachser ist schneller
// repariert als ein Intercity – Faktor √(Masse / 400 t), zwischen 0,2 und 1. Nach einem Ausfall
// z. B. Straßenbahn T57 6 min, Triebwagen (120 t) etwa 16 min, langer Zug 30 min.
func RepairDuration(t Train, condition float64, broken bool) time.Duration {
	size := math.Max(0.2, math.Min(1, math.Sqrt(t.MassT()/400)))
	full := time.Duration(float64(RepairTime) * size)
	if broken {
		return full
	}
	return max(minRepairTime, time.Duration(float64(full)*(1-condition)))
}

// Starter: Fährt der Zug mit Einsteiger-Material (alte Fahrzeuge mit hohem Verschleiß)?
func (t Train) Starter() bool {
	for _, u := range t.Units {
		if _, ok := wearPerKm[u.ID]; ok {
			return true
		}
	}
	return false
}
