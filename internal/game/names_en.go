package game

import (
	"strconv"
	"strings"
)

// Englische Katalognamen (Mehrsprachigkeit, docs/spielkonzept.md 11f). Typ- und Markennamen
// bleiben, übersetzt werden die beschreibenden Teile. Fehlt ein Eintrag, gilt der deutsche Name
// auch auf Englisch (reine Typnamen wie „Siemens Vectron AC (BR 193)“).

var unitNamesEn = map[string]string{
	"e_lok_regio":               "Electric loco (regional)",
	"taurus_ms":                 "Siemens Taurus 3 (ÖBB/ČD 1216, multi-system)",
	"vectron_ms":                "Siemens Vectron MS (multi-system)",
	"e_lok_fern":                "Electric loco (long-distance)",
	"e_lok_gueter":              "Electric loco (freight)",
	"diesellok":                 "Diesel loco",
	"traxx_p160de":              "Bombardier TRAXX P160 DE (diesel loco)",
	"vectron_dm":                "Siemens Vectron Dual Mode (bi-mode loco)",
	"dampflok":                  "Steam loco with tender",
	"dosto":                     "Double-deck coach",
	"dosto_steuer":              "Double-deck driving trailer",
	"dosto_200":                 "Double-deck coach (200 km/h)",
	"dosto_steuer_etcs":         "Double-deck driving trailer (ETCS, 200 km/h)",
	"twindexx_mittel":           "Bombardier Twindexx Vario – intermediate car",
	"twindexx_steuer":           "Bombardier Twindexx Vario – driving trailer",
	"rj_wagen":                  "ÖBB Railjet – coach",
	"rj_steuer":                 "ÖBB Railjet – driving trailer",
	"reisezugwagen":             "Passenger coach",
	"cpr_selkirk":               "Canadian Pacific T1 “Selkirk” (2-10-4, Canada)",
	"heavyweight_coach":         "Heavyweight coach (North America, c. 1925)",
	"sbb_krokodil":              "SBB Ce 6/8 II “Crocodile” (Switzerland)",
	"sbb_leichtstahl":           "SBB lightweight steel coach C4ü (Switzerland)",
	"lner_a3":                   "LNER A3 “Flying Scotsman” (Great Britain)",
	"gresley_teak":              "LNER teak coach (Gresley Corridor Third)",
	"containerwagen":            "Container flat wagon",
	"kesselwagen":               "Tank wagon",
	"schuettgutwagen":           "Bulk wagon",
	"silowagen":                 "Silo wagon",
	"rungenwagen":               "Stake wagon",
	"schiebewandwagen":          "Sliding-wall wagon",
	"autowagen":                 "Car transporter wagon",
	"br479":                     "DR class 479.2 (Oberweißbach flat section)",
	"t57":                       "Gotha T57 (two-axle car)",
	"wsw_gtw15":                 "Wuppertal Suspension Railway Generation 15",
	"wsw_gtw72":                 "Wuppertal Suspension Railway GTW 72",
	"wsw_kaiserwagen":           "Kaiserwagen (cars 5 + 22)",
	"hbahn_dortmund":            "H-Bahn Dortmund (cabin)",
	"skytrain_dus":              "SkyTrain Düsseldorf (2 cabins)",
	"dvb_schwebebahn":           "Dresden Suspension Railway (cable-hauled)",
	"b57":                       "Gotha B57 (trailer)",
	"t4_62":                     "Gotha T4-62 (large-capacity car)",
	"b4_62":                     "Gotha B4-62 (large-capacity trailer)",
	"b4d":                       "Tatra B4D (trailer)",
	"b6a2":                      "Tatra B6A2 (trailer)",
	"schmalspur_dampf":          "Narrow-gauge steam loco",
	"br99_73":                   "DR class 99.73–76 (Saxon standard loco)",
	"br99_77":                   "DR class 99.77–79 (new-build loco)",
	"br99_23":                   "DR class 99.23–24 (Brocken loco)",
	"iv_k":                      "Saxon IV K (DR 99.51–60)",
	"br99_32":                   "DR class 99.32 (Bäderbahn Molli, 900 mm)",
	"schmalspur_vt":             "HSB 187 011/013 “Fischstäbchen”",
	"hsb_187_016":               "HSB 187 016–019 (Halberstadt new-build railcar)",
	"wendelstein_lok_1912":      "Wendelsteinbahn loco 1–3 (Esslingen/BBC, 1912)",
	"wendelstein_vorstell_1912": "Wendelsteinbahn leading coach (MAN, 1912)",
	"wendelstein_hge22":         "Stadler HGe 2/2 (Wendelsteinbahn no. 5, 2022)",
	"wendelstein_wagen":         "Wendelsteinbahn coach (modernised)",
	"wendelstein_steuer":        "Wendelsteinbahn leading coach with driving cab (remote-controlled)",
	"bzb_lok_1929":              "Bayerische Zugspitzbahn rack loco 11–18 (AEG, 1929)",
	"bzb_wagen_1929":            "Bayerische Zugspitzbahn coach (1929)",
	"bzb_vorstell_1929":         "Bayerische Zugspitzbahn leading coach with brakeman's platform (1929)",
	"bzb_stadler_2006":          "Stadler twin railcar (Bayerische Zugspitzbahn, 2006)",
	"schmalspur_wagen":          "Narrow-gauge coach (open platforms)",
	"schmalspur_packwagen":      "Narrow-gauge luggage van with brake cabin",
	"hsb_199_8":                 "HSB 199 861–872 (“Harzkamel”)",
	"schmalspur_gwagen":         "Narrow-gauge covered goods wagon",
	"schmalspur_owagen":         "Narrow-gauge open goods wagon",
	"schmalspur_rungenwagen":    "Narrow-gauge stake wagon",
	"schmalspur_kesselwagen":    "Narrow-gauge tank wagon",
}

