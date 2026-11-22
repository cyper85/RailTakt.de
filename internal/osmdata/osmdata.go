// Package osmdata lädt eine (vorgefilterte) OSM-PBF-Datei vollständig in den Speicher.
//
// Die Datei enthält nach scripts/prepare-data.sh nur bahnrelevante Objekte, daher
// passt sie problemlos in den Arbeitsspeicher. Wir übernehmen bewusst nur die Felder,
// die wir brauchen, in eigene, einfache Typen – so bleibt der Rest des Codes
// unabhängig von der OSM-Bibliothek.
package osmdata

import (
	"context"
	"fmt"
	"os"
	"runtime"

	"github.com/paulmach/osm"
	"github.com/paulmach/osm/osmpbf"

	"trainsimulator/internal/geo"
)

type Node struct {
	ID    int64
	Point geo.Point
	Tags  map[string]string
}

type Way struct {
	ID      int64
	NodeIDs []int64
	Tags    map[string]string
}

type Member struct {
	Type string // "node", "way" oder "relation"
	Ref  int64
	Role string
}

type Relation struct {
	ID      int64
	Members []Member
	Tags    map[string]string
}

// Data hält alle geladenen Objekte, jeweils nach OSM-ID.
type Data struct {
	Nodes     map[int64]*Node
	Ways      map[int64]*Way
	Relations map[int64]*Relation
}

// Load liest die PBF-Datei unter path.
func Load(path string) (*Data, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	// defer führt f.Close() aus, sobald Load zurückkehrt – egal auf welchem Weg.
	defer f.Close()

	data := &Data{
		Nodes:     make(map[int64]*Node),
		Ways:      make(map[int64]*Way),
		Relations: make(map[int64]*Relation),
	}

	// Der Scanner dekodiert die PBF-Blöcke parallel auf allen CPU-Kernen.
	scanner := osmpbf.New(context.Background(), f, runtime.GOMAXPROCS(-1))
	defer scanner.Close()

	for scanner.Scan() {
		// Type-Switch: je nach konkretem Typ des Objekts einen anderen Zweig ausführen.
		switch o := scanner.Object().(type) {
		case *osm.Node:
			data.Nodes[int64(o.ID)] = &Node{
				ID:    int64(o.ID),
				Point: geo.Point{Lon: o.Lon, Lat: o.Lat},
				Tags:  tagMap(o.Tags),
			}
		case *osm.Way:
			ids := make([]int64, len(o.Nodes))
			for i, wn := range o.Nodes {
				ids[i] = int64(wn.ID)
			}
			data.Ways[int64(o.ID)] = &Way{ID: int64(o.ID), NodeIDs: ids, Tags: tagMap(o.Tags)}
		case *osm.Relation:
			members := make([]Member, len(o.Members))
			for i, m := range o.Members {
				members[i] = Member{Type: string(m.Type), Ref: m.Ref, Role: m.Role}
			}
			data.Relations[int64(o.ID)] = &Relation{ID: int64(o.ID), Members: members, Tags: tagMap(o.Tags)}
		}
	}
	if err := scanner.Err(); err != nil {
		return nil, fmt.Errorf("PBF lesen: %w", err)
	}
	return data, nil
}

func tagMap(tags osm.Tags) map[string]string {
	if len(tags) == 0 {
		return nil // eine nil-Map kann man in Go gefahrlos lesen, sie liefert immer ""
	}
	return tags.Map()
}

// WayPoints liefert die Koordinaten eines Ways.
func (d *Data) WayPoints(w *Way) []geo.Point {
	pts := make([]geo.Point, 0, len(w.NodeIDs))
	for _, id := range w.NodeIDs {
		if n, ok := d.Nodes[id]; ok {
			pts = append(pts, n.Point)
		}
	}
	return pts
}
