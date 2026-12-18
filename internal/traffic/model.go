// Package traffic ist das Fahrgastmodell: Wie viele Fahrgäste warten wo auf welches Ziel,
// wer steigt an einem Halt ein und aus, wer steigt um.
//
// Grundsatz „rechnen statt simulieren“: Für jedes Paar (Station A → Ziel D) merken wir uns nur
// die Zahl der Wartenden und wann sie zuletzt berechnet wurde. Fahrgäste entstehen mit einer
// Rate r und verfallen mit der Zeitkonstante τ. Kommt ein Zug, wird der Stand mit
//
//	W(t) = W₀ · e^(−Δt/τ) + r · τ · (1 − e^(−Δt/τ))
//
// nachgeführt – stundenweise, weil r über den Tag schwankt (Tageszeit, Wochenende).
//
// Nachfrage gibt es nur zwischen Stationen, die ein gespeicherter Zuglauf (irgendeines
// Spielers) in dieser Reihenfolge verbindet. Ihre Höhe folgt einem Gravitationsmodell:
// Station A „könnte“ α · Größe(A) Fahrten am Tag erzeugen, wenn sie überallhin verbunden wäre;
// ein Ziel D bekommt davon den Anteil, den seine Anziehung (gewichtet mit der Entfernung) an
// der Anziehung aller Stationen derselben Verkehrsart hat.
package traffic

import (
	"math"
	"sort"

	"trainsimulator/internal/geo"

	"trainsimulator/internal/uf"
)

// Station ist eine Station aus Sicht des Fahrgastmodells.
type Station struct {
	Key        string
	Name       string
	Mode       string // rail | tram
	Lon, Lat   float64
	Class      int     // Größenklasse 1 (sehr groß) … 7 (sehr klein)
	BusFeeders float64 // Zubringer-Busse je Tag (internal/busfeed) – Bonus über BusBonus
	Venues     []Venue // Veranstaltungsorte (Messe, Halle, Stadion), siehe events.go
	Residents  float64
	Jobs       float64
	Leisure    float64
	// Linked: Stationen, die eine Verbindung ohne Spielerzüge anbindet (Standseilbahn) – sie gehören
	// zum selben Umsteigeknoten wie Nachbarbahnhöfe (die Fahrzeit der Bergbahn ist nicht eingerechnet).
	Linked []string
	// Excursion: Ausflugsziel (Erlebnistarif, mehr Ausflügler), siehe excursion.go
	Excursion bool
	// LongDistance: Fernverkehrshalt – zwischen zwei solchen Bahnhöfen gibt es zusätzlich
	// Fernreisende (longFactor), auch über maxDistKm hinaus.
	LongDistance bool
	// Hub: großer Fernverkehrsknoten (DB-Preisklasse 1–2) – mehr Fernreisende (HubBoost).
	Hub bool
	// Corridors: Übergabebahnhof mit großen Verkehrsströmen dahinter (internal/world) – zusätzliche
	// Fernreisende von und nach dem Hinterland, siehe corridor.go.
	Corridors []Corridor
}

