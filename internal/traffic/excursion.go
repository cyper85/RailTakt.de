package traffic

import (
	"math"
	"strings"

	"trainsimulator/internal/geo"
)

// Ausflugsverkehr (Stufen B und C der historischen Züge, siehe Abschnitt 6 der Doku).
//
// B – Ausflugsziele: Stationen, die fast nur Ausflügler anziehen (der Brocken: keine Einwohner, ein
// großes Freizeitziel). Fahrten von und zu ihnen zahlen den Erlebnistarif – mit jedem Zug, wie das
// eigene Brocken-Ticket der HSB. Erkannt automatisch (IsExcursionTarget) plus kuratierte Liste
// (IsExcursionStation); wer Stationen anlegt (Server, econsim), setzt damit Station.Excursion.
//
// C – Ausflügler: Wo historische Züge direkt von A nach D fahren, entstehen zusätzliche Fahrgäste
// (Freizeit-Tagesgang, am Wochenende doppelt). Sie steigen nur in historische Züge, steigen nicht um
// und zahlen den Nostalgiezuschlag. Alle anderen Fahrgäste fahren im historischen Zug zum Normaltarif.

const (
	// ExcursionFare: Erlebnistarif – Faktor auf das Fahrgeld von und zu einem Ausflugsziel.
	ExcursionFare = 2.0
	// NostalgiaFare: Nostalgiezuschlag der Ausflügler (Faktor auf das Fahrgeld).
	NostalgiaFare = 1.5
	// ExcursionShare: Ausflügler je Relation als Anteil des Freizeitverkehrs (hin und zurück) bei vollem
	// Angebot historischer Züge; zu einem Ausflugsziel ExcursionTargetBoost-mal so viele.
	ExcursionShare       = 0.5
	ExcursionTargetBoost = 2.0
	// excursionLevel: Pool- und Gruppenkennung der Ausflügler (über MaxLevel – sie steigen nicht um).
	excursionLevel = 9

	// Automatische Erkennung eines Ausflugsziels: Bahnstation (keine Straßenbahn – dort wären es
	// Stadtparks und Zoos) mit großem Freizeitziel, kaum Einwohnern und wenig Arbeitsplätzen.
	excursionMinLeisure   = 1000
	excursionMaxResidents = 0.1 // Anteil am Freizeitgewicht
	excursionMaxJobs      = 0.2
)

// IsExcursionTarget: automatische Erkennung eines Ausflugsziels aus den Stationsdaten.
func IsExcursionTarget(mode string, residents, jobs, leisure float64) bool {
	return mode == "rail" && leisure >= excursionMinLeisure &&
		residents <= excursionMaxResidents*leisure && jobs <= excursionMaxJobs*leisure
}

// curatedExcursions: Ausflugsziele, die die Automatik nicht findet (Ortswissen). Ein Eintrag gilt für
// Bahnstationen dieses Namens (ohne Groß-/Kleinschreibung) im Umkreis von curatedRadius um den Punkt.
// Leisure: Ausflugsgewicht – ersetzt ein zu niedriges Freizeitgewicht aus den Daten. Das Freizeitmodell
// zählt nur Orte (Museum, Attraktion, Zoo …); ein Wanderweg wie der Rennsteig ist in OSM eine Route und
// bringt dem Bahnhof nichts, obwohl er das Ziel der Ausflügler ist.
var curatedExcursions = []struct {
	Name     string
	Lon, Lat float64
	Leisure  float64
}{
	{"Brocken", 10.6155, 51.7995, 0},      // Brockenbahn (HSB): eigenes Ticket ab Drei Annen Hohne; erkennt auch die Automatik
	{"Rennsteig", 10.8354, 50.6152, 1000}, // Bahnhof Rennsteig: Wanderziel am Rennsteig, kaum Einwohner, keine Freizeit-Orte in den Daten
}

const curatedRadius = 2000.0 // m

// ExcursionStation: Ist die Station ein Ausflugsziel (automatisch erkannt oder kuratiert)? leisureOut ist
// das Freizeitgewicht für das Fahrgastmodell (bei kuratierten Zielen mindestens ihr Ausflugsgewicht).
func ExcursionStation(name, mode string, lon, lat, residents, jobs, leisure float64) (ok bool, leisureOut float64) {
	if mode == "tram" || mode == "subway" || mode == "monorail" {
		return false, leisure
	}
	for _, c := range curatedExcursions {
		if strings.EqualFold(c.Name, name) && geo.Meters(c.Lon, c.Lat, lon, lat) <= curatedRadius {
			return true, math.Max(leisure, c.Leisure)
		}
	}
	return IsExcursionTarget(mode, residents, jobs, leisure), leisure
}

// IsExcursion: Ist dies eine Ausflügler-Gruppe (nur historische Züge, Nostalgiezuschlag)?
func (g Group) IsExcursion() bool { return g.Level == excursionLevel }

// fareFactor: Erlebnistarif (von oder zu einem Ausflugsziel) und Nostalgiezuschlag (Ausflügler).
func fareFactor(from, to *node, level int) float64 {
	f := 1.0
	if from.Excursion || to.Excursion {
		f *= ExcursionFare
	}
	if level == excursionLevel {
		f *= NostalgiaFare
	}
	return f
}

// excursionRatePerSecond: neue Ausflügler je Sekunde auf der Relation bei vollem historischem Angebot.
func (p *pair) excursionRatePerSecond(t float64) float64 {
	if p.excursionDaily <= 0 {
		return 0
	}
	hour, weekend := hourOf(t)
	r := p.excursionDaily * (hourShare[purposeLeisure][hour] + hourShare[purposeBack][hour]) / 2
	if weekend {
		r *= weekendFactor[purposeLeisure]
	}
	return r / 3600
}

// excursionDaily: Ausflügler je Tag auf A → D (bei vollem Angebot historischer Züge).
func excursionDaily(daily [numPurposes]float64, to *node) float64 {
	d := ExcursionShare * (daily[purposeLeisure] + daily[purposeBack])
	if to.Excursion {
		d *= ExcursionTargetBoost
	}
	return d
}

// ── Angebot historischer Züge je Relation ───────────────────────────────────

// historicLevel: wie relLevel, aber nur historische Abfahrten – und ohne Grundversorgung
// (ohne historischen Zug keine Ausflügler).
func (e *Engine) historicLevel(from, to string, t float64) float64 {
	s := e.relHistoric[relKey{from, to}]
	if s == nil {
		return 0
	}
	d := s.D * math.Exp(-(t-s.T)/ServiceMemory)
	mode := "rail"
	if n := e.nodes[from]; n != nil {
		mode = n.Mode
	}
	if d <= 0 {
		return 0
	}
	return taktLevel(mode, d) - taktLevel(mode, 0)*math.Max(0, 1-d) // bei kaum Abfahrten gegen 0
}

func (e *Engine) addHistoricDeparture(from, to string, t float64) {
	k := relKey{from, to}
	s := e.relHistoric[k]
	if s == nil {
		e.relHistoric[k] = &service{D: 1, T: t}
		return
	}
	if t < s.T {
		s.D += math.Exp(-(s.T - t) / ServiceMemory)
		return
	}
	s.D = s.D*math.Exp(-(t-s.T)/ServiceMemory) + 1
	s.T = t
}
