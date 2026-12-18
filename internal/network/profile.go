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

// FitsProfile: Passt ein Zug dieser Breite (Meter) auf das Gleis? Ohne Profil oder Breite: ja.
func (p *Path) FitsProfile(widthM float64) bool {
	w, ok := ProfileWidth[p.Profile]
	return !ok || widthM <= 0 || widthM <= w+0.005
}