// Parameter – an einer Stelle, damit man sie beim Abstimmen findet.
var (
	Tau = 3 * 3600.0 // s Spielzeit: so lange warten Fahrgäste im Mittel, dann verfallen sie
	// LongTau: so lange warten Fernreisende – lange Aufenthalte sind auf Fernreisen normal. Eine Relation
	// wartet nach ihrem Fernverkehrsanteil gemischt zwischen Tau und LongTau (pair.tau).
	LongTau        = 6 * 3600.0
	TransferRadius = 300.0 // m: Stationen in diesem Abstand bilden einen Umsteigeknoten (auch Bahn ↔ Straßenbahn)
	MaxLevel       = 2     // so oft darf ein Fahrgast umsteigen
	// Takt: Abfahrten je Relation → Faktor, siehe taktCurve in takt.go
	ServiceMin    = 0.1     // Versorgung ohne Bedienung: 10 % des Möglichen
	ServiceMemory = 86400.0 // s Spielzeit: so lange wirken Abfahrten auf die Versorgung nach
	maxDistKm     = map[string]float64{"rail": 120, "tram": 25, "subway": 30, "monorail": 25}
	// Fernverkehr zwischen Fernverkehrshalten (Station.LongDistance): Anteil, Anlauf und Abfall
	// des zusätzlichen Entfernungsfaktors (longFactor) und größte Entfernung.
	LongShare   = 0.05
	LongRampKm  = 40.0
	LongRangeKm = 250.0
	LongMaxKm   = 900.0
	// HubBoost: Fernverkehr von oder zu einem großen Knoten (Station.Hub) zählt so viel mehr.
	HubBoost = 1.5
	// LongTransferShare: An einem Fernverkehrshalt mit Fernzügen fährt dieser Anteil der Umsteiger
	// im Fernverkehr weiter – verteilt nach Größe × Fernfaktor. Ohne festen Anteil konkurrierte ein
	// Fernziel mit jeder einzelnen Straßenbahnhaltestelle am Bahnhofsplatz (rund 1–2 % der Umsteiger).
	LongTransferShare = 0.2
)

// Fahrtzwecke mit Quelle, Ziel und Tagesgang.
const (
	purposeWork    = iota // Wohnen → Arbeit (morgens)
	purposeHome           // Arbeit → Wohnen (nachmittags)
	purposeLeisure        // Wohnen → Freizeit/Einkauf (tagsüber, am Wochenende mehr)
	purposeBack           // Freizeit/Einkauf → Wohnen
	numPurposes
)

// alpha: Fahrten je „Größeneinheit“ der Quelle und Tag, wenn alles verbunden wäre.
var alpha = [numPurposes]float64{0.25, 0.2, 0.12, 0.12}

func origin(p int, s *Station) float64 {
	switch p {
	case purposeWork, purposeLeisure:
		return s.Residents
	case purposeHome:
		return s.Jobs
	default:
		return s.Leisure + 0.3*s.Jobs
	}
}

func attraction(p int, s *Station) float64 {
	switch p {
	case purposeWork:
		return s.Jobs
	case purposeLeisure:
		return s.Leisure + 0.3*s.Jobs
	default:
		return s.Residents
	}
}

// distanceFactor: Sehr kurze Wege fährt kaum jemand mit der Bahn (da geht man zu Fuß oder nimmt
// das Rad), lange Wege werden langsam seltener. Die Straßenbahn hat kürzere Wege, die U-Bahn
// liegt dazwischen.
func distanceFactor(mode string, km float64) float64 {
	switch mode {
	case "tram", "monorail": // Schwebebahn: Haltestellenabstand und Wege wie bei der Straßenbahn
		return (1 - math.Exp(-km/0.8)) * math.Exp(-km/8)
	case "subway":
		return (1 - math.Exp(-km/1.2)) * math.Exp(-km/12)
	}
	return (1 - math.Exp(-km/3)) * math.Exp(-km/20)
}

// longFactor: Fernreisende zwischen zwei Fernverkehrshalten – kaum auf kurzen Wegen (die fährt man
// im Nahverkehr), dann langsam abfallend: bei 150 km rund 50-mal so viel wie distanceFactor allein.
func longFactor(km float64) float64 {
	if km > LongMaxKm {
		return 0
	}
	return LongShare * (1 - math.Exp(-km/LongRampKm)) * math.Exp(-km/LongRangeKm)
}

// pairFactor: Entfernungsfaktor der Relation a → d – Nahverkehr nach Verkehrsart, zwischen
// Fernverkehrshalten der Eisenbahn zusätzlich Fernverkehr.
func pairFactor(a, d *node, km float64) float64 {
	return distanceFactor(a.Mode, km) + longPart(a, d, km)
}

// longPart: Fernverkehrsanteil des Entfernungsfaktors (0 außer zwischen Fernverkehrshalten der
// Eisenbahn), an großen Knoten verstärkt.
func longPart(a, d *node, km float64) float64 {
	if !a.LongDistance || !d.LongDistance || a.Mode != "rail" || d.Mode != "rail" {
		return 0
	}
	f := longFactor(km)
	if a.Hub || d.Hub {
		f *= HubBoost
	}
	return f
}

