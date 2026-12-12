package main

import (
	"encoding/binary"
	"encoding/json"
	"math"
	"testing"

	"trainsimulator/internal/network"
)

// Aufbau des Binärblocks: Kopf, Metadaten, Arrays auf 8 Byte ausgerichtet, Knotenindex in Gleisstücken.
func TestEncodeChunk(t *testing.T) {
	nodes := []binNode{
		{ID: -158, Lon: 11.01, Lat: 50, Kind: "stop", Rev: true, Tile: -1, Full: true},
		{ID: 14414343403, Lon: 11, Lat: 50.5, Kind: "switch", Tile: -1, Full: true},
	}
	paths := []binPath{{ID: 7, From: 14414343403, To: -158, Length: 162.8, Railway: "rail", Name: "Saalbahn", Power: "ac", Construction: true}}
	b := encodeChunk("v1", 7, nodes, paths, []binTrans{{A: 15, B: 14, Kmh: 40}}, []binZone{{ID: 3, Name: "B", Nodes: []int64{-158}, Paths: []int32{7}}}, nil)
	if string(b[:4]) != "RTG3" {
		t.Fatalf("Kopf %q", b[:4])
	}
	le := binary.LittleEndian
	n := int(le.Uint32(b[4:]))
	var meta struct {
		V       string   `json:"v"`
		MaxPath int      `json:"maxPath"`
		Strings []string `json:"strings"`
		N       []int    `json:"n"`
		Zones   [][]any  `json:"zones"`
	}
	if err := json.Unmarshal(b[8:8+n], &meta); err != nil {
		t.Fatal(err)
	}
	if meta.V != "v1" || meta.MaxPath != 7 || meta.N[0] != 2 || meta.N[1] != 1 || meta.N[2] != 1 || len(meta.Zones) != 1 {
		t.Fatalf("Metadaten %+v", meta)
	}
	off := (8 + n + 7) / 8 * 8
	f64 := func(i int) float64 { return math.Float64frombits(le.Uint64(b[off+8*i:])) }
	if f64(0) != -158 || f64(1) != 14414343403 {
		t.Errorf("Knoten-ids %v %v", f64(0), f64(1))
	}
	off += 16 // ids
	if f64(0) != 11.01 {
		t.Errorf("Länge %v", f64(0))
	}
	off += 16 + 16 // lon, lat
	off += 8       // Kachel (2×i32)
	off += 8       // Art (2×u16, aufgefüllt)
	off += 8       // Wenden
	off += 8       // vollständig
	if id := int32(le.Uint32(b[off:])); id != 7 {
		t.Errorf("Gleisstück-id %d", id)
	}
	off += 8
	if from := le.Uint32(b[off:]); from != 1 {
		t.Errorf("von = Knotenindex %d, erwartet 1", from)
	}
	if len(b)%8 != 0 {
		t.Errorf("Länge %d nicht auf 8 aufgefüllt", len(b))
	}
}

// Kacheln: vollständige Knoten der Zelle, angrenzende Gleisstücke, Endknoten jenseits der Grenze als Stummel.
func TestBuildTiles(t *testing.T) {
	n := &binNet{Version: "v", MaxPath: 2,
		Nodes: []binNode{{ID: 1, Lon: 10.1, Lat: 50.1, Kind: "stop"}, {ID: 2, Lon: 10.2, Lat: 50.1, Kind: "switch"}, {ID: 3, Lon: 10.6, Lat: 50.1, Kind: "stop"}},
		Paths: []binPath{{ID: 1, From: 1, To: 2, Length: 100}, {ID: 2, From: 2, To: 3, Length: 400}},
		Trans: []binTrans{{Node: 2, A: 1*2 + 1, B: 2 * 2}},
		Zones: []binZone{{ID: 9, Name: "Z", Nodes: []int64{2, 3}, Paths: []int32{2}}},
		Stops: []binStop{{ID: 5, Node: 3, Station: "Ost", Lon: 10.6, Lat: 50.1}},
	}
	tiles := buildTiles(n)
	a, b := tileKey(10.1, 50.1), tileKey(10.6, 50.1)
	if a == b || len(tiles) != 2 {
		t.Fatalf("Kacheln %v (a=%d, b=%d)", len(tiles), a, b)
	}
	meta := func(blk []byte) (m struct {
		N     []int   `json:"n"`
		Zones [][]any `json:"zones"`
		Stops [][]any `json:"stops"`
	}) {
		l := int(binary.LittleEndian.Uint32(blk[4:]))
		if err := json.Unmarshal(blk[8:8+l], &m); err != nil {
			t.Fatal(err)
		}
		return
	}
	ma, mb := meta(tiles[a]), meta(tiles[b])
	// West: Knoten 1, 2 vollständig + 3 als Stummel; beide Gleisstücke; Übergang an Knoten 2
	if ma.N[0] != 3 || ma.N[1] != 2 || ma.N[2] != 1 || len(ma.Stops) != 0 {
		t.Errorf("West: %v, %d Halte", ma.N, len(ma.Stops))
	}
	// Ost: Knoten 3 + Stummel 2; nur Gleisstück 2; Halt an Knoten 3
	if mb.N[0] != 2 || mb.N[1] != 1 || mb.N[2] != 0 || len(mb.Stops) != 1 {
		t.Errorf("Ost: %v, %d Halte", mb.N, len(mb.Stops))
	}
	// Bereich in beiden Kacheln, mit beiden Kacheln
	if len(ma.Zones) != 1 || len(mb.Zones) != 1 || len(ma.Zones[0][4].([]any)) != 2 {
		t.Errorf("Bereich: %v / %v", ma.Zones, mb.Zones)
	}
}

// Weichengeschwindigkeit je Übergang: abzweigend nach Winkel oder Gleisart; im Gleiswechsel mit eigener
// Angabe gilt die, sonst 40 km/h.
func TestMarkSwitches(t *testing.T) {
	mk := func(id int32, from, to int64, name, service string, v float64) binPath {
		return binPath{ID: id, From: from, To: to, Name: name, Service: service,
			net: &network.Path{ID: int(id), From: from, To: to, Length: 100, Railway: "rail", Name: name, Service: service, Maxspeed: v}}
	}
	paths := []binPath{
		mk(1, 1, 2, "A–B", "", 300), mk(2, 2, 3, "A–B", "", 300), mk(3, 2, 4, "", "crossover", 130),
		mk(4, 4, 5, "A–B", "", 300), mk(5, 6, 4, "A–B", "", 300), mk(6, 3, 7, "A–C", "", 160), mk(7, 3, 8, "", "siding", 0),
	}
	end := func(id, e int32) int32 { return id*2 + e }
	trans := []binTrans{
		{A: end(1, 1), B: end(2, 0)}, // Südgleis geradeaus
		{A: end(1, 1), B: end(3, 0)}, // in den Gleiswechsel (Winkel kaum messbar)
		{A: end(3, 1), B: end(4, 0)}, // aus dem Gleiswechsel aufs Nordgleis
		{A: end(5, 1), B: end(4, 0)}, // Nordgleis geradeaus
		{A: end(2, 1), B: end(6, 0)}, // Abzweig auf eine andere Strecke, deutlicher Winkel
		{A: end(2, 1), B: end(7, 0)}, // ins Überholgleis ohne Angabe
	}
	markSwitches(paths, trans, []float64{179.5, 179, 179, 179.8, 170, 179.6})
	want := []uint16{0, 130, 130, 0, 40, 40}
	for i, w := range want {
		if trans[i].Kmh != w {
			t.Errorf("Übergang %d: %d km/h, erwartet %d", i, trans[i].Kmh, w)
		}
	}
}
