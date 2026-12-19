package game

import (
	"fmt"
	"math"
	"slices"
	"strings"
	"trainsimulator/internal/msg"
	"trainsimulator/internal/network"
)

// Gelenkfahrzeuge aus Modulen: Kopfteil (Führerstand vorn), Mittelteile, Endteil – ohne
// Führerstand (Einrichtungsfahrzeug) oder mit (Zweirichtungsfahrzeug). Die Karte zeichnet jedes
// Teil einzeln, dadurch knicken die Fahrzeuge in Kurven an den Gelenken.
//
// Die Werte sind an reale Fahrzeuge angelehnt (Länge je nach Teilzahl), Plätze, Masse, Leistung
// und Preis werden je Meter aus einer Referenzausführung verteilt.

// Teile eines Gelenkfahrzeugs (UnitType.Part).
const (
	PartHead = "kopf"
	PartMid  = "mitte"
	PartTail = "ende"
)

// Endteile, die es je Familie gibt.
const (
	tailBoth  = "both"  // ohne und mit Führerstand
	tailCab   = "cab"   // nur mit Führerstand (Triebzüge der Eisenbahn, KT8D5)
	tailNoCab = "nocab" // nur ohne (KT4D, G4-65)
)

// Zweirichtungs-Endteil: Der Führerstand kostet Platz und Geld.
const (
	cabSeatLoss     = 6
	cabStandingGain = 3
	cabPriceFactor  = 1.2
	cabExtraMassT   = 0.5
)

type artFamily struct {
	ID, Name   string
	Mode       string
	Traction   string
	Railways   []string
	Gauge      string
	Unlock     string
	Systems    string  // Stromsysteme (siehe UnitType.Systems)
	BatteryKm  float64 // Akku-Reichweite ohne Fahrdraht
	Sections   []int   // erlaubte Teilzahlen (reale Ausführungen)
	Head, Mid  float64 // Länge Kopf-/Endteil und Mittelteil (m)
	Tails      string  // tailBoth, tailCab, tailNoCab
	DefaultCab bool    // Standardausführung (Vorlage mit der Familien-ID) mit Führerstand hinten
	Ref        int     // Teilzahl der Referenzausführung für die Werte unten
	Seats      int
	Standing   int
	MassT      float64
	PowerKW    float64
	Price      int
	VmaxKmh    float64
	WidthM     float64
	MaxVeh     int    // höchstens so viele Fahrzeuge in einem Zug (Mehrfachtraktion)
	Image      string // Präfix der Grafiken: <Image>_kopf.svg, _mitte, _ende, _ende_fs
	Legacy     string // frühere Einheit, die diese Familie ersetzt (Standardausführung)
	LegacyPre  string // ID der Standardvorlage, falls nicht gleich Legacy
	LegacyName string // Name der Standardvorlage
	// Hauled: Wagenzug ohne eigenen Antrieb (Talgo) – Kopf- und Mittelteile sind Wagen, das Endteil
	// ist ein Steuerwagen; vorn hängt eine Lok.
	Hauled bool
	Loco   string // Wagenzug: Lok für die Vorlagen
	// PowerEnds: Triebköpfe an beiden Enden (TGV) – nur sie haben Antrieb (je die Hälfte) und keine
	// Plätze; die Mittelteile sind Wagen mit allen Plätzen.
	PowerEnds bool
	Signal    string // Zugsicherung an Bord (UnitType.Signal)
	Hanging   string // Schwebebahn-System (UnitType.Hanging)
}

