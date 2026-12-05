package main

// Netz-Kacheln: Der Browser lädt die Topologie nicht mehr am Stück, sondern in Rasterzellen von
// tileCell Grad (in Deutschland rund 35 × 55 km) – nur, was er gerade braucht (Planer, Bahnhofsbereich,
// Zuglauf). Damit hängen Startzeit und Speicher nicht mehr an der Größe des Netzes.
//
// Eine Kachel ist ein Block wie in graphbin.go:
//   - vollständig: die Knoten, die in der Zelle liegen, samt Anschlüssen und Übergängen;
//   - alle Gleisstücke an diesen Knoten; deren andere Enden als unvollständige Knoten (mit ihrer Kachel);
//   - Haltepositionen an den Knoten der Zelle; Bahnhofsbereiche mit Knoten in der Zelle (mit allen ihren Kacheln).
//
// GET  /api/net                  {"v": Netzstand, "cell": Zellgröße}
// GET  /api/net/{v}/{Kachel}     Block (gezippt, unbegrenzt zwischenspeicherbar; anderer Netzstand: 404)
// POST /api/net/lookup           {"paths": [...], "nodes": [...]} → Block mit diesen Gleisstücken und Knoten
//                                (unvollständig) – für fahrende Züge, Zugläufe und Basen ohne ganze Kacheln.

import (
	"bytes"
	"compress/gzip"
	"context"
	"log"
	"math"
	"net/http"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	"trainsimulator/internal/network"
)

const tileCell = 0.5 // Grad

// tileKey: Kachel eines Punkts (Zeile·Spalten + Spalte).
func tileKey(lon, lat float64) int32 {
	cols := int32(math.Round(360 / tileCell))
	tx := int32(math.Floor((lon + 180) / tileCell))
	ty := int32(math.Floor((lat + 90) / tileCell))
	return ty*cols + tx
}

// buildTiles teilt das Netz in Kacheln (Ergebnis ungezippt).
func buildTiles(n *binNet) map[int32][]byte {
	nodeAt := make(map[int64]int, len(n.Nodes))
	for i := range n.Nodes {
		x := &n.Nodes[i]
		x.Tile = tileKey(x.Lon, x.Lat)
		nodeAt[x.ID] = i
	}
	type tile struct {
		nodes []int // vollständige Knoten (Index in n.Nodes)
		paths []int
		trans [][2]int32
		zones []binZone
		stops []binStop
	}
	tiles := map[int32]*tile{}
	get := func(k int32) *tile {
		t := tiles[k]
		if t == nil {
			t = &tile{}
			tiles[k] = t
		}
		return t
	}
	for i, x := range n.Nodes {
		get(x.Tile).nodes = append(get(x.Tile).nodes, i)
	}
	for j, p := range n.Paths {
		a, okA := nodeAt[p.From]
		b, okB := nodeAt[p.To]
		if !okA || !okB {
			continue
		}
		ta, tb := n.Nodes[a].Tile, n.Nodes[b].Tile
		get(ta).paths = append(get(ta).paths, j)
		if tb != ta {
			get(tb).paths = append(get(tb).paths, j)
		}
	}
	for _, t := range n.Trans {
		if i, ok := nodeAt[t.Node]; ok {
			k := n.Nodes[i].Tile
			get(k).trans = append(get(k).trans, [2]int32{t.A, t.B})
		}
	}
	for _, z := range n.Zones {
		seen := map[int32]bool{}
		for _, id := range z.Nodes {
			if i, ok := nodeAt[id]; ok && !seen[n.Nodes[i].Tile] {
				seen[n.Nodes[i].Tile] = true
				z.Tiles = append(z.Tiles, n.Nodes[i].Tile)
			}
		}
		for _, k := range z.Tiles {
			get(k).zones = append(get(k).zones, z)
		}
	}
	for _, s := range n.Stops {
		if i, ok := nodeAt[s.Node]; ok {
			k := n.Nodes[i].Tile
			get(k).stops = append(get(k).stops, s)
		}
	}
	out := make(map[int32][]byte, len(tiles))
	for k, t := range tiles {
		nodes := make([]binNode, 0, len(t.nodes))
		in := map[int64]bool{}
		for _, i := range t.nodes {
			nodes = append(nodes, n.Nodes[i])
			in[n.Nodes[i].ID] = true
		}
		paths := make([]binPath, 0, len(t.paths))
		for _, j := range t.paths {
			p := n.Paths[j]
			paths = append(paths, p)
			for _, id := range []int64{p.From, p.To} {
				if !in[id] {
					in[id] = true
					stub := n.Nodes[nodeAt[id]]
					stub.Full = false
					nodes = append(nodes, stub)
				}
			}
		}
		out[k] = encodeChunk(n.Version, n.MaxPath, nodes, paths, t.trans, t.zones, t.stops)
	}
	return out
}

