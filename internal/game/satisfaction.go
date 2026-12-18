package game

import (
	"math"
	"trainsimulator/internal/msg"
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
//   - Komfort (20): Anteil Stehender an den Personenkilometern, gewichtet nach Zugart
//     (StandingWeight); 50 % → 0 Punkte.
//
// Dazu das Ansehen außerhalb der Gewichte:
//   - Bonus „Traditionspflege“ (TraditionBonus, historic.go): Fahrten mit historischen Zügen bringen bis zu
//     5 Punkte obendrauf; ohne sie fehlt nichts.
//   - Abzug „Gleiswechsel“ (TrackChangeMalus): Halte mit festem Gleis, an denen der Zug wegen eines
//     Konflikts auf ein anderes Gleis ausweicht – bis zu 5 Punkte, voll ab 10 % der Halte.

const (
	SatisfactionHours = 72  // Spielstunden, über die gemessen wird
	starterGraceDays  = 7.0 // so lange stört Einsteiger-Material niemanden
)

// ServiceInput: Messwerte eines Spielers (Summen über SatisfactionHours).
type ServiceInput struct {
	Runs, StarterRuns, Breakdowns int
	HistoricRuns                  int // Fahrten mit historischen Zügen (Ansehen, nur Bonus)
	Halts, TrackChanges           int // Halte (ohne Start, Betriebshalte) und davon auf anderem Gleis (Ansehen, Abzug)
	Boarded, LeftBehind           float64
	DelayS, PKM                   float64
	CrowdPKM                      float64  // Stehende, gewichtet nach Zugart – zählt für den Komfort
	StandPKM                      float64  // Stehende tatsächlich (nur für den Text; 0 = wie CrowdPKM)
	LeftPeak, CrowdPeak           *msg.Msg // wann es meist voll ist, z. B. „7–10 Uhr“ (nur für den Text)
	AgeDays                       float64  // Spieltage seit Spielbeginn des Spielers
}

type SatPart struct {
	Key    string   `json:"key"`
	Label  *msg.Msg `json:"label"`
	Weight float64  `json:"weight"`
	Score  float64  `json:"score"`  // 0–100
	Detail *msg.Msg `json:"detail"` // Messwert als Meldung (Text im Frontend)
}

type Satisfaction struct {
	Score  float64   `json:"score"`  // 0–100
	Factor float64   `json:"factor"` // Wirkung auf die Nachfrage
	NoData bool      `json:"no_data,omitempty"`
	Parts  []SatPart `json:"parts"`
	// Bonus: Ansehen durch historische Züge („Traditionspflege“), schon in Score enthalten.
	Bonus *SatBonus `json:"bonus,omitempty"`
	// Abzug: Ansehen durch Gleiswechsel an Halten mit festem Gleis, schon in Score enthalten (Points negativ).
	Malus *SatBonus `json:"malus,omitempty"`
}

// SatBonus: Plus- bzw. Minuspunkte außerhalb der gewichteten Teile.
type SatBonus struct {
	Label  *msg.Msg `json:"label"`
	Points float64  `json:"points"`
	Detail *msg.Msg `json:"detail"`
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
	parts = append(parts, SatPart{Key: "wait", Label: msg.New("sat.label.wait"), Weight: 30, Score: linear(left, 0.3),
		Detail: withPeak(msg.New("sat.wait", "pct", pct(left)), in.LeftPeak, left >= 0.005)})
	delay := 0.0
	if in.Runs > 0 {
		delay = in.DelayS / float64(in.Runs)
	}
	parts = append(parts, SatPart{Key: "punct", Label: msg.New("sat.label.punct"), Weight: 20, Score: linear(delay, 900),
		Detail: msg.New("sat.punct", "min", int(math.Round(delay/60)))})
	per100 := 0.0
	if in.Runs > 0 {
		per100 = 100 * float64(in.Breakdowns) / float64(in.Runs)
	}
	parts = append(parts, SatPart{Key: "breakdowns", Label: msg.New("sat.label.breakdowns"), Weight: 15, Score: linear(per100, 10),
		Detail: msg.New("sat.breakdowns", "n", in.Breakdowns, "runs", in.Runs)})
	veh := SatPart{Key: "vehicles", Label: msg.New("sat.label.vehicles"), Weight: 15, Score: 100, Detail: msg.New("sat.starter", "pct", 0)}
	if in.Runs > 0 {
		share := float64(in.StarterRuns) / float64(in.Runs)
		if in.AgeDays < starterGraceDays {
			veh.Detail = msg.New("sat.starterGrace", "pct", pct(share), "day", int(starterGraceDays))
		} else {
			veh.Score = linear(share, 1)
			veh.Detail = msg.New("sat.starter", "pct", pct(share))
		}
	}
	parts = append(parts, veh)
	crowd := 0.0
	if in.PKM > 0 {
		crowd = in.CrowdPKM / in.PKM
	}
	comfort := SatPart{Key: "comfort", Label: msg.New("sat.label.comfort"), Weight: 20, Score: linear(crowd, 0.5),
		Detail: msg.New("sat.stand", "pct", pct(crowd))}
	if in.StandPKM > 0 && in.PKM > 0 {
		stand := in.StandPKM / in.PKM
		comfort.Detail = msg.New("sat.stand", "pct", pct(stand))
		if pct(stand) != pct(crowd) {
			comfort.Detail = msg.New("sat.standRated", "pct", pct(stand), "rated", pct(crowd))
		}
	}
	comfort.Detail = withPeak(comfort.Detail, in.CrowdPeak, crowd >= 0.005)
	parts = append(parts, comfort)
	sum, w := 0.0, 0.0
	for _, p := range parts {
		sum += p.Score * p.Weight
		w += p.Weight
	}
	score := sum / w
	var bonus *SatBonus
	if pts := TraditionBonus(in.HistoricRuns, in.Runs); pts > 0 {
		bonus = &SatBonus{Label: msg.New("sat.label.tradition"), Points: pts,
			Detail: msg.New("sat.tradition", "n", in.HistoricRuns, "runs", in.Runs)}
		score = math.Min(100, score+pts)
	}
	var malus *SatBonus
	if pts := TrackChangeMalus(in.TrackChanges, in.Halts); pts > 0 {
		malus = &SatBonus{Label: msg.New("sat.label.trackChange"), Points: -pts,
			Detail: msg.New("sat.trackChanges", "n", in.TrackChanges, "halts", in.Halts)}
		score = math.Max(0, score-pts)
	}
	score = math.Round(score*10) / 10
	return Satisfaction{Score: score, Factor: SatisfactionFactor(score), Parts: parts, Bonus: bonus, Malus: malus}
}

// Abzug „Gleiswechsel“: bis zu TrackChangeMalusMax Punkte, voll ab TrackChangeFullShare der Halte.
const (
	TrackChangeMalusMax  = 5.0
	TrackChangeFullShare = 0.1
)

// TrackChangeMalus: Punkte Abzug (positiv) für so viele Gleiswechsel an Halten mit festem Gleis.
func TrackChangeMalus(changes, halts int) float64 {
	if changes <= 0 || halts <= 0 {
		return 0
	}
	share := float64(changes) / float64(halts)
	return math.Round(TrackChangeMalusMax*math.Min(1, share/TrackChangeFullShare)*10) / 10
}

// withPeak: Messwert, bei Bedarf mit der Tageszeit, zu der es meist voll ist („…, meist 7–10 Uhr“).
func withPeak(m, peak *msg.Msg, show bool) *msg.Msg {
	if !show || peak == nil {
		return m
	}
	return msg.New("sat.withPeak", "text", m, "peak", peak)
}

// pct: Anteil als ganze Prozent.
func pct(share float64) int { return int(math.Round(share * 100)) }

// StandingWeight: wie sehr Stehen in einem Zug stört. In Straßenbahn und U-Bahn ist es üblich (¼),
// in Zügen in S-Bahn-Bauart (mindestens so viele Steh- wie Sitzplätze) kaum schlimmer (½), sonst voll.
func StandingWeight(t Train) float64 {
	if len(t.Units) == 0 {
		return 1
	}
	switch t.Mode() {
	case ModeTram, ModeSubway, ModeMonorail:
		return 0.25
	}
	if seats := t.Seats(); seats > 0 && t.Capacity()-seats >= seats {
		return 0.5
	}
	return 1
}

// PeakHours: die Stunden um die Spitze eines Tagesprofils (24 Werte), solange sie mindestens halb so
// hoch sind wie die Spitze – „7–10 Uhr“ (sat.hours). nil ohne Werte.
func PeakHours(v []float64) *msg.Msg {
	if len(v) != 24 {
		return nil
	}
	top := 0
	for i := range v {
		if v[i] > v[top] {
			top = i
		}
	}
	if v[top] <= 0 {
		return nil
	}
	from, to := top, top+1
	for from > 0 && v[from-1] >= v[top]/2 {
		from--
	}
	for to < 24 && v[to] >= v[top]/2 {
		to++
	}
	return msg.New("sat.hours", "from", from, "to", to)
}
