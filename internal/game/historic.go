package game

import "math"

// Historische Züge (Stufe A, siehe Abschnitt 6 der Doku): Ein Zug ist historisch, wenn alle seine
// Fahrzeuge historisch sind – Lok und Wagen. Er fährt Fahrgäste zum Normaltarif (wie die HSB im
// Nahverkehr), kostet aber doppelt: ein Betriebszuschlag (Kohle, Wasser, Personal) in Höhe der
// Trassengebühr und doppelter Verschleiß. Dafür steigert er das Ansehen (Bonus auf die Zufriedenheit);
// wer keine historischen Züge fährt, verliert nichts.

// historicUnits: historische Fahrzeuge (Dampfloks, Altbau-Triebwagen, Wagen alter Bauart).
var historicUnits = map[string]bool{
	"dampflok": true, "donnerbuechse": true, "br479": true,
	"schmalspur_dampf": true, "br99_73": true, "br99_77": true, "br99_23": true, "br99_32": true,
	"iv_k": true, "rbb_99_4011": true, "schmalspur_wagen": true, "schmalspur_packwagen": true,
	// international
	"cpr_selkirk": true, "heavyweight_coach": true, "sbb_krokodil": true, "sbb_leichtstahl": true,
	"lner_a3": true, "gresley_teak": true, "drgw_k36": true,
}

const (
	// HistoricSurcharge: Betriebszuschlag eines historischen Zuges als Anteil der Trassengebühr.
	HistoricSurcharge = 1.0
	// historicWear: Verschleiß historischer Züge gegenüber dem Normalwert.
	historicWear = 2.0
	// Ansehen: bis zu TraditionBonusMax Punkte auf die Zufriedenheit, voll ab TraditionFullShare der
	// Fahrten mit historischen Zügen (darunter anteilig).
	TraditionBonusMax  = 5.0
	TraditionFullShare = 0.1
)

func init() {
	for i := range UnitTypes {
		UnitTypes[i].Historic = historicUnits[UnitTypes[i].ID]
	}
}

// Historic: Sind alle Fahrzeuge des Zuges historisch?
func (t Train) Historic() bool {
	if len(t.Units) == 0 {
		return false
	}
	for _, u := range t.Units {
		if !historicUnits[u.ID] {
			return false
		}
	}
	return true
}

// HistoricIDs: Ist eine Zusammenstellung (Fahrzeug-IDs) komplett historisch?
func HistoricIDs(ids []string) bool {
	if len(ids) == 0 {
		return false
	}
	for _, id := range ids {
		if !historicUnits[id] {
			return false
		}
	}
	return true
}

// HistoricSurchargeOf: Betriebszuschlag einer Fahrt (Cent) zur Trassengebühr fee; 0 für andere Züge.
func (t Train) HistoricSurchargeOf(fee int64) int64 {
	if !t.Historic() {
		return 0
	}
	return int64(math.Round(float64(fee) * HistoricSurcharge))
}

// TraditionBonus: Bonuspunkte auf die Zufriedenheit für historische Fahrten (nie negativ).
func TraditionBonus(historicRuns, runs int) float64 {
	if historicRuns <= 0 || runs <= 0 {
		return 0
	}
	share := float64(historicRuns) / float64(runs)
	return math.Round(TraditionBonusMax*math.Min(1, share/TraditionFullShare)*10) / 10
}
