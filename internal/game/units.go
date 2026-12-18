package game

import (
	"slices"
	"strconv"
	"strings"

	"trainsimulator/internal/network"
)

// Fahrzeugkatalog: Loks, Triebwagen, Wagen und Steuerwagen. Ein Zug ist eine
// Reihenfolge solcher Einheiten (siehe train.go). Die Werte sind an reale Fahrzeuge
// angelehnt, aber bewusst gerundet und vereinfacht.

type UnitKind string

const (
	KindLoco    UnitKind = "loco"    // Lokomotive: zieht, keine Plätze, Führerstand an beiden Enden
	KindMU      UnitKind = "mu"      // Triebwagen/Triebzug: zieht und hat Plätze, Führerstände an beiden Enden
	KindCar     UnitKind = "car"     // Wagen: gezogen, kein Führerstand
	KindControl UnitKind = "control" // Steuerwagen: gezogen, mit Führerstand (Wendezug)
)

type UnitType struct {
	ID       string   `json:"id"`
	Name     string   `json:"name"`
	NameEn   string   `json:"name_en,omitempty"` // englischer Name (names_en.go; leer = wie Name)
	Kind     UnitKind `json:"kind"`
	Mode     string   `json:"mode"`
	Traction string   `json:"traction,omitempty"` // electric, diesel, dual (Zweikraft), battery (Akku), steam (leer = ohne Antrieb)
	PowerKW  float64  `json:"power_kw,omitempty"`
	MassT    float64  `json:"mass_t"`
	LengthM  float64  `json:"length_m"`
	WidthM   float64  `json:"width_m"`
	VmaxKmh  float64  `json:"vmax_kmh"`
	Seats    int      `json:"seats,omitempty"`
	Standing int      `json:"standing,omitempty"` // Stehplätze
	Price    int      `json:"price"`              // Neupreis in Euro
	Railways []string `json:"railways"`
	Gauge    string   `json:"gauge,omitempty"`    // feste Spurweite; leer = die der Basis
	Image    string   `json:"image"`              // Draufsicht: frontend/public/units/<image>.svg
	Unlock   string   `json:"unlock,omitempty"`   // nötige Freischaltung (siehe unlocks.go)
	CabEnds  string   `json:"cab_ends,omitempty"` // Führerstände: leer = an beiden Enden (bzw. keiner bei Wagen), front, none
	Coupling string   `json:"coupling,omitempty"` // Kupplungsfamilie: nur Fahrzeuge derselben Familie passen zusammen
	Cargo    string   `json:"cargo,omitempty"`    // Güterwagen: Ladegattung (siehe internal/freight)
	// Stromsysteme (network.PowerDC/PowerAC, mehrere mit „;“); leer = üblich für die Verkehrsart
	// (Eisenbahn Wechselstrom, Straßenbahn und Schmalspur Gleichstrom). Siehe PowerSystems.
	Systems string `json:"systems,omitempty"`
	// Akku: so viele km am Stück ohne passenden Fahrdraht; geladen wird unter Fahrdraht.
	BatteryKm float64 `json:"battery_km,omitempty"`
	Part      string  `json:"part,omitempty"`     // Teil eines Gelenkfahrzeugs: kopf, mitte, ende (siehe modules.go)
	Historic  bool    `json:"historic,omitempty"` // historisches Fahrzeug (gesetzt aus historic.go)
	Museum    bool    `json:"museum,omitempty"`   // Museumsfahrzeug (Zuschlag, doppelter Verschleiß) – sonst Nostalgie
	// Signal: Zugsicherung an Bord (signals.go): leer = PZB, SignalLZB = PZB + LZB, SignalETCS = PZB + LZB + ETCS.
	Signal string `json:"signal,omitempty"`
	// Hanging: Schwebebahn-System, auf dem das Fahrzeug fährt (network.HangWuppertal …) – nur dort.
	Hanging string `json:"hanging,omitempty"`
}

const (
	CabFront = "front" // Einrichtungsfahrzeug: nur vorn ein Führerstand
	CabNone  = "none"  // angetrieben, aber ohne Führerstand (z. B. hintere Hälfte eines Gelenkwagens)
)

// FrontCab: Kann man die Einheit an der Zugspitze fahren?
func (u UnitType) FrontCab() bool { return u.Kind != KindCar && u.CabEnds != CabNone }

// RearCab: Hat die Einheit am Zugende einen Führerstand (zum Wenden ohne Umsetzen)?
func (u UnitType) RearCab() bool { return u.Kind != KindCar && u.CabEnds == "" }

// Electric: Fährt die Einheit (auch) mit Strom aus dem Fahrdraht?
func (u UnitType) Electric() bool {
	return u.Traction == "electric" || u.Traction == "battery" || u.Traction == "dual"
}

// PowerSystems: Stromsysteme, die die Einheit aus dem Fahrdraht nehmen kann.
func (u UnitType) PowerSystems() []string {
	if !u.Electric() {
		return nil
	}
	if u.Systems != "" {
		return strings.Split(u.Systems, ";")
	}
	if u.Mode == ModeRail {
		return []string{network.PowerAC}
	}
	return []string{network.PowerDC}
}

// Powered: Kann die Einheit den Zug antreiben?
func (u UnitType) Powered() bool { return u.Kind == KindLoco || u.Kind == KindMU }

var (
	railways   = []string{"rail", "light_rail"}
	tramways   = []string{"tram", "light_rail"}
	narrowways = []string{"narrow_gauge"}
	subwayways = []string{"subway"}
	hangways   = []string{"monorail"} // Schwebebahn: welches System, sagt UnitType.Hanging
	// Stadtbahn (Tram-Train): auch auf Eisenbahn- und Schmalspurgleisen – dort nach deren Regeln
	// (Blockabstand, Trassenpreis); die Spurklasse muss passen (Basis).
	tramtrainways = []string{"tram", "light_rail", "rail", "narrow_gauge"}
)

// UnitTypes: Einzelfahrzeuge und die Teile der Gelenkfahrzeuge (modules.go).
var UnitTypes = append(baseUnits, familyUnits()...)