// netTiles: Kacheln des aktuellen Netzstands, gezippt im Speicher.
type netTiles struct {
	pool    *pgxpool.Pool
	mu      sync.Mutex
	version string
	maxPath int32
	tiles   map[int32][]byte
	empty   []byte // Kachel ohne Netz
}

func netVersion(ctx context.Context, pool *pgxpool.Pool) (string, error) {
	var v string
	err := pool.QueryRow(ctx, `SELECT coalesce((SELECT value::text FROM net.import_meta WHERE key = 'imported_at'), '')`).Scan(&v)
	return v, err
}

func gzipBytes(b []byte) []byte {
	var buf bytes.Buffer
	zw, _ := gzip.NewWriterLevel(&buf, gzip.DefaultCompression)
	zw.Write(b)
	zw.Close()
	return buf.Bytes()
}

// current: Kacheln zum aktuellen Netzstand (nach einem Import neu gebaut).
func (t *netTiles) current(ctx context.Context) (*netTiles, error) {
	v, err := netVersion(ctx, t.pool)
	if err != nil {
		return nil, err
	}
	t.mu.Lock()
	defer t.mu.Unlock()
	if t.tiles == nil || t.version != v {
		t0 := time.Now()
		n, err := loadBinNet(ctx, t.pool)
		if err != nil {
			return nil, err
		}
		raw := buildTiles(n)
		tiles := make(map[int32][]byte, len(raw))
		size, gz := 0, 0
		for k, b := range raw {
			tiles[k] = gzipBytes(b)
			size += len(b)
			gz += len(tiles[k])
		}
		t.version, t.maxPath, t.tiles = n.Version, n.MaxPath, tiles
		t.empty = gzipBytes(encodeChunk(n.Version, n.MaxPath, nil, nil, nil, nil, nil))
		log.Printf("Netz-Kacheln vorbereitet: %d Kacheln, %d kB, gezippt %d kB (%v)", len(tiles), size/1024, gz/1024,
			time.Since(t0).Round(time.Millisecond))
	}
	return t, nil
}

// serveGz: gezippten Block ausliefern (ungezippt, wenn der Browser kein gzip kann).
func serveGz(w http.ResponseWriter, r *http.Request, gz []byte) {
	w.Header().Set("Content-Type", "application/octet-stream")
	if strings.Contains(r.Header.Get("Accept-Encoding"), "gzip") {
		w.Header().Set("Content-Encoding", "gzip")
		w.Write(gz)
		return
	}
	zr, err := gzip.NewReader(bytes.NewReader(gz))
	if err != nil {
		writeRaw(w, nil, err)
		return
	}
	var out bytes.Buffer
	out.ReadFrom(zr)
	w.Write(out.Bytes())
}

