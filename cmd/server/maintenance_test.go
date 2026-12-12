package main

import (
	"math"
	"testing"

	"trainsimulator/internal/store"
)

func TestNextTaktDeparture(t *testing.T) {
	// Halbstundentakt, Betrieb 5–23 Uhr an allen Tagen
	s := &store.Schedule{IntervalMin: 30, HourFrom: 5, HourTo: 23, Days: 0x7f}
	at := func(h, m float64) float64 { return (h*60 + m) * 60 }

	// 10:10 – die 10:00-Fahrt ist noch nicht weg (kein LastSlot): sie zählt
	if got := nextTaktDeparture(s, at(10, 10)); got != at(10, 0) {
		t.Fatalf("offene Fahrt: %v, erwartet %v", got, at(10, 0))
	}
	// gefahren: die nächste um 10:30
	last := currentSlot(s, at(10, 10))
	s.LastSlot = &last
	if got := nextTaktDeparture(s, at(10, 10)); got != at(10, 30) {
		t.Fatalf("nächste Fahrt: %v, erwartet %v", got, at(10, 30))
	}
	// nach Betriebsschluss: erst am nächsten Morgen um 5:00
	last = currentSlot(s, at(23, 10))
	if got := nextTaktDeparture(s, at(23, 10)); got != at(24+5, 0) {
		t.Fatalf("Betriebsruhe: %v, erwartet %v", got, at(24+5, 0))
	}
	// ruhender Takt (keine Betriebstage): nie
	s.Days = 0
	if got := nextTaktDeparture(s, at(10, 10)); !math.IsInf(got, 1) {
		t.Fatalf("ohne Betriebstage: %v", got)
	}
}
