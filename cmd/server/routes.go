package main

import (
	"context"
	"encoding/json"
	"fmt"
	"log"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	"trainsimulator/internal/game"
	"trainsimulator/internal/network"
	"trainsimulator/internal/store"
)

// graphCache hält den Graphen im Speicher und lädt ihn neu, sobald ein neuer
// Import in der Datenbank liegt. So muss der Server nach einem Import nicht
// neu gestartet werden.
type graphCache struct {
	pool *pgxpool.Pool
	mu   sync.Mutex // schützt g: HTTP-Handler laufen in Go parallel (je Anfrage eine Goroutine)
	g    *network.Graph
	seen time.Time // letzte Prüfung des Importstands
}

// graphCheckEvery: so lange gilt der Graph ohne erneute Prüfung des Importstands (der Betrieb fragt
// je Takt einige hundert Mal; ein neuer Import wird so höchstens ein paar Sekunden später geladen).
const graphCheckEvery = 3 * time.Second

func (c *graphCache) get(ctx context.Context) (*network.Graph, error) {
	c.mu.Lock()
	if c.g != nil && time.Since(c.seen) < graphCheckEvery {
		g := c.g
		c.mu.Unlock()
		return g, nil
	}
	c.mu.Unlock()
	var version string
	if err := c.pool.QueryRow(ctx, `SELECT value::text FROM net.import_meta WHERE key = 'imported_at'`).Scan(&version); err != nil {
		return nil, err
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.g == nil || c.g.Version != version {
		g, err := network.Load(ctx, c.pool)
		if err != nil {
			return nil, err
		}
		log.Printf("Netz geladen: %d Knoten, %d Pfade (Import %s)", len(g.Nodes), len(g.Paths), g.Version)
		c.g = g
	}
	c.seen = time.Now()
	return c.g, nil
}

// graphJSON: der befahrbare Graph in kompakter Form für den Planer im Browser (GET /api/graph).
// Geometrien und Haltepositionen kommen aus /api/paths/geom und /api/layer/stops.
func graphJSON(ctx context.Context, pool *pgxpool.Pool) ([]byte, error) {
	var body []byte
	err := pool.QueryRow(ctx, `
			SELECT json_build_object(
			  'version', (SELECT value::text FROM net.import_meta WHERE key = 'imported_at'),
			  'nodes', (SELECT json_agg(json_build_array(id, kind, can_reverse, round(ST_X(geom)::numeric, 6), round(ST_Y(geom)::numeric, 6))) FROM net.node),
			  -- Gleisstücke ohne Geometrie (die holt das Frontend bei Bedarf: POST /api/paths/geom)
			  -- Fahrdraht: siehe powerSQL
			  'paths', (SELECT json_agg(json_build_array(id, from_node, to_node, round(length_m::numeric, 1), `+network.RailwaySQL+`, coalesce(service, ''), coalesce(name, ''),
			      `+powerSQL+`,
			      construction)) FROM net.path),
			  -- ohne Knoten: den kennt das Frontend über die Pfadenden
			  'transitions', (SELECT json_agg(json_build_array(path_a, end_a, path_b, end_b)) FROM net.transition),
			  'zones', (SELECT json_agg(json_build_array(z.id, z.name,
			      (SELECT json_agg(node_id) FROM net.zone_node WHERE zone_id = z.id),
			      (SELECT json_agg(path_id) FROM net.zone_path WHERE zone_id = z.id))) FROM net.zone z))`,
	).Scan(&body)
	return body, err
}

func registerRouteAPI(mux *http.ServeMux, pool *pgxpool.Pool, cache *graphCache, econ *economy, nj *netJSON) {
	// ganze Topologie als ein Binärblock (graphbin.go) – der Browser lädt Kacheln (nettiles.go);
	// das hier nur zur Fehlersuche und zum Vergleich, auf Anfrage gebaut
	build := func(ctx context.Context) ([]byte, error) { return graphBin(ctx, pool) }
	mux.HandleFunc("GET /api/graph", func(w http.ResponseWriter, r *http.Request) {
		nj.serve(w, r, "/api/graph", build)
	})
	// dieselbe Topologie als JSON (Fehlersuche, Vergleich) – nur auf Anfrage gebaut
	buildJSON := func(ctx context.Context) ([]byte, error) { return graphJSON(ctx, pool) }
	mux.HandleFunc("GET /api/graph.json", func(w http.ResponseWriter, r *http.Request) {
		nj.serve(w, r, "/api/graph.json", buildJSON)
	})

	// Geometrie von Gleisstücken bei Bedarf (Planer, Zugläufe, fahrende Züge) – das Frontend lädt beim
	// Start nur die Topologie. Antwort: {"id": [lon, lat, lon, lat, …], …}
	mux.HandleFunc("POST /api/paths/geom", func(w http.ResponseWriter, r *http.Request) {
		var req struct {
			IDs []int `json:"ids"`
		}
		if !decode(w, r, &req) {
			return
		}
		if len(req.IDs) > 10000 {
			clientError(w, "höchstens 10.000 Gleisstücke je Abruf")
			return
		}
		var body []byte
		err := pool.QueryRow(r.Context(), `
			SELECT coalesce(json_object_agg(id, (
			  SELECT json_agg(v ORDER BY i) FROM (
			    SELECT (d.path[1] - 1) * 2 + 1 AS i, round(ST_X(d.geom)::numeric, 6) AS v FROM ST_DumpPoints(geom) d
			    UNION ALL
			    SELECT (d.path[1] - 1) * 2 + 2, round(ST_Y(d.geom)::numeric, 6) FROM ST_DumpPoints(geom) d) c)), '{}')
			FROM net.path WHERE id = ANY($1)`, req.IDs).Scan(&body)
		writeRaw(w, body, err)
	})

	mux.HandleFunc("GET /api/routes", func(w http.ResponseWriter, r *http.Request) {
		playerID := 0
		if p, err := currentPlayer(r, pool); err == nil {
			playerID = p.ID
		}
		_, routes, err := loadRoutes(r.Context(), pool, cache, playerID)
		if err != nil {
			serverError(w, err)
			return
		}
		if playerID != 0 {
			if err := attachSchedules(r.Context(), pool, playerID, routes); err != nil {
				serverError(w, err)
				return
			}
		}
		writeJSON(w, http.StatusOK, nonNilSlice(routes))
	})

	// Fahrweg neu speichern (Bearbeiten im Planer) – nur, solange der Zuglauf in keinem Umlauf steckt
	// (Ausnahme: nach einem Neuimport zu prüfen, siehe unten).
	// Eine Variante ist dagegen ein neuer Zuglauf (POST).
	mux.HandleFunc("PUT /api/routes/{id}", withPlayer(pool, func(w http.ResponseWriter, r *http.Request, player *store.Player) {
		id, err := strconv.Atoi(r.PathValue("id"))
		if err != nil {
			clientError(w, "ungültige ID")
			return
		}
		var req struct {
			Name  string        `json:"name"`
			Route network.Route `json:"route"`
		}
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			clientError(w, "ungültiges JSON: "+err.Error())
			return
		}
		g, routes, err := loadRoutes(r.Context(), pool, cache, player.ID)
		if err != nil {
			serverError(w, err)
			return
		}
		var rec *store.RouteRecord
		for _, x := range routes {
			if x.ID == id && x.PlayerID != nil && *x.PlayerID == player.ID {
				rec = x
			}
		}
		if rec == nil {
			http.NotFound(w, r)
			return
		}
		if err := attachSchedules(r.Context(), pool, player.ID, []*store.RouteRecord{rec}); err != nil {
			serverError(w, err)
			return
		}
		// Ausnahme: Ein Zuglauf, der nach einem Neuimport zu prüfen ist, darf auch im Umlauf neu geplant
		// werden – mit gleich vielen Halten, damit Fahrplan und Haltezeiten des Umlaufs weiter passen.
		inSchedule := len(rec.Schedules) > 0
		if inSchedule && rec.Status == "ok" {
			clientError(w, "„"+rec.Name+"“ fährt im Umlauf „"+rec.Schedules[0].Name+"“ – erst dort herausnehmen oder als Variante speichern")
			return
		}
		plan, err := g.PlanFor(req.Route)
		if err != nil {
			clientError(w, err.Error())
			return
		}
		if inSchedule && len(plan.Halts()) != len(rec.Halts) {
			clientError(w, fmt.Sprintf("„%s“ fährt im Umlauf „%s“ – der neue Fahrweg braucht dieselbe Zahl an Halten (%d statt %d)",
				rec.Name, rec.Schedules[0].Name, len(rec.Halts), len(plan.Halts())))
			return
		}
		if name := strings.TrimSpace(req.Name); name != "" {
			rec.Name = name
		}
		rec.Plan, rec.Halts, rec.Route, rec.Length = plan, plan.Halts(), req.Route, plan.Length
		rec.NetworkVersion, rec.Status, rec.Problem = g.Version, "ok", ""
		if err := store.UpdateResolved(r.Context(), pool, rec); err != nil {
			serverError(w, err)
			return
		}
		go econ.routesChanged(context.Background())
		if inSchedule {
			invalidatePlans(0) // Umlaufpläne mit diesem Zuglauf neu rechnen
		}
		setPlaces(g, rec)
		writeJSON(w, http.StatusOK, rec)
	}))

	mux.HandleFunc("POST /api/routes", withPlayer(pool, func(w http.ResponseWriter, r *http.Request, player *store.Player) {
		var req struct {
			Name  string        `json:"name"`
			Route network.Route `json:"route"`
		}
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			clientError(w, "ungültiges JSON: "+err.Error())
			return
		}
		req.Name = strings.TrimSpace(req.Name)
		if req.Name == "" {
			clientError(w, "Name fehlt")
			return
		}
		g, err := cache.get(r.Context())
		if err != nil {
			serverError(w, err)
			return
		}
		plan, err := g.PlanFor(req.Route) // prüft den Zuglauf und erzeugt die stabile Form
		if err != nil {
			clientError(w, err.Error())
			return
		}
		rec := &store.RouteRecord{
			PlayerID: &player.ID, Name: req.Name, Plan: plan, Halts: plan.Halts(), Route: req.Route, Length: plan.Length,
			NetworkVersion: g.Version, Status: "ok",
		}
		if err := store.InsertRoute(r.Context(), pool, rec); err != nil {
			serverError(w, err)
			return
		}
		go econ.routesChanged(context.Background()) // neue Verbindungen für das Fahrgastmodell
		setPlaces(g, rec)
		writeJSON(w, http.StatusCreated, rec)
	}))

	// Bearbeiten: Name ändern und/oder Halte auf dem bestehenden Fahrweg ein- und ausschalten.
	mux.HandleFunc("PATCH /api/routes/{id}", withPlayer(pool, func(w http.ResponseWriter, r *http.Request, player *store.Player) {
		id, err := strconv.Atoi(r.PathValue("id"))
		if err != nil {
			clientError(w, "ungültige ID")
			return
		}
		var req struct {
			Name    *string `json:"name"`
			Halts   []int   `json:"halts"`    // Positionen im Zuglauf; nil = Halte unverändert
			OpHalts []int   `json:"op_halts"` // Betriebshalte (Positionen); nil = unverändert
			Accept  bool    `json:"accept"`   // automatisch neu verlegten Fahrweg übernehmen
		}
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			clientError(w, "ungültiges JSON: "+err.Error())
			return
		}
		g, routes, err := loadRoutes(r.Context(), pool, cache, player.ID)
		if err != nil {
			serverError(w, err)
			return
		}
		var rec *store.RouteRecord
		for _, x := range routes {
			if x.ID == id && x.PlayerID != nil && *x.PlayerID == player.ID {
				rec = x
			}
		}
		if rec == nil {
			http.NotFound(w, r)
			return
		}
		if req.Name != nil {
			name := strings.TrimSpace(*req.Name)
			if name == "" {
				clientError(w, "Name fehlt")
				return
			}
			rec.Name = name
		}
		if req.Accept {
			if rec.Status == "ok" || len(rec.Route.Steps) == 0 {
				clientError(w, "Kein neu verlegter Fahrweg zum Übernehmen")
				return
			}
			plan, err := g.PlanFor(rec.Route)
			if err != nil {
				clientError(w, err.Error())
				return
			}
			rec.Plan, rec.Halts, rec.Length = plan, plan.Halts(), plan.Length
			rec.NetworkVersion, rec.Status, rec.Problem = g.Version, "ok", ""
		}
		if req.Halts != nil || req.OpHalts != nil {
			if rec.Status != "ok" || len(rec.Route.Steps) == 0 {
				clientError(w, "Der Zuglauf passt nicht mehr zum Gleisnetz – Halte lassen sich erst nach einer Neuplanung ändern")
				return
			}
			// Betriebshalte ändern den Fahrweg nicht – auch bei Zugläufen in einem Umlauf erlaubt.
			halts, ops := req.Halts, req.OpHalts
			if halts == nil {
				for _, h := range rec.Route.Halts {
					if !slices.Contains(rec.Route.OpHalts, h) {
						halts = append(halts, h)
					}
				}
			}
			if ops == nil {
				ops = rec.Route.OpHalts
			}
			plan, route, err := g.WithHalts(rec.Route, halts, ops)
			if err != nil {
				clientError(w, err.Error())
				return
			}
			rec.Plan, rec.Halts, rec.Route, rec.Length = plan, plan.Halts(), route, plan.Length
			rec.NetworkVersion, rec.Status, rec.Problem = g.Version, "ok", ""
		}
		if err := store.UpdateResolved(r.Context(), pool, rec); err != nil {
			serverError(w, err)
			return
		}
		if req.Halts != nil || req.OpHalts != nil || req.Accept {
			go econ.routesChanged(context.Background()) // andere Verbindungen für das Fahrgastmodell
			invalidatePlans(0)                          // Umlaufpläne mit diesem Zuglauf neu rechnen
		}
		setPlaces(g, rec)
		writeJSON(w, http.StatusOK, rec)
	}))

	mux.HandleFunc("DELETE /api/routes/{id}", withPlayer(pool, func(w http.ResponseWriter, r *http.Request, player *store.Player) {
		id, err := strconv.Atoi(r.PathValue("id"))
		if err != nil {
			clientError(w, "ungültige ID")
			return
		}
		found, err := store.DeleteRoute(r.Context(), pool, id, player.ID)
		switch {
		case err != nil:
			serverError(w, err)
		case !found:
			http.NotFound(w, r)
		default:
			go econ.routesChanged(context.Background())
			w.WriteHeader(http.StatusNoContent)
		}
	}))
}