var presetNamesEn = map[string]string{
	"ferkeltaxi":           "Ferkeltaxi (DR VT 2.09, beginner)",
	"ferkeltaxi_doppel":    "Ferkeltaxi in multiple",
	"re_traxx":             "Regional Express diesel (TRAXX P160 DE, push-pull)",
	"re_vectron_etcs":      "Regional Express Vectron with double-deck coaches (ETCS push-pull, 200 km/h)",
	"re_twindexx":          "Regional Express Twindexx Vario (push-pull)",
	"rs1_doppel":           "Regio-Shuttle RS1 in multiple",
	"railjet_cd":           "ČD Railjet (multi-system, incl. 3 kV)",
	"ic_vectron_dm":        "Intercity with Vectron Dual Mode",
	"gueter_container":     "Container train",
	"gueter_diesel":        "Freight train (diesel)",
	"br479":                "DR class 479.2 (Oberweißbach flat section)",
	"br479_doppel":         "DR class 479.2 in multiple (two cars)",
	"dampf_sonderzug":      "Steam special with Donnerbüchse coaches",
	"selkirk_zug":          "Canadian Pacific “Selkirk” with heavyweight coaches (Canada)",
	"krokodil_zug":         "SBB “Crocodile” with lightweight steel coaches (Switzerland)",
	"flying_scotsman":      "Flying Scotsman (LNER A3) with teak coaches (Great Britain)",
	"t57":                  "Gotha T57 (beginner)",
	"t57_b57":              "Gotha T57 with trailer",
	"t57_zug":              "Gotha T57 + 2 B57 + T57 (reversible)",
	"wsw_gtw15":            "Wuppertal Suspension Railway Generation 15",
	"wsw_gtw72":            "Wuppertal Suspension Railway GTW 72",
	"wsw_kaiserwagen":      "Kaiserwagen (cars 5 + 22)",
	"hbahn_dortmund":       "H-Bahn Dortmund (cabin)",
	"skytrain_dus":         "SkyTrain Düsseldorf (2 cabins)",
	"dvb_schwebebahn":      "Dresden Suspension Railway (cable-hauled)",
	"t4_62":                "Gotha T4-62 with trailer",
	"t4d_zug":              "Tatra T4D + T4D + B4D (long train)",
	"schmalspur_dampf":     "Narrow-gauge steam train",
	"schmalspur_vt":        "HSB “Fischstäbchen” (beginner, metre gauge)",
	"hsb_187_016":          "HSB new-build railcar 187 016–019 (metre gauge)",
	"brockenzug":           "Brocken train (99.23–24, metre gauge)",
	"sachsen_dampfzug":     "Saxon steam train (99.73–76, 750 mm)",
	"iv_k_zug":             "Saxon IV K with passenger train (750 mm)",
	"schmalspur_gueterzug": "Narrow-gauge freight train (Harzkamel, metre gauge)",
	"ruegen_zug":           "99 4011 with passenger train (750 mm)",
	"wendelstein_1912":     "Wendelsteinbahn 1912 (loco 1–3 with leading coach, historic)",
	"wendelstein_hge22":    "Wendelsteinbahn HGe 2/2 with two coaches (2022)",
	"bzb_1929":             "Zugspitzbahn 1929 (AEG rack loco with two coaches, historic)",
	"bzb_stadler_2006":     "Zugspitzbahn Stadler twin railcar (2006)",
	// Mehrfachtraktionen aus Gelenkfahrzeugen
	"kt4d_doppel":   "Tatra KT4D in multiple",
	"ice4_7_doppel": "Siemens ICE 4 (BR 412, 2× 7-section)",
	"tgvm_doppel":   "Alstom TGV M (Duplex, double unit)",
}

