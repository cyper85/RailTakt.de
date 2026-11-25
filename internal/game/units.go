package game

import (
	"fmt"
	"slices"
	"strconv"
	"strings"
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
	Kind     UnitKind `json:"kind"`
	Mode     string   `json:"mode"`
	Traction string   `json:"traction,omitempty"` // electric, diesel, steam (leer = ohne Antrieb)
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
}

const (
	CabFront = "front" // Einrichtungsfahrzeug: nur vorn ein Führerstand
	CabNone  = "none"  // angetrieben, aber ohne Führerstand (z. B. hintere Hälfte eines Gelenkwagens)
)

// FrontCab: Kann man die Einheit an der Zugspitze fahren?
func (u UnitType) FrontCab() bool { return u.Kind != KindCar && u.CabEnds != CabNone }

// RearCab: Hat die Einheit am Zugende einen Führerstand (zum Wenden ohne Umsetzen)?
func (u UnitType) RearCab() bool { return u.Kind != KindCar && u.CabEnds == "" }

// Powered: Kann die Einheit den Zug antreiben?
func (u UnitType) Powered() bool { return u.Kind == KindLoco || u.Kind == KindMU }

var (
	railways   = []string{"rail", "light_rail"}
	tramways   = []string{"tram", "light_rail"}
	narrowways = []string{"narrow_gauge"}
)