var artFamilies = []artFamily{
	// Gotha G4-65: zwei fest gekuppelte Hälften, Einrichtungsfahrzeug (IDs wie bisher)
	{ID: "g4_65", Name: "Gotha G4-65", Mode: ModeTram, Traction: "electric", Railways: tramways,
		Sections: []int{2}, Head: 10.85, Tails: tailNoCab, Ref: 2,
		Seats: 36, Standing: 145, MassT: 22, PowerKW: 120, Price: 14000, VmaxKmh: 50, WidthM: 2.2, MaxVeh: 1,
		Image: "g4_65", Legacy: "g4_65", LegacyName: "Gotha G4-65 (Gelenkwagen)"},
	// Tatra KT4D: Kurzgelenkwagen, Einrichtung, bis Dreifachtraktion (Erfurt)
	{ID: "kt4d", Name: "Tatra KT4D", Mode: ModeTram, Traction: "electric", Railways: tramways,
		Sections: []int{2}, Head: 9.5, Tails: tailNoCab, Ref: 2,
		Seats: 34, Standing: 92, MassT: 20.3, PowerKW: 160, Price: 12000, VmaxKmh: 65, WidthM: 2.2, MaxVeh: 3,
		Image: "m_kt4d", Legacy: "kt4d", LegacyName: "Tatra KT4D"},
	// Tatra KT8D5: dreiteiliger Zweirichtungs-Gelenkwagen
	{ID: "kt8d5", Name: "Tatra KT8D5", Mode: ModeTram, Traction: "electric", Railways: tramways,
		Sections: []int{3}, Head: 11.1, Mid: 8.1, Tails: tailCab, DefaultCab: true, Ref: 3,
		Seats: 47, Standing: 150, MassT: 38, PowerKW: 360, Price: 18000, VmaxKmh: 65, WidthM: 2.48, MaxVeh: 2,
		Image: "m_kt8d5", Legacy: "kt8d5", LegacyName: "Tatra KT8D5"},
	// Stadler Variobahn: 5-teilig ≈ 30–32 m (Potsdam, Bochum, Chemnitz), 7-teilig ≈ 42 m
	{ID: "variobahn", Name: "Stadler Variobahn", Mode: ModeTram, Traction: "electric", Railways: tramways, Unlock: UnlockElectric,
		Sections: []int{5, 7}, Head: 7.875, Mid: 5.25, Tails: tailBoth, DefaultCab: true, Ref: 5,
		Seats: 64, Standing: 125, MassT: 38, PowerKW: 380, Price: 45000, VmaxKmh: 80, WidthM: 2.5, MaxVeh: 1,
		Image: "m_variobahn", Legacy: "variobahn", LegacyName: "Stadler Variobahn"},
	// Stadler Tina: 43,95 m (Darmstadt ST15, Gera NGT12G), Einrichtung mit Heck-Hilfsfahrerstand
	{ID: "tina", Name: "Stadler Tina", Mode: ModeTram, Traction: "electric", Railways: tramways, Unlock: UnlockElectric,
		Sections: []int{5}, Head: 10, Mid: 7.98, Tails: tailBoth, Ref: 5,
		Seats: 100, Standing: 171, MassT: 61, PowerKW: 480, Price: 60000, VmaxKmh: 70, WidthM: 2.4, MaxVeh: 1,
		Image: "m_tina", Legacy: "tina", LegacyName: "Stadler Tina"},
	// Stadler Tango: 3-teilig ≈ 28 m, 5-teilig ≈ 46 m
	{ID: "tango", Name: "Stadler Tango", Mode: ModeTram, Traction: "electric", Railways: tramways, Unlock: UnlockElectric,
		Sections: []int{3, 5}, Head: 9.6, Mid: 9, Tails: tailBoth, DefaultCab: true, Ref: 3,
		Seats: 70, Standing: 110, MassT: 36, PowerKW: 500, Price: 40000, VmaxKmh: 80, WidthM: 2.65, MaxVeh: 2,
		Image: "m_tango", Legacy: "tango", LegacyName: "Stadler Tango"},
	// Alstom Citadis: 302 = 5 Module ≈ 32,4 m, 402 = 7 Module ≈ 44 m
	{ID: "citadis", Name: "Alstom Citadis", Mode: ModeTram, Traction: "electric", Railways: tramways, Unlock: UnlockElectric,
		Sections: []int{5, 7}, Head: 7.5, Mid: 5.8, Tails: tailBoth, DefaultCab: true, Ref: 5,
		Seats: 56, Standing: 165, MassT: 41, PowerKW: 480, Price: 48000, VmaxKmh: 70, WidthM: 2.4, MaxVeh: 1,
		Image: "m_citadis", Legacy: "citadis", LegacyName: "Alstom Citadis"},
	// Alstom Citadis mit Akku (wie in Nizza über Place Masséna und Garibaldi): fährt kurze Stücke
	// ohne Fahrdraht und lädt darunter wieder; Werte wie Citadis, Akku etwas schwerer und teurer.
	{ID: "citadis_akku", Name: "Alstom Citadis (Akku)", Mode: ModeTram, Traction: "battery", Railways: tramways, Unlock: UnlockTramTrain,
		BatteryKm: 3,
		Sections:  []int{5, 7}, Head: 7.5, Mid: 5.8, Tails: tailBoth, DefaultCab: true, Ref: 5,
		Seats: 56, Standing: 160, MassT: 43, PowerKW: 480, Price: 54000, VmaxKmh: 70, WidthM: 2.4, MaxVeh: 1,
		Image: "m_citadis_akku", Legacy: "citadis_akku", LegacyName: "Alstom Citadis (Akku)"},
	// Stadtbahnen (Tram-Train) – fahren auch auf Eisenbahn- bzw. Schmalspurgleisen.
	// Siemens Combino Duo (Nordhausen, Linie 10 auf der Harzquerbahn nach Ilfeld): in der Stadt
	// elektrisch, auf der HSB dieselelektrisch. Werte geschätzt (dreiteilig, etwa 26 m).
	{ID: "combino_duo", Name: "Siemens Combino Duo", Mode: ModeTram, Traction: "dual", Railways: tramtrainways, Unlock: UnlockTramTrain,
		Sections: []int{3}, Head: 9, Mid: 8, Tails: tailBoth, DefaultCab: true, Ref: 3,
		Seats: 54, Standing: 100, MassT: 38, PowerKW: 400, Price: 58000, VmaxKmh: 70, WidthM: 2.3, MaxVeh: 2,
		Image: "m_combino_duo", Legacy: "combino_duo", LegacyName: "Siemens Combino Duo (Stadtbahn)"},
	// Stadler Citylink (Chemnitzer Modell): 37,2 m, 100 km/h, in der Stadt 750 V, auf DB-Strecken
	// (Burgstädt, Mittweida, Hainichen) mit Diesel-Powerpacks; Fahrmotoren 4 × 145 kW. Masse geschätzt.
	{ID: "citylink", Name: "Stadler Citylink", Mode: ModeTram, Traction: "dual", Railways: tramtrainways, Unlock: UnlockTramTrain,
		Sections: []int{3}, Head: 12.7, Mid: 11.8, Tails: tailBoth, DefaultCab: true, Ref: 3,
		Seats: 88, Standing: 141, MassT: 66, PowerKW: 580, Price: 72000, VmaxKmh: 100, WidthM: 2.65, MaxVeh: 2,
		Image: "m_citylink", Legacy: "citylink", LegacyName: "Stadler Citylink (Stadtbahn)"},
	// Karlsruher Zweisystem-Stadtbahnwagen GT8-100D/2S-M: 37,61 m, 59,8 t, 508 kW, 100 km/h,
	// 100 + 123 Plätze; 750 V Gleichstrom und 15 kV Bahnstrom. Breite geschätzt.
	{ID: "gt8_2s", Name: "Karlsruher Zweisystemwagen GT8-100D/2S-M", Mode: ModeTram, Traction: "electric", Railways: tramtrainways, Unlock: UnlockTramTrain,
		Systems:  "dc;ac",
		Sections: []int{3}, Head: 14.2, Mid: 9.21, Tails: tailBoth, DefaultCab: true, Ref: 3,
		Seats: 100, Standing: 123, MassT: 59.8, PowerKW: 508, Price: 68000, VmaxKmh: 100, WidthM: 2.65, MaxVeh: 2,
		Image: "m_gt8_2s", Legacy: "gt8_2s", LegacyName: "Karlsruher Zweisystemwagen (Stadtbahn)"},
	// Alstom (Bombardier) Flexity Classic: Dresden NGT D8DD 3-teilig 30 m, NGT D12DD 5-teilig 45 m
	{ID: "flexity", Name: "Alstom Flexity Classic", Mode: ModeTram, Traction: "electric", Railways: tramways, Unlock: UnlockElectric,
		Sections: []int{3, 5}, Head: 11.26, Mid: 7.525, Tails: tailBoth, Ref: 5,
		Seats: 107, Standing: 153, MassT: 57, PowerKW: 540, Price: 62000, VmaxKmh: 70, WidthM: 2.3, MaxVeh: 1,
		Image: "m_flexity", Legacy: "flexity", LegacyName: "Alstom Flexity Classic"},
	// Siemens Avenio (München, MVG T-Wagen): Datenblatt „Avenio München TZ“ – 2-, 3- und 4-teilig
	// (19,07 / 27,70 / 36,85 m), 2,30 m breit, 4-teilig ≈ 47 t, 6 × 100 kW, 70 km/h, 69 Sitz- und
	// 147 Stehplätze. Zweirichtungsfahrzeug.
	{ID: "avenio", Name: "Siemens Avenio", Mode: ModeTram, Traction: "electric", Railways: tramways, Unlock: UnlockElectric,
		Sections: []int{2, 3, 4}, Head: 9.535, Mid: 8.89, Tails: tailBoth, DefaultCab: true, Ref: 4,
		Seats: 69, Standing: 147, MassT: 47, PowerKW: 600, Price: 58000, VmaxKmh: 70, WidthM: 2.3, MaxVeh: 1,
		Image: "m_avenio", Legacy: "avenio", LegacyName: "Siemens Avenio"},
	// Siemens Avenio mit Sitras HES (Hybrid-Energiespeicher aus Doppelschichtkondensator und Akku, wie in
	// Doha): laut Siemens bis 2,5 km ohne Fahrdraht, lädt unter Fahrdraht und beim Bremsen. Speicher auf
	// dem Dach – etwas schwerer und teurer (geschätzt), ein paar Stehplätze weniger.
	{ID: "avenio_hes", Name: "Siemens Avenio (Sitras HES)", Mode: ModeTram, Traction: "battery", Railways: tramways, Unlock: UnlockTramTrain,
		BatteryKm: 2.5,
		Sections:  []int{2, 3, 4}, Head: 9.535, Mid: 8.89, Tails: tailBoth, DefaultCab: true, Ref: 4,
		Seats: 69, Standing: 142, MassT: 50, PowerKW: 600, Price: 66000, VmaxKmh: 70, WidthM: 2.3, MaxVeh: 1,
		Image: "m_avenio_hes", Legacy: "avenio_hes", LegacyName: "Siemens Avenio (Sitras HES)"},
	// Bombardier (heute Alstom) Flexity 2: 5-teilig 32,23 m (Blackpool, 74 Sitz- und 148 Stehplätze),
	// 7-teilig ≈ 43,5 m (Gold Coast), 2,65 m breit, 70 km/h. Masse und Leistung geschätzt.
	{ID: "flexity2", Name: "Bombardier Flexity 2", Mode: ModeTram, Traction: "electric", Railways: tramways, Unlock: UnlockElectric,
		Sections: []int{5, 7}, Head: 7.66, Mid: 5.635, Tails: tailBoth, DefaultCab: true, Ref: 5,
		Seats: 74, Standing: 148, MassT: 41, PowerKW: 480, Price: 52000, VmaxKmh: 70, WidthM: 2.65, MaxVeh: 1,
		Image: "m_flexity2", Legacy: "flexity2", LegacyName: "Bombardier Flexity 2"},
	// Flexity 2 mit PRIMOVE-Akku (Nanjing: zwei PRIMOVE-Batteriesysteme je Zug, rund 90 % der Strecke
	// ohne Fahrdraht, geladen an Haltestellen; Rekordfahrt 41,6 km am Stück). Das Laden an Haltestellen
	// bildet das Spiel nicht ab – daher eine Reichweite für Lücken im Fahrdraht (geschätzt 5 km).
	{ID: "flexity2_primove", Name: "Bombardier Flexity 2 (PRIMOVE)", Mode: ModeTram, Traction: "battery", Railways: tramways, Unlock: UnlockTramTrain,
		BatteryKm: 5,
		Sections:  []int{5, 7}, Head: 7.66, Mid: 5.635, Tails: tailBoth, DefaultCab: true, Ref: 5,
		Seats: 74, Standing: 142, MassT: 44, PowerKW: 480, Price: 61000, VmaxKmh: 70, WidthM: 2.65, MaxVeh: 1,
		Image: "m_flexity2_primove", Legacy: "flexity2_primove", LegacyName: "Bombardier Flexity 2 (PRIMOVE)"},
	// Alstom Coradia LINT 41 (DB-Baureihe 648): zwei Wagenteile auf Jakobs-Drehgestell, 41,8 m,
	// 2 × 335 kW, 120 km/h, ≈ 120 Sitzplätze. (Bis Nov. 2026 der allgemeine „Dieseltriebwagen“; die
	// IDs bleiben für den Bestand.)
	{ID: "vt_regio", Name: "Alstom Coradia LINT 41 (BR 648)", Mode: ModeRail, Traction: "diesel", Railways: railways, Gauge: "1435",
		Sections: []int{2}, Head: 20.9, Tails: tailCab, DefaultCab: true, Ref: 2,
		Seats: 120, Standing: 80, MassT: 70, PowerKW: 670, Price: 35000, VmaxKmh: 120, WidthM: 2.9, MaxVeh: 3,
		Image: "m_vt_regio", Legacy: "vt_regio", LegacyPre: "rb_vt", LegacyName: "Alstom Coradia LINT 41 (BR 648)"},
	// Bombardier RegioSwinger (DB-Baureihe 612): zweiteiliger Diesel-Neigetechnik-Triebzug, 51,75 m,
	// 2 × 560 kW, 160 km/h, bis Dreifachtraktion. Masse und Plätze geschätzt (≈ 116 t, 146 Sitzplätze).
	// Die Neigetechnik bildet das Spiel nicht ab (keine Bogengeschwindigkeiten in den Daten).
	{ID: "br612", Name: "Bombardier RegioSwinger (BR 612)", Mode: ModeRail, Traction: "diesel", Railways: railways, Gauge: "1435",
		Sections: []int{2}, Head: 25.875, Tails: tailCab, DefaultCab: true, Ref: 2,
		Seats: 146, Standing: 90, MassT: 116, PowerKW: 1120, Price: 45000, VmaxKmh: 160, WidthM: 2.85, MaxVeh: 3,
		Image: "m_br612", Legacy: "br612", LegacyName: "Bombardier RegioSwinger (BR 612)"},
	// Bombardier Talent 2 (DB-Baureihe 442): Gelenktriebzug 2- bis 6-teilig, 40,1–104,5 m (5-teilig
	// 88,4 m, ~300 Sitzplätze); Leistung und Masse geschätzt.
	{ID: "talent2", Name: "Bombardier Talent 2 (BR 442)", Mode: ModeRail, Traction: "electric", Railways: railways, Gauge: "1435", Unlock: UnlockElectric,
		Sections: []int{2, 3, 4, 5, 6}, Head: 20.05, Mid: 16.1, Tails: tailCab, DefaultCab: true, Ref: 5,
		Seats: 300, Standing: 220, MassT: 150, PowerKW: 2880, Price: 85000, VmaxKmh: 160, WidthM: 2.9, MaxVeh: 2,
		Image: "m_talent2", Legacy: "talent2", LegacyName: "Bombardier Talent 2 (BR 442)"},
	// Bombardier/Alstom Talent 3: 3-teilig 56,2 m, 160 Sitz- + ~178 Stehplätze, 2.020 kW (vlexx);
	// länger bis 6-teilig. Masse geschätzt.
	{ID: "talent3", Name: "Bombardier Talent 3", Mode: ModeRail, Traction: "electric", Railways: railways, Gauge: "1435", Unlock: UnlockElectric,
		Sections: []int{3, 4, 5, 6}, Head: 20.05, Mid: 16.1, Tails: tailCab, DefaultCab: true, Ref: 3,
		Seats: 160, Standing: 178, MassT: 105, PowerKW: 2020, Price: 60000, VmaxKmh: 160, WidthM: 2.92, MaxVeh: 3,
		Image: "m_talent3", Legacy: "talent3", LegacyName: "Bombardier Talent 3"},
	// Siemens Mireo: 3-teilig 69,86 m, bis 2.600 kW, ~214 Sitzplätze, 160 km/h; Masse geschätzt.
	{ID: "mireo", Name: "Siemens Mireo", Mode: ModeRail, Traction: "electric", Railways: railways, Gauge: "1435", Unlock: UnlockElectric,
		Sections: []int{3, 4, 5}, Head: 23.28, Mid: 23.3, Tails: tailCab, DefaultCab: true, Ref: 3,
		Seats: 214, Standing: 200, MassT: 108, PowerKW: 2600, Price: 75000, VmaxKmh: 160, WidthM: 2.8, MaxVeh: 2,
		Image: "m_mireo", Legacy: "mireo", LegacyName: "Siemens Mireo"},
	// Siemens Mireo Plus B: Akkutriebzug, 2-teilig 46,56 m, 1.700 kW, 120 Sitzplätze, 160 km/h. Fährt
	// auch ohne Fahrdraht (Traction "battery"), real etwa 80–90 km am Stück; lädt unter Fahrdraht.
	{ID: "mireo_b", Name: "Siemens Mireo Plus B", Mode: ModeRail, Traction: "battery", Railways: railways, Gauge: "1435", Unlock: UnlockElectric,
		BatteryKm: 80,
		Sections:  []int{2}, Head: 23.28, Tails: tailCab, DefaultCab: true, Ref: 2,
		Seats: 120, Standing: 110, MassT: 80, PowerKW: 1700, Price: 70000, VmaxKmh: 160, WidthM: 2.8, MaxVeh: 3,
		Image: "m_mireo_b", Legacy: "mireo_b", LegacyName: "Siemens Mireo Plus B"},
	// ── Schnelle Doppelstock-Triebzüge (Freischaltung „Elektrozüge“, ETCS an Bord) ──
	// Immer die schnelle Ausführung. Werte aus Herstellerangaben, wo genannt; sonst geschätzt.
	// Stadler KISS (200-km/h-Ausführung, wie WESTbahn): 6-teilig 150 m, 501 Sitzplätze, 296 t,
	// bis 6.000 kW am Rad; auch 4-teilig. Stehplätze geschätzt.
	{ID: "kiss", Signal: SignalETCS, Name: "Stadler KISS", Mode: ModeRail, Traction: "electric", Railways: railways, Gauge: "1435", Unlock: UnlockElectric,
		Sections: []int{4, 6}, Head: 26.8, Mid: 24.1, Tails: tailCab, DefaultCab: true, Ref: 6,
		Seats: 501, Standing: 300, MassT: 296, PowerKW: 6000, Price: 150000, VmaxKmh: 200, WidthM: 2.8, MaxVeh: 2,
		Image: "m_kiss", Legacy: "kiss", LegacyName: "Stadler KISS"},
	// Siemens Desiro HC (schnelle Ausführung wie im Franken-Thüringen-Express Erfurt – Coburg – Nürnberg):
	// 190 km/h, 4-teilig 105,3 m mit 380 Sitzplätzen, 6-teilig 157,3 m; 4.000 kW. Masse geschätzt.
	{ID: "desiro_hc", Signal: SignalETCS, Name: "Siemens Desiro HC", Mode: ModeRail, Traction: "electric", Railways: railways, Gauge: "1435", Unlock: UnlockElectric,
		Sections: []int{4, 6}, Head: 27.43, Mid: 25.4, Tails: tailCab, DefaultCab: true, Ref: 4,
		Seats: 380, Standing: 230, MassT: 220, PowerKW: 4000, Price: 110000, VmaxKmh: 190, WidthM: 2.82, MaxVeh: 2,
		Image: "m_desiro_hc", Legacy: "desiro_hc", LegacyName: "Siemens Desiro HC"},
	// Alstom Coradia Max (wie in Baden-Württemberg, mit ETCS): 200 km/h, 4-teilig 106 m mit 380 Sitz-
	// plätzen; 3-teilig 265, 5-teilig 462 (DB Regio Nord). Leistung und Masse geschätzt.
	{ID: "coradia_max", Signal: SignalETCS, Name: "Alstom Coradia Max", Mode: ModeRail, Traction: "electric", Railways: railways, Gauge: "1435", Unlock: UnlockElectric,
		Sections: []int{3, 4, 5}, Head: 27.9, Mid: 25.1, Tails: tailCab, DefaultCab: true, Ref: 4,
		Seats: 380, Standing: 250, MassT: 210, PowerKW: 4000, Price: 105000, VmaxKmh: 200, WidthM: 2.8, MaxVeh: 2,
		Image: "m_coradia_max", Legacy: "coradia_max", LegacyName: "Alstom Coradia Max"},
	// CRRC DDEMU2 (WESTbahn-Baureihe 4100 „Panda“): 6-teilig 158 m, 571 Sitzplätze, 200 km/h,
	// 2 Trieb- und 4 Beiwagen. Leistung und Masse geschätzt.
	{ID: "ddemu2", Signal: SignalETCS, Name: "CRRC DDEMU2 (WESTbahn „Panda“)", Mode: ModeRail, Traction: "electric", Railways: railways, Gauge: "1435", Unlock: UnlockElectric,
		Sections: []int{6}, Head: 27.5, Mid: 25.75, Tails: tailCab, DefaultCab: true, Ref: 6,
		Seats: 571, Standing: 300, MassT: 300, PowerKW: 4800, Price: 140000, VmaxKmh: 200, WidthM: 2.8, MaxVeh: 2,
		Image: "m_ddemu2", Legacy: "ddemu2", LegacyName: "CRRC DDEMU2 (WESTbahn „Panda“)"},
	// ── Schnellzüge (Freischaltung „Schnellzüge“) ──
	// Siemens ICE 4 (DB-Baureihe 412): 7-, 12- und 13-teilig (200 / 346 / 374 m), 12-teilig 830 Sitz-
	// plätze, 9,9 MW, 670 t, 250 km/h; Wagen je ≈ 28,75 m.
	{ID: "ice4", Signal: SignalETCS, Name: "Siemens ICE 4 (BR 412)", Mode: ModeRail, Traction: "electric", Railways: railways, Gauge: "1435", Unlock: UnlockExpress,
		Sections: []int{7, 12, 13}, Head: 28.75, Mid: 28.75, Tails: tailCab, DefaultCab: true, Ref: 12,
		Seats: 830, Standing: 120, MassT: 670, PowerKW: 9900, Price: 380000, VmaxKmh: 250, WidthM: 2.85, MaxVeh: 2,
		Image: "m_ice4", Legacy: "ice4", LegacyName: "Siemens ICE 4 (BR 412)"},
	// Hitachi Frecciarossa 1000 (ETR 1000): 8-teilig 202 m, 457 Sitzplätze, 9,8 MW, ≈ 500 t;
	// zugelassen 300 km/h (Auslegung 360 km/h).
	{ID: "frecciarossa", Signal: SignalETCS, Name: "Hitachi Frecciarossa 1000", Mode: ModeRail, Traction: "electric", Railways: railways, Gauge: "1435", Unlock: UnlockExpress,
		Sections: []int{8}, Head: 26.25, Mid: 24.92, Tails: tailCab, DefaultCab: true, Ref: 8,
		Seats: 457, Standing: 40, MassT: 500, PowerKW: 9800, Price: 330000, VmaxKmh: 300, WidthM: 2.92, MaxVeh: 2,
		Image: "m_frecciarossa", Legacy: "frecciarossa", LegacyName: "Hitachi Frecciarossa 1000"},
	// Eurostar e320 (Siemens Velaro): 16-teilig 400 m, 894 Sitzplätze, 16 MW, ≈ 965 t, 320 km/h.
	{ID: "e320", Signal: SignalETCS, Name: "Eurostar e320 (Siemens Velaro)", Mode: ModeRail, Traction: "electric", Railways: railways, Gauge: "1435", Unlock: UnlockExpress,
		Sections: []int{16}, Head: 25.7, Mid: 24.775, Tails: tailCab, DefaultCab: true, Ref: 16,
		Seats: 894, Standing: 60, MassT: 965, PowerKW: 16000, Price: 600000, VmaxKmh: 320, WidthM: 2.95, MaxVeh: 1,
		Image: "m_e320", Legacy: "e320", LegacyName: "Eurostar e320 (Siemens Velaro)"},
	// Stadler Smile (SBB Giruno, RABe 501): 11-teilig 202 m, 403 Sitzplätze, 6 MW, ≈ 375 t, 250 km/h.
	{ID: "smile", Signal: SignalETCS, Name: "Stadler Smile (SBB Giruno)", Mode: ModeRail, Traction: "electric", Railways: railways, Gauge: "1435", Unlock: UnlockExpress,
		Sections: []int{11}, Head: 20, Mid: 18, Tails: tailCab, DefaultCab: true, Ref: 11,
		Seats: 403, Standing: 80, MassT: 375, PowerKW: 6000, Price: 280000, VmaxKmh: 250, WidthM: 2.9, MaxVeh: 2,
		Image: "m_smile", Legacy: "smile", LegacyName: "Stadler Smile (SBB Giruno)"},
	// Alstom TGV M (Avelia Horizon), Doppelstock: 2 Triebköpfe + 5, 7 oder 9 Mittelwagen (Gelenk);
	// 2 + 7 ≈ 200 m und bis 740 Plätze, 320 km/h. Leistung und Masse geschätzt.
	{ID: "tgvm", Signal: SignalETCS, Name: "Alstom TGV M (Duplex)", Mode: ModeRail, Traction: "electric", Railways: railways, Gauge: "1435", Unlock: UnlockExpress,
		Sections: []int{7, 9, 11}, Head: 20, Mid: 22.86, Tails: tailCab, DefaultCab: true, Ref: 9, PowerEnds: true,
		Seats: 740, Standing: 40, MassT: 400, PowerKW: 8000, Price: 450000, VmaxKmh: 320, WidthM: 2.9, MaxVeh: 2,
		Image: "m_tgvm", Legacy: "tgvm", LegacyName: "Alstom TGV M (Duplex)"},
	// SVT Görlitz (DR VT 18.16, später 175): dieselhydraulischer Schnelltriebzug von VEB Waggonbau Görlitz
	// (1963–1968) für Vindobona, Neptun und Karlex. 4-, 5- oder 6-teilig (98,06 / 121,58 / 145,10 m,
	// daraus Endwagen 25,51 m und Mittelwagen 23,52 m), 4-teilig 214,4 t, 130 Plätze + 23 im Speiseraum,
	// 2 × 736 kW, 160 km/h (6-teilig real nur 140). Breite geschätzt. Historisch (historic.go).
	{ID: "svt_goerlitz", Name: "SVT Görlitz (DR VT 18.16)", Mode: ModeRail, Traction: "diesel", Railways: railways, Gauge: "1435", Unlock: UnlockHistoric,
		Sections: []int{4, 5, 6}, Head: 25.51, Mid: 23.52, Tails: tailCab, DefaultCab: true, Ref: 4,
		Seats: 153, Standing: 20, MassT: 214.4, PowerKW: 1472, Price: 90000, VmaxKmh: 160, WidthM: 2.83, MaxVeh: 1,
		Image: "m_svt_goerlitz", Legacy: "svt_goerlitz", LegacyName: "SVT Görlitz (DR VT 18.16)"},
	// Talgo 230 (bei der DB als ICE L): Gelenkwagenzug mit kurzen Wagen (≈ 13,1 m) und Steuerwagen,
	// gezogen von einer Lok; 17 Wagen ≈ 562 Sitzplätze, 230 km/h. Masse geschätzt.
	{ID: "talgo230", Signal: SignalETCS, Name: "Talgo 230", Mode: ModeRail, Railways: railways, Gauge: "1435", Unlock: UnlockExpress,
		Sections: []int{13, 17}, Head: 13.14, Mid: 13.14, Tails: tailCab, DefaultCab: true, Ref: 17, Hauled: true, Loco: "vectron_ac",
		Seats: 562, Standing: 40, MassT: 270, Price: 200000, VmaxKmh: 230, WidthM: 2.94, MaxVeh: 1,
		Image: "m_talgo230", Legacy: "talgo230", LegacyName: "Talgo 230"},
	// Stadler FLIRT: 3- bis 6-teilig (58,6 / 74,7 / 90,8 / 106,9 m), 160 km/h. (Bis Nov. 2026 der
	// allgemeine „Elektrotriebzug“; die IDs bleiben für den Bestand.)
	{ID: "et_regio", Name: "Stadler FLIRT", Mode: ModeRail, Traction: "electric", Railways: railways, Gauge: "1435", Unlock: UnlockElectric,
		Sections: []int{3, 4, 5, 6}, Head: 21.25, Mid: 16.1, Tails: tailCab, DefaultCab: true, Ref: 4,
		Seats: 200, Standing: 150, MassT: 120, PowerKW: 2600, Price: 70000, VmaxKmh: 160, WidthM: 2.9, MaxVeh: 2,
		Image: "m_et_regio", Legacy: "et_regio", LegacyPre: "rb_et", LegacyName: "Stadler FLIRT"},
	// ── S-Bahn mit Stromschiene (Freischaltung „Elektrozüge“) ──
	// Berlin: Stromschiene 750 V, von unten bestrichen; Hamburg: 1200 V, seitlich bestrichen.
	// DB-Baureihe 481 (Berlin, 1996–2004): Viertelzug aus 2 Wagen, 36,8 m, 100 km/h; bis Vollzug (4×).
	{ID: "br481", Name: "S-Bahn Berlin BR 481", Mode: ModeRail, Traction: "electric", Railways: railways, Gauge: "1435", Unlock: UnlockElectric,
		Systems:  "rail_bottom_750",
		Sections: []int{2}, Head: 18.4, Tails: tailCab, DefaultCab: true, Ref: 2,
		Seats: 94, Standing: 200, MassT: 56, PowerKW: 594, Price: 30000, VmaxKmh: 100, WidthM: 3.14, MaxVeh: 4,
		Image: "m_br481", Legacy: "br481", LegacyName: "S-Bahn Berlin BR 481"},
	// DB-Baureihe 483 (Berlin, Stadler/Siemens, seit 2021): Viertelzug aus 2 Wagen, 36,8 m, 100 km/h.
	{ID: "br483", Name: "S-Bahn Berlin BR 483", Mode: ModeRail, Traction: "electric", Railways: railways, Gauge: "1435", Unlock: UnlockElectric,
		Systems:  "rail_bottom_750",
		Sections: []int{2}, Head: 18.4, Tails: tailCab, DefaultCab: true, Ref: 2,
		Seats: 84, Standing: 220, MassT: 58, PowerKW: 840, Price: 35000, VmaxKmh: 100, WidthM: 3.1, MaxVeh: 4,
		Image: "m_br483", Legacy: "br483", LegacyName: "S-Bahn Berlin BR 483"},
	// DB-Baureihe 474 (Hamburg): 3 Wagen, 66 m, Stromschiene 1200 V, 100 km/h; bis Langzug (3×).
	{ID: "br474", Name: "S-Bahn Hamburg BR 474", Mode: ModeRail, Traction: "electric", Railways: railways, Gauge: "1435", Unlock: UnlockElectric,
		Systems:  "rail_side_1200",
		Sections: []int{3}, Head: 22.4, Mid: 21.2, Tails: tailCab, DefaultCab: true, Ref: 3,
		Seats: 192, Standing: 300, MassT: 105, PowerKW: 1500, Price: 45000, VmaxKmh: 100, WidthM: 2.9, MaxVeh: 3,
		Image: "m_br474", Legacy: "br474", LegacyName: "S-Bahn Hamburg BR 474"},
	// DB-Baureihe 490 (Hamburg, Alstom, seit 2018): 3 Wagen, 66 m; Zweisystem – Stromschiene 1200 V
	// und Fahrdraht 15 kV (Stade, Ahrensburg), 140 km/h.
	{ID: "br490", Name: "S-Bahn Hamburg BR 490", Mode: ModeRail, Traction: "electric", Railways: railways, Gauge: "1435", Unlock: UnlockElectric,
		Systems:  "rail_side_1200;ac",
		Sections: []int{3}, Head: 22.4, Mid: 21.2, Tails: tailCab, DefaultCab: true, Ref: 3,
		Seats: 192, Standing: 300, MassT: 120, PowerKW: 2350, Price: 60000, VmaxKmh: 140, WidthM: 2.9, MaxVeh: 3,
		Image: "m_br490", Legacy: "br490", LegacyName: "S-Bahn Hamburg BR 490"},
	// ── Schwebebahn Wuppertal (Freischaltung „Schwebebahn“) ──
	// Baureihe 14 „Generation 15“ (Vossloh Kiepe, 2015–2020, 31 Züge): dreiteiliger Gelenktriebwagen,
	// 24 m, Führerstände an beiden Enden, 4 × 75 kW, 65 km/h (Strecke 60), ETCS. Teillängen geschätzt.
	{ID: "wsw_gtw15", Signal: SignalETCS, Hanging: network.HangWuppertal, Name: "Schwebebahn Wuppertal Generation 15",
		Mode: ModeMonorail, Traction: "electric", Railways: hangways, Unlock: UnlockMonorail,
		Sections: []int{3}, Head: 8.25, Mid: 7.5, Tails: tailCab, DefaultCab: true, Ref: 3,
		Seats: 45, Standing: 130, MassT: 23.4, PowerKW: 300, Price: 30000, VmaxKmh: 65, WidthM: 2.2, MaxVeh: 1,
		Image: "m_wsw_gtw15", Legacy: "wsw_gtw15", LegacyName: "Schwebebahn Wuppertal Generation 15"},
	// Baureihe 72 (MAN/Siemens/Kiepe, 1972–1974, 28 Züge, bis 2019 im Einsatz): dreiteilig, 24,06 m,
	// 4 × 50 kW. Nostalgiefahrzeug (historic.go).
	{ID: "wsw_gtw72", Signal: SignalETCS, Hanging: network.HangWuppertal, Name: "Schwebebahn Wuppertal GTW 72",
		Mode: ModeMonorail, Traction: "electric", Railways: hangways, Unlock: UnlockMonorail,
		Sections: []int{3}, Head: 8.28, Mid: 7.5, Tails: tailCab, DefaultCab: true, Ref: 3,
		Seats: 48, Standing: 156, MassT: 22.2, PowerKW: 200, Price: 14000, VmaxKmh: 60, WidthM: 2.2, MaxVeh: 1,
		Image: "m_wsw_gtw72", Legacy: "wsw_gtw72", LegacyName: "Schwebebahn Wuppertal GTW 72"},
	// ── U-Bahn (Freischaltung „U-Bahn“) ──
	// Jeder Zug fährt überall, wo Spurweite, Stromschiene und Lichtraumprofil (Breite) passen.
	// Siemens C2 (München): 6 Wagen durchgängig, 115 m, 2,90 m breit, Stromschiene 750 V seitlich
	// angeordnet, von unten bestrichen. In OSM ist München durchweg als „side“ erfasst – daher beides.
	{ID: "c2", Name: "U-Bahn München C2", Mode: ModeSubway, Traction: "electric", Railways: subwayways, Gauge: "1435", Unlock: UnlockSubway,
		Systems:  "rail_bottom_750;rail_side_750",
		Sections: []int{6}, Head: 19.6, Mid: 18.9, Tails: tailCab, DefaultCab: true, Ref: 6,
		Seats: 228, Standing: 712, MassT: 170, PowerKW: 3000, Price: 95000, VmaxKmh: 80, WidthM: 2.9, MaxVeh: 1,
		Image: "m_c2", Legacy: "c2", LegacyName: "U-Bahn München C2"},
	// Siemens G1 (Nürnberg): 4 Wagen durchgängig, 76 m, 2,90 m breit, Stromschiene 750 V seitlich
	// angeordnet, von unten bestrichen (wie München; in OSM „side“ oder „bottom“).
	{ID: "g1", Name: "U-Bahn Nürnberg G1", Mode: ModeSubway, Traction: "electric", Railways: subwayways, Gauge: "1435", Unlock: UnlockSubway,
		Systems:  "rail_bottom_750;rail_side_750",
		Sections: []int{4}, Head: 19.4, Mid: 18.6, Tails: tailCab, DefaultCab: true, Ref: 4,
		Seats: 132, Standing: 470, MassT: 115, PowerKW: 2000, Price: 70000, VmaxKmh: 80, WidthM: 2.9, MaxVeh: 1,
		Image: "m_g1", Legacy: "g1", LegacyName: "U-Bahn Nürnberg G1"},
	// Stadler J (Berlin, Großprofil): 4 oder 6 Wagen durchgängig, 2,65 m breit, Stromschiene 750 V von unten.
	{ID: "bvg_j", Name: "U-Bahn Berlin J (Großprofil)", Mode: ModeSubway, Traction: "electric", Railways: subwayways, Gauge: "1435", Unlock: UnlockSubway,
		Systems:  "rail_bottom_750",
		Sections: []int{4, 6}, Head: 17.4, Mid: 16.8, Tails: tailCab, DefaultCab: true, Ref: 4,
		Seats: 132, Standing: 400, MassT: 100, PowerKW: 1600, Price: 60000, VmaxKmh: 70, WidthM: 2.65, MaxVeh: 1,
		Image: "m_bvg_j", Legacy: "bvg_j", LegacyName: "U-Bahn Berlin J (Großprofil)"},
	// Stadler JK (Berlin, Kleinprofil): 4 Wagen durchgängig, 51 m, 2,30 m breit, Stromschiene 750 V
	// von oben; bis 2 Einheiten.
	{ID: "bvg_jk", Name: "U-Bahn Berlin JK (Kleinprofil)", Mode: ModeSubway, Traction: "electric", Railways: subwayways, Gauge: "1435", Unlock: UnlockSubway,
		Systems:  "rail_top_750",
		Sections: []int{4}, Head: 12.9, Mid: 12.4, Tails: tailCab, DefaultCab: true, Ref: 4,
		Seats: 100, Standing: 250, MassT: 70, PowerKW: 1100, Price: 45000, VmaxKmh: 70, WidthM: 2.3, MaxVeh: 2,
		Image: "m_bvg_jk", Legacy: "bvg_jk", LegacyName: "U-Bahn Berlin JK (Kleinprofil)"},
	// Alstom/Bombardier DT5 (Hamburg): 3 Wagen durchgängig, 39,6 m, 2,60 m breit, Stromschiene 750 V
	// seitlich; bis 3 Einheiten (Langzug).
	{ID: "dt5", Name: "U-Bahn Hamburg DT5", Mode: ModeSubway, Traction: "electric", Railways: subwayways, Gauge: "1435", Unlock: UnlockSubway,
		Systems:  "rail_side_750",
		Sections: []int{3}, Head: 13.25, Mid: 13.1, Tails: tailCab, DefaultCab: true, Ref: 3,
		Seats: 96, Standing: 240, MassT: 63, PowerKW: 1040, Price: 40000, VmaxKmh: 80, WidthM: 2.6, MaxVeh: 3,
		Image: "m_dt5", Legacy: "dt5", LegacyName: "U-Bahn Hamburg DT5"},
	// Alstom MF 19 (Paris): 3 bis 5 Wagen durchgängig, 2,45 m breit, 750 V. Im Spiel mit seitlichem
	// Stromabnehmer – damit passt er nach Hamburg.
	{ID: "mf19", Name: "Métro Paris MF 19", Mode: ModeSubway, Traction: "electric", Railways: subwayways, Gauge: "1435", Unlock: UnlockSubway,
		Systems:  "rail_side_750",
		Sections: []int{3, 4, 5}, Head: 15.5, Mid: 14.6, Tails: tailCab, DefaultCab: true, Ref: 5,
		Seats: 140, Standing: 560, MassT: 130, PowerKW: 2200, Price: 75000, VmaxKmh: 80, WidthM: 2.45, MaxVeh: 1,
		Image: "m_mf19", Legacy: "mf19", LegacyName: "Métro Paris MF 19"},
}