// Tagesgang je Zweck (Werktag), Stunde 0–23 – wird auf Summe 1 normiert.
var weekdayProfile = [numPurposes][24]float64{
	purposeWork:    {0, 0, 0, 0, 0.2, 1, 4, 6, 4, 2, 1, 0.8, 0.8, 0.8, 0.8, 0.6, 0.5, 0.4, 0.3, 0.2, 0.1, 0.1, 0.05, 0},
	purposeHome:    {0.05, 0, 0, 0, 0, 0, 0.1, 0.2, 0.3, 0.4, 0.5, 0.7, 1, 1.5, 2.5, 4, 5, 4, 2.5, 1.5, 1, 0.6, 0.4, 0.2},
	purposeLeisure: {0, 0, 0, 0, 0, 0.1, 0.3, 0.6, 1, 1.5, 2, 2, 1.8, 1.6, 1.6, 1.5, 1.4, 1.4, 1.2, 1, 0.6, 0.3, 0.1, 0.05},
	purposeBack:    {0.1, 0, 0, 0, 0, 0, 0.1, 0.2, 0.3, 0.5, 0.8, 1.2, 1.5, 1.6, 1.8, 2, 2, 1.8, 1.6, 1.4, 1, 0.7, 0.4, 0.2},
}

// Am Wochenende: weniger Berufsverkehr, mehr Freizeit.
var weekendFactor = [numPurposes]float64{0.25, 0.25, 2, 2}

var hourShare [numPurposes][24]float64

// corridorProfile: Tagesgang der Fernreisenden aus den Korridoren – ein leichter Bogen, rund um die Uhr
// (Nachtzüge), tagsüber etwa das Doppelte der Nacht; am Wochenende gleich. Wird auf Summe 1 normiert.
var corridorProfile = [24]float64{0.6, 0.5, 0.5, 0.5, 0.6, 0.8, 1.0, 1.2, 1.3, 1.3, 1.3, 1.3,
	1.3, 1.3, 1.3, 1.3, 1.3, 1.3, 1.2, 1.1, 1.0, 0.9, 0.8, 0.7}

var corridorShare [24]float64

// NightShare: Grundverkehr – jede Stunde bekommt mindestens diesen Anteil des Tagesaufkommens
// (sonst ist es nachts völlig tot, und das wirkt wie ein Fehler).
const NightShare = 0.015

func init() {
	for p := range numPurposes {
		sum := 0.0
		for _, v := range weekdayProfile[p] {
			sum += v
		}
		total := 0.0
		for h, v := range weekdayProfile[p] {
			hourShare[p][h] = math.Max(v/sum, NightShare)
			total += hourShare[p][h]
		}
		for h := range hourShare[p] {
			hourShare[p][h] /= total
		}
	}
	sum := 0.0
	for _, v := range corridorProfile {
		sum += v
	}
	for h, v := range corridorProfile {
		corridorShare[h] = v / sum
	}
}

// Clock: Spielzeit in Sekunden. Tag 0 ist ein Montag, 0:00 Uhr.
func hourOf(t float64) (hour int, weekend bool) {
	day := math.Floor(t / 86400)
	hour = int(math.Floor((t - day*86400) / 3600))
	wd := int(day) % 7
	if wd < 0 {
		wd += 7
	}
	return hour, wd >= 5
}

// node ist eine Station im Modell.
type node struct {
	*Station
	cluster   int
	norm      [numPurposes]float64 // Σ Anziehung · Entfernungsfaktor über alle Stationen derselben Art
	mass      float64              // für die Verteilung der Umsteiger
	bus       float64              // 1 + BusBonus: Fahrgäste kommen mit dem Bus und fahren mit ihm weiter
	eventNorm float64              // Veranstaltungsort: Summe Einwohner × Entfernungsfaktor im Umkreis
	corrNorm  []float64            // je Korridor: Σ Gewicht aller Ziele (corridor.go)
}