var UnitTypes = []UnitType{
	// Eisenbahn – Loks
	{ID: "e_lok_regio", Name: "E-Lok (Regionalverkehr)", Kind: KindLoco, Mode: ModeRail, Traction: "electric",
		PowerKW: 5600, MassT: 84, LengthM: 19, WidthM: 3.0, VmaxKmh: 160, Railways: railways, Gauge: "1435", Price: 45000, Image: "e_lok_regio"},
	{ID: "e_lok_fern", Name: "E-Lok (Fernverkehr)", Kind: KindLoco, Mode: ModeRail, Traction: "electric",
		PowerKW: 6400, MassT: 87, LengthM: 19, WidthM: 3.0, VmaxKmh: 220, Railways: railways, Gauge: "1435", Price: 60000, Image: "e_lok_fern"},
	{ID: "e_lok_gueter", Name: "E-Lok (Güterverkehr)", Kind: KindLoco, Mode: ModeRail, Traction: "electric",
		PowerKW: 5600, MassT: 85, LengthM: 19, WidthM: 3.0, VmaxKmh: 140, Railways: railways, Gauge: "1435", Price: 45000, Image: "e_lok_gueter"},
	{ID: "diesellok", Name: "Diesellok", Kind: KindLoco, Mode: ModeRail, Traction: "diesel",
		PowerKW: 1850, MassT: 79, LengthM: 16.5, WidthM: 3.0, VmaxKmh: 140, Railways: railways, Gauge: "1435", Price: 25000, Image: "diesellok"},
	{ID: "dampflok", Name: "Dampflok mit Tender", Kind: KindLoco, Mode: ModeRail, Traction: "steam",
		PowerKW: 1500, MassT: 110, LengthM: 23, WidthM: 3.0, VmaxKmh: 100, Railways: railways, Gauge: "1435", Price: 30000, Image: "dampflok"},
	// Eisenbahn – Triebzüge
	{ID: "et_regio", Name: "Elektrotriebzug", Kind: KindMU, Mode: ModeRail, Traction: "electric",
		PowerKW: 2000, MassT: 120, LengthM: 70, WidthM: 2.9, VmaxKmh: 160, Seats: 200, Railways: railways, Gauge: "1435", Standing: 150, Price: 70000, Image: "et_regio"},
	{ID: "vt_regio", Name: "Dieseltriebwagen", Kind: KindMU, Mode: ModeRail, Traction: "diesel",
		PowerKW: 800, MassT: 70, LengthM: 42, WidthM: 2.9, VmaxKmh: 120, Seats: 120, Railways: railways, Gauge: "1435", Standing: 80, Price: 35000, Image: "vt_regio"},
	// Einsteigerfahrzeug: alt, langsam, leicht – kostet wenig Trassengebühr
	{ID: "schienenbus", Name: "Schienenbus", Kind: KindMU, Mode: ModeRail, Traction: "diesel",
		PowerKW: 300, MassT: 27, LengthM: 13.3, WidthM: 2.9, VmaxKmh: 90, Seats: 56, Standing: 40, Price: 8000, Railways: railways, Gauge: "1435", Image: "schienenbus"},
	// Eisenbahn – Personenwagen
	{ID: "dosto", Name: "Doppelstockwagen", Kind: KindCar, Mode: ModeRail,
		MassT: 50, LengthM: 27, WidthM: 2.8, VmaxKmh: 160, Seats: 120, Railways: railways, Gauge: "1435", Standing: 40, Price: 18000, Image: "dosto"},
	{ID: "dosto_steuer", Name: "Doppelstock-Steuerwagen", Kind: KindControl, Mode: ModeRail,
		MassT: 52, LengthM: 27, WidthM: 2.8, VmaxKmh: 160, Seats: 100, Railways: railways, Gauge: "1435", Standing: 30, Price: 24000, Image: "dosto_steuer"},
	{ID: "reisezugwagen", Name: "Reisezugwagen", Kind: KindCar, Mode: ModeRail,
		MassT: 45, LengthM: 26.4, WidthM: 2.8, VmaxKmh: 200, Seats: 70, Railways: railways, Gauge: "1435", Standing: 10, Price: 12000, Image: "reisezugwagen"},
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

	// Straßenbahn
	{ID: "tram", Name: "Niederflur-Straßenbahn", Kind: KindMU, Mode: ModeTram, Traction: "electric",
		PowerKW: 400, MassT: 40, LengthM: 30, WidthM: 2.3, VmaxKmh: 70, Seats: 60, Railways: tramways, Standing: 120, Price: 30000, Image: "tram"},
	{ID: "tram_beiwagen", Name: "Straßenbahn-Beiwagen", Kind: KindCar, Mode: ModeTram,
		MassT: 15, LengthM: 15, WidthM: 2.3, VmaxKmh: 70, Seats: 40, Railways: tramways, Standing: 60, Price: 8000, Image: "tram_beiwagen"},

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
	// Gelenktriebwagen G4-65: zwei fest gekuppelte Hälften (vorn mit Führerstand), Einrichtungsfahrzeug
	{ID: "g4_65_a", Name: "Gotha G4-65 (vordere Hälfte)", Kind: KindMU, Mode: ModeTram, Traction: "electric", Coupling: "g4_65", CabEnds: CabFront,
		PowerKW: 60, MassT: 11, LengthM: 10.85, WidthM: 2.2, VmaxKmh: 50, Seats: 18, Standing: 72, Price: 7000, Railways: tramways, Image: "g4_65_a"},
	{ID: "g4_65_b", Name: "Gotha G4-65 (hintere Hälfte)", Kind: KindMU, Mode: ModeTram, Traction: "electric", Coupling: "g4_65", CabEnds: CabNone,
		PowerKW: 60, MassT: 11, LengthM: 10.85, WidthM: 2.2, VmaxKmh: 50, Seats: 18, Standing: 73, Price: 7000, Railways: tramways, Image: "g4_65_b"},

	// Tatra (ČKD Praha) – Hochflur-Standardwagen der DDR-Betriebe, in Thüringen u. a. KT4D in Erfurt,
	// Gera, Gotha (Thüringerwaldbahn). Werte nach Wikipedia; Leermasse T4D/B4D und Stehplätze geschätzt.
	// Die Spurweite ist (wie bei allen Straßenbahnen hier) frei – real gab es T6A2 und KT8D5 nicht in Meterspur.
	{ID: "t4d", Name: "Tatra T4D", Kind: KindMU, Mode: ModeTram, Traction: "electric", Coupling: "tatra4", CabEnds: CabFront,
		PowerKW: 176, MassT: 17, LengthM: 14.0, WidthM: 2.2, VmaxKmh: 65, Seats: 26, Standing: 89, Price: 9000, Railways: tramways, Image: "t4d"},
	{ID: "b4d", Name: "Tatra B4D (Beiwagen)", Kind: KindCar, Mode: ModeTram, Coupling: "tatra4",
		MassT: 11, LengthM: 14.0, WidthM: 2.2, VmaxKmh: 65, Seats: 28, Standing: 72, Price: 4000, Railways: tramways, Image: "b4d"},
	{ID: "kt4d", Name: "Tatra KT4D (Kurzgelenkwagen)", Kind: KindMU, Mode: ModeTram, Traction: "electric", Coupling: "kt4d", CabEnds: CabFront,
		PowerKW: 160, MassT: 20.3, LengthM: 19.0, WidthM: 2.2, VmaxKmh: 65, Seats: 34, Standing: 92, Price: 12000, Railways: tramways, Image: "kt4d"},
	{ID: "t6a2", Name: "Tatra T6A2", Kind: KindMU, Mode: ModeTram, Traction: "electric", Coupling: "tatra6", CabEnds: CabFront,
		PowerKW: 180, MassT: 18.3, LengthM: 15.3, WidthM: 2.2, VmaxKmh: 55, Seats: 24, Standing: 74, Price: 10000, Railways: tramways, Image: "t6a2"},
	{ID: "b6a2", Name: "Tatra B6A2 (Beiwagen)", Kind: KindCar, Mode: ModeTram, Coupling: "tatra6",
		MassT: 14.3, LengthM: 15.3, WidthM: 2.2, VmaxKmh: 55, Seats: 25, Standing: 92, Price: 4500, Railways: tramways, Image: "b6a2"},
	{ID: "kt8d5", Name: "Tatra KT8D5 (Zweirichtungs-Gelenkwagen)", Kind: KindMU, Mode: ModeTram, Traction: "electric", Coupling: "kt8d5",
		PowerKW: 360, MassT: 38, LengthM: 30.3, WidthM: 2.48, VmaxKmh: 65, Seats: 47, Standing: 150, Price: 18000, Railways: tramways, Image: "kt8d5"},

	// Moderne Niederflurbahnen (Freischaltung Elektrozüge). Stadler Tina fährt seit 2026 in Gera.
	// Citadis und Flexity: Leistung, Masse und Plätze teils geschätzt (in den Quellen nicht angegeben).
	{ID: "variobahn", Name: "Stadler Variobahn", Kind: KindMU, Mode: ModeTram, Traction: "electric", Coupling: "variobahn",
		PowerKW: 380, MassT: 38, LengthM: 32.2, WidthM: 2.5, VmaxKmh: 80, Seats: 90, Standing: 100, Price: 45000, Railways: tramways, Image: "variobahn"},
	{ID: "tina", Name: "Stadler Tina", Kind: KindMU, Mode: ModeTram, Traction: "electric", Coupling: "tina", CabEnds: CabFront,
		PowerKW: 480, MassT: 61, LengthM: 43.0, WidthM: 2.4, VmaxKmh: 70, Seats: 104, Standing: 171, Price: 60000, Railways: tramways, Image: "tina"},
	{ID: "tango", Name: "Stadler Tango (Stadtbahn)", Kind: KindMU, Mode: ModeTram, Traction: "electric", Coupling: "tango",
		PowerKW: 500, MassT: 36, LengthM: 28.2, WidthM: 2.65, VmaxKmh: 80, Seats: 70, Standing: 110, Price: 40000, Railways: tramways, Image: "tango"},
	{ID: "citadis", Name: "Alstom Citadis", Kind: KindMU, Mode: ModeTram, Traction: "electric", Coupling: "citadis",
		PowerKW: 480, MassT: 41, LengthM: 32.0, WidthM: 2.4, VmaxKmh: 70, Seats: 60, Standing: 160, Price: 48000, Railways: tramways, Image: "citadis"},
	{ID: "flexity", Name: "Alstom Flexity Classic (XXL)", Kind: KindMU, Mode: ModeTram, Traction: "electric", Coupling: "flexity", CabEnds: CabFront,
		PowerKW: 540, MassT: 57, LengthM: 45.1, WidthM: 2.3, VmaxKmh: 70, Seats: 153, Standing: 107, Price: 62000, Railways: tramways, Image: "flexity"},

	// Schmalspur
	{ID: "schmalspur_dampf", Name: "Schmalspur-Dampflok", Kind: KindLoco, Mode: ModeNarrowGauge, Traction: "steam",
		PowerKW: 700, MassT: 60, LengthM: 13, WidthM: 2.6, VmaxKmh: 40, Railways: narrowways, Price: 15000, Image: "schmalspur_dampf"},
	{ID: "schmalspur_vt", Name: "Schmalspur-Triebwagen", Kind: KindMU, Mode: ModeNarrowGauge, Traction: "diesel",
		PowerKW: 300, MassT: 25, LengthM: 17, WidthM: 2.6, VmaxKmh: 50, Seats: 50, Railways: narrowways, Standing: 20, Price: 12000, Image: "schmalspur_vt"},
	{ID: "schmalspur_wagen", Name: "Schmalspur-Personenwagen", Kind: KindCar, Mode: ModeNarrowGauge,
		MassT: 12, LengthM: 11, WidthM: 2.5, VmaxKmh: 50, Seats: 40, Railways: narrowways, Standing: 10, Price: 4000, Image: "schmalspur_wagen"},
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
	ID    string   `json:"id"`
	Name  string   `json:"name"`
	Mode  string   `json:"mode"`
	Units []string `json:"units"`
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

var Presets = []Preset{
	{ID: "schienenbus", Name: "Schienenbus (Einsteiger)", Mode: ModeRail, Shop: true, Units: []string{"schienenbus"}},
	{ID: "rb_et", Name: "Regionalbahn (Elektrotriebzug)", Mode: ModeRail, Shop: true, Units: []string{"et_regio"}},
	{ID: "rb_vt", Name: "Regionalbahn (Dieseltriebwagen)", Mode: ModeRail, Shop: true, Units: []string{"vt_regio"}},
	{ID: "re_dosto", Name: "Regionalexpress (Wendezug)", Mode: ModeRail,
		Units: append(append([]string{"e_lok_regio"}, repeat("dosto", 4)...), "dosto_steuer")},
	{ID: "ic", Name: "Intercity", Mode: ModeRail, Units: append([]string{"e_lok_fern"}, repeat("reisezugwagen", 8)...)},
	{ID: "gueter_container", Name: "Containerzug", Mode: ModeRail, Units: append([]string{"e_lok_gueter"}, repeat("containerwagen", 20)...)},
	{ID: "gueter_diesel", Name: "Güterzug (Diesel)", Mode: ModeRail, Shop: true,
		Units: append(append([]string{"diesellok"}, repeat("kesselwagen", 6)...), repeat("schuettgutwagen", 6)...)},
	{ID: "dampf_sonderzug", Name: "Dampf-Sonderzug", Mode: ModeRail, Units: append([]string{"dampflok"}, repeat("reisezugwagen", 5)...)},
	{ID: "t57", Name: "Gotha T57 (Einsteiger)", Mode: ModeTram, Shop: true, Units: []string{"t57"}},
	{ID: "t57_b57", Name: "Gotha T57 mit Beiwagen", Mode: ModeTram, Units: []string{"t57", "b57"}},
	{ID: "t57_zug", Name: "Gotha T57 + 2 B57 + T57 (wendefähig)", Mode: ModeTram, Shop: true, Units: []string{"t57", "b57", "b57", "t57"}},
	{ID: "t4_62", Name: "Gotha T4-62 mit Beiwagen", Mode: ModeTram, Units: []string{"t4_62", "b4_62"}},
	{ID: "g4_65", Name: "Gotha G4-65 (Gelenkwagen)", Mode: ModeTram, Units: []string{"g4_65_a", "g4_65_b"}},
	{ID: "t4d_zug", Name: "Tatra T4D + T4D + B4D (Großzug)", Mode: ModeTram, Units: []string{"t4d", "t4d", "b4d"}},
	{ID: "kt4d", Name: "Tatra KT4D", Mode: ModeTram, Shop: true, Units: []string{"kt4d"}},
	{ID: "kt4d_doppel", Name: "Tatra KT4D in Doppeltraktion", Mode: ModeTram, Units: []string{"kt4d", "kt4d"}},
	{ID: "t6a2_zug", Name: "Tatra T6A2 + T6A2 + B6A2", Mode: ModeTram, Units: []string{"t6a2", "t6a2", "b6a2"}},
	{ID: "kt8d5", Name: "Tatra KT8D5", Mode: ModeTram, Units: []string{"kt8d5"}},
	{ID: "variobahn", Name: "Stadler Variobahn", Mode: ModeTram, Units: []string{"variobahn"}},
	{ID: "tina", Name: "Stadler Tina", Mode: ModeTram, Units: []string{"tina"}},
	{ID: "tango", Name: "Stadler Tango", Mode: ModeTram, Units: []string{"tango"}},
	{ID: "citadis", Name: "Alstom Citadis", Mode: ModeTram, Units: []string{"citadis"}},
	{ID: "flexity", Name: "Alstom Flexity Classic", Mode: ModeTram, Units: []string{"flexity"}},
	{ID: "tram", Name: "Straßenbahn", Mode: ModeTram, Units: []string{"tram"}},
	{ID: "tram_beiwagen", Name: "Straßenbahn mit Beiwagen", Mode: ModeTram, Units: []string{"tram", "tram_beiwagen"}},
	{ID: "schmalspur_dampf", Name: "Schmalspur-Dampfzug", Mode: ModeNarrowGauge, Shop: true,
		Units: append([]string{"schmalspur_dampf"}, repeat("schmalspur_wagen", 4)...)},
	{ID: "schmalspur_vt", Name: "Schmalspur-Triebwagen", Mode: ModeNarrowGauge, Shop: true, Units: []string{"schmalspur_vt"}},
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
func LegacyComposition(typeID string) []string {
	switch typeID {
	case "regio":
		return []string{"et_regio"}
	case "ic":
		p, _ := PresetByID("ic")
		return p.Units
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
// Klammern), sonst die Fahrzeuge kurz aufgezählt, z. B. „Gotha T57 + 2× Gotha B57“.
func TrainName(ids []string) string {
	strip := func(s string) string {
		if i := strings.Index(s, " ("); i > 0 {
			return s[:i]
		}
		return s
	}
	for _, p := range Presets {
		if slices.Equal(p.Units, ids) {
			return strip(p.Name)
		}
	}
	var parts []string
	for i := 0; i < len(ids); {
		j := i
		for j < len(ids) && ids[j] == ids[i] {
			j++
		}
		name := ids[i]
		if u, ok := UnitByID(ids[i]); ok {
			name = strip(u.Name)
		}
		if j-i > 1 {
			name = fmt.Sprintf("%d× %s", j-i, name)
		}
		parts = append(parts, name)
		i = j
	}
	if len(parts) == 0 {
		return "Zug"
	}
	return strings.Join(parts, " + ")
}

// Renamed: neuer Name nach einem Umbau – Typname plus die bisherige Nummer am Ende
// („Gotha G4-65 7“ → „Gotha T57 + 2 B57 + T57 7“).
func Renamed(oldName string, ids []string) string {
	num := ""
	if i := strings.LastIndexByte(oldName, ' '); i > 0 {
		if _, err := strconv.Atoi(oldName[i+1:]); err == nil {
			num = oldName[i:]
		}
	}
	return TrainName(ids) + num
}