// Standardausführungen, die direkt in der Kaufauswahl der Basen stehen.
var shopFamilies = map[string]bool{"kt4d": true, "vt_regio": true, "et_regio": true, "dt5": true, "bvg_j": true, "svt_goerlitz": true,
	"wsw_gtw15": true, "wsw_gtw72": true}

// Bisherige IDs der G4-65-Hälften bleiben (Bestandsfahrzeuge, Verschleiß, Grafiken).
var partIDs = map[string]map[string]string{
	"g4_65": {PartHead: "g4_65_a", PartTail: "g4_65_b"},
}

func (f artFamily) refLength() float64 { return 2*f.Head + float64(f.Ref-2)*f.Mid }

// Length: Gesamtlänge bei n Teilen.
func (f artFamily) Length(n int) float64 { return 2*f.Head + float64(n-2)*f.Mid }

func (f artFamily) partID(part string, cab bool) string {
	if id, ok := partIDs[f.ID][part]; ok {
		return id
	}
	id := f.ID + "_" + part
	if cab {
		id += "_fs"
	}
	return id
}

// Composition: Teile eines Fahrzeugs mit n Teilen.
func (f artFamily) Composition(n int, cab bool) []string {
	ids := []string{f.partID(PartHead, false)}
	for range n - 2 {
		ids = append(ids, f.partID(PartMid, false))
	}
	return append(ids, f.partID(PartTail, cab))
}

