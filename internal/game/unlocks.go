package game

import (
	"math"
	"trainsimulator/internal/msg"
)

// Freischaltungen: Teile werden durch Spielfortschritt (beförderte Fahrgäste) freigespielt,
// andere mit Geld gekauft. Fahrzeuge, die ein Spieler schon besitzt, bleiben nutzbar – gesperrt
// ist nur das Kaufen bzw. Anhängen neuer Fahrzeuge.

type Unlock struct {
	ID          string   `json:"id"`
	Name        string   `json:"name"`
	Description string   `json:"description"`
	Price       Cents    `json:"price,omitempty"`      // mit Geld zu kaufen (0 = nicht käuflich)
	Passengers  float64  `json:"passengers,omitempty"` // ab so vielen beförderten Fahrgästen frei
	Requires    []string `json:"requires,omitempty"`
}

const (
	UnlockSchedule      = "schedule"
	UnlockElectric      = "electric"
	UnlockExpress       = "express"
	UnlockHistoric      = "historic"
	UnlockFreight       = "freight"
	UnlockAutoRepair    = "auto_repair"
	UnlockScheduleHours = "schedule_hours"
	UnlockScheduleDays  = "schedule_days"
	UnlockTimetable     = "timetable"
	UnlockTramTrain     = "tramtrain"
	UnlockFluegel       = "fluegel"
	UnlockSymmetry      = "symmetry"
	UnlockPlannerPlus   = "planner_plus"
	UnlockSubway        = "subway"
	UnlockMonorail      = "monorail"
	UnlockETCS          = "etcs"
)

var Unlocks = []Unlock{
	{ID: UnlockSchedule, Name: "Takt", Passengers: 1000,
		Description: "Umläufe mit festen Abfahrten: Eisenbahn alle 1–24 Stunden, Straßenbahn alle 10–480 Minuten, U-Bahn und Schwebebahn alle 5–480 Minuten (Spielzeit)."},
	{ID: UnlockElectric, Name: "Elektrozüge", Price: 30000 * 100,
		Description: "E-Loks für den Regionalverkehr, Elektro- und Akkutriebzüge (FLIRT, Talent, Mireo), schnelle Doppelstock-Triebzüge (KISS, Desiro HC, Coradia Max, DDEMU2 – bis 200 km/h, mit ETCS), S-Bahnen mit Stromschiene (Berlin, Hamburg) moderne Niederflur-Straßenbahnen und die heutigen Zahnradbahn-Züge (Wendelstein, Zugspitze)."},
	{ID: UnlockExpress, Name: "Schnellzüge", Price: 80000 * 100, Requires: []string{UnlockElectric},
		Description: "Schnellzüge (ICE 4, TGV M, Frecciarossa, Eurostar, Smile, Talgo, Railjet), Fernverkehrsloks und Reisezugwagen über 160 km/h – auch Mehrsystemloks für Gleichstrom 1,5/3 kV im Ausland (Taurus 1216, Vectron MS) –, schnelle Doppelstockwagen mit ETCS-Steuerwagen."},
	{ID: UnlockTramTrain, Name: "Stadtbahn (Tram-Train)", Price: 50000 * 100, Requires: []string{UnlockElectric},
		Description: "Straßenbahnen, die auch auf Eisenbahn- und Schmalspurstrecken fahren (Combino Duo wie in Nordhausen, Citylink wie in Chemnitz, Zweisystemwagen wie in Karlsruhe) und Akku-Straßenbahnen für Abschnitte ohne Fahrdraht."},
	{ID: UnlockSubway, Name: "U-Bahn", Price: 60000 * 100, Requires: []string{UnlockElectric},
		Description: "Basen an U-Bahnhöfen und U-Bahn-Züge aus München (C2), Nürnberg (G1), Berlin (J und JK), Hamburg (DT5) und Paris (MF 19). Jeder Zug fährt, wo Stromschiene und Profil passen."},
	{ID: UnlockMonorail, Name: "Schwebebahn", Price: 30000 * 100, Requires: []string{UnlockElectric},
		Description: "Basen an Schwebebahnhöfen und ihre Fahrzeuge: Wuppertal (Generation 15, GTW 72; Kaiserwagen mit „Historische Züge“), H-Bahn Dortmund und SkyTrain Düsseldorf sowie die Bergschwebebahn Dresden. Jedes Fahrzeug fährt nur auf seiner eigenen Schwebebahn."},
	{ID: UnlockHistoric, Name: "Historische Züge", Price: 40000 * 100,
		Description: "Dampfloks für Sonderzüge – auch auf der Schmalspur – die ersten Züge der Zahnradbahnen (Wendelstein 1912, Zugspitze 1929) und den Kaiserwagen der Wuppertaler Schwebebahn (1900)."},
	{ID: UnlockFreight, Name: "Güterverkehr", Price: 60000 * 100,
		Description: "Güterlok und Güterwagen: Wagenladungen zwischen Werken, Steinbrüchen, Silos und Terminals an Anschlussgleisen."},
	{ID: UnlockAutoRepair, Name: "Automatische Wartung", Price: 25000 * 100,
		Description: "Züge, die an einer eigenen Basis stehen, werden ab 80 % Zustand abwärts von selbst gewartet (Kosten wie von Hand)."},
	{ID: UnlockScheduleHours, Name: "Betriebszeiten", Price: 15000 * 100, Requires: []string{UnlockSchedule},
		Description: "Umläufe nur zu bestimmten Uhrzeiten fahren lassen – z. B. Nachtlinien oder Verstärker im Berufsverkehr."},
	{ID: UnlockScheduleDays, Name: "Betriebstage", Price: 10000 * 100, Requires: []string{UnlockSchedule},
		Description: "Umläufe nur an bestimmten Wochentagen fahren lassen – z. B. nur werktags oder nur am Wochenende."},
	{ID: UnlockTimetable, Name: "Bildfahrplan", Price: 20000 * 100, Requires: []string{UnlockSchedule},
		Description: "Zeit-Weg-Diagramm je Umlauf: alle Züge auf der Strecke, Konflikte, zweigleisige Abschnitte; planmäßige Wartezeiten an Kreuzungshalten und Startminute per Ziehen."},
	{ID: UnlockFluegel, Name: "Flügelzug", Price: 30000 * 100, Requires: []string{UnlockSchedule, UnlockTimetable},
		Description: "Umläufe mit Zugteilen: gemeinsam losfahren, unterwegs flügeln (3 min), Teile stehen lassen und wieder vereinigen (7 min) – wie RB 23/46 Erfurt–Arnstadt–Saalfeld/Ilmenau."},
	{ID: UnlockSymmetry, Name: "Symmetrieminute", Price: 25000 * 100, Requires: []string{UnlockSchedule, UnlockTimetable},
		Description: "Integraler Taktfahrplan: Symmetrieachsen im Bildfahrplan, Abweichung je Bahnhof und Ausrichten per Knopf – damit mehrere Takte an Knoten zusammenpassen."},
	{ID: UnlockETCS, Name: "ETCS", Price: 40000 * 100,
		Description: "Zugsicherung ETCS: Züge mit ETCS an Bord (ICE 4, TGV M, Frecciarossa, e320, Smile, Talgo 230, Railjet, Vectron, KISS, Desiro HC, Coradia Max, DDEMU2, Doppelstock-Steuerwagen ETCS) befahren Strecken, die nur mit ETCS gesichert sind (Nürnberg–Erfurt, Erfurt–Leipzig/Halle, Wendlingen–Ulm) – auch Güterzüge mit Vectron ab 120 km/h."},
	{ID: UnlockPlannerPlus, Name: "Taktplaner Plus", Price: 15000 * 100, Requires: []string{UnlockSchedule, UnlockTimetable},
		Description: "Schneller planen: zwischen Umlauf und Bildfahrplan hin- und herspringen, Züge direkt im Umlauf oder Bildfahrplan duplizieren (bei voller Basis samt Stellplatz)."},
}

