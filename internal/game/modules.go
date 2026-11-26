package game

import (
	"fmt"
	"math"
	"slices"
	"strings"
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
}

var artFamilies = []artFamily{
	{ID: "tram", Name: "Niederflur-Straßenbahn", Mode: ModeTram, Traction: "electric", Railways: tramways, Unlock: UnlockElectric,
		Sections: []int{3, 5}, Head: 11, Mid: 8, Tails: tailBoth, DefaultCab: true, Ref: 3,
		Seats: 60, Standing: 120, MassT: 40, PowerKW: 400, Price: 30000, VmaxKmh: 70, WidthM: 2.3, MaxVeh: 2,
		Image: "m_tram", Legacy: "tram", LegacyName: "Straßenbahn"},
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
	// Alstom (Bombardier) Flexity Classic: Dresden NGT D8DD 3-teilig 30 m, NGT D12DD 5-teilig 45 m
	{ID: "flexity", Name: "Alstom Flexity Classic", Mode: ModeTram, Traction: "electric", Railways: tramways, Unlock: UnlockElectric,
		Sections: []int{3, 5}, Head: 11.26, Mid: 7.525, Tails: tailBoth, Ref: 5,
		Seats: 107, Standing: 153, MassT: 57, PowerKW: 540, Price: 62000, VmaxKmh: 70, WidthM: 2.3, MaxVeh: 1,
		Image: "m_flexity", Legacy: "flexity", LegacyName: "Alstom Flexity Classic"},
	// Dieseltriebwagen: zwei Wagenteile auf Jakobs-Drehgestell (wie LINT 41, 41,8 m)
	{ID: "vt_regio", Name: "Dieseltriebwagen", Mode: ModeRail, Traction: "diesel", Railways: railways, Gauge: "1435",
		Sections: []int{2}, Head: 20.9, Tails: tailCab, DefaultCab: true, Ref: 2,
		Seats: 120, Standing: 80, MassT: 70, PowerKW: 800, Price: 35000, VmaxKmh: 120, WidthM: 2.9, MaxVeh: 3,
		Image: "m_vt_regio", Legacy: "vt_regio", LegacyPre: "rb_vt", LegacyName: "Regionalbahn (Dieseltriebwagen)"},
	// Elektrotriebzug: 3- bis 6-teilig (wie FLIRT: 58,6 / 74,7 / 90,8 / 106,9 m)
	{ID: "et_regio", Name: "Elektrotriebzug", Mode: ModeRail, Traction: "electric", Railways: railways, Gauge: "1435", Unlock: UnlockElectric,
		Sections: []int{3, 4, 5, 6}, Head: 21.25, Mid: 16.1, Tails: tailCab, DefaultCab: true, Ref: 4,
		Seats: 200, Standing: 150, MassT: 120, PowerKW: 2600, Price: 70000, VmaxKmh: 160, WidthM: 2.9, MaxVeh: 2,
		Image: "m_et_regio", Legacy: "et_regio", LegacyPre: "rb_et", LegacyName: "Regionalbahn (Elektrotriebzug)"},
}

// Standardausführungen, die direkt in der Kaufauswahl der Basen stehen.
var shopFamilies = map[string]bool{"kt4d": true, "vt_regio": true, "et_regio": true}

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
		Railways: f.Railways, Gauge: f.Gauge, Unlock: f.Unlock,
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
	if f.ID == "g4_65" { // bisherige Namen und Grafiken
		u.Name = map[string]string{PartHead: "Gotha G4-65 (vordere Hälfte)", PartTail: "Gotha G4-65 (hintere Hälfte)"}[part]
		u.Image = u.ID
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
				name := fmt.Sprintf("%s (%d-teilig)", f.Name, n)
				if f.Tails == tailBoth {
					dir := "Einrichtung"
					if cab {
						dir = "Zweirichtung"
					}
					name = fmt.Sprintf("%s (%d-teilig, %s)", f.Name, n, dir)
				}
				def := n == f.Ref && cab == f.DefaultCab
				if def {
					id = f.Legacy
					if f.LegacyPre != "" {
						id = f.LegacyPre
					}
					switch {
					case f.ID == "g4_65":
						name = f.LegacyName
					case f.Mode == ModeRail:
						name = fmt.Sprintf("Regionalbahn (%s, %d-teilig)", f.Name, n)
					}
				}
				out = append(out, Preset{ID: id, Name: name, Mode: f.Mode, Units: f.Composition(n, cab), Shop: def && shopFamilies[f.ID]})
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

// ExpandLegacy ersetzt frühere Einzel-Einheiten (z. B. "tina") durch die Teile der
// Standardausführung. Alles andere bleibt, wie es ist.
func ExpandLegacy(ids []string) []string {
	var out []string
	changed := false
	for _, id := range ids {
		if _, ok := UnitByID(id); !ok {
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
			return fmt.Errorf("%s gibt es nur %s – Kopfteil vorn, dann Mittelteile, hinten ein Endteil", f.Name, sectionsText(f))
		}
	}
	if f.MaxVeh > 0 && vehicles > f.MaxVeh {
		if f.MaxVeh == 1 {
			return fmt.Errorf("%s fährt nur einzeln (keine Mehrfachtraktion)", f.Name)
		}
		return fmt.Errorf("höchstens %d× %s in einem Zug", f.MaxVeh, f.Name)
	}
	return nil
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
func vehicleName(part []UnitType) string {
	u := part[0]
	if u.Part == "" {
		return u.Name
	}
	f, ok := familyByID(u.Coupling)
	if !ok {
		return u.Name
	}
	name := fmt.Sprintf("%s %d-teilig", f.Name, len(part))
	if f.Tails == tailBoth {
		if part[len(part)-1].CabEnds == "" {
			name += " (Zweirichtung)"
		} else {
			name += " (Einrichtung)"
		}
	}
	return name
}

// extraPresets: Mehrfachtraktionen und Züge mit Beiwagen aus Gelenkfahrzeugen.
func extraPresets() []Preset {
	kt4d, _ := familyByID("kt4d")
	tram, _ := familyByID("tram")
	return []Preset{
		{ID: "kt4d_doppel", Name: "Tatra KT4D in Doppeltraktion", Mode: ModeTram,
			Units: slices.Concat(kt4d.Composition(2, false), kt4d.Composition(2, false))},
		{ID: "tram_beiwagen", Name: "Straßenbahn mit Beiwagen", Mode: ModeTram,
			Units: append(tram.Composition(3, true), "tram_beiwagen")},
	}
}

// vehicleList zählt die Fahrzeuge eines Zuges auf, gleiche hintereinander zusammengefasst
// („E-Lok (Fernverkehr) + 8× Reisezugwagen“, „2× Tatra KT4D 2-teilig“). short: Namen ohne
// Klammerzusatz.
func vehicleList(units []UnitType, short bool) string {
	var names []string
	for _, s := range vehicleSpans(units) {
		name := vehicleName(units[s[0]:s[1]])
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
