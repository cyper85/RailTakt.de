package game

import (
	"math"

	"trainsimulator/internal/network"
)

// Infrastrukturkasse der öffentlichen Hand (gemeinsam für alle Spieler).
//
// Einnahmen: alle Trassen- und Stationsentgelte. Ausgaben (Instandhaltung):
//   - Verschleiß je Zugkilometer (bei jeder Fahrt): WearPerTrainKm × Streckensatz × Zugfaktor –
//     schwere Züge auf Hauptstrecken kosten am meisten.
//   - Grundkosten je Spielstunde für jede Strecke und Station, die in den letzten 7 Spieltagen
//     genutzt wurde (nie befahrene Strecken kosten nichts).
//
// Regelkreis: Einmal je Spieltag passt sich der Gebührenfaktor (FeeLevel) an die Reserve der Kasse
// an (Tage Instandhaltung im Voraus); ist sie übervoll, entnimmt das Land einen Teil (StateGrab).
// Dazu kommt ein Zuschlag nach Unternehmensgröße (SizeFactor) und ggf. ein Ereignis.

const (
	InfraUseHours  = 7 * 24 // so lange zählt eine Strecke/Station als genutzt
	WearPerTrainKm = 1.2    // € je Zugkm × Streckensatz × Zugfaktor (Streckensatz wie bei der Gebühr)

	ReserveLow    = 5.0  // Tage: darunter steigen die Gebühren
	ReserveHigh   = 20.0 // Tage: darüber sinken sie
	ReserveGrab   = 30.0 // Tage: darüber greift das Land zu …
	ReserveAfter  = 15.0 // … und lässt so viele Tage in der Kasse
	FeeLevelMin   = 0.5
	FeeLevelMax   = 5.0
	InfraStartEUR = 1_000_000 // Anfangsbestand der Kasse
)

// Grundkosten je Spieltag (Euro) je genutztem Streckenkilometer nach Streckenart.
func trackUpkeepPerKmDay(p *network.Path) float64 {
	switch {
	case p.Railway == "tram":
		return 80
	case p.Railway == "subway" || p.Railway == "monorail":
		return 100
	case p.Railway == "narrow_gauge":
		return 50
	case p.Maxspeed >= 200:
		return 200
	case p.Usage == "main":
		return 120
	default:
		return 60
	}
}

// Grundkosten je Spieltag (Euro) einer genutzten Station nach Größenklasse.
var stationUpkeepPerDay = [8]float64{0, 4000, 2000, 1000, 400, 200, 80, 30}

// PathUpkeepPerHour: Grundkosten (Cent) einer genutzten Strecke je Spielstunde.
func PathUpkeepPerHour(p *network.Path) float64 {
	return trackUpkeepPerKmDay(p) * p.Length / 1000 / 24 * 100
}

// StationUpkeepPerHour: Grundkosten (Cent) einer genutzten Station je Spielstunde.
func StationUpkeepPerHour(class int) float64 {
	class = max(1, min(7, class))
	return stationUpkeepPerDay[class] / 24 * 100
}

// Wear: Verschleißkosten (Cent) einer Fahrt für die Kasse.
func Wear(g *network.Graph, r network.Route, t Train) Cents {
	km := 0.0
	for _, s := range r.Steps {
		p := g.Paths[s.Path]
		km += p.Length / 1000 * trackRate(p)
	}
	return Euro(km * TrainFactor(t) * WearPerTrainKm)
}

// sizeSteps: Zuschlag nach Unternehmensgröße – Stützpunkte (Euro → Faktor), dazwischen
// logarithmisch; darüber gedeckelt.
var (
	sizeByAssets  = [][2]float64{{1e6, 1}, {1e7, 1.5}, {5e7, 2}}
	sizeByRevenue = [][2]float64{{5e5, 1}, {5e6, 1.5}, {2e7, 2}}
)

func logInterp(pts [][2]float64, x float64) float64 {
	if x <= pts[0][0] {
		return pts[0][1]
	}
	for i := 1; i < len(pts); i++ {
		if x <= pts[i][0] {
			a, b := pts[i-1], pts[i]
			f := math.Log(x/a[0]) / math.Log(b[0]/a[0])
			return a[1] + f*(b[1]-a[1])
		}
	}
	return pts[len(pts)-1][1]
}

// SizeFactor: Zuschlag auf die Gebühren nach Vermögen (Geld + Fahrzeugwert, Euro) und Umsatz der
// letzten 7 Spieltage (Euro) – der höhere zählt. Einsteiger ×1, große Unternehmen bis ×2.
func SizeFactor(assets, weekRevenue float64) float64 {
	return math.Max(logInterp(sizeByAssets, assets), logInterp(sizeByRevenue, weekRevenue))
}

// NextFeeLevel: Regelkreis einmal je Spieltag. reserveDays = Kasse / Instandhaltung je Tag.
func NextFeeLevel(level, reserveDays float64) float64 {
	switch {
	case reserveDays < 0:
		level *= 1.15
	case reserveDays < ReserveLow:
		level *= 1.07
	case reserveDays > ReserveHigh:
		level *= 0.95
	}
	return math.Max(FeeLevelMin, math.Min(FeeLevelMax, math.Round(level*100)/100))
}

// StateGrab: Wie viel (Cent) entnimmt das Land bei dieser Kasse und Instandhaltung je Tag (Cent)?
// 0, solange die Reserve unter ReserveGrab Tagen liegt; sonst die Hälfte über ReserveAfter Tagen.
func StateGrab(balance, upkeepPerDay float64) Cents {
	if upkeepPerDay <= 0 || balance/upkeepPerDay <= ReserveGrab {
		return 0
	}
	return Cents(math.Round((balance - ReserveAfter*upkeepPerDay) / 2))
}
