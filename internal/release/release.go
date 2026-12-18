// Package release: Spielversion und Neuigkeiten (Release Notes).
//
// Versionen zählen nach Datum: JJJJ.MM.N – N-te Auslieferung im Monat (2026.12.1, 2026.12.2 …).
// Jede Auslieferung mit Änderungen, die Spieler bemerken, bekommt einen Eintrag in notes.go –
// in Spielersprache, nicht als Commit-Text, auf Deutsch und Englisch (TitleEn, drittes Feld je Punkt).
// Rein technische Änderungen brauchen keinen.
//
// Am Spieler steht, welche Version er zuletzt gesehen hat (game.player.seen_release); beim nächsten
// Besuch zeigt das Spiel ihm die Einträge seitdem.
package release

import "slices"

// Arten eines Punkts.
const (
	New     = "neu"
	Changed = "geändert"
	Fixed   = "behoben"
)

type Item struct {
	Kind string `json:"kind"` // New, Changed, Fixed
	Text string `json:"text"`
	En   string `json:"text_en"` // englische Fassung (KI-übersetzt)
}

type Note struct {
	Version string `json:"version"`
	Date    string `json:"date"` // JJJJ-MM-TT
	Title   string `json:"title"`
	TitleEn string `json:"title_en"`
	Items   []Item `json:"items"`
}

// Current: die aktuelle Spielversion (neuester Eintrag).
func Current() string { return Notes[0].Version }

// Since: Einträge nach der Version seen, neueste zuerst. Unbekannte oder leere Version: alle.
func Since(seen string) []Note {
	i := slices.IndexFunc(Notes, func(n Note) bool { return n.Version == seen })
	if i < 0 {
		return Notes
	}
	return Notes[:i]
}
