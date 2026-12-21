// Package topology baut aus den rohen OSM-Gleisen ein befahrbares Netz:
// Knoten (Weichen, Kreuzungen, Haltepositionen, Gleisenden …), Pfade zwischen diesen
// Knoten, erlaubte Übergänge an den Knoten, Stationen mit Haltepositionen und Signale.
package topology

import (
	"strconv"
	"strings"

	"trainsimulator/internal/demand"
	"trainsimulator/internal/geo"
	"trainsimulator/internal/network"
	"trainsimulator/internal/osmdata"
)

// NodeKind beschreibt, warum ein Knoten ein Pfad-Ende ist.
type NodeKind string

const (
	KindSwitch   NodeKind = "switch"   // Weiche (getaggt oder implizit: ≥3 Gleise)
	KindCrossing NodeKind = "crossing" // Kreuzung ohne Abbiegemöglichkeit
	KindSlip     NodeKind = "slip"     // Kreuzungsweiche (einfach/doppelt)
	KindEnd      NodeKind = "end"      // Prellbock oder Gleisende
	KindBorder   NodeKind = "border"   // Gleis verlässt das Importgebiet
	KindStop     NodeKind = "stop"     // Halteposition
	KindJoint    NodeKind = "joint"    // Wechsel der Gleiseigenschaften (z. B. Spurweite) oder Ringschluss
)

// Node ist ein Knoten, an dem Pfade beginnen bzw. enden.
type Node struct {
	ID         int64 // OSM-Node-ID; erzeugte Knoten haben negative IDs
	Kind       NodeKind
	Point      geo.Point
	Degree     int  // Anzahl angeschlossener Gleisstücke
	CanReverse bool // Richtungswechsel erlaubt (Halteposition, Gleisende)
	Tagged     bool // Knotentyp stammt aus einem OSM-Tag (statt aus der Geometrie abgeleitet)
}

// TrackAttrs sind die Gleiseigenschaften eines Pfades (aus den OSM-Tags).
type TrackAttrs struct {
	Railway     string // rail, light_rail, tram, narrow_gauge, subway, monorail (Schwebebahn)
	Gauge       string
	Electrified string
	Voltage     string
	Service     string // leer = Strecken-/Hauptgleis
	Usage       string
	Maxspeed    string
	Name        string
	Ref         string
	// RailContact: Stromschiene – von oben (top), seitlich (side) oder unten (bottom) bestrichen
	// (OSM electrified:rail; leer = unbekannt oder keine Stromschiene)
	RailContact string
	// Profile: Lichtraumprofil der U-Bahn (siehe network.ProfileWidth) bzw. System der Schwebebahn
	// (network.HangingSystems); leer = unbekannt
	Profile string
	// Construction: Baustellengleis (siehe construction.go) – eigener Pfad, Langsamfahrstelle
	Construction bool
	// Protection: Zugsicherung laut OSM (railway:etcs, railway:lzb, railway:pzb), z. B. "etcs;pzb"
	// (siehe network.ParseSignals; leer = nichts getaggt)
	Protection string
}

func attrsFromTags(t map[string]string) TrackAttrs {
	railway := wayRailway(t)
	a := TrackAttrs{
		Railway:     railway,
		Gauge:       t["gauge"],
		Electrified: t["electrified"],
		Voltage:     t["voltage"],
		Service:     t["service"],
		Usage:       t["usage"],
		Maxspeed:    t["maxspeed"],
		Name:        t["name"],
		Ref:         t["ref"],

		Construction: t[ConstructionTag] == "yes",
		Protection:   network.ProtectionFromTags(t),
	}
	if strings.Contains(a.Electrified, "rail") {
		switch c := t["electrified:rail"]; c {
		case "top", "side", "bottom":
			a.RailContact = c
		}
	}
	switch railway {
	case "subway":
		a.Profile = network.ProfileFromTags(t["loading_gauge"], t["operator"])
	case "monorail":
		a.Profile = network.HangingSystemFromTags(t)
	}
	return a
}

// wayRailway: Gleisart eines OSM-Ways für das Spiel. U-Bahn-Strecken mit Fahrdraht und ohne
// Stromschiene sind Stadtbahn (Frankfurt, Hannover, Köln, Stuttgart: Straßenbahnfahrzeuge im
// Tunnel) – sie zählen als light_rail. Siehe auch network.EffectiveRailway.
func wayRailway(t map[string]string) string {
	r := t["railway"]
	if r == "subway" {
		e := t["electrified"]
		if strings.Contains(e, "contact_line") && !strings.Contains(e, "rail") {
			return "light_rail"
		}
	}
	return network.EffectiveRailway(r, t["gauge"])
}

// topoKey enthält die Eigenschaften, deren Wechsel einen Pfad beendet.
func (a TrackAttrs) topoKey() string {
	return a.Railway + "|" + a.Gauge + "|" + a.Service + "|" + a.Electrified + "|" + a.RailContact + "|" + a.Profile + "|" +
		strconv.FormatBool(a.Construction) + "|" + a.Protection
}

// gaugesCompatible prüft, ob es mindestens eine gemeinsame Spurweite gibt.
// Fehlt die Angabe auf einer Seite, nehmen wir Kompatibilität an.
func gaugesCompatible(a, b string) bool {
	if a == "" || b == "" {
		return true
	}
	for _, ga := range strings.Split(a, ";") {
		for _, gb := range strings.Split(b, ";") {
			if strings.TrimSpace(ga) == strings.TrimSpace(gb) {
				return true
			}
		}
	}
	return false
}