// pair ist eine verbundene Relation A → D mit ihrer Nachfrage.
type pair struct {
	from, to *node
	daily    [numPurposes]float64 // Fahrten je Tag bei voller Versorgung
	corridor float64              // davon nicht erfasst: Fernreisende aus Korridoren je Tag (eigener Tagesgang)
	tau      float64              // mittlere Wartezeit (s) nach Fernverkehrsanteil, Tau … LongTau
	// Ausflügler je Tag bei vollem Angebot historischer Züge (excursion.go)
	excursionDaily float64
	// Veranstaltungen: Anreise zu Orten am Ziel bzw. Abreise von Orten am Start (siehe events.go)
	eventTo, eventBack []eventPart
}

func (p *pair) ratePerSecond(t float64) float64 {
	hour, weekend := hourOf(t)
	r := 0.0
	for k := range numPurposes {
		f := hourShare[k][hour] * p.daily[k]
		if weekend {
			f *= weekendFactor[k]
		}
		r += f
	}
	r += corridorShare[hour] * p.corridor
	r += eventRate(p.eventTo, t, false) + eventRate(p.eventBack, t, true)
	return r / 3600
}

// total: neue Fahrgäste je Tag bei voller Versorgung (ohne Ausflüge und Veranstaltungen).
func (p *pair) total() float64 {
	sum := p.corridor
	for _, v := range p.daily {
		sum += v
	}
	return sum
}

// Kilometers: Luftlinie zwischen zwei Stationen.
func Kilometers(a, b *Station) float64 { return geo.Meters(a.Lon, a.Lat, b.Lon, b.Lat) / 1000 }

// buildNodes legt die Stationen an: Umsteigeknoten und Normierung der Anziehung.
func buildNodes(stations []Station) (map[string]*node, map[int][]*node) {
	nodes := make(map[string]*node, len(stations))
	list := make([]*node, 0, len(stations))
	for i := range stations {
		s := &stations[i]
		if _, dup := nodes[s.Key]; dup {
			continue
		}
		n := &node{Station: s, mass: s.Residents + s.Jobs + s.Leisure, bus: 1 + BusBonus(s.Class, s.BusFeeders)}
		nodes[s.Key] = n
		list = append(list, n)
	}
	sort.Slice(list, func(i, j int) bool { return list[i].Key < list[j].Key }) // reproduzierbar

	// Umsteigeknoten: Union-Find über nahe Stationen (Raster ~ 0,005° ≈ 350–550 m)
	sets := uf.New[int]()
	find := sets.Find
	const cell = 0.005
	grid := make(map[[2]int][]int)
	for i, n := range list {
		k := [2]int{int(math.Floor(n.Lon / cell)), int(math.Floor(n.Lat / cell))}
		grid[k] = append(grid[k], i)
	}
	for i, n := range list {
		cx, cy := int(math.Floor(n.Lon/cell)), int(math.Floor(n.Lat/cell))
		for dx := -1; dx <= 1; dx++ {
			for dy := -1; dy <= 1; dy++ {
				for _, j := range grid[[2]int{cx + dx, cy + dy}] {
					if j > i && Kilometers(n.Station, list[j].Station)*1000 <= TransferRadius {
						sets.Union(i, j)
					}
				}
			}
		}
	}
	index := make(map[string]int, len(list))
	for i, n := range list {
		index[n.Key] = i
	}
	for i, n := range list {
		for _, k := range n.Linked {
			if j, ok := index[k]; ok {
				sets.Union(i, j)
			}
		}
	}
	clusters := make(map[int][]*node)
	for i, n := range list {
		n.cluster = find(i)
		clusters[n.cluster] = append(clusters[n.cluster], n)
	}

	// Normierung: Anziehung aller Stationen derselben Verkehrsart in Reichweite, zwischen
	// Fernverkehrshalten auch weiter entfernt
	addNorm := func(a, d *node, km float64) {
		f := pairFactor(a, d, km)
		for p := range numPurposes {
			a.norm[p] += attraction(p, d.Station) * f * d.bus
		}
	}
	forEachNear(list, addNorm)
	forEachFar(list, addNorm)
	for _, n := range list {
		if len(n.Venues) > 0 {
			n.eventNorm = eventNorm(n, list)
		}
		for _, c := range n.Corridors {
			n.corrNorm = append(n.corrNorm, corridorNorm(n, c, list))
		}
	}
	return nodes, clusters
}