// setPlaces: Bahnhof bzw. Bereich von Start und Ziel (zum Verketten im Umlauf).
func setPlaces(g *network.Graph, rec *store.RouteRecord) {
	if len(rec.Route.Steps) > 0 {
		rec.StartPlace = g.PlaceOf(g.NodeAt(rec.Route, 0))
		rec.EndPlace = endPlace(g, rec)
		rec.EndPlaces = g.NearPlaces(arrivalStep(rec), linkMaxLen)
	}
	rec.Notes = routeNotes(g, rec.Route)
}

// routeNotes: Hinweise, welche Züge den Fahrweg befahren dürfen – der Zuglauf kennt seinen Zug nicht,
// geprüft wird erst im Umlauf bzw. beim Losschicken (game.Train.Check).
func routeNotes(g *network.Graph, r network.Route) []string {
	var etcs []string
	highSpeed := false
	for _, s := range r.Steps {
		p := g.Paths[s.Path]
		if p == nil {
			continue
		}
		if p.ETCSOnly() {
			name := p.Name
			if name == "" {
				name = "ohne Namen"
			}
			if !slices.Contains(etcs, name) {
				etcs = append(etcs, name)
			}
		}
		if game.HighSpeedTrack(p) {
			highSpeed = true
		}
	}
	var out []string
	if len(etcs) > 0 {
		out = append(out, "Nur mit ETCS befahrbar ("+strings.Join(etcs, ", ")+"): nur Züge mit ETCS an Bord und der Freischaltung ETCS.")
	}
	if highSpeed {
		out = append(out, fmt.Sprintf("Über eine Schnellfahrstrecke: nur Züge ab %.0f km/h, unter %.0f km/h mit Zuschlag auf die Trassengebühr.",
			game.HighSpeedMinKmh, game.HighSpeedKmh))
	}
	return out
}

