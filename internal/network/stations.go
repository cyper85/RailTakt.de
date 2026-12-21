package network

import (
	"context"
	"fmt"
	"slices"
	"strings"

	"github.com/jackc/pgx/v5/pgxpool"
)

// Station ist ein Bahnhof bzw. eine Haltestelle mit ihrer geschätzten Größe
// (siehe internal/demand). Haltepositionen (Stop) gehören zu einer Station.
type Station struct {
	ID        int
	Key       string // stabil über Importe: OSM-Objekt, sonst Verkehrsart + Name + Lage
	Name      string
	Mode      string // rail | tram
	Lon, Lat  float64
	Residents float64
	Jobs      float64
	Leisure   float64
	Class     int // 1 (sehr groß) … 7 (sehr klein); 7, wenn unbekannt
	// Category: Stationskategorie 1 … 7 (0 = unbekannt) – in Deutschland die DB-Preisklasse aus OSM,
	// sonst ihr Gegenstück (internal/world/categories.go); siehe LongDistance
	Category int

	// Bus-Zubringer (internal/busfeed): Zubringer-Busse je Tag, Buslinien in der Nähe, Quelle.
	BusFeeders float64
	BusLines   int
	BusSource  string

	// Veranstaltungsorte (Messe, Halle, Stadion, Kreuzfahrtterminal) für den Veranstaltungskalender,
	// siehe internal/traffic.
	Venues []Venue
	// Ferry: Fährhafen – Inseln, deren Fährgäste hier umsteigen (internal/ferry), die größte zuerst.
	Ferry []string

	// Güterkunde (Kind == "freight"): Kundenart und Fläche, siehe internal/freight.
	// Übergabebahnhof (Kind == "handover", Ende des Spielgebiets): Handover = passengers | all.
	Kind          string
	Handover      string
	FreightCat    string
	FreightAreaHa float64
	// YardKm: Rangiergleise im Umkreis (km, ohne Werksflächen) – große Rangierbahnhöfe werden
	// Umschlagplätze (cmd/server/hubs.go).
	YardKm float64
	// Isolated: Kein Gleis verbindet die Station mit dem übrigen Netz (z. B. ein einzeln erfasstes
	// Anschlussgleis) – als Güterkunde nicht erreichbar, siehe markIsolated.
	Isolated bool
}

// Venue ist ein Veranstaltungsort an einer Station.
type Venue struct {
	Key      string // stabil über Importe: OSM-Objekt bzw. cruise/<ID>, ferry/<ID> (ships.go)
	Name     string
	Kind     string  // messe | halle | stadion | kreuzfahrt | faehre
	Visitors float64 // Besucher je Veranstaltung (alle Verkehrsmittel); Fähre: Fahrgäste je Schiff
	PerWeek  float64 // Veranstaltungen je Woche (nur Schiffe; sonst Kalender der Art)
	// Fähre: volle Stunden der Abfahrten und Ankünfte am Tag
	Departs, Arrives []int
}

// StationKey bildet den stabilen Schlüssel einer Station.
func StationKey(osmType string, osmID int64, mode, name string, lon, lat float64) string {
	if osmType != "" && osmID != 0 {
		return fmt.Sprintf("%s/%d", osmType, osmID)
	}
	return fmt.Sprintf("%s:%s@%.3f,%.3f", mode, name, lon, lat)
}