func newPair(a, d *node) *pair {
	pr := &pair{from: a, to: d}
	pr.eventTo, pr.eventBack = eventParts(a, d), eventParts(d, a)
	km := Kilometers(a.Station, d.Station)
	f := pairFactor(a, d, km)
	for p := range numPurposes {
		if a.norm[p] > 0 {
			pr.daily[p] = alpha[p] * origin(p, a.Station) * a.bus * attraction(p, d.Station) * d.bus * f / a.norm[p]
		}
	}
	pr.excursionDaily = excursionDaily(pr.daily, d)
	pr.corridor = corridorDaily(a, d) + corridorDaily(d, a)
	// Fernverkehrsanteil: der Fernteil des Entfernungsfaktors, Korridor-Fahrgäste ganz
	pr.tau = Tau
	if total := pr.total(); total > 0 && f > 0 {
		long := (total-pr.corridor)*longPart(a, d, km)/f + pr.corridor
		pr.tau = Tau + (LongTau-Tau)*long/total
	}
	return pr
}

// Fare: Fahrpreis je Fahrgast und Teilstrecke in Euro (Grundpreis + Kilometer Luftlinie).
// Die Luftlinie zählt, nicht der gefahrene Umweg – Fahrgäste zahlen für ihr Ziel.
// Abgestimmt so, dass ein Einsteigerzug im regelmäßigen Betrieb seinen Preis in etwa 1–1,5 echten
// Stunden einfährt (siehe cmd/econsim).
func Fare(km float64) float64 { return FareBase + 0.8*km }

// forEachFar ruft fn für Paare von Fernverkehrshalten jenseits von maxDistKm auf (die näheren
// kommen schon über forEachNear). Fernverkehrshalte sind wenige, daher jeder mit jedem.
func forEachFar(list []*node, fn func(a, d *node, km float64)) {
	var far []*node
	for _, n := range list {
		if n.LongDistance && n.Mode == "rail" {
			far = append(far, n)
		}
	}
	for _, a := range far {
		for _, d := range far {
			if d == a {
				continue
			}
			if km := Kilometers(a.Station, d.Station); km > maxDistKm["rail"] && km <= LongMaxKm {
				fn(a, d, km)
			}
		}
	}
}

// forEachNear ruft fn für alle Paare verschiedener Stationen derselben Verkehrsart in Reichweite
// (maxDistKm) auf – über ein Raster statt jede mit jeder: Bei ganz Deutschland (13.700 Stationen)
// dauerte das sonst über eine Minute.
func forEachNear(list []*node, fn func(a, d *node, km float64)) {
	const k = 4 // Zelle = Reichweite / k; gesucht wird ±k Zellen
	byMode := map[string][]*node{}
	for _, n := range list {
		byMode[n.Mode] = append(byMode[n.Mode], n)
	}
	for mode, ns := range byMode {
		maxKm := maxDistKm[mode]
		if maxKm <= 0 {
			continue
		}
		latC := maxKm / 111.32 / k
		lonC := maxKm / (111.32 * 0.5) / k // breit genug bis 60° Breite (cos 60° = 0,5)
		cell := func(n *node) [2]int {
			return [2]int{int(math.Floor(n.Lon / lonC)), int(math.Floor(n.Lat / latC))}
		}
		grid := map[[2]int][]*node{}
		for _, n := range ns {
			c := cell(n)
			grid[c] = append(grid[c], n)
		}
		for _, a := range ns {
			c := cell(a)
			for dx := -k; dx <= k; dx++ {
				for dy := -k; dy <= k; dy++ {
					for _, d := range grid[[2]int{c[0] + dx, c[1] + dy}] {
						if d == a {
							continue
						}
						if km := Kilometers(a.Station, d.Station); km <= maxKm {
							fn(a, d, km)
						}
					}
				}
			}
		}
	}
}