func registerNetTileAPI(mux *http.ServeMux, pool *pgxpool.Pool) {
	nt := &netTiles{pool: pool}
	go func() { // beim Start vorbereiten
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Minute)
		defer cancel()
		if _, err := nt.current(ctx); err != nil {
			log.Printf("Netz-Kacheln: %v", err)
		}
	}()

	mux.HandleFunc("GET /api/net", func(w http.ResponseWriter, r *http.Request) {
		t, err := nt.current(r.Context())
		if err != nil {
			serverError(w, err)
			return
		}
		w.Header().Set("Cache-Control", "no-cache")
		writeJSON(w, http.StatusOK, map[string]any{"v": t.version, "cell": tileCell, "maxPath": t.maxPath})
	})

	mux.HandleFunc("GET /api/net/{v}/{key}", func(w http.ResponseWriter, r *http.Request) {
		key, err := strconv.ParseInt(r.PathValue("key"), 10, 32)
		if err != nil {
			http.NotFound(w, r)
			return
		}
		t, err := nt.current(r.Context())
		if err != nil {
			serverError(w, err)
			return
		}
		t.mu.Lock()
		version, gz, empty := t.version, t.tiles[int32(key)], t.empty
		t.mu.Unlock()
		if r.PathValue("v") != version {
			http.Error(w, "anderer Netzstand", http.StatusNotFound) // der Browser lädt dann neu
			return
		}
		if gz == nil {
			gz = empty
		}
		w.Header().Set("Cache-Control", "public, max-age=31536000, immutable") // Netzstand steht in der Adresse
		serveGz(w, r, gz)
	})

	mux.HandleFunc("POST /api/net/lookup", func(w http.ResponseWriter, r *http.Request) {
		var req struct {
			Paths []int32 `json:"paths"`
			Nodes []int64 `json:"nodes"`
		}
		if !decode(w, r, &req) {
			return
		}
		if len(req.Paths)+len(req.Nodes) > 20000 {
			clientError(w, "höchstens 20.000 Gleisstücke und Knoten je Abruf")
			return
		}
		b, err := lookupChunk(r.Context(), pool, req.Paths, req.Nodes)
		if err != nil {
			serverError(w, err)
			return
		}
		w.Header().Set("Content-Type", "application/octet-stream")
		w.Write(b) // die gzip-Middleware komprimiert
	})
}

// lookupChunk: Block mit den gewünschten Gleisstücken (samt Endknoten) und Knoten, alle unvollständig.
func lookupChunk(ctx context.Context, pool *pgxpool.Pool, pathIDs []int32, nodeIDs []int64) ([]byte, error) {
	version, err := netVersion(ctx, pool)
	if err != nil {
		return nil, err
	}
	var maxPath int32
	if err := pool.QueryRow(ctx, `SELECT coalesce(max(id), 0) FROM net.path`).Scan(&maxPath); err != nil {
		return nil, err
	}
	var paths []binPath
	rows, err := pool.Query(ctx, `SELECT id, from_node, to_node, round(length_m::numeric, 1)::float8, `+network.RailwaySQL+`,
		coalesce(service, ''), coalesce(name, ''), `+powerSQL+`, construction FROM net.path WHERE id = ANY($1)`, pathIDs)
	if err != nil {
		return nil, err
	}
	want := map[int64]bool{}
	for _, id := range nodeIDs {
		want[id] = true
	}
	for rows.Next() {
		var x binPath
		if err := rows.Scan(&x.ID, &x.From, &x.To, &x.Length, &x.Railway, &x.Service, &x.Name, &x.Power, &x.Construction); err != nil {
			return nil, err
		}
		paths = append(paths, x)
		want[x.From], want[x.To] = true, true
	}
	if rows.Err() != nil {
		return nil, rows.Err()
	}
	ids := make([]int64, 0, len(want))
	for id := range want {
		ids = append(ids, id)
	}
	var nodes []binNode
	rows, err = pool.Query(ctx, `SELECT id, kind, can_reverse, ST_X(geom), ST_Y(geom) FROM net.node WHERE id = ANY($1)`, ids)
	if err != nil {
		return nil, err
	}
	for rows.Next() {
		var x binNode
		if err := rows.Scan(&x.ID, &x.Kind, &x.Rev, &x.Lon, &x.Lat); err != nil {
			return nil, err
		}
		x.Tile = tileKey(x.Lon, x.Lat)
		nodes = append(nodes, x)
	}
	if rows.Err() != nil {
		return nil, rows.Err()
	}
	// nur Gleisstücke, deren beide Knoten da sind
	have := map[int64]bool{}
	for _, x := range nodes {
		have[x.ID] = true
	}
	kept := paths[:0]
	for _, p := range paths {
		if have[p.From] && have[p.To] {
			kept = append(kept, p)
		}
	}
	return encodeChunk(version, maxPath, nodes, kept, nil, nil, nil), nil
}
