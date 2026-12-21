// Der Server liefert das importierte Netz als GeoJSON, die Spiel-API und die
// statischen Seiten (Startseite, Netz-Inspektor, gebautes Spiel-Frontend).
//
//	docker compose up server   →   http://localhost:8080
package main

import (
	"compress/gzip"
	"context"
	"io"
	"log"
	"mime"
	"net/http"
	_ "net/http/pprof" // Profiler (nur DEV_MODE, Port 6060 im Docker-Netz)
	"os"
	"os/signal"
	"strings"
	"syscall"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	"trainsimulator/internal/game"
	"trainsimulator/internal/network"
	"trainsimulator/internal/store"
)

// layers: Name → SQL. Jede Abfrage liefert eine Zeile je Element mit der Spalte geom; daraus werden
// eine GeoJSON-FeatureCollection (/api/layer/{name}: ST_AsGeoJSON(t.*), alle Nicht-Geometrie-Spalten
// landen in "properties") und die Vektorkacheln des Netz-Inspektors (inspector.go).
var layers = map[string]string{
	"paths": `SELECT id, from_node, to_node, railway, gauge, electrified, voltage, rail_contact, profile, service, usage,
	                 maxspeed, name, ref, round(length_m::numeric, 1) AS length_m,
	                 array_to_json(osm_ways)::text AS osm_ways, construction, geom
	          FROM net.path`,
	"nodes": `SELECT id, kind, degree, can_reverse, tagged, geom FROM net.node WHERE kind <> 'stop'`,
	"stations": `SELECT s.id, s.osm_type, s.osm_id, s.name, s.mode,
	                    (SELECT count(*) FROM net.stop_position p WHERE p.station_id = s.id) AS stops,
	                    s.size_class, round(s.residents::numeric) AS residents, round(s.jobs::numeric) AS jobs,
	                    round(s.leisure::numeric) AS leisure, s.top_leisure, round(s.size_score::numeric) AS size_score,
	                    s.db_category, s.geom
	             FROM net.station s`,
	"stops": `SELECT p.id, p.station_id, s.name AS station, p.node_id, p.source, p.track_ref, p.osm_type, p.osm_id, p.geom
	          FROM net.stop_position p JOIN net.station s ON s.id = p.station_id`,
	"signals": `SELECT s.id, s.path_id, round(s.offset_m::numeric, 1) AS offset_m, s.direction, s.source, s.block,
	                   s.type, s.ref, s.osm_id,
	                   -- Blickrichtung des Signals (für die Pfeildarstellung im Viewer)
	                   degrees(ST_Azimuth(
	                     ST_LineInterpolatePoint(p.geom, greatest(0, least(1, (s.offset_m - 3 * s.direction) / nullif(p.length_m, 0)))),
	                     ST_LineInterpolatePoint(p.geom, greatest(0, least(1, (s.offset_m + 3 * s.direction) / nullif(p.length_m, 0))))
	                   )) AS bearing,
	                   s.geom
	            FROM net.signal s JOIN net.path p ON p.id = s.path_id`,
	// Auffälligkeiten des Imports; Gleise mit railway=rail, aber Schmalspurweite (network.EffectiveRailway)
	// meldet erst der Importer ab Nov. 2026 – für ältere Importe hier aus net.path ergänzt.
	"issues": `SELECT id, kind, message, osm_type, osm_id, geom FROM net.issue
	           UNION ALL
	           SELECT -id, 'railway_gauge', 'railway=rail, aber gauge=' || gauge || ' – als Schmalspurgleis gewertet',
	                  'way', osm_ways[1], ST_LineInterpolatePoint(geom, 0.5)
	           FROM net.path
	           WHERE (` + network.RailwaySQL + `) <> railway
	             AND NOT EXISTS (SELECT 1 FROM net.issue WHERE kind = 'railway_gauge')`,
	"zones": `SELECT id, name, switches, stops, ports, round(track_m::numeric) AS track_m, geom
	          FROM net.zone WHERE geom IS NOT NULL`,
}