var baseUnits = []UnitType{
	// Eisenbahn – Loks
	{ID: "e_lok_regio", Name: "E-Lok (Regionalverkehr)", Kind: KindLoco, Mode: ModeRail, Traction: "electric",
		PowerKW: 5600, MassT: 84, LengthM: 19, WidthM: 3.0, VmaxKmh: 160, Railways: railways, Gauge: "1435", Price: 45000, Image: "e_lok_regio"},
	// Schnellfahr-E-Loks (230 km/h): Siemens Vectron AC (DB-Baureihe 193, zieht den Talgo 230 als
	// ICE L) und Siemens Taurus (ÖBB 1116, Railjet).
	{ID: "vectron_ac", Signal: SignalETCS, Name: "Siemens Vectron AC (BR 193)", Kind: KindLoco, Mode: ModeRail, Traction: "electric",
		PowerKW: 6400, MassT: 90, LengthM: 18.98, WidthM: 3.0, VmaxKmh: 230, Railways: railways, Gauge: "1435", Price: 55000, Image: "vectron_ac"},
	{ID: "taurus", Signal: SignalETCS, Name: "Siemens Taurus (ÖBB 1116)", Kind: KindLoco, Mode: ModeRail, Traction: "electric",
		PowerKW: 6400, MassT: 86, LengthM: 19.28, WidthM: 3.0, VmaxKmh: 230, Railways: railways, Gauge: "1435", Price: 55000, Image: "taurus"},
	// Mehrsystemloks für den grenzüberschreitenden Verkehr: Siemens Taurus 3 (ES64U4, ÖBB/ČD 1216) zieht die
	// ČD-Railjets nach Prag – 15/25 kV Wechselstrom und 3 kV Gleichstrom (Tschechien), 230 km/h. Siemens
	// Vectron MS: alle vier Systeme (auch 1,5 kV: Niederlande), 200 km/h. Leistung unter Gleichstrom
	// etwas geringer – im Spiel vereinfacht gleich.
	{ID: "taurus_ms", Signal: SignalETCS, Name: "Siemens Taurus 3 (ÖBB/ČD 1216, Mehrsystem)", Kind: KindLoco, Mode: ModeRail,
		Traction: "electric", Systems: network.PowerAC + ";" + network.PowerDC3000,
		PowerKW: 6400, MassT: 87, LengthM: 19.58, WidthM: 3.0, VmaxKmh: 230, Railways: railways, Gauge: "1435", Price: 62000, Image: "taurus_ms"},
	{ID: "vectron_ms", Signal: SignalETCS, Name: "Siemens Vectron MS (Mehrsystem)", Kind: KindLoco, Mode: ModeRail,
		Traction: "electric", Systems: network.PowerAC + ";" + network.PowerDC1500 + ";" + network.PowerDC3000,
		PowerKW: 6400, MassT: 90, LengthM: 18.98, WidthM: 3.0, VmaxKmh: 200, Railways: railways, Gauge: "1435", Price: 60000, Image: "vectron_ms"},
	{ID: "e_lok_fern", Signal: SignalLZB, Name: "E-Lok (Fernverkehr)", Kind: KindLoco, Mode: ModeRail, Traction: "electric",
		PowerKW: 6400, MassT: 87, LengthM: 19, WidthM: 3.0, VmaxKmh: 220, Railways: railways, Gauge: "1435", Price: 60000, Image: "e_lok_fern"},
	{ID: "e_lok_gueter", Name: "E-Lok (Güterverkehr)", Kind: KindLoco, Mode: ModeRail, Traction: "electric",
		PowerKW: 5600, MassT: 85, LengthM: 19, WidthM: 3.0, VmaxKmh: 140, Railways: railways, Gauge: "1435", Price: 45000, Image: "e_lok_gueter"},
	{ID: "diesellok", Name: "Diesellok", Kind: KindLoco, Mode: ModeRail, Traction: "diesel",
		PowerKW: 1850, MassT: 79, LengthM: 16.5, WidthM: 3.0, VmaxKmh: 140, Railways: railways, Gauge: "1435", Price: 25000, Image: "diesellok"},
	// Moderne Streckendieselloks: Bombardier TRAXX P160 DE (DB-Baureihe 246, u. a. metronom) und die
	// Zweikraftlok Siemens Vectron Dual Mode (Baureihe 248) – fährt unter Fahrdraht elektrisch, sonst
	// mit Diesel, braucht also keinen Fahrdraht (Traction "dual").
	{ID: "traxx_p160de", Name: "Bombardier TRAXX P160 DE (Diesellok)", Kind: KindLoco, Mode: ModeRail, Traction: "diesel",
		PowerKW: 2200, MassT: 84, LengthM: 18.9, WidthM: 3.0, VmaxKmh: 160, Railways: railways, Gauge: "1435", Price: 40000, Image: "traxx_p160de"},
	{ID: "vectron_dm", Signal: SignalETCS, Name: "Siemens Vectron Dual Mode (Zweikraftlok)", Kind: KindLoco, Mode: ModeRail, Traction: "dual",
		PowerKW: 2400, MassT: 90, LengthM: 19.98, WidthM: 3.0, VmaxKmh: 160, Railways: railways, Gauge: "1435", Price: 50000, Image: "vectron_dm"},
	{ID: "dampflok", Name: "Dampflok mit Tender", Kind: KindLoco, Mode: ModeRail, Traction: "steam",
		PowerKW: 1500, MassT: 110, LengthM: 23, WidthM: 3.0, VmaxKmh: 100, Railways: railways, Gauge: "1435", Price: 30000, Image: "dampflok"},
	// Eisenbahn – Triebzüge (Diesel- und Elektrotriebzug: modules.go)
	// Einsteigerfahrzeug: DR-Baureihe VT 2.09 („Ferkeltaxi“, später 771/772) – alt, langsam, leicht,
	// kostet wenig Trassengebühr, verschleißt aber schnell. 13,55 m, 21,7 t, 132 kW (180 PS), 90 km/h,
	// 55 Sitzplätze; in Doppeltraktion möglich. (Ersetzt den früheren Schienenbus.)
	{ID: "ferkeltaxi", Name: "Ferkeltaxi (DR VT 2.09)", Kind: KindMU, Mode: ModeRail, Traction: "diesel", Coupling: "vt209",
		PowerKW: 132, MassT: 21.7, LengthM: 13.55, WidthM: 2.9, VmaxKmh: 90, Seats: 55, Standing: 35, Price: 8000, Railways: railways, Gauge: "1435", Image: "ferkeltaxi"},
	// Einteilige Regionaltriebwagen (Diesel), bis Dreifachtraktion:
	// Stadler Regio-Shuttle RS1 (DB-Baureihe 650): 514 kW, 120 km/h; Länge ≈ 25,5 m, Masse ≈ 40 t,
	// ≈ 70 Sitzplätze (Länge/Masse/Plätze Erfahrungswerte).
	{ID: "rs1", Name: "Stadler Regio-Shuttle RS1 (BR 650)", Kind: KindMU, Mode: ModeRail, Traction: "diesel", Coupling: "rs1",
		PowerKW: 514, MassT: 40, LengthM: 25.5, WidthM: 2.9, VmaxKmh: 120, Seats: 70, Standing: 60, Price: 18000, Railways: railways, Gauge: "1435", Image: "rs1"},
	// Alstom Coradia A TER (DB-Baureihe 641, „Walfisch“): 80 Plätze; Länge ≈ 28,9 m, Masse ≈ 48 t,
	// 2 × 257 kW, 120 km/h (Erfahrungswerte).
	{ID: "br641", Name: "Alstom Coradia A TER (BR 641)", Kind: KindMU, Mode: ModeRail, Traction: "diesel", Coupling: "br641",
		PowerKW: 514, MassT: 48, LengthM: 28.9, WidthM: 2.9, VmaxKmh: 120, Seats: 80, Standing: 60, Price: 20000, Railways: railways, Gauge: "1435", Image: "br641"},
	// Eisenbahn – Personenwagen
	{ID: "dosto", Name: "Doppelstockwagen", Kind: KindCar, Mode: ModeRail,
		MassT: 50, LengthM: 27, WidthM: 2.8, VmaxKmh: 160, Seats: 120, Railways: railways, Gauge: "1435", Standing: 40, Price: 18000, Image: "dosto"},
	{ID: "dosto_steuer", Name: "Doppelstock-Steuerwagen", Kind: KindControl, Mode: ModeRail,
		MassT: 52, LengthM: 27, WidthM: 2.8, VmaxKmh: 160, Seats: 100, Railways: railways, Gauge: "1435", Standing: 30, Price: 24000, Image: "dosto_steuer"},
	// Schnelle Doppelstockwagen für den Regionalexpress über Schnellfahrstrecken (wie die Skoda-Wagen des
	// München-Nürnberg-Express): 200 km/h; der Steuerwagen mit ETCS. Werte wie die übrigen Doppelstockwagen.
	{ID: "dosto_200", Name: "Doppelstockwagen (200 km/h)", Kind: KindCar, Mode: ModeRail,
		MassT: 50, LengthM: 27, WidthM: 2.8, VmaxKmh: 200, Seats: 120, Railways: railways, Gauge: "1435", Standing: 40, Price: 20000, Image: "dosto"},
	{ID: "dosto_steuer_etcs", Signal: SignalETCS, Name: "Doppelstock-Steuerwagen (ETCS, 200 km/h)", Kind: KindControl, Mode: ModeRail,
		MassT: 52, LengthM: 27, WidthM: 2.8, VmaxKmh: 200, Seats: 100, Railways: railways, Gauge: "1435", Standing: 30, Price: 27000, Image: "dosto_steuer"},
	// Bombardier Twindexx Vario (DB-Doppelstockwagen der neuen Generation, bis 160 km/h im Regel-
	// betrieb): Mittelwagen und Steuerwagen; Längen, Massen und Plätze Erfahrungswerte.
	{ID: "twindexx_mittel", Name: "Bombardier Twindexx Vario – Mittelwagen", Kind: KindCar, Mode: ModeRail,
		MassT: 50, LengthM: 26.8, WidthM: 2.8, VmaxKmh: 160, Seats: 120, Railways: railways, Gauge: "1435", Standing: 60, Price: 22000, Image: "twindexx_mittel"},
	{ID: "twindexx_steuer", Name: "Bombardier Twindexx Vario – Steuerwagen", Kind: KindControl, Mode: ModeRail,
		MassT: 55, LengthM: 27.3, WidthM: 2.8, VmaxKmh: 160, Seats: 90, Railways: railways, Gauge: "1435", Standing: 50, Price: 28000, Image: "twindexx_steuer"},
	// ÖBB Railjet: 7 Wagen (davon ein Steuerwagen), 205 m mit Lok, 408 Sitzplätze, 230 km/h;
	// Längen und Massen Erfahrungswerte.
	{ID: "rj_wagen", Name: "ÖBB Railjet – Wagen", Kind: KindCar, Mode: ModeRail,
		MassT: 46, LengthM: 26.5, WidthM: 2.8, VmaxKmh: 230, Seats: 62, Railways: railways, Gauge: "1435", Standing: 10, Price: 15000, Image: "rj_wagen"},
	{ID: "rj_steuer", Signal: SignalETCS, Name: "ÖBB Railjet – Steuerwagen", Kind: KindControl, Mode: ModeRail,
		MassT: 50, LengthM: 27.3, WidthM: 2.8, VmaxKmh: 230, Seats: 36, Railways: railways, Gauge: "1435", Standing: 10, Price: 22000, Image: "rj_steuer"},
	{ID: "reisezugwagen", Name: "Reisezugwagen", Kind: KindCar, Mode: ModeRail,
		MassT: 45, LengthM: 26.4, WidthM: 2.8, VmaxKmh: 200, Seats: 70, Railways: railways, Gauge: "1435", Standing: 10, Price: 12000, Image: "reisezugwagen"},
	// Historischer Personenwagen „Donnerbüchse“ (DRG Ci-28, Ganzstahl, zweiachsig): 13,92 m, 58 Sitzplätze,
	// 90 km/h, Leermasse 19,5–21,4 t; Breite wie Bi-29 (3,10 m), Stehplätze wie andere Wagen angenommen.
	{ID: "donnerbuechse", Name: "Donnerbüchse (DRG Ci-28)", Kind: KindCar, Mode: ModeRail,
		MassT: 20, LengthM: 13.92, WidthM: 3.1, VmaxKmh: 90, Seats: 58, Railways: railways, Gauge: "1435", Standing: 10, Price: 5000, Image: "donnerbuechse"},

	// Internationale historische Züge (Regelspur). Werte nach Wikipedia u. a.; was dort fehlt, ist
	// ausdrücklich geschätzt (siehe Kommentar). Lok samt Tender als ein Fahrzeug wie die „Dampflok mit Tender“.
	// Kanada: Canadian Pacific T1 „Selkirk“ (2-10-4, Montreal Locomotive Works 1929–49): Lok 205 t + Tender 134 t,
	// Zugkraft 350 kN. Geschätzt: Leistung, Länge, Breite, Höchstgeschwindigkeit.
	{ID: "cpr_selkirk", Name: "Canadian Pacific T1 „Selkirk“ (2-10-4, Kanada)", Kind: KindLoco, Mode: ModeRail, Traction: "steam",
		PowerKW: 3700, MassT: 339, LengthM: 30.2, WidthM: 3.2, VmaxKmh: 105, Railways: railways, Gauge: "1435", Price: 45000, Image: "cpr_selkirk"},
	// Nordamerikanischer Personenwagen der Heavyweight-Ära (um 1915–30): ca. 81 ft (24,7 m) über Kupplung,
	// 88 Sitzplätze (NYC-Wagen ab 1921). Geschätzt: Masse (Faustregel etwa eine Tonne je Fuß), Breite, Höchstgeschwindigkeit.
	{ID: "heavyweight_coach", Name: "Heavyweight-Personenwagen (Nordamerika, um 1925)", Kind: KindCar, Mode: ModeRail,
		MassT: 70, LengthM: 24.7, WidthM: 3.1, VmaxKmh: 130, Seats: 88, Standing: 10, Railways: railways, Gauge: "1435", Price: 7000, Image: "heavyweight_coach"},
	// Schweiz: SBB Ce 6/8 II „Krokodil“ (1919–22): 19,4 m, 128 t, Stundenleistung 1.650 kW, 65 km/h. Breite geschätzt.
	{ID: "sbb_krokodil", Name: "SBB Ce 6/8 II „Krokodil“ (Schweiz)", Kind: KindLoco, Mode: ModeRail, Traction: "electric",
		PowerKW: 1650, MassT: 128, LengthM: 19.4, WidthM: 3.0, VmaxKmh: 65, Railways: railways, Gauge: "1435", Price: 35000, Image: "sbb_krokodil"},
	// SBB-Leichtstahlwagen C4ü (1937–54): 22,7 m, 27–29 t, 72 Sitzplätze, 125 km/h (ab 1969 140). Breite geschätzt.
	{ID: "sbb_leichtstahl", Name: "SBB-Leichtstahlwagen C4ü (Schweiz)", Kind: KindCar, Mode: ModeRail,
		MassT: 28, LengthM: 22.7, WidthM: 2.9, VmaxKmh: 125, Seats: 72, Standing: 10, Railways: railways, Gauge: "1435", Price: 6000, Image: "sbb_leichtstahl"},
	// Großbritannien: LNER A3 „Flying Scotsman“ (Gresley, 4-6-2): 21,46 m mit Tender, 161 km/h (100 mph), Zugkraft 147 kN,
	// Lok 92,8 t (Wert der A1). Geschätzt: Tendermasse (≈ 57 t), Leistung, Breite.
	{ID: "lner_a3", Name: "LNER A3 „Flying Scotsman“ (Großbritannien)", Kind: KindLoco, Mode: ModeRail, Traction: "steam",
		PowerKW: 1800, MassT: 150, LengthM: 21.46, WidthM: 2.75, VmaxKmh: 161, Railways: railways, Gauge: "1435", Price: 38000, Image: "lner_a3"},
	// LNER-Teakwagen (Gresley Corridor Third, Diagram 115): 61 ft 6 in Untergestell (18,75 m), 31–35 t, 64 Sitzplätze
	// in acht Abteilen. Geschätzt: Länge über Puffer (= Untergestell), Breite, Höchstgeschwindigkeit.
	{ID: "gresley_teak", Name: "LNER-Teakwagen (Gresley Corridor Third)", Kind: KindCar, Mode: ModeRail,
		MassT: 33, LengthM: 18.75, WidthM: 2.75, VmaxKmh: 145, Seats: 64, Standing: 10, Railways: railways, Gauge: "1435", Price: 6000, Image: "gresley_teak"},
	// Eisenbahn – Güterwagen (beladen)
	{ID: "containerwagen", Name: "Containertragwagen", Kind: KindCar, Mode: ModeRail,
		MassT: 60, LengthM: 19.7, WidthM: 2.8, VmaxKmh: 120, Railways: railways, Gauge: "1435", Price: 6000, Image: "containerwagen", Cargo: "container"},
	{ID: "kesselwagen", Name: "Kesselwagen", Kind: KindCar, Mode: ModeRail,
		MassT: 80, LengthM: 16, WidthM: 2.9, VmaxKmh: 100, Railways: railways, Gauge: "1435", Price: 7000, Image: "kesselwagen", Cargo: "kessel"},
	{ID: "schuettgutwagen", Name: "Schüttgutwagen", Kind: KindCar, Mode: ModeRail,
		MassT: 90, LengthM: 15, WidthM: 3.0, VmaxKmh: 100, Railways: railways, Gauge: "1435", Price: 6000, Image: "schuettgutwagen", Cargo: "schuett"},
	{ID: "silowagen", Name: "Silowagen", Kind: KindCar, Mode: ModeRail,
		MassT: 80, LengthM: 14, WidthM: 3.0, VmaxKmh: 100, Railways: railways, Gauge: "1435", Price: 6500, Image: "silowagen", Cargo: "silo"},
	{ID: "rungenwagen", Name: "Rungenwagen", Kind: KindCar, Mode: ModeRail,
		MassT: 75, LengthM: 20, WidthM: 2.9, VmaxKmh: 120, Railways: railways, Gauge: "1435", Price: 5500, Image: "rungenwagen", Cargo: "flach"},
	{ID: "schiebewandwagen", Name: "Schiebewandwagen", Kind: KindCar, Mode: ModeRail,
		MassT: 60, LengthM: 23, WidthM: 2.9, VmaxKmh: 120, Railways: railways, Gauge: "1435", Price: 7000, Image: "schiebewandwagen", Cargo: "stueck"},
	{ID: "autowagen", Name: "Autotransportwagen", Kind: KindCar, Mode: ModeRail,
		MassT: 45, LengthM: 27, WidthM: 3.0, VmaxKmh: 120, Railways: railways, Gauge: "1435", Price: 8000, Image: "autowagen", Cargo: "auto"},

	// DR/DB-Baureihe 479.2 (bis 1992: 279.2): elektrische Triebwagen der Flachstrecke Lichtenhain –
	// Cursdorf (Oberweißbacher Bergbahn), Neubauten 1982/84 im RAW Berlin-Schöneweide; 600 V Gleichstrom,
	// 11,6 m, 19,5 t, 2 × 60 kW, 50 km/h, 24 + 84 Plätze (Wikipedia). Einzeln oder zu zweit; Breite geschätzt.
	{ID: "br479", Name: "DR-Baureihe 479.2 (Flachstrecke Oberweißbach)", Kind: KindMU, Mode: ModeRail, Traction: "electric",
		Systems: "dc", Coupling: "br479", PowerKW: 120, MassT: 19.5, LengthM: 11.6, WidthM: 2.2, VmaxKmh: 50, Seats: 24, Standing: 84,
		Price: 9000, Railways: railways, Gauge: "1435", Image: "br479"},

	// ── Schwebebahn (Freischaltung „Schwebebahn“) ── Werte nach Wikipedia (Stehplätze Generation 15:
	// höchster der dort genannten Werte; H-Bahn: je Kabine). Jedes Fahrzeug fährt nur auf seinem System.
	// Wuppertal, Baureihe 14 „Generation 15“ (Vossloh Kiepe, 2015–2020, 31 Züge): dreiteiliger
	// Gelenktriebwagen, Führerstände an beiden Enden, 4 × 75 kW, 65 km/h (Strecke 60), ETCS.
	{ID: "wsw_gtw15", Name: "Schwebebahn Wuppertal Generation 15", Kind: KindMU, Mode: ModeMonorail, Traction: "electric", Hanging: network.HangWuppertal,
		Signal: SignalETCS, PowerKW: 300, MassT: 23.4, LengthM: 24, WidthM: 2.2, VmaxKmh: 65, Seats: 45, Standing: 130,
		Price: 30000, Railways: hangways, Image: "wsw_gtw15"},
	// Baureihe 72 (MAN/Siemens/Kiepe, 1972–1974, 28 Züge, bis 2019 im Einsatz): dreiteilig, 4 × 50 kW.
	{ID: "wsw_gtw72", Name: "Schwebebahn Wuppertal GTW 72", Kind: KindMU, Mode: ModeMonorail, Traction: "electric", Hanging: network.HangWuppertal,
		Signal: SignalETCS, PowerKW: 200, MassT: 22.2, LengthM: 24.06, WidthM: 2.2, VmaxKmh: 60, Seats: 48, Standing: 156,
		Price: 14000, Railways: hangways, Image: "wsw_gtw72"},
	// Kaiserwagen (Baureihe 00, Wagen 5 + 22, Van der Zypen & Charlier 1900): Kaiser Wilhelm II. fuhr
	// 1900 die Probefahrt. Ein Paar aus Hauptwagen (mit Führerstand) und Nebenwagen – im Spiel eine
	// Einheit, Führerstand nur vorn (wendet in den Schleifen Vohwinkel und Oberbarmen). Heute Kaffeefahrten.
	{ID: "wsw_kaiserwagen", Name: "Kaiserwagen (Wagen 5 + 22)", Kind: KindMU, Mode: ModeMonorail, Traction: "electric", Hanging: network.HangWuppertal,
		Signal: SignalETCS, CabEnds: CabFront, PowerKW: 100, MassT: 27.7, LengthM: 23.8, WidthM: 2.1, VmaxKmh: 60, Seats: 61, Standing: 16,
		Price: 25000, Railways: hangways, Image: "wsw_kaiserwagen"},
	// H-Bahn (Siemens SIPEM): Kabine 9,2 m, 2,24 m breit, 4 × 31 kW, 50 km/h; Dortmund 16 Sitz- und 29
	// Stehplätze. Düsseldorf (SkyTrain): zwei fest gekuppelte Kabinen mit je 15 + 32 Plätzen.
	{ID: "hbahn_dortmund", Name: "H-Bahn Dortmund (Kabine)", Kind: KindMU, Mode: ModeMonorail, Traction: "electric", Hanging: network.HangHBahn,
		PowerKW: 124, MassT: 8.5, LengthM: 9.2, WidthM: 2.24, VmaxKmh: 50, Seats: 16, Standing: 29,
		Price: 9000, Railways: hangways, Image: "hbahn_dortmund"},
	{ID: "skytrain_dus", Name: "SkyTrain Düsseldorf (2 Kabinen)", Kind: KindMU, Mode: ModeMonorail, Traction: "electric", Hanging: network.HangHBahn,
		PowerKW: 248, MassT: 17, LengthM: 18.4, WidthM: 2.24, VmaxKmh: 50, Seats: 30, Standing: 64,
		Price: 16000, Railways: hangways, Image: "skytrain_dus"},
	// Bergschwebebahn Dresden-Loschwitz (System Langen, 1901): zwei Abteilwagen am Seil, heutige
	// Wagen seit 1991. Ohne eigenen Antrieb – im Spiel ein Triebwagen mit der Leistung der Seilwinde,
	// 9 km/h wie auf der Strecke. Plätze geschätzt (fünf Abteile).
	{ID: "dvb_schwebebahn", Name: "Schwebebahn Dresden (Seilzug)", Kind: KindMU, Mode: ModeMonorail, Traction: "electric", Hanging: network.HangDresden,
		PowerKW: 60, MassT: 6, LengthM: 8.5, WidthM: 2.2, VmaxKmh: 9, Seats: 20, Standing: 20,
		Price: 6000, Railways: hangways, Image: "dvb_schwebebahn"},

	// Gothawagen (VEB Waggonbau Gotha, in Thüringen u. a. in Erfurt, Gera, Gotha, Jena, Nordhausen).
	// Werte nach Wikipedia; wo dort nichts steht (Stehplätze T4-62/B4-62, Leistung T4-62), geschätzt.
	// Einsteigerfahrzeug: T57, Zweirichtungs-Zweiachser – mit Beiwagen B57 nur über Wendeschleifen,
	// außer hinten hängt noch ein T57.
	{ID: "t57", Name: "Gotha T57 (Zweiachser)", Kind: KindMU, Mode: ModeTram, Traction: "electric", Coupling: "gotha57",
		PowerKW: 120, MassT: 13, LengthM: 11.8, WidthM: 2.2, VmaxKmh: 50, Seats: 22, Standing: 65, Price: 6000, Railways: tramways, Image: "t57"},
	{ID: "b57", Name: "Gotha B57 (Beiwagen)", Kind: KindCar, Mode: ModeTram, Coupling: "gotha57",
		MassT: 8, LengthM: 11.8, WidthM: 2.2, VmaxKmh: 50, Seats: 22, Standing: 83, Price: 2500, Railways: tramways, Image: "b57"},
	// Großraumwagen T4-62 mit Beiwagen B4-62: Einrichtungsfahrzeuge – wenden nur in Schleifen
	{ID: "t4_62", Name: "Gotha T4-62 (Großraumwagen)", Kind: KindMU, Mode: ModeTram, Traction: "electric", Coupling: "gotha62", CabEnds: CabFront,
		PowerKW: 160, MassT: 18, LengthM: 14.9, WidthM: 2.2, VmaxKmh: 60, Seats: 25, Standing: 75, Price: 11000, Railways: tramways, Image: "t4_62"},
	{ID: "b4_62", Name: "Gotha B4-62 (Großraum-Beiwagen)", Kind: KindCar, Mode: ModeTram, Coupling: "gotha62",
		MassT: 12, LengthM: 14.9, WidthM: 2.2, VmaxKmh: 60, Seats: 28, Standing: 80, Price: 5000, Railways: tramways, Image: "b4_62"},
	// Gelenkfahrzeuge (G4-65, KT4D, KT8D5, Niederflurbahnen, Regio-Triebzüge): siehe modules.go

	// Tatra (ČKD Praha) – Hochflur-Standardwagen der DDR-Betriebe, in Thüringen u. a. KT4D in Erfurt,
	// Gera, Gotha (Thüringerwaldbahn). Werte nach Wikipedia; Leermasse T4D/B4D und Stehplätze geschätzt.
	// Die Spurweite ist (wie bei allen Straßenbahnen hier) frei – real gab es T6A2 und KT8D5 nicht in Meterspur.
	{ID: "t4d", Name: "Tatra T4D", Kind: KindMU, Mode: ModeTram, Traction: "electric", Coupling: "tatra4", CabEnds: CabFront,
		PowerKW: 176, MassT: 17, LengthM: 14.0, WidthM: 2.2, VmaxKmh: 65, Seats: 26, Standing: 89, Price: 9000, Railways: tramways, Image: "t4d"},
	{ID: "b4d", Name: "Tatra B4D (Beiwagen)", Kind: KindCar, Mode: ModeTram, Coupling: "tatra4",
		MassT: 11, LengthM: 14.0, WidthM: 2.2, VmaxKmh: 65, Seats: 28, Standing: 72, Price: 4000, Railways: tramways, Image: "b4d"},
	{ID: "t6a2", Name: "Tatra T6A2", Kind: KindMU, Mode: ModeTram, Traction: "electric", Coupling: "tatra6", CabEnds: CabFront,
		PowerKW: 180, MassT: 18.3, LengthM: 15.3, WidthM: 2.2, VmaxKmh: 55, Seats: 24, Standing: 74, Price: 10000, Railways: tramways, Image: "t6a2"},
	{ID: "b6a2", Name: "Tatra B6A2 (Beiwagen)", Kind: KindCar, Mode: ModeTram, Coupling: "tatra6",
		MassT: 14.3, LengthM: 15.3, WidthM: 2.2, VmaxKmh: 55, Seats: 25, Standing: 92, Price: 4500, Railways: tramways, Image: "b6a2"},

	// Schmalspur. Spurklassen (network.GaugeClass): Fahrzeuge mit fester Spurweite fahren nur in ihrer
	// Klasse (Meterspur wie die HSB, Schmalspur 750 mm wie in Sachsen); ohne Angabe gilt die der Basis.
	{ID: "schmalspur_dampf", Name: "Schmalspur-Dampflok", Kind: KindLoco, Mode: ModeNarrowGauge, Traction: "steam",
		PowerKW: 700, MassT: 60, LengthM: 13, WidthM: 2.6, VmaxKmh: 40, Railways: narrowways, Price: 15000, Image: "schmalspur_dampf"},
	// Historische Dampfloks, Werte nach Wikipedia (Leistung = indizierte Leistung, Masse = Dienstmasse;
	// Breiten der 750-mm-Loks geschätzt).
	{ID: "br99_73", Name: "DR-Baureihe 99.73–76 (Sächsische Einheitslok)", Kind: KindLoco, Mode: ModeNarrowGauge, Traction: "steam",
		PowerKW: 441, MassT: 56.7, LengthM: 10.54, WidthM: 2.3, VmaxKmh: 30, Railways: narrowways, Gauge: "750", Price: 16000, Image: "br99_73"},
	{ID: "br99_77", Name: "DR-Baureihe 99.77–79 (Neubaulok)", Kind: KindLoco, Mode: ModeNarrowGauge, Traction: "steam",
		PowerKW: 425, MassT: 55, LengthM: 11.3, WidthM: 2.3, VmaxKmh: 30, Railways: narrowways, Gauge: "750", Price: 16000, Image: "br99_77"},
	{ID: "br99_23", Name: "DR-Baureihe 99.23–24 (Brockenlok)", Kind: KindLoco, Mode: ModeNarrowGauge, Traction: "steam",
		PowerKW: 515, MassT: 60.5, LengthM: 12.5, WidthM: 2.65, VmaxKmh: 40, Railways: narrowways, Gauge: "1000", Price: 18000, Image: "br99_23"},
	{ID: "iv_k", Name: "Sächsische IV K (DR 99.51–60)", Kind: KindLoco, Mode: ModeNarrowGauge, Traction: "steam",
		PowerKW: 154, MassT: 28, LengthM: 9.0, WidthM: 1.98, VmaxKmh: 30, Railways: narrowways, Gauge: "750", Price: 8000, Image: "iv_k"},
	// Orenstein & Koppel 1931 für die Mansfelder Bergwerksbahn (Nr. 7), heute Rügensche Bäderbahn (450 PSi)
	{ID: "rbb_99_4011", Name: "99 4011 (O&K, Rügensche Bäderbahn)", Kind: KindLoco, Mode: ModeNarrowGauge, Traction: "steam",
		PowerKW: 331, MassT: 38, LengthM: 9.04, WidthM: 2.2, VmaxKmh: 35, Railways: narrowways, Gauge: "750", Price: 11000, Image: "rbb_99_4011"},
	// Bäderbahn Molli (Bad Doberan – Kühlungsborn, 900 mm): DR 99.32, O&K 1932, 1'D1'h2t; 338 kW (460 PSi),
	// 43,7 t Dienstmasse, 10,6 m, 50 km/h (Strecke 40 km/h). 2009 in Meiningen nachgebaut (99 2324). Breite geschätzt.
	{ID: "br99_32", Name: "DR-Baureihe 99.32 (Bäderbahn Molli, 900 mm)", Kind: KindLoco, Mode: ModeNarrowGauge, Traction: "steam",
		PowerKW: 338, MassT: 43.7, LengthM: 10.6, WidthM: 2.5, VmaxKmh: 50, Railways: narrowways, Gauge: "900", Price: 13000, Image: "br99_32"},
	// USA: Durango & Silverton (3 ft = 914 mm, Meterspur-Klasse): D&RGW K-36 (Baldwin 1925, 2-8-2), Lok 84,9 t,
	// Tender leer 44,7 t (+ Wasser und Kohle), Zugkraft 161 kN. Geschätzt: Leistung, Länge, Breite, Höchstgeschwindigkeit.
	{ID: "drgw_k36", Name: "D&RGW K-36 (Durango & Silverton, 914 mm, USA)", Kind: KindLoco, Mode: ModeNarrowGauge, Traction: "steam",
		PowerKW: 1100, MassT: 157, LengthM: 20, WidthM: 3.0, VmaxKmh: 48, Railways: narrowways, Gauge: "914", Price: 22000, Image: "drgw_k36"},
	// Einsteiger: HSB 187 011/013 („Fischstäbchen“), 1955 von Talbot für die Kreis Altenaer Eisenbahn,
	// seit 1996 im Harz, heute 206 kW. Die ID bleibt vom früheren allgemeinen Schmalspur-Triebwagen.
	{ID: "schmalspur_vt", Name: "HSB 187 011/013 „Fischstäbchen“", Kind: KindMU, Mode: ModeNarrowGauge, Traction: "diesel",
		PowerKW: 206, MassT: 28.2, LengthM: 16.2, WidthM: 2.42, VmaxKmh: 50, Seats: 48, Standing: 45, Railways: narrowways, Gauge: "1000",
		Price: 12000, Image: "schmalspur_vt"},
	// HSB 187 016–019: Neubautriebwagen des DB-Werks Halberstadt (1999); Breite geschätzt
	{ID: "hsb_187_016", Name: "HSB 187 016–019 (Halberstädter Neubautriebwagen)", Kind: KindMU, Mode: ModeNarrowGauge, Traction: "diesel",
		PowerKW: 242, MassT: 34, LengthM: 17.3, WidthM: 2.6, VmaxKmh: 50, Seats: 45, Standing: 40, Railways: narrowways, Gauge: "1000",
		Price: 22000, Image: "hsb_187_016"},
	// Zahnradbahnen (Meterspur, Gleichstrom 1,5 kV): Die Zahnstange selbst bildet das Spiel nicht ab,
	// wohl aber Spurweite und Stromsystem. Die Lok steht immer talseitig und schiebt; vorn bergseitig
	// fährt ein Vorstellwagen mit Brems- bzw. Steuerstand – im Spiel ein Steuerwagen, damit der Zug ohne
	// Umsetzen wendet. Belegt (de.wikipedia): Wendelstein-Lok 1912 17 t, 2 × 100 kW, Zahnstange
	// 8–10 km/h, Vorstellwagen 50 Plätze; HGe 2/2 Nr. 5 700 kW. Übrige Maße, Massen, Plätze und die
	// Zugspitzbahn-Werte sind geschätzt.
	{ID: "wendelstein_lok_1912", Name: "Wendelsteinbahn Lok 1–3 (Esslingen/BBC, 1912)", Kind: KindLoco, Mode: ModeNarrowGauge,
		Traction: "electric", Systems: network.PowerDC1500,
		PowerKW: 200, MassT: 17, LengthM: 6.0, WidthM: 2.4, VmaxKmh: 15, Railways: narrowways, Gauge: "1000", Price: 9000, Image: "wendelstein_lok_1912"},
	{ID: "wendelstein_vorstell_1912", Name: "Wendelsteinbahn Vorstellwagen (MAN, 1912)", Kind: KindControl, Mode: ModeNarrowGauge,
		MassT: 7, LengthM: 10.5, WidthM: 2.4, VmaxKmh: 15, Seats: 50, Standing: 10, Railways: narrowways, Gauge: "1000",
		Price: 4500, Image: "wendelstein_vorstell_1912"},
	{ID: "wendelstein_hge22", Name: "Stadler HGe 2/2 (Wendelsteinbahn Nr. 5, 2022)", Kind: KindLoco, Mode: ModeNarrowGauge,
		Traction: "electric", Systems: network.PowerDC1500,
		PowerKW: 700, MassT: 24, LengthM: 8.0, WidthM: 2.5, VmaxKmh: 25, Railways: narrowways, Gauge: "1000", Price: 28000, Image: "wendelstein_hge22"},
	{ID: "wendelstein_wagen", Name: "Wendelsteinbahn Personenwagen (modernisiert)", Kind: KindCar, Mode: ModeNarrowGauge,
		MassT: 8, LengthM: 10.5, WidthM: 2.4, VmaxKmh: 25, Seats: 50, Standing: 15, Railways: narrowways, Gauge: "1000",
		Price: 6000, Image: "wendelstein_wagen"},
	{ID: "wendelstein_steuer", Name: "Wendelsteinbahn Vorstellwagen mit Steuerstand (fernbedient)", Kind: KindControl, Mode: ModeNarrowGauge,
		MassT: 8.5, LengthM: 10.5, WidthM: 2.4, VmaxKmh: 25, Seats: 46, Standing: 15, Railways: narrowways, Gauge: "1000",
		Price: 8000, Image: "wendelstein_steuer"},
	// Bayerische Zugspitzbahn (1929/30): AEG-Zahnradloks 11–18 schoben bis Eibsee drei, darüber zwei Wagen.
	{ID: "bzb_lok_1929", Name: "Bayerische Zugspitzbahn Zahnradlok 11–18 (AEG, 1929)", Kind: KindLoco, Mode: ModeNarrowGauge,
		Traction: "electric", Systems: network.PowerDC1500,
		PowerKW: 450, MassT: 30, LengthM: 8.0, WidthM: 2.6, VmaxKmh: 25, Railways: narrowways, Gauge: "1000", Price: 12000, Image: "bzb_lok_1929"},
	{ID: "bzb_wagen_1929", Name: "Bayerische Zugspitzbahn Personenwagen (1929)", Kind: KindCar, Mode: ModeNarrowGauge,
		MassT: 9, LengthM: 12, WidthM: 2.6, VmaxKmh: 25, Seats: 50, Standing: 20, Railways: narrowways, Gauge: "1000",
		Price: 5000, Image: "bzb_wagen_1929"},
	{ID: "bzb_vorstell_1929", Name: "Bayerische Zugspitzbahn Vorstellwagen mit Bremserstand (1929)", Kind: KindControl, Mode: ModeNarrowGauge,
		MassT: 9.5, LengthM: 12, WidthM: 2.6, VmaxKmh: 25, Seats: 44, Standing: 20, Railways: narrowways, Gauge: "1000",
		Price: 5500, Image: "bzb_vorstell_1929"},
	// Stadler-Doppeltriebwagen 12, 14–16 (2006): dreiteilig, alle Drehgestelle mit Zahnradantrieb;
	// 70 km/h auf der Talstrecke.
	{ID: "bzb_stadler_2006", Name: "Stadler-Doppeltriebwagen (Bayerische Zugspitzbahn, 2006)", Kind: KindMU, Mode: ModeNarrowGauge,
		Traction: "electric", Systems: network.PowerDC1500,
		PowerKW: 1300, MassT: 62, LengthM: 31, WidthM: 2.65, VmaxKmh: 70, Seats: 100, Standing: 120, Railways: narrowways, Gauge: "1000",
		Price: 45000, Image: "bzb_stadler_2006"},
	// Wagen ohne feste Spurweite: Ausführung passend zur Basis (Maße typischer Bauarten, geschätzt)
	{ID: "schmalspur_wagen", Name: "Schmalspur-Personenwagen (offene Bühnen)", Kind: KindCar, Mode: ModeNarrowGauge,
		MassT: 12, LengthM: 11, WidthM: 2.5, VmaxKmh: 50, Seats: 40, Railways: narrowways, Standing: 10, Price: 4000, Image: "schmalspur_wagen"},
	{ID: "schmalspur_packwagen", Name: "Schmalspur-Packwagen mit Bremserhaus", Kind: KindCar, Mode: ModeNarrowGauge,
		MassT: 9, LengthM: 9.5, WidthM: 2.4, VmaxKmh: 50, Railways: narrowways, Price: 3000, Image: "schmalspur_packwagen"},
	// Güterverkehr auf der Schmalspur (Freischaltung Güterverkehr): Diesellok HSB 199 861–872
	// („Harzkamel“, umgebaute DR V 100 für Meterspur; Werte teils geschätzt) und Wagen ohne feste
	// Spurweite. Ein Schmalspurwagen zählt wie ein Regelspurwagen als eine Wagenladung (vereinfacht).
	{ID: "hsb_199_8", Name: "HSB 199 861–872 („Harzkamel“)", Kind: KindLoco, Mode: ModeNarrowGauge, Traction: "diesel",
		PowerKW: 880, MassT: 60, LengthM: 14.2, WidthM: 2.65, VmaxKmh: 50, Railways: narrowways, Gauge: "1000", Price: 20000, Image: "hsb_199_8"},
	{ID: "schmalspur_gwagen", Name: "Schmalspur-Güterwagen, gedeckt", Kind: KindCar, Mode: ModeNarrowGauge,
		MassT: 14, LengthM: 9, WidthM: 2.5, VmaxKmh: 50, Railways: narrowways, Price: 2500, Image: "schmalspur_gwagen", Cargo: "stueck"},
	{ID: "schmalspur_owagen", Name: "Schmalspur-Güterwagen, offen", Kind: KindCar, Mode: ModeNarrowGauge,
		MassT: 16, LengthM: 9, WidthM: 2.5, VmaxKmh: 50, Railways: narrowways, Price: 2200, Image: "schmalspur_owagen", Cargo: "schuett"},
	{ID: "schmalspur_rungenwagen", Name: "Schmalspur-Rungenwagen", Kind: KindCar, Mode: ModeNarrowGauge,
		MassT: 14, LengthM: 10, WidthM: 2.4, VmaxKmh: 50, Railways: narrowways, Price: 2200, Image: "schmalspur_rungenwagen", Cargo: "flach"},
	{ID: "schmalspur_kesselwagen", Name: "Schmalspur-Kesselwagen", Kind: KindCar, Mode: ModeNarrowGauge,
		MassT: 16, LengthM: 8.5, WidthM: 2.4, VmaxKmh: 50, Railways: narrowways, Price: 3000, Image: "schmalspur_kesselwagen", Cargo: "kessel"},
}

