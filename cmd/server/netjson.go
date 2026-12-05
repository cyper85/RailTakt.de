package main

// Große, nur vom Import abhängige Antworten (/api/graph, /api/layer/stops) einmal je Netzstand bauen und
// fertig komprimiert im Speicher halten. Mit ganz Deutschland braucht allein die Abfrage des Graphen
// mehrere Sekunden und die Antwort ist gezippt rund 10 MB groß. Mit ETag lädt der Browser sie beim
// nächsten Start gar nicht erst neu (304), solange kein neuer Import kommt.

import (
	"bytes"
	"compress/gzip"
	"context"
	"crypto/sha1"
	"encoding/hex"
	"io"
	"log"
	"net/http"
	"strings"
	"sync"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
)

// precompressed: Pfade, die ihre Antwort selbst komprimieren (die gzip-Middleware lässt sie aus).
var precompressed = map[string]bool{"/api/graph": true, "/api/graph.json": true, "/api/layer/stops": true}

// isPrecompressed: dazu die Netz-Kacheln (GET /api/net/{v}/{key}, schon gezippt vorbereitet).
func isPrecompressed(path string) bool {
	return precompressed[path] || strings.HasPrefix(path, "/api/net/") && path != "/api/net/lookup"
}

type netJSONEntry struct {
	mu      sync.Mutex
	version string
	etag    string
	gz      []byte
}

type netJSON struct {
	pool    *pgxpool.Pool
	mu      sync.Mutex
	entries map[string]*netJSONEntry
}

func newNetJSON(pool *pgxpool.Pool) *netJSON {
	return &netJSON{pool: pool, entries: map[string]*netJSONEntry{}}
}

// get: komprimierte Antwort und ETag für den aktuellen Netzstand; build fragt die Datenbank ab.
func (n *netJSON) get(ctx context.Context, name string, build func(ctx context.Context) ([]byte, error)) (gz []byte, etag string, err error) {
	var version string
	if err := n.pool.QueryRow(ctx, `SELECT coalesce((SELECT value::text FROM net.import_meta WHERE key = 'imported_at'), '')`).Scan(&version); err != nil {
		return nil, "", err
	}
	n.mu.Lock()
	e := n.entries[name]
	if e == nil {
		e = &netJSONEntry{}
		n.entries[name] = e
	}
	n.mu.Unlock()
	e.mu.Lock() // gleichzeitige Anfragen warten auf denselben Aufbau
	defer e.mu.Unlock()
	if e.gz == nil || e.version != version {
		t0 := time.Now()
		body, err := build(ctx)
		if err != nil {
			return nil, "", err
		}
		var buf bytes.Buffer
		zw, _ := gzip.NewWriterLevel(&buf, gzip.DefaultCompression)
		zw.Write(body)
		zw.Close()
		sum := sha1.Sum(body)
		e.version, e.gz, e.etag = version, buf.Bytes(), `"`+hex.EncodeToString(sum[:8])+`"`
		log.Printf("%s vorbereitet: %d kB, gezippt %d kB (%v)", name, len(body)/1024, buf.Len()/1024, time.Since(t0).Round(time.Millisecond))
	}
	return e.gz, e.etag, nil
}

// serve: Antwort mit ETag ausliefern (304, wenn der Browser sie schon hat).
func (n *netJSON) serve(w http.ResponseWriter, r *http.Request, name string, build func(ctx context.Context) ([]byte, error)) {
	gz, etag, err := n.get(r.Context(), name, build)
	if err != nil {
		writeRaw(w, nil, err)
		return
	}
	h := w.Header()
	h.Set("ETag", etag)
	h.Set("Cache-Control", "no-cache") // immer nachfragen, aber bei gleichem Netzstand nur 304
	h.Set("Vary", "Accept-Encoding")
	if r.Header.Get("If-None-Match") == etag {
		w.WriteHeader(http.StatusNotModified)
		return
	}
	if strings.HasSuffix(name, "/api/graph") {
		h.Set("Content-Type", "application/octet-stream")
	} else {
		h.Set("Content-Type", "application/json")
	}
	if strings.Contains(r.Header.Get("Accept-Encoding"), "gzip") {
		h.Set("Content-Encoding", "gzip")
		w.Write(gz)
		return
	}
	zr, err := gzip.NewReader(bytes.NewReader(gz))
	if err != nil {
		writeRaw(w, nil, err)
		return
	}
	io.Copy(w, zr)
}

// warm: beim Start im Hintergrund vorbereiten, damit schon der erste Besucher nicht warten muss.
func (n *netJSON) warm(name string, build func(ctx context.Context) ([]byte, error)) {
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Minute)
		defer cancel()
		if _, _, err := n.get(ctx, name, build); err != nil {
			log.Printf("%s vorbereiten: %v", name, err)
		}
	}()
}