// unitUnlock: Welche Freischaltung braucht ein Fahrzeug? (nicht aufgeführt = frei)
var unitUnlock = map[string]string{
	"e_lok_regio": UnlockElectric, // Gelenkfahrzeuge: Feld Unlock der Familie (modules.go)
	"e_lok_fern":  UnlockExpress, "reisezugwagen": UnlockExpress,
	"vectron_ac": UnlockExpress, "taurus": UnlockExpress, "taurus_ms": UnlockExpress, "vectron_ms": UnlockExpress, "dosto_200": UnlockExpress, "dosto_steuer_etcs": UnlockExpress, "rj_wagen": UnlockExpress, "rj_steuer": UnlockExpress,
	"dampflok": UnlockHistoric, "schmalspur_dampf": UnlockHistoric,
	"br479": UnlockHistoric, "br99_73": UnlockHistoric, "br99_77": UnlockHistoric, "br99_23": UnlockHistoric, "iv_k": UnlockHistoric, "rbb_99_4011": UnlockHistoric,
	"br99_32": UnlockHistoric, "donnerbuechse": UnlockHistoric,
	"cpr_selkirk": UnlockHistoric, "heavyweight_coach": UnlockHistoric, "sbb_krokodil": UnlockHistoric, "sbb_leichtstahl": UnlockHistoric,
	"lner_a3": UnlockHistoric, "gresley_teak": UnlockHistoric, "drgw_k36": UnlockHistoric,
	"wendelstein_lok_1912": UnlockHistoric, "wendelstein_vorstell_1912": UnlockHistoric,
	"bzb_lok_1929": UnlockHistoric, "bzb_wagen_1929": UnlockHistoric, "bzb_vorstell_1929": UnlockHistoric,
	"wendelstein_hge22": UnlockElectric, "wendelstein_wagen": UnlockElectric, "wendelstein_steuer": UnlockElectric,
	"bzb_stadler_2006": UnlockElectric,
	"e_lok_gueter":     UnlockFreight, "containerwagen": UnlockFreight, "kesselwagen": UnlockFreight, "schuettgutwagen": UnlockFreight,
	"silowagen": UnlockFreight, "rungenwagen": UnlockFreight, "schiebewandwagen": UnlockFreight, "autowagen": UnlockFreight,
	"schmalspur_gwagen": UnlockFreight, "schmalspur_owagen": UnlockFreight, "schmalspur_rungenwagen": UnlockFreight,
	"schmalspur_kesselwagen": UnlockFreight,
	"wsw_gtw15":              UnlockMonorail, "wsw_gtw72": UnlockMonorail, "hbahn_dortmund": UnlockMonorail, "skytrain_dus": UnlockMonorail,
	"dvb_schwebebahn": UnlockMonorail, "wsw_kaiserwagen": UnlockHistoric, // Basis braucht ohnehin „Schwebebahn“
}