// Path ist ein Gleisstück zwischen zwei Knoten, ohne Verzweigung dazwischen.
type Path struct {
	ID       int
	From, To int64 // Knoten-IDs
	NodeIDs  []int64
	Points   []geo.Point
	Cum      []float64 // Entfernung vom Pfadanfang bis zum i-ten Punkt
	Length   float64
	Attrs    TrackAttrs
	WayIDs   []int64
	Speeds   []network.SpeedSeg // Höchstgeschwindigkeit je Abschnitt und Richtung (aus jedem OSM-Way)

	segWays    []*osmdata.Way // OSM-Way des Abschnitts i → i+1
	segForward []bool         // läuft der Abschnitt in Richtung des OSM-Ways?
}

// PathEnd bezeichnet ein Ende eines Pfades: End 0 = Anfang (From), 1 = Ende (To).
type PathEnd struct {
	Path int
	End  int
}

// Transition ist ein erlaubter Übergang zwischen zwei Pfad-Enden an einem Knoten.
// Übergänge gelten in beide Fahrtrichtungen.
type Transition struct {
	Node  int64
	A, B  PathEnd
	Angle float64 // 180° = geradeaus
}

// Station gruppiert Haltepositionen (Bahnhof, Haltepunkt, Straßenbahnhaltestelle).
type Station struct {
	ID      int
	OSMType string // node, way, relation – leer, wenn nur aus Haltepositionen abgeleitet
	OSMID   int64
	Name    string
	Mode    string // rail, tram, subway oder monorail
	Point   geo.Point

	// Stationskategorie 1–7, 0 = unbekannt: DB-Preisklasse aus OSM (railway:station_category), außerhalb
	// Deutschlands ihr Gegenstück (cmd/importer/categories.go).
	Category int
	// Halt: reiner Haltepunkt (railway=halt) – zählt jenseits der Grenze nur als Ersatz-Übergabebahnhof.
	Halt bool
	// Größe (siehe internal/demand), vom Importer nachträglich gesetzt.
	Residents, Jobs, Leisure, SizeScore float64
	TopLeisure                          string
	SizeClass                           int
	// Veranstaltungsorte im Umkreis (Messe, Halle, Stadion) – für den Veranstaltungskalender
	Venues []demand.Venue

	// Güterkunde (Kind = "freight"): Kundenart und Fläche. Sonst leer.
	// Übergabebahnhof (Kind = "handover", siehe world.go): Handover = passengers | all.
	Kind          string
	Handover      string
	FreightCat    string
	FreightAreaHa float64
	// YardKm: Rangiergleise (km) außerhalb von Werksflächen, die diesem Personenbahnhof zugeordnet
	// sind (yards.go) – der Server macht große Rangierbahnhöfe zu Umschlagplätzen.
	YardKm float64
	// Ferry: Inseln, deren Fährgäste hier umsteigen (Fährhafen, internal/ferry), die größte zuerst.
	Ferry []string
}

// JoinFerry und SplitFerry: Inseln eines Fährhafens als eine Spalte (net.station.ferry).
func JoinFerry(islands []string) string { return strings.Join(islands, "|") }

func SplitFerry(s string) []string {
	if s == "" {
		return nil
	}
	return strings.Split(s, "|")
}

// Quellen einer Halteposition – entspricht der Fallback-Kette.
const (
	SourceOSM       = "osm"       // public_transport=stop_position o. ä. direkt am Gleis
	SourcePlatform  = "platform"  // aus einem Bahnsteig auf das Gleis projiziert
	SourceGenerated = "generated" // aus dem Bahnhofspunkt erzeugt
	SourceFreight   = "freight"   // Ladestelle am Ende eines Anschlussgleises (Güterkunde)
)

type StopPosition struct {
	ID       int
	Station  int
	Node     int64
	Source   string
	TrackRef string
	Name     string
	OSMID    int64 // OSM-Objekt, aus dem die Position stammt (Node, Bahnsteig oder Station)
	OSMType  string
	Point    geo.Point
}

// Signal steht an einer Stelle eines Pfades und gilt für eine Fahrtrichtung.
type Signal struct {
	ID        int
	Path      int
	Offset    float64 // Meter ab Pfadanfang
	Direction int     // +1 = in Pfadrichtung, -1 = gegen die Pfadrichtung
	Source    string  // osm oder virtual
	Block     bool    // begrenzt einen Blockabschnitt (Haupt-/Kombinationssignal)
	Type      string
	Ref       string
	OSMID     int64
	Point     geo.Point
}

// Issue ist eine Auffälligkeit, die wir beim Import gefunden haben.
type Issue struct {
	Kind    string
	Message string
	OSMType string
	OSMID   int64
	Point   geo.Point
}

// Network ist das Ergebnis des Imports.
type Network struct {
	Region      string // Importgebiet (-region), steht in net.import_meta
	Nodes       map[int64]*Node
	Paths       []*Path
	Transitions []Transition
	Stations    []*Station
	Stops       []*StopPosition
	Signals     []*Signal
	Zones       []*Zone
	Issues      []Issue
	Stats       map[string]int
}
