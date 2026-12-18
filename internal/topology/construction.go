package topology

import (
	"maps"
	"strconv"

	"trainsimulator/internal/network"
)

// Baustellen (Dez. 2026, „Variante B“): Gleise im Bau bzw. in Sanierung (railway=construction +
// construction=tram, oder construction:railway=tram) werden befahrbar importiert – als Baustelle
// gekennzeichnet (Karte gestrichelt, Hinweis im Planer) und mit Langsamfahrstelle. In OSM sieht eine
// Sanierung genauso aus wie eine Neubaustrecke; ohne sie zerfällt z. B. das Leipziger Straßenbahnnetz
// während großer Bauarbeiten in Stücke. Ist die Baustelle in OSM fertig, wird beim nächsten Import ein
// normales Gleis daraus.

// ConstructionTag markiert im Importer ein Baustellengleis (nur intern, kein OSM-Schlüssel).
const ConstructionTag = "railtakt:construction"

// ConstructionSpeed: Höchstgeschwindigkeit auf Baustellengleisen (km/h) je Gleisart.
var ConstructionSpeed = map[string]float64{"tram": 20, "light_rail": 20, "narrow_gauge": 30, "rail": 40, "subway": 30, "monorail": 20}

// constructionRailway: Gleisart eines Baustellengleises ("" = keins). Standseilbahnen nicht.
func constructionRailway(t map[string]string) string {
	if t["area"] == "yes" {
		return ""
	}
	ok := func(v string) bool { return trackTypes[v] && v != "funicular" }
	switch t["railway"] {
	case "construction":
		if v := t["construction"]; ok(v) {
			return v
		}
		if v := t["construction:railway"]; ok(v) {
			return v
		}
	case "":
		if v := t["construction:railway"]; ok(v) {
			return v
		}
	}
	return ""
}

// stopLifecycleKeys: Haltestellen-Schlüssel, die an Baustellen oft mit Präfix getaggt sind
// (disused:public_transport=stop_position). Auf Baustellengleisen gelten sie wie ohne Präfix.
var stopLifecycleKeys = []string{"railway", "public_transport", "name", "ref", "tram", "train", "light_rail", "local_ref"}

// activateConstruction macht Baustellengleise zu befahrbaren Gleisen (vor selectTracks).
func (b *builder) activateConstruction() {
	onSite := map[int64]bool{}
	for _, w := range b.data.Ways {
		r := constructionRailway(w.Tags)
		if r == "" {
			continue
		}
		t := maps.Clone(w.Tags)
		t["railway"] = r
		t[ConstructionTag] = "yes"
		limit := ConstructionSpeed[r]
		for _, k := range []string{"maxspeed", "maxspeed:forward", "maxspeed:backward"} {
			v := network.ParseMaxspeed(t[k])
			if (k == "maxspeed" && v == 0) || v > limit {
				t[k] = strconv.FormatFloat(limit, 'f', -1, 64)
			}
		}
		w.Tags = t
		for _, n := range w.NodeIDs {
			onSite[n] = true
		}
		b.issueCount["construction_track"]++
	}
	// Haltestellen auf Baustellengleisen: Lebenszyklus-Präfix ignorieren – aber nur dort, sonst kämen
	// echte stillgelegte Haltepunkte zurück.
	for id := range onSite {
		n := b.data.Nodes[id]
		if n == nil {
			continue
		}
		var t map[string]string
		for _, prefix := range []string{"disused:", "construction:"} {
			for _, k := range stopLifecycleKeys {
				v, ok := n.Tags[prefix+k]
				if !ok || n.Tags[k] != "" {
					continue
				}
				if t == nil {
					t = maps.Clone(n.Tags)
				}
				if t[k] == "" {
					t[k] = v
				}
			}
		}
		if t != nil {
			n.Tags = t
		}
	}
}
