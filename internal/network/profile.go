package network

// Lichtraumprofil der U-Bahn-Netze: Wie breit darf ein Zug sein? Die Netze sind unterschiedlich breit
// gebaut (Berlin Kleinprofil 2,30 m, Großprofil 2,65 m, Hamburg 2,60 m, München und Nürnberg 2,90 m).
// Ein Zug passt, wenn er höchstens so breit ist wie das Profil – wie bei der Spurweite entscheiden die
// OSM-Daten: loading_gauge am Gleis, sonst der Betreiber (operator), sonst das Profil des übrigen
// zusammenhängenden U-Bahn-Netzes (topology). Gleise ohne Profil schränken nicht ein.

import (
	"strings"
	"trainsimulator/internal/msg"
)

// ProfileWidth: zulässige Fahrzeugbreite je Profil (Meter).
var ProfileWidth = map[string]float64{
	"Kleinprofil": 2.30,
	"Großprofil":  2.65,
	"Hamburg":     2.60,
	"München":     2.90, // auch Nürnberg (dieselben Fahrzeugmaße)
}

// ProfileMsg: Profil als Meldung für Spieler (Schlüssel profile.*).
func ProfileMsg(profile string) *msg.Msg { return msg.New("profile." + profile) }

// ProfileNames: Anzeige (Protokolle und Werkzeuge; Spieler sehen ProfileMsg).
var ProfileNames = map[string]string{
	"Kleinprofil": "Kleinprofil (Berlin)",
	"Großprofil":  "Großprofil (Berlin)",
	"Hamburg":     "Profil Hamburg",
	"München":     "Profil München/Nürnberg",
}

// ProfileFromTags: Profil eines U-Bahn-Gleises aus loading_gauge oder dem Betreiber ("" = unbekannt).
func ProfileFromTags(loadingGauge, operator string) string {
	switch strings.ToLower(strings.TrimSpace(loadingGauge)) {
	case "kleinprofil":
		return "Kleinprofil"
	case "großprofil", "grossprofil":
		return "Großprofil"
	}
	op := strings.ToLower(operator)
	switch {
	case strings.Contains(op, "hochbahn"):
		return "Hamburg"
	case op == "mvg" || strings.Contains(op, "münchner verkehrs") || strings.Contains(op, "vag") && strings.Contains(op, "nürnberg"):
		return "München"
	}
	return ""
}

// Systeme der Schwebebahnen (hängende Einschienenbahnen, Path.Profile bei railway=monorail). Ihre
// Fahrzeuge passen nur auf ihr eigenes System – Fahrbahn, Fahrwerk und Stromzuführung sind jeweils
// eigene Bauarten:
//   - Wuppertal: System Eugen Langen, Stromschiene 750 V Gleichstrom. Erkannt nur am Strom
//     (electrified=rail, voltage=750, frequency=0) – so fährt die Wuppertaler Schwebebahn nur auf einer
//     hängenden Einschienenbahn mit 750 V Gleichstrom.
//   - H-Bahn: Siemens-Kabinenbahn (SIPEM) in Dortmund und Düsseldorf (SkyTrain), Fahrwerk im Hohlträger.
//     In OSM ohne Spannung – erkannt am Namen oder Betreiber.
//   - Dresden: Bergschwebebahn Loschwitz (System Langen, Seilzug) – erkannt am Betreiber.
//
// Gleise ohne eigene Angaben übernehmen das System ihres zusammenhängenden Netzes (topology).
const (
	HangWuppertal = "Wuppertal"
	HangHBahn     = "H-Bahn"
	HangDresden   = "Dresden"
)

// HangingSystemFromTags: System einer Schwebebahn aus den OSM-Tags ("" = nicht erkennbar).
func HangingSystemFromTags(t map[string]string) string {
	volt750 := false
	for _, v := range strings.Split(t["voltage"], ";") {
		volt750 = volt750 || strings.TrimSpace(v) == "750"
	}
	if strings.Contains(t["electrified"], "rail") && volt750 && strings.TrimSpace(t["frequency"]) == "0" {
		return HangWuppertal
	}
	name := strings.ToLower(t["name"] + " " + t["operator"])
	switch {
	case strings.Contains(name, "h-bahn") || strings.Contains(name, "skytrain"):
		return HangHBahn
	case strings.Contains(name, "dresdner verkehrsbetriebe"):
		return HangDresden
	}
	return ""
}

// HangingMsg: Schwebebahn-System als Meldung für Spieler (Schlüssel hang.*).
func HangingMsg(system string) *msg.Msg { return msg.New("hang." + system) }

// FitsHanging: Passt ein Fahrzeug für dieses Schwebebahn-System auf das Gleis? Nur auf Schwebebahnen
// mit genau diesem System – ein unbekanntes System lässt hier (anders als beim U-Bahn-Profil) nichts zu.
func (p *Path) FitsHanging(system string) bool {
	return p.Railway != "monorail" || (system != "" && p.Profile == system)
}

// FitsProfile: Passt ein Zug dieser Breite (Meter) auf das Gleis? Ohne Profil oder Breite: ja.
func (p *Path) FitsProfile(widthM float64) bool {
	if p.Railway == "monorail" {
		return true // Schwebebahn: System statt Profil (FitsHanging)
	}
	w, ok := ProfileWidth[p.Profile]
	return !ok || widthM <= 0 || widthM <= w+0.005
}