func (f artFamily) hasCabTail() bool   { return f.Tails != tailNoCab }
func (f artFamily) hasNoCabTail() bool { return f.Tails != tailCab }

// module: ein Teil, Werte anteilig nach Länge.
func (f artFamily) module(part string, cab bool) UnitType {
	length := f.Mid
	if part != PartMid {
		length = f.Head
	}
	share := length / f.refLength()
	u := UnitType{
		ID: f.partID(part, cab), Kind: KindMU, Mode: f.Mode, Traction: f.Traction, Part: part, Coupling: f.ID,
		PowerKW: math.Round(f.PowerKW * share), MassT: math.Round(f.MassT*share*10) / 10, LengthM: length,
		WidthM: f.WidthM, VmaxKmh: f.VmaxKmh, Seats: int(math.Round(float64(f.Seats) * share)),
		Standing: int(math.Round(float64(f.Standing) * share)), Price: int(math.Round(float64(f.Price)*share/100)) * 100,
		Railways: f.Railways, Gauge: f.Gauge, Unlock: f.Unlock, Systems: f.Systems, BatteryKm: f.BatteryKm,
		Signal: f.Signal, Hanging: f.Hanging,
	}
	switch {
	case part == PartHead:
		u.Name, u.CabEnds, u.Image = f.Name+" – Kopfteil", CabFront, f.Image+"_kopf"
	case part == PartMid:
		u.Name, u.CabEnds, u.Image = f.Name+" – Mittelteil", CabNone, f.Image+"_mitte"
	case cab:
		u.Name, u.CabEnds, u.Image = f.Name+" – Endteil mit Führerstand", "", f.Image+"_ende_fs"
		if f.Tails == tailBoth { // Zweirichtungsausführung: Führerstand statt Sitzplätzen
			u.Seats = max(0, u.Seats-cabSeatLoss)
			u.Standing += cabStandingGain
			u.Price = int(math.Round(float64(u.Price)*cabPriceFactor/100)) * 100
			u.MassT += cabExtraMassT
		}
	default:
		u.Name, u.CabEnds, u.Image = f.Name+" – Endteil", CabNone, f.Image+"_ende"
	}
	switch {
	case f.Hauled:
		u.Traction, u.PowerKW = "", 0
		u.Kind = KindCar
		switch {
		case part == PartHead:
			u.Name = f.Name + " – Endwagen (Lokseite)"
		case part == PartMid:
			u.Name = f.Name + " – Mittelwagen"
		default:
			u.Name, u.Kind = f.Name+" – Steuerwagen", KindControl
		}
	case f.PowerEnds:
		mids := float64(f.Ref - 2)
		if part == PartMid {
			u.Name, u.Kind, u.Traction, u.PowerKW = f.Name+" – Mittelwagen", KindCar, "", 0
			u.Seats = int(math.Round(float64(f.Seats) / mids))
			u.Standing = int(math.Round(float64(f.Standing) / mids))
		} else {
			u.Name = f.Name + " – Triebkopf (vorn)"
			if part == PartTail {
				u.Name = f.Name + " – Triebkopf (hinten)"
			}
			u.PowerKW, u.Seats, u.Standing = f.PowerKW/2, 0, 0
		}
	}
	if f.ID == "g4_65" { // bisherige Namen und Grafiken
		u.Name = map[string]string{PartHead: "Gotha G4-65 (vordere Hälfte)", PartTail: "Gotha G4-65 (hintere Hälfte)"}[part]
		u.Image = u.ID
	}
	if en := f.partNameEn(u.Name); en != u.Name {
		u.NameEn = en
	}
	return u
}