// loadStations liest die Stationen samt Größe.
func loadStations(ctx context.Context, pool *pgxpool.Pool, region string) (map[int]*Station, error) {
	rows, err := pool.Query(ctx, `
		SELECT id, coalesce(osm_type, ''), coalesce(osm_id, 0), coalesce(name, ''), mode, ST_X(geom), ST_Y(geom),
		       coalesce(residents, 0), coalesce(jobs, 0), coalesce(leisure, 0), coalesce(size_class, 7), coalesce(db_category, 0),
		       kind, coalesce(freight_cat, ''), coalesce(freight_area_ha, 0), coalesce(to_jsonb(s)->>'handover', ''),
		       coalesce((to_jsonb(s)->>'yard_km')::float8, 0), coalesce(to_jsonb(s)->>'ferry', ''),
		       coalesce(b.feeders, 0), coalesce(b.lines, 0), coalesce(b.source, '')
		FROM net.station s LEFT JOIN net.station_bus b ON b.station_id = s.id`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := make(map[int]*Station)
	for rows.Next() {
		s := &Station{}
		var osmType, ferry string
		var osmID int64
		if err := rows.Scan(&s.ID, &osmType, &osmID, &s.Name, &s.Mode, &s.Lon, &s.Lat,
			&s.Residents, &s.Jobs, &s.Leisure, &s.Class, &s.Category, &s.Kind, &s.FreightCat, &s.FreightAreaHa, &s.Handover, &s.YardKm, &ferry,
			&s.BusFeeders, &s.BusLines, &s.BusSource); err != nil {
			return nil, err
		}
		if ferry != "" {
			s.Ferry = strings.Split(ferry, "|")
		}
		s.Key = StationKey(osmType, osmID, s.Mode, s.Name, s.Lon, s.Lat)
		out[s.ID] = s
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	if err := loadVenues(ctx, pool, out); err != nil {
		return nil, err
	}
	addShips(out, region)
	return out, nil
}

// loadVenues hängt die Veranstaltungsorte an ihre Stationen (Tabelle gibt es erst ab dem Import
// mit Veranstaltungskalender – fehlt sie, gibt es eben keine).
func loadVenues(ctx context.Context, pool *pgxpool.Pool, stations map[int]*Station) error {
	var exists bool
	if err := pool.QueryRow(ctx, `SELECT to_regclass('net.station_venue') IS NOT NULL`).Scan(&exists); err != nil || !exists {
		return err
	}
	rows, err := pool.Query(ctx, `SELECT station_id, coalesce(osm_type, ''), coalesce(osm_id, 0), coalesce(name, ''), kind, visitors
		FROM net.station_venue ORDER BY station_id, visitors DESC`)
	if err != nil {
		return err
	}
	defer rows.Close()
	for rows.Next() {
		var id int
		var osmType string
		var osmID int64
		var v Venue
		if err := rows.Scan(&id, &osmType, &osmID, &v.Name, &v.Kind, &v.Visitors); err != nil {
			return err
		}
		v.Key = fmt.Sprintf("%s/%d", osmType, osmID)
		if s := stations[id]; s != nil {
			s.Venues = append(s.Venues, v)
		}
	}
	return rows.Err()
}

// StationAt liefert die Station der Halteposition an einem Knoten (oder nil).
func (g *Graph) StationAt(node int64) *Station {
	s := g.StopAt(node)
	if s == nil {
		return nil
	}
	return g.Stations[s.Station]
}

// HaltStations liefert die Stationen aller Halte eines Zuglaufs (nil, wo unbekannt).
// Betriebshalte haben keine Station (kein Fahrgast- und Güterwechsel).
func (g *Graph) HaltStations(r Route) []*Station {
	out := make([]*Station, len(r.Halts))
	for i, pos := range r.Halts {
		if !slices.Contains(r.OpHalts, pos) {
			out[i] = g.StationAt(g.NodeAt(r, pos))
		}
	}
	return out
}

// Freight: Ist die Station ein Güterkunde (Ladestelle an einem Anschlussgleis)?
func (s *Station) Freight() bool { return s != nil && s.Kind == "freight" }

// IsHandover: Übergabebahnhof am Rand des Spielgebiets (enden, wenden, keine Basis).
func (s *Station) IsHandover() bool { return s != nil && s.Kind == "handover" }

// LongDistance: Fernverkehrshalt für das Fahrgastmodell (internal/traffic) – nur zwischen solchen
// Bahnhöfen gibt es Fernreisende. Maßgeblich ist die Stationskategorie 1–3 (DB-Preisklasse bzw. ihr
// Gegenstück); ohne Kategorie die Größenklasse 1–3. Übergabebahnhöfe zählen, wenn dort Fernverkehr übergeht.
func (s *Station) LongDistance() bool {
	switch {
	case s == nil || s.Mode != "rail" || s.Freight():
		return false
	case s.IsHandover():
		return s.Handover == "all"
	case s.Category > 0:
		return s.Category <= 3
	}
	return s.Class <= 3
}

// Hub: großer Fernverkehrsknoten (Stationskategorie 1–2) – das Fahrgastmodell gibt ihm mehr
// Fernreisende (traffic.HubBoost).
func (s *Station) Hub() bool { return s.LongDistance() && s.Category > 0 && s.Category <= 2 }

// isolatedMinStops: So viele Fahrgast-Haltepositionen braucht ein zusammenhängendes Gleisnetz,
// damit es als befahrbar gilt. Kleinere Stücke sind einzeln erfasste Anschluss- oder
// Werksgleise ohne Verbindung (in OSM unterbrochen oder abgebaut).
const isolatedMinStops = 3

// markIsolated markiert Stationen, deren Haltepositionen alle auf solchen Gleisstücken liegen.
// Zusammenhang ungerichtet über die Pfade – Weichenrichtungen zählen hier nicht.
func (g *Graph) markIsolated() {
	comp := map[int64]int{}
	adj := map[int64][]int64{}
	for _, p := range g.Paths {
		adj[p.From] = append(adj[p.From], p.To)
		adj[p.To] = append(adj[p.To], p.From)
	}
	n := 0
	for start := range adj {
		if comp[start] != 0 {
			continue
		}
		n++
		comp[start] = n
		for q := []int64{start}; len(q) > 0; q = q[1:] {
			for _, y := range adj[q[0]] {
				if comp[y] == 0 {
					comp[y] = n
					q = append(q, y)
				}
			}
		}
	}
	passengers := map[int]int{}
	for _, s := range g.Stops {
		if st := g.Stations[s.Station]; st != nil && !st.Freight() {
			passengers[comp[s.Node]]++
		}
	}
	connected := map[int]bool{}
	for _, s := range g.Stops {
		if c := comp[s.Node]; c != 0 && passengers[c] >= isolatedMinStops {
			connected[s.Station] = true
		}
	}
	for id, st := range g.Stations {
		st.Isolated = !connected[id]
	}
}
