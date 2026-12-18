package game

import (
	"math"
	"slices"
	"time"

	"trainsimulator/internal/network"
)

// Wirtschaft: Startkapital, Preise für Basen und Fahrzeuge, Trassengebühr.
// Geld wird in Cent gespeichert und gerechnet (Cents), angezeigt in Euro.

type Cents = int64

func Euro(e float64) Cents { return Cents(math.Round(e * 100)) }

const (
	StartMoney     Cents = 20000 * 100 // Startkapital
	StartBaseClass       = 6           // erste Basis kostenlos an Stationen dieser Klasse oder kleiner (6, 7)
	StartSlots           = 2           // Stellplätze einer neuen Basis
	ResaleShare          = 0.6         // Anteil des Neupreises beim Verkauf
	SlotPriceShare       = 0.3         // ein weiterer Stellplatz kostet diesen Anteil des Basispreises
	minSlotPrice   Cents = 2000 * 100
)

// Basispreis nach Größenklasse 1 … 7 (Eisenbahn). Straßenbahn, U-Bahn und Schmalspur sind günstiger.
var basePrices = [8]float64{0, 400000, 200000, 100000, 50000, 25000, 10000, 5000}
var baseModeFactor = map[string]float64{ModeRail: 1, ModeTram: 0.5, ModeNarrowGauge: 0.6, ModeSubway: 0.7, ModeMonorail: 0.6}

// BasePrice: Preis einer Basis an einer Station dieser Klasse.
func BasePrice(class int, mode string) Cents {
	class = max(1, min(7, class))
	f := baseModeFactor[mode]
	if f == 0 {
		f = 1
	}
	return Euro(basePrices[class] * f)
}

// SlotPrice: Preis für einen weiteren Stellplatz an einer Basis.
func SlotPrice(class int, mode string) Cents {
	return max(minSlotPrice, Cents(float64(BasePrice(class, mode))*SlotPriceShare))
}

// UnitsPrice: Neupreis einer Liste von Fahrzeugen.
func UnitsPrice(ids []string) Cents {
	var c Cents
	for _, id := range ids {
		if u, ok := UnitByID(id); ok {
			c += Cents(u.Price) * 100
		}
	}
	return c
}

// ResaleValue: Erlös beim Verkauf.
func ResaleValue(ids []string) Cents { return Cents(float64(UnitsPrice(ids)) * ResaleShare) }

// RebuildCost: Umbauen kostet die neu angehängten Fahrzeuge zum Neupreis; abgehängte bringen den
// Verkaufserlös. Negativ = der Spieler bekommt Geld zurück.
func RebuildCost(old, new []string) Cents {
	added, removed := Diff(old, new)
	return UnitsPrice(added) - ResaleValue(removed)
}

// Diff: Welche Fahrzeuge kommen beim Umbau dazu, welche fallen weg?
func Diff(old, new []string) (added, removed []string) {
	count := map[string]int{}
	for _, id := range old {
		count[id]++
	}
	for _, id := range new {
		if count[id] > 0 {
			count[id]--
		} else {
			added = append(added, id)
		}
	}
	for id, n := range count {
		for range n {
			removed = append(removed, id)
		}
	}
	return added, removed
}

// ── Trassengebühr ────────────────────────────────────────────────────────────

// Fee ist die Trassengebühr einer Fahrt, aufgeschlüsselt.
type Fee struct {
	Track    Cents `json:"track"`    // Streckenkilometer × Streckenfaktor × Zugfaktor
	Stations Cents `json:"stations"` // Stationsentgelte an den Halten
	Total    Cents `json:"total"`
}

// Satz je Zugkilometer (Euro) nach Streckenart.
func trackRate(p *network.Path) float64 {
	switch {
	case p.Railway == "tram" || p.Railway == "subway" || p.Railway == "monorail": // U-Bahn und Schwebebahn wie Straßenbahn
		return 0.6
	case p.Railway == "narrow_gauge":
		return 0.8
	case p.Maxspeed >= 200:
		return 3.5
	case p.Usage == "main":
		return 2.0
	default:
		return 1.2 // Nebenbahn, Anschluss- und Bahnhofsgleise, unbekannt
	}
}