// familyUnits: alle Teile aller Familien (für den Katalog).
func familyUnits() []UnitType {
	var out []UnitType
	for _, f := range artFamilies {
		out = append(out, f.module(PartHead, false))
		if slices.ContainsFunc(f.Sections, func(n int) bool { return n > 2 }) {
			out = append(out, f.module(PartMid, false))
		}
		if f.hasNoCabTail() {
			out = append(out, f.module(PartTail, false))
		}
		if f.hasCabTail() {
			out = append(out, f.module(PartTail, true))
		}
	}
	return out
}

// familyPresets: je Familie jede reale Länge in jeder Richtungsausführung. Die Standardausführung
// behält die frühere Vorlagen-ID (so passen Zugnamen und Schnellauswahl weiter).
func familyPresets() []Preset {
	var out []Preset
	for _, f := range artFamilies {
		for _, n := range f.Sections {
			for _, cab := range []bool{false, true} {
				if (cab && !f.hasCabTail()) || (!cab && !f.hasNoCabTail()) {
					continue
				}
				id := fmt.Sprintf("%s_%d%s", f.ID, n, map[bool]string{true: "z", false: "e"}[cab])
				// Zusätze stehen in Klammern – der Zugname (TrainName) lässt sie weg.
				name := withDetail(f.Name, f.detail(n, cab))
				nameEn := withDetail(f.nameEn(), f.detailEn(n, cab))
				def := n == f.Ref && cab == f.DefaultCab
				if def {
					id = f.Legacy
					if f.LegacyPre != "" {
						id = f.LegacyPre
					}
					switch {
					case f.ID == "g4_65":
						name, nameEn = f.LegacyName, f.LegacyName
						if s, ok := legacyNamesEn[f.LegacyName]; ok {
							nameEn = s
						}
					}
				}
				units := f.Composition(n, cab)
				if f.Loco != "" {
					units = append([]string{f.Loco}, units...)
				}
				out = append(out, Preset{ID: id, Name: name, NameEn: nameEn, Mode: f.Mode, Units: units, Shop: def && shopFamilies[f.ID]})
			}
		}
	}
	return out
}

