package traffic

import (
	"hash/fnv"
	"math"
	"sort"
	"strconv"
)

// ── Veranstaltungskalender ───────────────────────────────────────────────────
//
// Messen, Veranstaltungshallen und Stadien (Venue an einer Station, aus dem Import) haben an
// Veranstaltungstagen viele zusätzliche Besucher mit eigenem Tagesgang: Messe vormittags hin und
// nachmittags zurück, Konzerte früh abends hin und spät abends zurück, Fußball nachmittags.
// Kreuzfahrtterminals (kuratiert, internal/network/ships.go): An Anlauftagen reisen die Gäste des
// letzten Törns vormittags ab, die neuen kommen ab Mittag. Fernfähren ins Ausland (ebenfalls dort)
// fahren täglich zu festen Zeiten: Die Fahrgäste kommen ein bis zwei Stunden vor der Abfahrt und
// fahren nach der Ankunft weiter. Sie stehen nicht im Kalender (UpcomingEvents), das Stationsfenster
// zeigt sie mit ihren Zeiten (FerryInfo).
//
// Der Kalender ist VORHERSAGBAR: Ob an einem Spieltag etwas stattfindet, folgt aus einer
// Prüfsumme von Ort und Tag – für alle Spieler gleich, auch im Voraus (Anzeige im
// Stationsfenster, damit man Takte darauf abstimmen kann).
//
// Ein Teil der Besucher (EventShare) kommt mit Bahn und Straßenbahn. Er verteilt sich auf die
// Herkunftsstationen wie im Gravitationsmodell (Einwohner × Entfernungsfaktor) – Fahrgäste
// entstehen aber nur auf Relationen, die ein Zuglauf verbindet.

// Venue ist ein Veranstaltungsort an einer Station.
type Venue struct {
	Key      string // OSM-Objekt, stabil über Importe
	Name     string
	Kind     string  // messe | halle | stadion | kreuzfahrt | faehre
	Visitors float64 // Besucher je Veranstaltung (alle Verkehrsmittel); Fähre: Fahrgäste je Schiff
	PerWeek  float64 // Schiffe: Anläufe bzw. Fahrtage je Woche
	// Fähre: volle Stunden der Abfahrten und Ankünfte
	Departs, Arrives []int
}

var EventShare = 0.25 // Anteil der Besucher, die mit Bahn oder Straßenbahn kommen

// CruiseShare: Anteil der Kreuzfahrtgäste, die mit der Bahn an- bzw. abreisen – die meisten kommen
// mit Auto, Reisebus oder Flugzeug und Transfer.
var CruiseShare = 0.15

// FerryShare: Anteil der Fahrgäste einer Fernfähre, die mit der Bahn kommen bzw. weiterfahren – die
// meisten reisen mit Auto oder Lkw.
var FerryShare = 0.05

// share: Bahnanteil der Besucher einer Art.
func share(kind string) float64 {
	switch kind {
	case "kreuzfahrt":
		return CruiseShare
	case "faehre":
		return FerryShare
	}
	return EventShare
}

// kindOf: Tagesgang eines Ortes – bei Fähren aus ihren Zeiten: Anreise 2 und 1 Stunde vor jeder
// Abfahrt (1 : 2), Weiterfahrt in der Stunde der Ankunft und der folgenden (2 : 1). Je Schiff ist die
// Summe 1, der Tag hat also so viele Schiffsladungen, wie es Abfahrten bzw. Ankünfte gibt.
func kindOf(v Venue) (eventKind, bool) {
	if v.Kind != "faehre" {
		k, ok := eventKinds[v.Kind]
		return k, ok
	}
	var k eventKind
	for _, h := range v.Departs {
		k.arrive[(h+22)%24] += 1.0 / 3
		k.arrive[(h+23)%24] += 2.0 / 3
	}
	for _, h := range v.Arrives {
		k.depart[h%24] += 2.0 / 3
		k.depart[(h+1)%24] += 1.0 / 3
	}
	return k, len(v.Departs)+len(v.Arrives) > 0
}