func main() {
	ctx := context.Background()
	if serverRole() == rolePortal { // Anmeldung und Startseite für mehrere Welten (portal.go)
		runPortal(ctx)
		return
	}
	cfg, err := pgxpool.ParseConfig(os.Getenv("DATABASE_URL"))
	if err != nil {
		log.Fatal(err)
	}
	cfg.ConnConfig.Tracer = queryTracer{} // zählt Abfragen nur in Abschnitten mit withQueryStats
	pool, err := pgxpool.NewWithConfig(ctx, cfg)
	if err != nil {
		log.Fatal(err)
	}
	defer pool.Close()

	if err := store.MigrateGame(ctx, pool); err != nil {
		log.Fatalf("Spiel-Schema anlegen: %v", err)
	}
	// Frühere Einzel-Einheiten (z. B. "tina") → Teile der Gelenkfahrzeuge
	if n, err := store.MigrateCompositions(ctx, pool, game.ExpandLegacy); err != nil {
		log.Fatalf("Zusammenstellungen umstellen: %v", err)
	} else if n > 0 {
		log.Printf("%d Zusammenstellungen auf Gelenkfahrzeug-Teile umgestellt", n)
	}
	// Mehrere Welten: Kontenverzeichnis (worlds.go); ohne ACCOUNTS_DATABASE_URL eine einzelne Welt
	if directory, err = connectDirectory(ctx, pool); err != nil {
		log.Fatalf("Kontenverzeichnis: %v", err)
	}

	mux := http.NewServeMux()
	nj := newNetJSON(pool)
	layerJSON := func(query string) func(ctx context.Context) ([]byte, error) {
		return func(ctx context.Context) ([]byte, error) {
			var body []byte
			err := pool.QueryRow(ctx, `
				SELECT json_build_object('type', 'FeatureCollection',
				       'features', coalesce(json_agg(ST_AsGeoJSON(t.*, 'geom', 6)::json), '[]'::json))
				FROM (`+query+`) t`).Scan(&body)
			return body, err
		}
	}

	// Seit Go 1.22 kann der Standard-Router Methoden und Platzhalter wie {name}.
	mux.HandleFunc("GET /api/layer/{name}", func(w http.ResponseWriter, r *http.Request) {
		name := r.PathValue("name")
		query, ok := layers[name]
		if !ok {
			http.NotFound(w, r)
			return
		}
		if name == "stops" { // beim Start jedes Spielers: vorbereitet und gezippt im Speicher
			nj.serve(w, r, "/api/layer/stops", layerJSON(query))
			return
		}
		body, err := layerJSON(query)(r.Context())
		writeRaw(w, body, err)
	})

	mux.HandleFunc("GET /api/node/{id}/transitions", func(w http.ResponseWriter, r *http.Request) {
		var body []byte
		err := pool.QueryRow(r.Context(), `
			SELECT coalesce(json_agg(json_build_object(
			         'path_a', path_a, 'end_a', end_a, 'path_b', path_b, 'end_b', end_b,
			         'angle', round(angle::numeric, 1)) ORDER BY path_a, path_b), '[]'::json)
			FROM net.transition WHERE node_id = $1::bigint`, r.PathValue("id")).Scan(&body)
		writeRaw(w, body, err)
	})

	mux.HandleFunc("GET /api/stats", func(w http.ResponseWriter, r *http.Request) {
		var body []byte
		err := pool.QueryRow(r.Context(), `
			SELECT json_object_agg(key, value) FROM net.import_meta`).Scan(&body)
		writeRaw(w, body, err)
	})

	cache := &graphCache{pool: pool}
	econ, err := newEconomy(ctx, pool, cache)
	if err != nil {
		log.Fatalf("Fahrgastmodell: %v", err)
	}
	registerRouteAPI(mux, pool, cache, econ, nj)
	registerNetTileAPI(mux, pool)
	registerFleetAPI(mux, pool, cache, econ)
	registerScheduleAPI(mux, pool, cache, econ)
	registerConflicts(mux, econ)
	registerTimetableAPI(mux, pool, cache)
	registerSymmetryAPI(mux, pool)
	registerTileAPI(mux, pool, cache)
	registerInspectorAPI(mux, pool, cache)
	registerReleaseAPI(mux, pool)
	registerAccountAPI(mux, pool, econ)
	registerTutorialAPI(mux, pool)
	registerPresetAPI(mux, pool, cache)
	registerFreightAPI(mux, cache, econ)
	registerStatsAPI(mux, pool, cache)
	registerNewsAPI(mux, pool)
	registerCharterAPI(mux, pool)
	registerAuthAPI(mux, pool)
	registerMapStartAPI(mux)
	registerRankingAPI(mux, pool)
	hub := newEventHub(pool, cache, econ)
	mux.HandleFunc("GET /api/events", hub.serve)

	// Der Netz-Inspektor ist Teil des Vite-Builds (web/play/inspector/); alte Adresse weiterleiten.
	mux.Handle("GET /inspector/", http.RedirectHandler("/play/inspector/", http.StatusMovedPermanently))
	// Das Alpine-Image hat keine /etc/mime.types; ohne diese Zeile käme das PWA-Manifest als text/plain.
	_ = mime.AddExtensionType(".webmanifest", "application/manifest+json")
	if directory != nil {
		// Startseite, Neuigkeiten und Anmeldung liefert das Portal; hier gleich ins Spiel
		mux.Handle("GET /{$}", http.RedirectHandler("/play/", http.StatusFound))
	}
	mux.Handle("GET /", http.FileServer(http.Dir("web")))

	addr := os.Getenv("LISTEN_ADDR")
	if addr == "" {
		addr = ":8080"
	}
	// Beim Beenden (Strg+C, docker stop) den Zustand des Fahrgastmodells sichern.
	runCtx, stop := signal.NotifyContext(ctx, os.Interrupt, syscall.SIGTERM)
	defer stop()
	econDone := make(chan struct{})
	go func() {
		econ.run(runCtx)
		close(econDone)
	}()
	go hub.run(runCtx)

	if devMode {
		// CPU-Profil: docker compose run --rm go go tool pprof -top http://server:6060/debug/pprof/profile?seconds=20
		go func() { log.Printf("Profiler: %v", http.ListenAndServe(":6060", http.DefaultServeMux)) }()
	}
	// Zeitlimits gegen langsame oder hängende Verbindungen (öffentlich läuft zusätzlich nginx davor)
	srv := &http.Server{Addr: addr, Handler: gzipMiddleware(sameOrigin(mux)),
		ReadHeaderTimeout: 10 * time.Second, ReadTimeout: 30 * time.Second, IdleTimeout: 2 * time.Minute}
	srv.RegisterOnShutdown(hub.close) // offene Push-Verbindungen trennen, sonst wartet Shutdown auf sie
	go func() {
		log.Printf("Server läuft auf http://localhost%s", addr)
		if err := srv.ListenAndServe(); err != nil && err != http.ErrServerClosed {
			log.Fatal(err)
		}
	}()
	<-runCtx.Done()
	log.Print("Server wird beendet …")
	shutdownCtx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	_ = srv.Shutdown(shutdownCtx)
	<-econDone
}