// resolve baut einen Zuglauf auf dem aktuellen Netz nach und setzt den Status.
func resolve(g *network.Graph, rec *store.RouteRecord) {
	rec.NetworkVersion = g.Version
	var route network.Route
	var err error
	if rec.Plan.IsLegacy() {
		// Altes Format: nachbauen und gleich auf das neue Format (mit Bahnhofsbereichen)
		// umstellen. Der Plan wird dabei ersetzt.
		if route, err = g.ResolveLegacy(rec.Plan); err == nil {
			var plan network.Plan
			if plan, err = g.PlanFor(route); err == nil {
				rec.Plan, rec.Halts = plan, plan.Halts()
			} else {
				err = fmt.Errorf("Umstellung auf Bahnhofsbereiche: %w", err)
			}
		}
	} else {
		route, err = g.Resolve(rec.Plan)
		if err != nil {
			resolveLoose(g, rec, err)
			return
		}
	}
	if err != nil {
		// Der Plan bleibt erhalten – nur die aufgelöste Form passt nicht mehr.
		rec.Route = network.Route{}
		rec.Status, rec.Problem = "review", err.Error()
		return
	}
	rec.Route, rec.Length = route, g.Length(route)
	rec.Status, rec.Problem = "ok", ""
	// Deutlich andere Länge: vermutlich eine andere Strecke erwischt – prüfen lassen.
	if !similarLength(rec.Length, rec.Plan.Length) {
		rec.Status = "review"
		rec.Problem = "Länge hat sich nach dem Neuimport um mehr als 5 % geändert"
	}
}