func familyByID(id string) (artFamily, bool) {
	for _, f := range artFamilies {
		if f.ID == id {
			return f, true
		}
	}
	return artFamily{}, false
}

// replacedUnits: entfernte Fahrzeuge und ihr Ersatz im Bestand (leer = entfällt).
var replacedUnits = map[string][]string{
	"schienenbus": {"ferkeltaxi"}, // Einsteigerfahrzeug seit Nov. 2026
	// Standard-Niederflurbahn (entfernt Nov. 2026) → Variobahn, gleiche Länge und Richtung
	"tram":          {"variobahn_kopf", "variobahn_mitte", "variobahn_mitte", "variobahn_mitte", "variobahn_ende_fs"},
	"tram_kopf":     {"variobahn_kopf"},
	"tram_mitte":    {"variobahn_mitte"},
	"tram_ende":     {"variobahn_ende"},
	"tram_ende_fs":  {"variobahn_ende_fs"},
	"tram_beiwagen": nil,
}

// ExpandLegacy ersetzt frühere Einzel-Einheiten (z. B. "tina") durch die Teile der
// Standardausführung. Alles andere bleibt, wie es ist.
func ExpandLegacy(ids []string) []string {
	var out []string
	changed := false
	for _, id := range ids {
		if _, ok := UnitByID(id); !ok {
			if repl, ok := replacedUnits[id]; ok {
				out = append(out, repl...)
				changed = true
				continue
			}
			for _, f := range artFamilies {
				if f.Legacy == id && f.ID != "g4_65" {
					out = append(out, f.Composition(f.Ref, f.DefaultCab)...)
					changed = true
					goto next
				}
			}
		}
		out = append(out, id)
	next:
	}
	if !changed {
		return ids
	}
	return out
}

