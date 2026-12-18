package game

import (
	"regexp"
	"testing"
)

// Deutsche Wortteile, die in einem englischen Katalognamen nicht stehen dürfen (Eigennamen wie
// „Bäderbahn Molli“, „Donnerbüchse“, „Zugspitzbahn“ ausgenommen).
var germanInName = regexp.MustCompile(`(?i)wagen\b|lok\b|teil|\bmit\b|\bund\b|zug\b|richtung|traktion|spur|historisch|einsteiger|beiwagen|großraum|mehrsystem|zweikraft|doppelstock|kesselwagen|steuer|fernverkehr|güter|akku|stadtbahn|profil\b|schweiz|kanada|großbritannien|nordamerika|baureihe|„`)

// Jeder Fahrzeug- und Vorlagenname muss auf Englisch ohne deutsche Wörter auskommen: fehlt die
// Übersetzung in names_en.go, fällt der Test auf.
func TestEnglishCatalogNames(t *testing.T) {
	for _, u := range UnitTypes {
		if n := u.NameIn("en"); germanInName.MatchString(n) {
			t.Errorf("Fahrzeug %s: englischer Name %q", u.ID, n)
		}
	}
	for _, p := range Presets {
		if n := p.NameIn("en"); germanInName.MatchString(n) {
			t.Errorf("Vorlage %s: englischer Name %q", p.ID, n)
		}
	}
	if n := TrainName([]string{"reisezugwagen", "reisezugwagen"}, "en"); n != "2× Passenger coach" {
		t.Errorf("TrainName en = %q", n)
	}
}