// Stationsentgelt je Halt nach Größenklasse (Euro, Eisenbahn); Straßenbahn- und U-Bahn-Halte ein Fünftel.
var stationFees = [8]float64{0, 40, 25, 15, 8, 4, 1.5, 0.5}

// TrainFactor: schwere Züge nutzen das Netz stärker ab. Ein leichter Schienenbus kostet
// gut die Hälfte, ein Intercity etwa das Doppelte eines Regionaltriebzugs.
func TrainFactor(t Train) float64 { return math.Max(0.4, math.Sqrt(t.MassT()/100)) }

// HighSpeedSurcharge: Auf Schnellfahrstrecken belegt ein langsamerer Zug die Blöcke länger und nimmt
// schnellen Zügen Trassen weg – sein Satz steigt mit HighSpeedKmh / vmax (ab 200 km/h kein Zuschlag,
// 160 km/h ×1,25, 120 km/h ×1,67).
func HighSpeedSurcharge(t Train) float64 {
	v := t.VmaxKmh()
	if math.IsInf(v, 0) || v >= HighSpeedKmh || v <= 0 {
		return 1
	}
	return HighSpeedKmh / v
}

// TrackFee berechnet die Trassengebühr einer Fahrt.
func TrackFee(g *network.Graph, r network.Route, t Train) Fee {
	km := 0.0
	slow := HighSpeedSurcharge(t)
	for _, s := range r.Steps {
		p := g.Paths[s.Path]
		rate := trackRate(p)
		if HighSpeedTrack(p) {
			rate *= slow
		}
		km += p.Length / 1000 * rate
	}
	fee := Fee{Track: Euro(km * TrainFactor(t))}
	stations := 0.0
	for i, st := range g.HaltStations(r) {
		if slices.Contains(r.OpHalts, r.Halts[i]) {
			continue // Betriebshalt: kein Stationsentgelt
		}
		class := 7
		if st != nil {
			class = max(1, min(7, st.Class))
		}
		f := stationFees[class]
		if (t.Mode() == ModeTram || t.Mode() == ModeSubway || t.Mode() == ModeMonorail) && (st == nil || st.Mode != ModeRail) {
			f /= 5 // Stadtbahn an einem Eisenbahnhalt zahlt den vollen Satz
		}
		stations += f
	}
	fee.Stations = Euro(stations)
	fee.Total = fee.Track + fee.Stations
	return fee
}

// ── Spielzeit ────────────────────────────────────────────────────────────────

// Epoch: zu diesem echten Zeitpunkt beginnt die Spielzeit (Tag 0 = Montag, 0:00 Uhr).
var Epoch = time.Date(2026, 1, 5, 0, 0, 0, 0, time.UTC)

// GameTime: Spielsekunden seit Epoch für einen echten Zeitpunkt.
func GameTime(t time.Time) float64 { return t.Sub(Epoch).Seconds() * GameSpeed }

// StarterPreset: Mit der ersten Basis bekommt der Spieler einen Einsteigerzug ihrer Verkehrsart
// (Schmalspur: das „Fischstäbchen“ fährt nur auf Meterspur, an 750-mm-Bahnen gibt es einen Dampfzug).
// U-Bahn: keiner – sie braucht eine Freischaltung und kann nicht die erste Basis sein.
func StarterPreset(mode, gauge string) (Preset, bool) {
	id := map[string]string{ModeRail: "ferkeltaxi", ModeTram: "t57", ModeNarrowGauge: "schmalspur_vt"}[mode]
	if mode == ModeNarrowGauge && network.GaugeClass(gauge) == network.GaugeNarrow {
		id = "schmalspur_dampf"
	}
	return PresetByID(id)
}
