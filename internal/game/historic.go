package game

import "math"

// Historische Züge (Stufe A, siehe Abschnitt 6 der Doku): Ein Zug ist historisch, wenn alle seine
// Fahrzeuge historisch sind – Lok und Wagen. Er fährt Fahrgäste zum Normaltarif (wie die HSB im
// Nahverkehr), kostet aber doppelt: ein Betriebszuschlag (Kohle, Wasser, Personal) in Höhe der
// Trassengebühr und doppelter Verschleiß. Dafür steigert er das Ansehen (Bonus auf die Zufriedenheit);
// wer keine historischen Züge fährt, verliert nichts.
//
// Zwei Arten: Museumsfahrzeuge (Dampf, Krokodil, Donnerbüchse …) mit Zuschlag und doppeltem Verschleiß;
// Nostalgiefahrzeuge (Ferkeltaxi, Gotha- und Tatra-Straßenbahnen) noch im Alltagsbetrieb – sie
// verschleißen als Einsteigerfahrzeuge ohnehin schneller (failure.go), zahlen keinen Zuschlag, zählen
// aber genauso für Ansehen und Ausflügler.

// historicUnits: Museumsfahrzeuge (Dampfloks, Altbau-Triebwagen, Wagen alter Bauart).
var historicUnits = map[string]bool{
	"dampflok": true, "donnerbuechse": true, "br479": true,
	"schmalspur_dampf": true, "br99_73": true, "br99_77": true, "br99_23": true, "br99_32": true,
	"iv_k": true, "rbb_99_4011": true, "schmalspur_wagen": true, "schmalspur_packwagen": true,
	// SVT Görlitz (DR VT 18.16): alle Teile der Familie
	"svt_goerlitz_kopf": true, "svt_goerlitz_mitte": true, "svt_goerlitz_ende_fs": true,
	// Zahnradbahnen: die ersten Züge von Wendelstein (1912) und Zugspitze (1929)
	"wendelstein_lok_1912": true, "wendelstein_vorstell_1912": true,
	"bzb_lok_1929": true, "bzb_wagen_1929": true, "bzb_vorstell_1929": true,
	// international
	"cpr_selkirk": true, "heavyweight_coach": true, "sbb_krokodil": true, "sbb_leichtstahl": true,
	"lner_a3": true, "gresley_teak": true, "drgw_k36": true,
	"wsw_kaiserwagen": true, "wsw_kaiserwagen22": true, // Kaiserwagen der Wuppertaler Schwebebahn (1900)
}

// nostalgiaUnits: Nostalgiefahrzeuge – historisch, aber ohne Betriebszuschlag.
var nostalgiaUnits = map[string]bool{
	"ferkeltaxi": true, "t57": true, "b57": true, "t4_62": true, "b4_62": true,
	"t4d": true, "b4d": true, "t6a2": true, "b6a2": true,
	"wsw_gtw72_kopf": true, "wsw_gtw72_mitte": true, "wsw_gtw72_ende_fs": true, // Wuppertaler Schwebebahn bis 2019
}

func isHistoricUnit(id string) bool { return historicUnits[id] || nostalgiaUnits[id] }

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
		UnitTypes[i].Historic = isHistoricUnit(UnitTypes[i].ID)
		UnitTypes[i].Museum = historicUnits[UnitTypes[i].ID]
	}
}

// Historic: Sind alle Fahrzeuge des Zuges historisch (Museum oder Nostalgie)? Zählt für Ansehen und Ausflügler.
func (t Train) Historic() bool {
	if len(t.Units) == 0 {
		return false
	}
	for _, u := range t.Units {
		if !isHistoricUnit(u.ID) {
			return false
		}
	}
	return true
}

// Museum: Sind alle Fahrzeuge Museumsfahrzeuge? Nur dann Betriebszuschlag, doppelter Verschleiß und
// Sonderzug-Aufträge.
func (t Train) Museum() bool {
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
		if !isHistoricUnit(id) {
			return false
		}
	}
	return true
}

// HistoricSurchargeOf: Betriebszuschlag einer Fahrt (Cent) zur Trassengebühr fee; 0 für andere Züge
// (auch für Nostalgiezüge).
func (t Train) HistoricSurchargeOf(fee int64) int64 {
	if !t.Museum() {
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
