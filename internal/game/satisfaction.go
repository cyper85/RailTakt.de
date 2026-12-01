package game

import (
	"fmt"
	"math"
)

// Kundenzufriedenheit (0–100) je Spieler, gleitend über die letzten SatisfactionHours Spielstunden.
// Sie multipliziert die Nachfrage auf den Verbindungen, die der Spieler bedient (traffic): 0 → ×0,3,
// 50 → ×1,0, 100 → ×1,5 (dazwischen linear). Ohne Fahrten: 50 (neutral).
//
// Teile (Gewicht):
//   - Warten (30): Anteil der Fahrgäste, die zurückgelassen werden (Zug voll); 30 % → 0 Punkte.
//   - Pünktlichkeit (20): Wartezeit gegenüber dem Plan je Fahrt; 15 min → 0 Punkte.
//   - Störungen (15): je 100 Fahrten; 10 → 0 Punkte.
//   - Fahrzeuge (15): Anteil der Fahrten mit Einsteiger-Material (Ferkeltaxi, T57/B57) – erst ab dem
//     7. Spieltag des Spielers (vorher Schonfrist).
//   - Komfort (20): Anteil Stehender an den Personenkilometern; 50 % → 0 Punkte.
//
// Dazu das Ansehen als reiner Bonus (TraditionBonus, historic.go): Fahrten mit historischen Zügen
// bringen bis zu 5 Punkte obendrauf; ohne sie fehlt nichts.

const (
	SatisfactionHours = 72  // Spielstunden, über die gemessen wird
	starterGraceDays  = 7.0 // so lange stört Einsteiger-Material niemanden
)

// ServiceInput: Messwerte eines Spielers (Summen über SatisfactionHours).
type ServiceInput struct {
	Runs, StarterRuns, Breakdowns int
	HistoricRuns                  int // Fahrten mit historischen Zügen (Ansehen, nur Bonus)
	Boarded, LeftBehind           float64
	DelayS, PKM, CrowdPKM         float64
	AgeDays                       float64 // Spieltage seit Spielbeginn des Spielers
}

type SatPart struct {
	Key    string  `json:"key"`
	Label  string  `json:"label"`
	Weight float64 `json:"weight"`
	Score  float64 `json:"score"`  // 0–100
	Detail string  `json:"detail"` // Messwert im Klartext
}

type Satisfaction struct {
	Score  float64   `json:"score"`  // 0–100
	Factor float64   `json:"factor"` // Wirkung auf die Nachfrage
	NoData bool      `json:"no_data,omitempty"`
	Parts  []SatPart `json:"parts"`
	// Bonus: Ansehen durch historische Züge („Traditionspflege“), schon in Score enthalten.
	Bonus *SatBonus `json:"bonus,omitempty"`
}

// SatBonus: Pluspunkte außerhalb der gewichteten Teile.
type SatBonus struct {
	Label  string  `json:"label"`
	Points float64 `json:"points"`
	Detail string  `json:"detail"`
}

// SatisfactionFactor: Wirkung einer Zufriedenheit auf die Nachfrage.
func SatisfactionFactor(score float64) float64 {
	s := math.Max(0, math.Min(100, score))
	if s <= 50 {
		return 0.3 + 0.7*s/50
	}
	return 1 + 0.5*(s-50)/50
}

// linear: 100 Punkte bei 0, 0 Punkte ab worst.
func linear(v, worst float64) float64 { return 100 * (1 - math.Max(0, math.Min(1, v/worst))) }

// Rate bewertet die Messwerte.
func Rate(in ServiceInput) Satisfaction {
	if in.Runs == 0 && in.Boarded == 0 {
		return Satisfaction{Score: 50, Factor: 1, NoData: true, Parts: []SatPart{}}
	}
	var parts []SatPart
	wanted := in.Boarded + in.LeftBehind
	left := 0.0
	if wanted > 0 {
		left = in.LeftBehind / wanted
	}
	parts = append(parts, SatPart{Key: "wait", Label: "Warten", Weight: 30, Score: linear(left, 0.3),
		Detail: fmt.Sprintf("%.0f %% zurückgelassen", left*100)})
	delay := 0.0
	if in.Runs > 0 {
		delay = in.DelayS / float64(in.Runs)
	}
	parts = append(parts, SatPart{Key: "punct", Label: "Pünktlichkeit", Weight: 20, Score: linear(delay, 900),
		Detail: fmt.Sprintf("Ø %.0f min Wartezeit je Fahrt", delay/60)})
	per100 := 0.0
	if in.Runs > 0 {
		per100 = 100 * float64(in.Breakdowns) / float64(in.Runs)
	}
	parts = append(parts, SatPart{Key: "breakdowns", Label: "Störungen", Weight: 15, Score: linear(per100, 10),
		Detail: fmt.Sprintf("%d Störungen bei %d Fahrten", in.Breakdowns, in.Runs)})
	veh := SatPart{Key: "vehicles", Label: "Fahrzeuge", Weight: 15, Score: 100}
	if in.Runs > 0 {
		share := float64(in.StarterRuns) / float64(in.Runs)
		if in.AgeDays < starterGraceDays {
			veh.Detail = fmt.Sprintf("%.0f %% der Fahrten mit Einsteiger-Fahrzeugen – zählt ab Spieltag %.0f", share*100, starterGraceDays)
		} else {
			veh.Score = linear(share, 1)
			veh.Detail = fmt.Sprintf("%.0f %% der Fahrten mit Einsteiger-Fahrzeugen", share*100)
		}
	}
	parts = append(parts, veh)
	crowd := 0.0
	if in.PKM > 0 {
		crowd = in.CrowdPKM / in.PKM
	}
	parts = append(parts, SatPart{Key: "comfort", Label: "Komfort", Weight: 20, Score: linear(crowd, 0.5),
		Detail: fmt.Sprintf("%.0f %% der Fahrt im Stehen", crowd*100)})
	sum, w := 0.0, 0.0
	for _, p := range parts {
		sum += p.Score * p.Weight
		w += p.Weight
	}
	score := sum / w
	var bonus *SatBonus
	if pts := TraditionBonus(in.HistoricRuns, in.Runs); pts > 0 {
		bonus = &SatBonus{Label: "Traditionspflege", Points: pts,
			Detail: fmt.Sprintf("%d von %d Fahrten mit historischen Zügen", in.HistoricRuns, in.Runs)}
		score = math.Min(100, score+pts)
	}
	score = math.Round(score*10) / 10
	return Satisfaction{Score: score, Factor: SatisfactionFactor(score), Parts: parts, Bonus: bonus}
}