func UnitByID(id string) (UnitType, bool) {
	for _, u := range UnitTypes {
		if u.ID == id {
			return u, true
		}
	}
	return UnitType{}, false
}

// Preset ist eine fertige Zusammenstellung zum schnellen Start.
type Preset struct {
	ID     string   `json:"id"`
	Name   string   `json:"name"`
	NameEn string   `json:"name_en,omitempty"` // englischer Name (names_en.go; leer = wie Name)
	Mode   string   `json:"mode"`
	Units  []string `json:"units"`
	// Shop: direkt in der Kaufauswahl der Basen (wenige je Verkehrsart). Alles andere stellt der
	// Spieler im Editor zusammen; die übrigen Vorlagen liefern weiter die Zugnamen.
	Shop bool `json:"shop,omitempty"`
}

func repeat(id string, n int) []string {
	out := make([]string, n)
	for i := range out {
		out[i] = id
	}
	return out
}

// Presets: feste Vorlagen, je Gelenkfahrzeug-Familie alle realen Ausführungen (modules.go) und
// einige Mehrfachtraktionen.
var Presets = slices.Concat(basePresets, familyPresets(), extraPresets(), expressPresets())

var basePresets = []Preset{
	{ID: "ferkeltaxi", Name: "Ferkeltaxi (DR VT 2.09, Einsteiger)", Mode: ModeRail, Shop: true, Units: []string{"ferkeltaxi"}},
	{ID: "ferkeltaxi_doppel", Name: "Ferkeltaxi in Doppeltraktion", Mode: ModeRail, Units: []string{"ferkeltaxi", "ferkeltaxi"}},
	{ID: "re_traxx", Name: "Regionalexpress Diesel (TRAXX P160 DE, Wendezug)", Mode: ModeRail,
		Units: append(append([]string{"traxx_p160de"}, repeat("dosto", 4)...), "dosto_steuer")},
	{ID: "re_vectron_etcs", Name: "Regionalexpress Vectron mit Doppelstockwagen (ETCS-Wendezug, 200 km/h)", Mode: ModeRail,
		Units: append(append([]string{"vectron_ac"}, repeat("dosto_200", 4)...), "dosto_steuer_etcs")},
	{ID: "re_twindexx", Name: "Regionalexpress Twindexx Vario (Wendezug)", Mode: ModeRail,
		Units: append(append([]string{"e_lok_regio"}, repeat("twindexx_mittel", 4)...), "twindexx_steuer")},
	{ID: "rs1", Name: "Stadler Regio-Shuttle RS1 (BR 650)", Mode: ModeRail, Units: []string{"rs1"}},
	{ID: "rs1_doppel", Name: "Regio-Shuttle RS1 in Doppeltraktion", Mode: ModeRail, Units: []string{"rs1", "rs1"}},
	{ID: "br641", Name: "Alstom Coradia A TER (BR 641)", Mode: ModeRail, Units: []string{"br641"}},
	{ID: "railjet", Name: "ÖBB Railjet", Mode: ModeRail,
		Units: append(append([]string{"taurus"}, repeat("rj_wagen", 6)...), "rj_steuer")},
	{ID: "railjet_cd", Name: "ČD Railjet (Mehrsystem, auch 3 kV)", Mode: ModeRail,
		Units: append(append([]string{"taurus_ms"}, repeat("rj_wagen", 6)...), "rj_steuer")},
	{ID: "ic_vectron_dm", Name: "Intercity mit Vectron Dual Mode", Mode: ModeRail,
		Units: append([]string{"vectron_dm"}, repeat("reisezugwagen", 6)...)},
	{ID: "gueter_container", Name: "Containerzug", Mode: ModeRail, Units: append([]string{"e_lok_gueter"}, repeat("containerwagen", 20)...)},
	{ID: "gueter_diesel", Name: "Güterzug (Diesel)", Mode: ModeRail, Shop: true,
		Units: append(append([]string{"diesellok"}, repeat("kesselwagen", 6)...), repeat("schuettgutwagen", 6)...)},
	{ID: "br479", Name: "DR-Baureihe 479.2 (Flachstrecke Oberweißbach)", Mode: ModeRail, Units: []string{"br479"}},
	{ID: "br479_doppel", Name: "DR-Baureihe 479.2 im Zweierverband", Mode: ModeRail, Units: []string{"br479", "br479"}},
	// Historische Züge: komplett historisch (Lok und Wagen), siehe historic.go
	{ID: "dampf_sonderzug", Name: "Dampf-Sonderzug mit Donnerbüchsen", Mode: ModeRail, Shop: true,
		Units: append([]string{"dampflok"}, repeat("donnerbuechse", 5)...)},
	{ID: "selkirk_zug", Name: "Canadian Pacific „Selkirk“ mit Heavyweight-Wagen (Kanada)", Mode: ModeRail, Shop: true,
		Units: append([]string{"cpr_selkirk"}, repeat("heavyweight_coach", 6)...)},
	{ID: "krokodil_zug", Name: "SBB „Krokodil“ mit Leichtstahlwagen (Schweiz)", Mode: ModeRail, Shop: true,
		Units: append([]string{"sbb_krokodil"}, repeat("sbb_leichtstahl", 5)...)},
	{ID: "flying_scotsman", Name: "Flying Scotsman (LNER A3) mit Teakwagen (Großbritannien)", Mode: ModeRail, Shop: true,
		Units: append([]string{"lner_a3"}, repeat("gresley_teak", 7)...)},
	{ID: "t57", Name: "Gotha T57 (Einsteiger)", Mode: ModeTram, Shop: true, Units: []string{"t57"}},
	{ID: "t57_b57", Name: "Gotha T57 mit Beiwagen", Mode: ModeTram, Units: []string{"t57", "b57"}},
	{ID: "t57_zug", Name: "Gotha T57 + 2 B57 + T57 (wendefähig)", Mode: ModeTram, Shop: true, Units: []string{"t57", "b57", "b57", "t57"}},
	// Schwebebahn: je Fahrzeug eine Vorlage (die Basis zeigt nur, was auf ihr System passt)
	{ID: "wsw_gtw15", Name: "Schwebebahn Wuppertal Generation 15", Mode: ModeMonorail, Shop: true, Units: []string{"wsw_gtw15"}},
	{ID: "wsw_gtw72", Name: "Schwebebahn Wuppertal GTW 72", Mode: ModeMonorail, Shop: true, Units: []string{"wsw_gtw72"}},
	{ID: "wsw_kaiserwagen", Name: "Kaiserwagen (Wagen 5 + 22)", Mode: ModeMonorail, Shop: true, Units: []string{"wsw_kaiserwagen"}},
	{ID: "hbahn_dortmund", Name: "H-Bahn Dortmund (Kabine)", Mode: ModeMonorail, Shop: true, Units: []string{"hbahn_dortmund"}},
	{ID: "skytrain_dus", Name: "SkyTrain Düsseldorf (2 Kabinen)", Mode: ModeMonorail, Shop: true, Units: []string{"skytrain_dus"}},
	{ID: "dvb_schwebebahn", Name: "Schwebebahn Dresden (Seilzug)", Mode: ModeMonorail, Shop: true, Units: []string{"dvb_schwebebahn"}},
	{ID: "t4_62", Name: "Gotha T4-62 mit Beiwagen", Mode: ModeTram, Units: []string{"t4_62", "b4_62"}},
	{ID: "t4d_zug", Name: "Tatra T4D + T4D + B4D (Großzug)", Mode: ModeTram, Units: []string{"t4d", "t4d", "b4d"}},
	{ID: "t6a2_zug", Name: "Tatra T6A2 + T6A2 + B6A2", Mode: ModeTram, Units: []string{"t6a2", "t6a2", "b6a2"}},
	{ID: "schmalspur_dampf", Name: "Schmalspur-Dampfzug", Mode: ModeNarrowGauge, Shop: true,
		Units: append([]string{"schmalspur_dampf", "schmalspur_packwagen"}, repeat("schmalspur_wagen", 4)...)},
	{ID: "schmalspur_vt", Name: "HSB „Fischstäbchen“ (Einsteiger, Meterspur)", Mode: ModeNarrowGauge, Shop: true, Units: []string{"schmalspur_vt"}},
	{ID: "hsb_187_016", Name: "HSB-Neubautriebwagen 187 016–019 (Meterspur)", Mode: ModeNarrowGauge, Shop: true, Units: []string{"hsb_187_016"}},
	{ID: "brockenzug", Name: "Brockenzug (99.23–24, Meterspur)", Mode: ModeNarrowGauge, Shop: true,
		Units: append([]string{"br99_23", "schmalspur_packwagen"}, repeat("schmalspur_wagen", 5)...)},
	{ID: "sachsen_dampfzug", Name: "Sächsischer Dampfzug (99.73–76, 750 mm)", Mode: ModeNarrowGauge, Shop: true,
		Units: append([]string{"br99_73", "schmalspur_packwagen"}, repeat("schmalspur_wagen", 4)...)},
	// Rasender Roland (Rügensche Bäderbahn, Putbus – Göhren, 750 mm): u. a. 99 1784 der Baureihe 99.77–79
	{ID: "neubaulok_zug", Name: "Rasender Roland (99.77–79, 750 mm)", Mode: ModeNarrowGauge, Shop: true,
		Units: append([]string{"br99_77", "schmalspur_packwagen"}, repeat("schmalspur_wagen", 4)...)},
	{ID: "molli", Name: "Bäderbahn Molli (99.32, 900 mm)", Mode: ModeNarrowGauge, Shop: true,
		Units: append([]string{"br99_32", "schmalspur_packwagen"}, repeat("schmalspur_wagen", 4)...)},
	// Durango & Silverton: Wagen mit offenen Bühnen wie dort (Maße der echten Wagen fehlen – daher die allgemeinen)
	{ID: "durango_silverton", Name: "Durango & Silverton (K-36, 914 mm, USA)", Mode: ModeNarrowGauge, Shop: true,
		Units: append([]string{"drgw_k36"}, repeat("schmalspur_wagen", 6)...)},
	{ID: "iv_k_zug", Name: "Sächsische IV K mit Personenzug (750 mm)", Mode: ModeNarrowGauge,
		Units: append([]string{"iv_k", "schmalspur_packwagen"}, repeat("schmalspur_wagen", 2)...)},
	{ID: "schmalspur_gueterzug", Name: "Schmalspur-Güterzug (Harzkamel, Meterspur)", Mode: ModeNarrowGauge, Shop: true,
		Units: append(append([]string{"hsb_199_8"}, repeat("schmalspur_owagen", 4)...), repeat("schmalspur_gwagen", 2)...)},
	{ID: "ruegen_zug", Name: "99 4011 mit Personenzug (750 mm)", Mode: ModeNarrowGauge,
		Units: append([]string{"rbb_99_4011", "schmalspur_packwagen"}, repeat("schmalspur_wagen", 3)...)},
	// Zahnradbahnen (Meterspur, 1,5 kV): je der älteste Zug (historisch) und der modernste
	{ID: "wendelstein_1912", Name: "Wendelsteinbahn 1912 (Lok 1–3 mit Vorstellwagen, historisch)", Mode: ModeNarrowGauge, Shop: true,
		Units: []string{"wendelstein_lok_1912", "wendelstein_vorstell_1912"}},
	{ID: "wendelstein_hge22", Name: "Wendelsteinbahn HGe 2/2 mit zwei Wagen (2022)", Mode: ModeNarrowGauge, Shop: true,
		Units: []string{"wendelstein_hge22", "wendelstein_wagen", "wendelstein_steuer"}},
	{ID: "bzb_1929", Name: "Zugspitzbahn 1929 (AEG-Zahnradlok mit zwei Wagen, historisch)", Mode: ModeNarrowGauge, Shop: true,
		Units: []string{"bzb_lok_1929", "bzb_wagen_1929", "bzb_vorstell_1929"}},
	{ID: "bzb_stadler_2006", Name: "Zugspitzbahn Stadler-Doppeltriebwagen (2006)", Mode: ModeNarrowGauge, Shop: true,
		Units: []string{"bzb_stadler_2006"}},
}

