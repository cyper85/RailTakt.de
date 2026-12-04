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
	return w
}

// hazardPerKm: Störungen je Kilometer – auch neue Züge bleiben selten liegen.
func hazardPerKm(condition float64) float64 {
	worn := 1 - math.Max(0, math.Min(1, condition))
	return 0.0003 + 0.008*worn*worn
}

// BreakdownChance: Wahrscheinlichkeit, auf einer Fahrt dieser Länge liegen zu bleiben.
func BreakdownChance(condition, lengthM float64) float64 {
	return 1 - math.Exp(-hazardPerKm(condition)*lengthM/1000)
}

// DrawBreakdown würfelt aus, ob und nach wie vielen Metern der Zug liegen bleibt.
func DrawBreakdown(condition, lengthM float64, rng *rand.Rand) (float64, bool) {
	d := rng.ExpFloat64() / hazardPerKm(condition) * 1000
	// nicht direkt beim Anfahren und nicht erst am Ziel
	if d < 200 || d > lengthM-100 {
		return 0, false
	}
	return d, true
}

// FixPrice: Entstören unterwegs.
func FixPrice(ids []string) Cents { return Cents(float64(UnitsPrice(ids)) * FixShare) }

// RepairPrice und RepairDuration: Reparatur an der Basis. Nach einem Ausfall voller Preis,
// sonst (Wartung) anteilig zum Verschleiß.
func RepairPrice(ids []string, condition float64, broken bool) Cents {
	share := RepairShare * (1 - condition)
	if broken {
		share = RepairShare
	}
	return Cents(float64(UnitsPrice(ids)) * share)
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