func similarLength(a, b float64) bool { return a-b <= 0.05*b && b-a <= 0.05*b }

// resolveLoose: Der genaue Nachbau ist gescheitert (exact) – Ersatz-Nachbau über die Wegpunkte des Plans.
// Kaum andere Länge: Der Weg gilt als derselbe, der Plan wird auf das neue Netz umgestellt und der Zuglauf
// fährt weiter. Sonst bleibt der alte Plan, der Zuglauf ist zu prüfen – mit dem neuen Weg als Vorschlag,
// den der Spieler übernehmen oder im Planer ändern kann.
func resolveLoose(g *network.Graph, rec *store.RouteRecord, exact error) {
	route, err := g.ResolveLoose(rec.Plan)
	if err != nil {
		rec.Route = network.Route{}
		rec.Status, rec.Problem = "review", exact.Error()
		return
	}
	length := g.Length(route)
	if similarLength(length, rec.Plan.Length) {
		if plan, err := g.PlanFor(route); err == nil {
			rec.Plan, rec.Halts = plan, plan.Halts()
			rec.Route, rec.Length = route, length
			rec.Status, rec.Problem = "ok", ""
			log.Printf("Zuglauf %d (%s) nach dem Neuimport über seine Wegpunkte nachgebaut (%s)", rec.ID, rec.Name, exact)
			return
		}
	}
	rec.Route, rec.Length = route, length
	rec.Status = "review"
	rec.Problem = fmt.Sprintf("Nach dem Neuimport automatisch neu verlegt (%s): jetzt %.1f km statt %.1f km – bitte prüfen und übernehmen oder neu planen",
		exact, length/1000, rec.Plan.Length/1000)
}