func PresetByID(id string) (Preset, bool) {
	for _, p := range Presets {
		if p.ID == id {
			return p, true
		}
	}
	return Preset{}, false
}

// LegacyComposition übersetzt die früheren festen Zugtypen in Zusammenstellungen.
func LegacyComposition(typeID string) []string { return ExpandLegacy(legacyComposition(typeID)) }

func legacyComposition(typeID string) []string {
	switch typeID {
	case "regio":
		return []string{"et_regio"}
	case "ic": // frühere Vorlage „Intercity“
		return append([]string{"e_lok_fern"}, repeat("reisezugwagen", 8)...)
	case "freight":
		p, _ := PresetByID("gueter_diesel")
		return p.Units
	case "tram":
		return []string{"tram"}
	case "narrow":
		p, _ := PresetByID("schmalspur_dampf")
		return p.Units
	}
	return nil
}

// TrainName: Typname einer Zusammenstellung – der Name der passenden Vorlage (ohne Zusatz in
// Klammern), sonst die Fahrzeuge kurz aufgezählt, z. B. „Gotha T57 + 2× Gotha B57“; in der
// Spielersprache lang.
func TrainName(ids []string, lang string) string {
	ids = ExpandLegacy(ids)
	for _, p := range Presets {
		if slices.Equal(p.Units, ids) {
			return stripParens(p.NameIn(lang))
		}
	}
	var units []UnitType
	for _, id := range ids {
		if u, ok := UnitByID(id); ok {
			units = append(units, u)
		}
	}
	if len(units) == 0 {
		if lang == "en" {
			return "Train"
		}
		return "Zug"
	}
	return vehicleList(units, true, lang)
}

// Renamed: neuer Name nach einem Umbau – Typname plus die bisherige Nummer am Ende
// („Gotha G4-65 7“ → „Gotha T57 + 2 B57 + T57 7“).
func Renamed(oldName string, ids []string, lang string) string {
	num := ""
	if i := strings.LastIndexByte(oldName, ' '); i > 0 {
		if _, err := strconv.Atoi(oldName[i+1:]); err == nil {
			num = oldName[i:]
		}
	}
	return TrainName(ids, lang) + num
}