// UnitUnlock liefert die nötige Freischaltung eines Fahrzeugs ("" = keine).
func UnitUnlock(id string) string {
	if need, ok := unitUnlock[id]; ok {
		return need
	}
	u, _ := UnitByID(id) // Teile von Gelenkfahrzeugen: Freischaltung der Familie
	return u.Unlock
}

func UnlockByID(id string) (Unlock, bool) {
	for _, u := range Unlocks {
		if u.ID == id {
			return u, true
		}
	}
	return Unlock{}, false
}

// Progress ist der Stand eines Spielers.
type Progress struct {
	Passengers float64
	Bought     map[string]bool
}

// Has: Ist die Freischaltung frei (gekauft oder durch Fortschritt erreicht)?
func (p Progress) Has(id string) bool {
	if p.Bought[id] {
		return true
	}
	u, ok := UnlockByID(id)
	return ok && u.Price == 0 && u.Passengers > 0 && p.Passengers >= u.Passengers
}

// CanBuy: Lässt sich die Freischaltung jetzt kaufen? Liefert sonst den Grund.
func (p Progress) CanBuy(id string) (bool, *msg.Msg) {
	u, ok := UnlockByID(id)
	switch {
	case !ok:
		return false, msg.New("unlock.unknown")
	case p.Has(id):
		return false, msg.New("unlock.already")
	case u.Price == 0:
		return false, msg.New("unlock.byPassengers")
	}
	for _, r := range u.Requires {
		if !p.Has(r) {
			return false, msg.New("unlock.needFirst", "unlock", msg.New("ul."+r))
		}
	}
	return true, nil
}

// MissingUnlock: erste Freischaltung, die für diese Fahrzeuge fehlt ("" = alles frei).
func (p Progress) MissingUnlock(ids []string) string {
	for _, id := range ExpandLegacy(ids) {
		if need := UnitUnlock(id); need != "" && !p.Has(need) {
			return need
		}
	}
	return ""
}

func init() {
	for i := range UnitTypes {
		if need, ok := unitUnlock[UnitTypes[i].ID]; ok {
			UnitTypes[i].Unlock = need
		}
	}
}

// ScheduleLimit: Wie viele Umläufe darf ein Spieler mit so vielen beförderten Fahrgästen haben?
// Der erste kommt mit 1.000 Fahrgästen, jeder weitere mit 10.000 mehr (10.000, 20.000, 30.000 …).
func ScheduleLimit(passengers float64) int {
	if passengers < 1000 {
		return 0
	}
	return 1 + int(passengers/10000)
}

// ScheduleThreshold: ab so vielen Fahrgästen ist der n-te Umlauf (n ≥ 1) erlaubt.
func ScheduleThreshold(n int) float64 {
	if n <= 1 {
		return 1000
	}
	return float64(n-1) * 10000
}

// Betriebszeit eines Umlaufs: Stunden [HourFrom, HourTo) – über Mitternacht, wenn HourFrom > HourTo
// (Nachtlinie 22–5) – und Wochentage als Bitmaske (Bit 0 = Montag … Bit 6 = Sonntag).
const AllDays = 0x7f

// Operates: Fährt der Umlauf zur Spielzeit t (Sekunden, Tag 0 = Montag)? Eine Abfahrt nach
// Mitternacht in einem Fenster über Mitternacht gehört zum Betriebstag davor (die Nacht von
// Freitag auf Samstag zählt zum Freitag).
func Operates(hourFrom, hourTo, days int, t float64) bool {
	day := int(math.Floor(t / 86400))
	hour := int((t - float64(day)*86400) / 3600)
	in := true
	switch {
	case hourFrom == hourTo || (hourFrom == 0 && hourTo == 24):
		// ganztags
	case hourFrom < hourTo:
		in = hour >= hourFrom && hour < hourTo
	default: // über Mitternacht
		in = hour >= hourFrom || hour < hourTo
		if hour < hourTo {
			day-- // gehört zum Vortag
		}
	}
	wd := ((day % 7) + 7) % 7
	return in && days&(1<<wd) != 0
}