// eventKind: Öffnungszeit (für die Anzeige) und Tagesgang der An- und Abreise.
type eventKind struct {
	label    string
	from, to int         // Uhrzeit von–bis (Anzeige)
	arrive   [24]float64 // Anteil der Anreisen je Stunde (Summe 1)
	depart   [24]float64 // Anteil der Abreisen je Stunde (Summe 1)
}

func hours(m map[int]float64) (out [24]float64) {
	sum := 0.0
	for _, v := range m {
		sum += v
	}
	for h, v := range m {
		out[h] = v / sum
	}
	return out
}

var eventKinds = map[string]eventKind{
	"messe": {label: "Messe", from: 9, to: 18,
		arrive: hours(map[int]float64{8: 2, 9: 4, 10: 3, 11: 1.5, 12: 1, 13: 0.5}),
		depart: hours(map[int]float64{13: 0.5, 14: 1, 15: 2, 16: 3, 17: 3, 18: 1.5})},
	"halle": {label: "Veranstaltung", from: 19, to: 23,
		arrive: hours(map[int]float64{17: 1, 18: 3, 19: 2}),
		depart: hours(map[int]float64{21: 0.5, 22: 3, 23: 1.5})},
	"stadion": {label: "Spiel", from: 15, to: 17,
		arrive: hours(map[int]float64{12: 1, 13: 2, 14: 3}),
		depart: hours(map[int]float64{17: 3, 18: 1.5})},
	// arrive: neue Gäste zum Schiff, depart: die Gäste des letzten Törns vom Schiff
	"kreuzfahrt": {label: "Kreuzfahrtschiff", from: 7, to: 18,
		arrive: hours(map[int]float64{11: 1, 12: 2, 13: 3, 14: 3, 15: 2, 16: 1}),
		depart: hours(map[int]float64{7: 1, 8: 3, 9: 4, 10: 3, 11: 2, 12: 1})},
}

func hash(key string, n int) uint64 {
	h := fnv.New64a()
	h.Write([]byte(key))
	h.Write([]byte{'#'})
	h.Write([]byte(strconv.Itoa(n)))
	return h.Sum64()
}

// EventOn: Findet am Ort an diesem Spieltag (0 = Montag) eine Veranstaltung statt?
func EventOn(v Venue, day int) bool {
	if day < 0 {
		return false
	}
	week, wd := day/7, day%7 // wd 0 = Montag
	switch v.Kind {
	case "messe":
		// In etwa zwei von drei Wochen ein Block von 2–4 Tagen.
		h := hash(v.Key, week)
		if h%3 == 0 {
			return false
		}
		length := 2 + int(h>>8%3)
		start := int(h >> 16 % uint64(7-length+1))
		return wd >= start && wd < start+length
	case "halle":
		// Etwa 1,5 Abende je Woche, vor allem Donnerstag bis Samstag.
		chance := [7]uint64{5, 5, 15, 25, 45, 55, 15} // Prozent, Mo … So
		return hash(v.Key, day)%100 < chance[wd]
	case "stadion":
		// Jedes zweite Wochenende ein Heimspiel, samstags oder sonntags.
		h := hash(v.Key, week)
		if h%2 == 1 {
			return false
		}
		return wd == 5+int(h>>8%2)
	case "kreuzfahrt", "faehre":
		// PerWeek Anläufe bzw. Fahrtage je Woche, gleich über die Tage verteilt (ohne Saison).
		return float64(hash(v.Key, day)%1000) < v.PerWeek/7*1000
	}
	return false
}

// eventPart: Anteil einer Herkunfts-/Zielstation an den Bahnbesuchern eines Ortes.
type eventPart struct {
	venue Venue
	share float64 // Anteil der Station an den Bahnbesuchern dieses Ortes
}