// vehicleSpans teilt einen Zug in Fahrzeuge: Ein Gelenkfahrzeug beginnt mit seinem Kopfteil,
// Mittel- und Endteile gehören zum Fahrzeug davor. [i, j) je Fahrzeug.
func vehicleSpans(units []UnitType) [][2]int {
	var out [][2]int
	for i, u := range units {
		if i > 0 && (u.Part == PartMid || u.Part == PartTail) {
			out[len(out)-1][1] = i + 1
			continue
		}
		out = append(out, [2]int{i, i + 1})
	}
	return out
}

// checkArticulated: Jedes Gelenkfahrzeug ist Kopfteil + Mittelteile + Endteil in einer realen
// Länge; höchstens MaxVeh Fahrzeuge der Familie.
func checkArticulated(f artFamily, units []UnitType) error {
	vehicles := 0
	for _, s := range vehicleSpans(units) {
		part := units[s[0]:s[1]]
		if part[0].Part == "" {
			continue // z. B. Beiwagen der Familie – zählen die übrigen Regeln
		}
		vehicles++
		n := len(part)
		ok := n >= 2 && part[0].Part == PartHead && part[n-1].Part == PartTail && slices.Contains(f.Sections, n)
		for i := 1; ok && i < n-1; i++ {
			ok = part[i].Part == PartMid
		}
		if !ok {
			return msg.New("err.sections", "name", f.Name, "sections", sectionsMsg(f))
		}
	}
	if f.MaxVeh > 0 && vehicles > f.MaxVeh {
		if f.MaxVeh == 1 {
			return msg.New("err.singleOnly", "name", f.Name)
		}
		return msg.New("err.maxVeh", "n", f.MaxVeh, "name", f.Name)
	}
	return nil
}