// writeRaw schreibt fertiges JSON aus der Datenbank.
func writeRaw(w http.ResponseWriter, body []byte, err error) {
	if err != nil {
		log.Printf("Abfrage fehlgeschlagen: %v", err)
		http.Error(w, "Datenbankfehler", http.StatusInternalServerError)
		return
	}
	w.Header().Set("Content-Type", "application/json")
	w.Write(body)
}

// gzipMiddleware komprimiert API-Antworten, wenn der Browser das unterstützt.
// GeoJSON schrumpft dadurch auf etwa ein Fünftel.
//
// Ein Middleware ist in Go einfach eine Funktion, die einen http.Handler
// entgegennimmt und einen neuen Handler zurückgibt, der den alten "umhüllt".
func gzipMiddleware(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		// Nur die API: Der Dateiserver setzt Content-Length, das passt nach dem Komprimieren nicht mehr.
		if !strings.HasPrefix(r.URL.Path, "/api/") || isPrecompressed(r.URL.Path) || !strings.Contains(r.Header.Get("Accept-Encoding"), "gzip") {
			next.ServeHTTP(w, r)
			return
		}
		w.Header().Set("Content-Encoding", "gzip")
		w.Header().Add("Vary", "Accept-Encoding")
		gz, _ := gzip.NewWriterLevel(w, gzip.BestSpeed)
		defer gz.Close()
		next.ServeHTTP(gzipResponseWriter{ResponseWriter: w, w: gz}, r)
	})
}

// gzipResponseWriter leitet alle Schreibzugriffe durch den gzip-Writer.
// Durch das Einbetten von http.ResponseWriter "erbt" er alle übrigen Methoden.
type gzipResponseWriter struct {
	http.ResponseWriter
	w io.Writer
}

func (g gzipResponseWriter) Write(b []byte) (int, error) { return g.w.Write(b) }

// Flush: für den Push-Kanal (events.go) – erst den gzip-Puffer, dann die Verbindung leeren.
func (g gzipResponseWriter) Flush() {
	if f, ok := g.w.(interface{ Flush() error }); ok {
		_ = f.Flush()
	}
	if f, ok := g.ResponseWriter.(http.Flusher); ok {
		f.Flush()
	}
}

// Unwrap: http.ResponseController erreicht so die Verbindung darunter (z. B. für Lese-Fristen).
func (g gzipResponseWriter) Unwrap() http.ResponseWriter { return g.ResponseWriter }