// eventRate: zusätzliche Fahrten je Stunde zur Zeit t (Anreise zum Ort bzw. Abreise vom Ort).
func eventRate(parts []eventPart, t float64, back bool) float64 {
	if len(parts) == 0 {
		return 0
	}
	day := int(math.Floor(t / 86400))
	hour, _ := hourOf(t)
	r := 0.0
	for _, p := range parts {
		k, ok := kindOf(p.venue)
		if !ok || !EventOn(p.venue, day) {
			continue
		}
		f := k.arrive[hour]
		if back {
			f = k.depart[hour]
		}
		r += p.venue.Visitors * share(p.venue.Kind) * p.share * f
	}
	return r
}

// eventNorm: Summe Einwohner × Entfernungsfaktor über alle Stationen derselben Verkehrsart im
// Umkreis eines Veranstaltungsortes – Nenner für den Anteil jeder Herkunftsstation.
func eventNorm(d *node, list []*node) float64 {
	sum := 0.0
	for _, a := range list {
		if a == d || a.Mode != d.Mode {
			continue
		}
		km := Kilometers(a.Station, d.Station)
		if km > maxDistKm[a.Mode] {
			continue
		}
		sum += a.Residents * distanceFactor(a.Mode, km)
	}
	return sum
}

// eventParts: Anteil der Station a an den Bahnbesuchern der Orte an Station d.
func eventParts(a, d *node) []eventPart {
	if len(d.Venues) == 0 || d.eventNorm <= 0 {
		return nil
	}
	km := Kilometers(a.Station, d.Station)
	share := a.Residents * distanceFactor(a.Mode, km) / d.eventNorm
	if share <= 0 {
		return nil
	}
	out := make([]eventPart, len(d.Venues))
	for i, v := range d.Venues {
		out[i] = eventPart{v, share}
	}
	return out
}

// EventInfo: Veranstaltung an einer Station (für die Anzeige).
type EventInfo struct {
	Name  string `json:"name"`
	Kind  string `json:"kind"`  // messe | halle | stadion | kreuzfahrt
	Label string `json:"label"` // Messe, Veranstaltung, Spiel
	Day   int    `json:"day"`   // Spieltag (0 = Montag der ersten Woche)
	From  int    `json:"from"`  // Uhrzeit
	To    int    `json:"to"`
	// Bahnbesucher (Anteil EventShare bzw. CruiseShare) – wie viele davon kommen, hängt von den Verbindungen ab
	Visitors float64 `json:"visitors"`
}

// UpcomingEvents: Veranstaltungen an der Station ab heute für die nächsten days Spieltage.
func UpcomingEvents(venues []Venue, now float64, days int) []EventInfo {
	today := int(math.Floor(now / 86400))
	var out []EventInfo
	for d := today; d < today+days; d++ {
		for _, v := range venues {
			k, ok := eventKinds[v.Kind] // ohne Fähren: täglich, eigene Anzeige (FerryInfo)
			if !ok || !EventOn(v, d) {
				continue
			}
			if d == today && now-float64(d)*86400 > float64(k.to+1)*3600 {
				continue // heute schon vorbei
			}
			out = append(out, EventInfo{Name: v.Name, Kind: v.Kind, Label: k.label, Day: d, From: k.from, To: k.to,
				Visitors: math.Round(v.Visitors * share(v.Kind))})
		}
	}
	sort.SliceStable(out, func(i, j int) bool { return out[i].Day < out[j].Day })
	return out
}

// FerryInfo: Fernfähre an einer Station (für die Anzeige).
type FerryInfo struct {
	Dest       string  `json:"dest"`
	Departs    []int   `json:"departs"`
	Arrives    []int   `json:"arrives"`
	PerWeek    float64 `json:"per_week"`
	Passengers float64 `json:"passengers"` // Bahnreisende je Schiff (Anteil FerryShare)
}

// Ferries: die Fernfähren unter den Veranstaltungsorten einer Station.
func Ferries(venues []Venue) []FerryInfo {
	var out []FerryInfo
	for _, v := range venues {
		if v.Kind == "faehre" {
			out = append(out, FerryInfo{Dest: v.Name, Departs: v.Departs, Arrives: v.Arrives, PerWeek: v.PerWeek,
				Passengers: math.Round(v.Visitors * FerryShare)})
		}
	}
	return out
}