// looseTried: Zugläufe, die schon vor dem Ersatz-Nachbau als „prüfen“ ohne Fahrweg gespeichert wurden,
// bekommen je Netzstand und Serverlauf einen Versuch.
var looseTried sync.Map // "id|version" → true

// needsResolve: Muss der Zuglauf (erneut) auf das aktuelle Netz übertragen werden?
func needsResolve(g *network.Graph, rec *store.RouteRecord) bool {
	if rec.NetworkVersion != g.Version || rec.Plan.Version != network.PlanVersion {
		return true
	}
	if rec.Status != "review" || len(rec.Route.Steps) > 0 {
		return false
	}
	_, tried := looseTried.LoadOrStore(fmt.Sprintf("%d|%s", rec.ID, g.Version), true)
	return !tried
}

func nonNilSlice[T any](s []T) []T {
	if s == nil {
		return []T{}
	}
	return s
}

// loadRoutes lädt die Zugläufe eines Spielers und überträgt sie bei Bedarf auf das
// aktuelle Netz (neuer Import oder altes Planformat).
func loadRoutes(ctx context.Context, pool *pgxpool.Pool, cache *graphCache, playerID int) (*network.Graph, []*store.RouteRecord, error) {
	g, err := cache.get(ctx)
	if err != nil {
		return nil, nil, err
	}
	routes, err := store.ListRoutes(ctx, pool, playerID)
	if err != nil {
		return nil, nil, err
	}
	for _, rec := range routes {
		if !needsResolve(g, rec) {
			continue
		}
		resolve(g, rec)
		if err := store.UpdateResolved(ctx, pool, rec); err != nil {
			return nil, nil, err
		}
	}
	for _, rec := range routes {
		setPlaces(g, rec)
	}
	return g, routes, nil
}

// attachSchedules trägt ein, in welchen Umläufen die Zugläufe stecken.
func attachSchedules(ctx context.Context, db store.Querier, playerID int, routes []*store.RouteRecord) error {
	list, err := store.ListSchedules(ctx, db, playerID)
	if err != nil {
		return err
	}
	byRoute := map[int][]store.RouteSchedule{}
	for _, s := range list {
		seen := map[int]bool{}
		for _, id := range s.Routes {
			if !seen[id] {
				seen[id] = true
				byRoute[id] = append(byRoute[id], store.RouteSchedule{ID: s.ID, Name: s.Name})
			}
		}
	}
	for _, r := range routes {
		r.Schedules = byRoute[r.ID]
	}
	return nil
}