// sectionsMsg: die erlaubten Teilzahlen („3, 4 oder 5“) als Meldung.
func sectionsMsg(f artFamily) *msg.Msg {
	n := len(f.Sections)
	if n == 1 {
		return msg.New("fmt.plain", "text", fmt.Sprint(f.Sections[0]))
	}
	list := make([]string, n-1)
	for i, s := range f.Sections[:n-1] {
		list[i] = fmt.Sprint(s)
	}
	return msg.New("fmt.or", "list", strings.Join(list, ", "), "last", fmt.Sprint(f.Sections[n-1]))
}

func sectionsText(f artFamily) string {
	s := ""
	for i, n := range f.Sections {
		switch {
		case i == 0:
		case i == len(f.Sections)-1:
			s += " oder "
		default:
			s += ", "
		}
		s += fmt.Sprint(n)
	}
	return s + "-teilig"
}

// vehicleName: kurzer Name eines Fahrzeugs im Zug – Gelenkfahrzeuge mit Teilzahl und Richtung.
func vehicleName(part []UnitType, lang string) string {
	u := part[0]
	if u.Part == "" {
		return u.NameIn(lang)
	}
	f, ok := familyByID(u.Coupling)
	if !ok {
		return u.NameIn(lang)
	}
	cab := part[len(part)-1].CabEnds == ""
	if lang == "en" {
		return withDetail(f.nameEn(), f.detailEn(len(part), cab))
	}
	return withDetail(f.Name, f.detail(len(part), cab))
}

// extraPresets: Mehrfachtraktionen aus Gelenkfahrzeugen.
func extraPresets() []Preset {
	kt4d, _ := familyByID("kt4d")
	return []Preset{
		{ID: "kt4d_doppel", Name: "Tatra KT4D in Doppeltraktion", Mode: ModeTram,
			Units: slices.Concat(kt4d.Composition(2, false), kt4d.Composition(2, false))},
	}
}

// vehicleList zählt die Fahrzeuge eines Zuges auf, gleiche hintereinander zusammengefasst
// („E-Lok (Fernverkehr) + 8× Reisezugwagen“, „2× Tatra KT4D 2-teilig“). short: Namen ohne
// Klammerzusatz.
func vehicleList(units []UnitType, short bool, lang string) string {
	var names []string
	for _, s := range vehicleSpans(units) {
		name := vehicleName(units[s[0]:s[1]], lang)
		if short {
			name = stripParens(name)
		}
		names = append(names, name)
	}
	var parts []string
	for i := 0; i < len(names); {
		j := i
		for j < len(names) && names[j] == names[i] {
			j++
		}
		if j-i > 1 {
			parts = append(parts, fmt.Sprintf("%d× %s", j-i, names[i]))
		} else {
			parts = append(parts, names[i])
		}
		i = j
	}
	return strings.Join(parts, " + ")
}

func stripParens(s string) string {
	if i := strings.Index(s, " ("); i > 0 {
		return s[:i]
	}
	return s
}

// detail: Zusatz zur Ausführung, z. B. „5-teilig, Zweirichtung“ (Richtung nur, wo wählbar).
func (f artFamily) detail(n int, cab bool) string {
	s := fmt.Sprintf("%d-teilig", n)
	if f.Tails == tailBoth {
		if cab {
			s += ", Zweirichtung"
		} else {
			s += ", Einrichtung"
		}
	}
	return s
}

// withDetail hängt einen Zusatz in Klammern an – steht schon einer da („Talent 2 (BR 442)“),
// kommt er mit hinein: „Talent 2 (BR 442, 5-teilig)“.
func withDetail(name, detail string) string {
	if strings.HasSuffix(name, ")") {
		return name[:len(name)-1] + ", " + detail + ")"
	}
	return name + " (" + detail + ")"
}

// expressPresets: Doppeltraktionen der Schnellzüge.
func expressPresets() []Preset {
	ice4, _ := familyByID("ice4")
	tgv, _ := familyByID("tgvm")
	return []Preset{
		{ID: "ice4_7_doppel", Name: "Siemens ICE 4 (BR 412, 2× 7-teilig)", Mode: ModeRail,
			Units: slices.Concat(ice4.Composition(7, true), ice4.Composition(7, true))},
		{ID: "tgvm_doppel", Name: "Alstom TGV M (Duplex, Doppeltraktion)", Mode: ModeRail,
			Units: slices.Concat(tgv.Composition(9, true), tgv.Composition(9, true))},
	}
}
