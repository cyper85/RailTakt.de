package game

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
	UnlockSchedule   = "schedule"
	UnlockElectric   = "electric"
	UnlockExpress    = "express"
	UnlockHistoric   = "historic"
	UnlockFreight    = "freight"
	UnlockAutoRepair = "auto_repair"
)

var Unlocks = []Unlock{
	{ID: UnlockSchedule, Name: "Takt", Passengers: 1000,
		Description: "Umläufe mit festen Abfahrten: Eisenbahn alle 1–24 Stunden, Straßenbahn alle 10–480 Minuten (Spielzeit)."},
	{ID: UnlockElectric, Name: "Elektrozüge", Price: 30000 * 100,
		Description: "E-Loks für den Regionalverkehr, Elektrotriebzug und Niederflur-Straßenbahn."},
	{ID: UnlockExpress, Name: "Schnellzüge", Price: 80000 * 100, Requires: []string{UnlockElectric},
		Description: "Fernverkehrs-Lok und Reisezugwagen für über 160 km/h."},
	{ID: UnlockHistoric, Name: "Historische Züge", Price: 40000 * 100,
		Description: "Dampfloks für Sonderzüge – auch auf der Schmalspur."},
	{ID: UnlockFreight, Name: "Güterverkehr", Price: 60000 * 100,
		Description: "Güterloks und Güterwagen (Güterkunden folgen)."},
	{ID: UnlockAutoRepair, Name: "Automatische Wartung", Price: 25000 * 100,
		Description: "Züge, die an einer eigenen Basis stehen, werden ab 80 % Zustand abwärts von selbst gewartet (Kosten wie von Hand)."},
}

// unitUnlock: Welche Freischaltung braucht ein Fahrzeug? (nicht aufgeführt = frei)
var unitUnlock = map[string]string{
	"e_lok_regio": UnlockElectric, "et_regio": UnlockElectric, "tram": UnlockElectric,
	"e_lok_fern": UnlockExpress, "reisezugwagen": UnlockExpress,
	"dampflok": UnlockHistoric, "schmalspur_dampf": UnlockHistoric,
	"e_lok_gueter": UnlockFreight, "containerwagen": UnlockFreight, "kesselwagen": UnlockFreight, "schuettgutwagen": UnlockFreight,
}

// UnitUnlock liefert die nötige Freischaltung eines Fahrzeugs ("" = keine).
func UnitUnlock(id string) string { return unitUnlock[id] }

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
func (p Progress) CanBuy(id string) (bool, string) {
	u, ok := UnlockByID(id)
	switch {
	case !ok:
		return false, "unbekannte Freischaltung"
	case p.Has(id):
		return false, "schon freigeschaltet"
	case u.Price == 0:
		return false, "wird durch beförderte Fahrgäste freigespielt"
	}
	for _, r := range u.Requires {
		if !p.Has(r) {
			req, _ := UnlockByID(r)
			return false, "erst " + req.Name + " freischalten"
		}
	}
	return true, ""
}

// MissingUnlock: erste Freischaltung, die für diese Fahrzeuge fehlt ("" = alles frei).
func (p Progress) MissingUnlock(ids []string) string {
	for _, id := range ids {
		if need := unitUnlock[id]; need != "" && !p.Has(need) {
			return need
		}
	}
	return ""
}

func init() {
	for i := range UnitTypes {
		UnitTypes[i].Unlock = unitUnlock[UnitTypes[i].ID]
	}
}
