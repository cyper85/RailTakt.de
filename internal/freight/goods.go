// Package freight ist der Güterverkehr: welche Kunden es gibt (aus OSM-Flächen an
// Anschlussgleisen), welche Waren sie versenden und empfangen, und das Gütermodell, das
// Chargen (Wagenladungen) zu festen Zielen anbietet – nach dem Muster der Fahrgäste.
package freight

// Cargo ist eine Wagengattung: Welche Waren ein Wagen laden kann.
type Cargo string

const (
	CargoBulk      Cargo = "schuett"   // offener Schüttgutwagen
	CargoSilo      Cargo = "silo"      // gedeckter Schüttgut-/Silowagen
	CargoTank      Cargo = "kessel"    // Kesselwagen
	CargoFlat      Cargo = "flach"     // Flach-/Rungenwagen
	CargoBox       Cargo = "stueck"    // gedeckter Wagen (Schiebewand)
	CargoContainer Cargo = "container" // Containertragwagen
	CargoCar       Cargo = "auto"      // Autotransportwagen
)

// Good ist eine Warengruppe.
type Good struct {
	ID    string  `json:"id"`
	Name  string  `json:"name"`
	Cargo Cargo   `json:"cargo"`
	Tons  float64 `json:"tons"`   // Nutzlast je Wagen (nur zur Anzeige)
	PerKm float64 `json:"per_km"` // Fracht in Euro je Wagen und Kilometer Luftlinie
}

// Goods ist der Warenkatalog.
var Goods = []Good{
	{ID: "kohle", Name: "Kohle", Cargo: CargoBulk, Tons: 60, PerKm: 3.2},
	{ID: "kies", Name: "Kies und Schotter", Cargo: CargoBulk, Tons: 60, PerKm: 3.0},
	{ID: "schrott", Name: "Schrott", Cargo: CargoBulk, Tons: 50, PerKm: 3.4},
	{ID: "zement", Name: "Zement und Kalk", Cargo: CargoSilo, Tons: 55, PerKm: 3.6},
	{ID: "getreide", Name: "Getreide", Cargo: CargoSilo, Tons: 50, PerKm: 3.6},
	{ID: "kali", Name: "Kali und Salz", Cargo: CargoSilo, Tons: 55, PerKm: 3.4},
	{ID: "oel", Name: "Mineralöl", Cargo: CargoTank, Tons: 55, PerKm: 4.2},
	{ID: "chemie", Name: "Chemie", Cargo: CargoTank, Tons: 50, PerKm: 4.6},
	{ID: "stahl", Name: "Stahl", Cargo: CargoFlat, Tons: 55, PerKm: 4.2},
	{ID: "holz", Name: "Holz", Cargo: CargoFlat, Tons: 45, PerKm: 3.4},
	{ID: "papier", Name: "Papier", Cargo: CargoBox, Tons: 35, PerKm: 4.2},
	{ID: "stueckgut", Name: "Stückgut", Cargo: CargoBox, Tons: 25, PerKm: 4.4},
	{ID: "container", Name: "Container", Cargo: CargoContainer, Tons: 40, PerKm: 4.6},
	{ID: "autos", Name: "Autos", Cargo: CargoCar, Tons: 15, PerKm: 5.0},
}

var goodByID = func() map[string]*Good {
	m := map[string]*Good{}
	for i := range Goods {
		m[Goods[i].ID] = &Goods[i]
	}
	return m
}()

// GoodByID liefert eine Ware (nil, wenn unbekannt).
func GoodByID(id string) *Good { return goodByID[id] }

// Freight: Fracht in Euro für eine Wagenladung über km (Luftlinie) – Grundbetrag für
// Be- und Entladen plus Kilometer.
func (g *Good) Freight(km float64) float64 { return FreightScale * (freightBase + g.PerKm*km) }

// freightBase: Grundbetrag je Wagenladung fürs Be- und Entladen (Euro, vor FreightScale).
const freightBase = 15.0

// FreightScale: Frachtsätze (PerKm, freightBase) entsprechen etwa echten Preisen; Trassengebühren und
// Fahrgeld sind im Spiel aber hochskaliert. Damit ein voller Güterzug wie ein Personenzug seine Gebühr
// einfährt, gilt dieser Faktor (Dez. 2026; vorher brachte ein Getreidewagen über 44 km 174 € – etwa so
// viel wie vier Fahrgäste, bei 1.944 € Trassengebühr für den Zug).
const FreightScale = 5.0
