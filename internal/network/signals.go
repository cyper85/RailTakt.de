package network

import "strings"

// Zugsicherung je Gleis (OSM railway:etcs, railway:lzb, railway:pzb).
//
// In Deutschland reicht PZB bis 160 km/h; schneller geht es nur mit Führerraumsignalisierung (LZB oder
// ETCS). Einige Neubaustrecken haben nur ETCS (keine Signale, kein PZB/LZB): VDE 8.1 Nürnberg–Erfurt,
// VDE 8.2 Erfurt–Leipzig/Halle, Wendlingen–Ulm – dort fährt nur ein Zug mit ETCS.

const (
	SigPZB uint8 = 1 << iota
	SigLZB
	SigETCS
)

// PZBMaxKmh: Höchstgeschwindigkeit ohne Führerraumsignalisierung.
const PZBMaxKmh = 160.0

// ProtectionFromTags: Zugsicherung eines OSM-Ways, normiert ("etcs;lzb;pzb", nur die vorhandenen).
func ProtectionFromTags(t map[string]string) string {
	var out []string
	if v := t["railway:etcs"]; v != "" && v != "no" {
		out = append(out, "etcs")
	}
	if t["railway:lzb"] == "yes" {
		out = append(out, "lzb")
	}
	if t["railway:pzb"] == "yes" {
		out = append(out, "pzb")
	}
	return strings.Join(out, ";")
}

// ParseSignals liest die gespeicherte Angabe (siehe ProtectionFromTags).
func ParseSignals(s string) uint8 {
	var sig uint8
	for _, x := range strings.Split(s, ";") {
		switch x {
		case "etcs":
			sig |= SigETCS
		case "lzb":
			sig |= SigLZB
		case "pzb":
			sig |= SigPZB
		}
	}
	return sig
}

// SignalSet: Zugsicherung des Gleises fürs Spiel. Fehlt bei einem Gleis über 160 km/h jede Angabe zu
// LZB und ETCS (ältere Importe, Lücken in OSM), zählt es als LZB-Strecke – so wird kein Zug langsamer,
// nur weil ein Tag fehlt.
func (p *Path) SignalSet() uint8 {
	s := p.Signals
	if p.Maxspeed > PZBMaxKmh && s&(SigLZB|SigETCS) == 0 {
		s |= SigLZB
	}
	return s
}

// ETCSOnly: Nur mit ETCS befahrbar – ETCS getaggt, weder LZB noch PZB, schneller als 160 km/h
// (Rampen und Bahnhofsgleise ohne PZB-Angabe zählen so nicht mit).
func (p *Path) ETCSOnly() bool {
	return p.Railway == "rail" && p.Signals&SigETCS != 0 && p.Signals&(SigLZB|SigPZB) == 0 && p.Maxspeed > PZBMaxKmh
}