// familyNamesEn: Gelenkfahrzeug-Familien mit deutschem Namensteil.
var familyNamesEn = map[string]string{
	"citadis_akku": "Alstom Citadis (battery)",
	"ddemu2":       "CRRC DDEMU2 (WESTbahn “Panda”)",
	"gt8_2s":       "Karlsruhe dual-system car GT8-100D/2S-M",
	"bvg_j":        "U-Bahn Berlin J (large profile)",
	"bvg_jk":       "U-Bahn Berlin JK (small profile)",
}

// legacyNamesEn: Namen der Standardvorlagen (LegacyName) mit deutschem Namensteil.
var legacyNamesEn = map[string]string{
	"Gotha G4-65 (Gelenkwagen)":              "Gotha G4-65 (articulated car)",
	"Alstom Citadis (Akku)":                  "Alstom Citadis (battery)",
	"Siemens Combino Duo (Stadtbahn)":        "Siemens Combino Duo (tram-train)",
	"Stadler Citylink (Stadtbahn)":           "Stadler Citylink (tram-train)",
	"Karlsruher Zweisystemwagen (Stadtbahn)": "Karlsruhe dual-system car (tram-train)",
	"U-Bahn Berlin J (Großprofil)":           "U-Bahn Berlin J (large profile)",
	"U-Bahn Berlin JK (Kleinprofil)":         "U-Bahn Berlin JK (small profile)",
}

// partSuffixEn: Zusätze der Teile eines Gelenkfahrzeugs (artFamily.module).
var partSuffixEn = map[string]string{
	" – Kopfteil":                  " – front section",
	" – Mittelteil":                " – middle section",
	" – Endteil mit Führerstand":   " – end section with cab",
	" – Endteil":                   " – end section",
	" – Endwagen (Lokseite)":       " – end car (loco end)",
	" – Mittelwagen":               " – intermediate car",
	" – Steuerwagen":               " – driving trailer",
	" – Triebkopf (vorn)":          " – power car (front)",
	" – Triebkopf (hinten)":        " – power car (rear)",
	"Gotha G4-65 (vordere Hälfte)": "Gotha G4-65 (front half)",
	"Gotha G4-65 (hintere Hälfte)": "Gotha G4-65 (rear half)",
}

func (f artFamily) nameEn() string {
	if s, ok := familyNamesEn[f.ID]; ok {
		return s
	}
	return f.Name
}

// partNameEn: englischer Name eines Teils aus seinem deutschen Namen.
func (f artFamily) partNameEn(name string) string {
	if s, ok := partSuffixEn[name]; ok { // ganzer Name (G4-65)
		return s
	}
	if s, ok := partSuffixEn[strings.TrimPrefix(name, f.Name)]; ok {
		return f.nameEn() + s
	}
	return name
}

// detailEn: englischer Ausführungszusatz, z. B. „5-section, bidirectional“.
func (f artFamily) detailEn(n int, cab bool) string {
	s := strconv.Itoa(n) + "-section"
	if f.Tails == tailBoth {
		if cab {
			s += ", bidirectional"
		} else {
			s += ", unidirectional"
		}
	}
	return s
}

// NameIn: Name in der Spielersprache (leer oder unbekannt = Deutsch).
func (u UnitType) NameIn(lang string) string {
	if lang == "en" && u.NameEn != "" {
		return u.NameEn
	}
	return u.Name
}

// NameIn: Name der Vorlage in der Spielersprache.
func (p Preset) NameIn(lang string) string {
	if lang == "en" && p.NameEn != "" {
		return p.NameEn
	}
	return p.Name
}

func init() {
	for i := range UnitTypes {
		if s, ok := unitNamesEn[UnitTypes[i].ID]; ok && UnitTypes[i].Part == "" {
			UnitTypes[i].NameEn = s
		}
	}
	for i := range Presets {
		if s, ok := presetNamesEn[Presets[i].ID]; ok {
			Presets[i].NameEn = s
		}
	}
}
