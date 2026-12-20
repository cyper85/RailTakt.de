package main

import (
	"context"
	"log"
	"math"
	"slices"
	"sort"
	"sync"
	"time"
	"trainsimulator/internal/msg"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"trainsimulator/internal/freight"
	"trainsimulator/internal/game"
	"trainsimulator/internal/network"
	"trainsimulator/internal/store"
	"trainsimulator/internal/traffic"
)

// economy betreibt das Fahrgastmodell: Ein Takt arbeitet alle fälligen Halte aller Fahrten
// in zeitlicher Reihenfolge ab (wichtig, weil sich alle Spieler dieselben Fahrgäste teilen),
// bucht die Einnahmen und sichert den Zustand regelmäßig in der Datenbank.
type economy struct {
	pool    *pgxpool.Pool
	cache   *graphCache
	engine  *traffic.Engine
	cargo   *freight.Engine // Gütermodell
	mu      sync.Mutex      // ein Durchlauf zur Zeit
	version string          // Importstand, dessen Stationen das Modell kennt
	relaxed bool            // Wartehalte nach dem Start einmal bereinigt (siehe operations)
	// freed: entstörte Fahrten seit dem letzten Betriebstakt – wer auf sie wartete, wird dort neu geplant
	// (fixRun, operations; beide unter bookMu)
	freed map[int]bool
	// shifts: Umläufe, für die shiftWorker eine Startminute ohne Trassenkonflikt suchen soll
	shifts chan int
	// lastFullReplan: letzte Neuplanung aller laufenden Fahrten (siehe fullReplanEvery)
	lastFullReplan time.Time
}

const (
	tickInterval = 2 * time.Second
	saveInterval = time.Minute
	// houseInterval: Wartung, Infrastruktur, Sonderzüge, Aufräumen – nach der Uhr, nicht nach
	// Durchläufen: Ein langsamer Takt (z. B. nach einem Netz-Update) streckte „jeder 15. Durchlauf“
	// auf viele Minuten, defekte Züge standen so lange an der Basis.
	houseInterval = 30 * time.Second
)

func newEconomy(ctx context.Context, pool *pgxpool.Pool, cache *graphCache) (*economy, error) {
	e := &economy{pool: pool, cache: cache, engine: traffic.NewEngine(), cargo: freight.NewEngine(), shifts: make(chan int, 256)}
	if err := refreshETCS(ctx, pool); err != nil {
		return nil, err
	}
	snap, err := store.LoadTrafficState(ctx, pool)
	if err != nil {
		return nil, err
	}
	e.engine.Restore(snap)
	fsnap, err := store.LoadFreightState(ctx, pool)
	if err != nil {
		return nil, err
	}
	e.cargo.Restore(fsnap)
	if err := e.refresh(ctx, true); err != nil {
		return nil, err
	}
	log.Printf("Fahrgastmodell: %d gespeicherte Wartegruppen geladen", len(snap.Pools))
	e.updateSatisfaction(ctx)
	if !e.engine.HasRelationService() {
		// Erster Start mit Takt je Relation: die Abfahrten des letzten Spieltags nachtragen,
		// sonst fiele die Nachfrage überall auf die Grundnachfrage zurück.
		since := time.Now().Add(-time.Duration(traffic.ServiceMemory / game.GameSpeed * float64(time.Second)))
		runs, err := store.ListRunHaltsSince(ctx, pool, since)
		if err != nil {
			return nil, err
		}
		n := 0
		for _, r := range runs {
			start := game.GameTime(r.DepartedAt)
			for i := 0; i < r.HaltsDone && i < len(r.HaltKeys) && i < len(r.HaltArr); i++ {
				e.engine.SeedDeparture(r.HaltKeys, i, start+r.HaltArr[i])
				n++
			}
		}
		log.Printf("Fahrgastmodell: Takt je Relation aus %d Fahrten (%d Abfahrten) nachgetragen", len(runs), n)
	}
	return e, nil
}

// slowPhase: Schritte des Betriebstakts, die länger dauern, landen im Log – solange sie laufen,
// warten Klicks wie Entstören auf bookMu.
const slowPhase = 2 * time.Second

// compactLogMin: Verdichtungen des Kontoauszugs erst ab so vielen Buchungen ins Log (Rückstau, etwa
// nach einem Deploy) – der laufende Betrieb verdichtet in jedem Durchlauf nur wenige Dutzend.
const compactLogMin = 1000

func slowLog(name string, fn func() error) error {
	t0 := time.Now()
	err := fn()
	if d := time.Since(t0); d > slowPhase {
		log.Printf("Langsam: %s %v", name, d.Round(time.Millisecond))
	}
	return err
}

// run läuft bis ctx endet.
func (e *economy) run(ctx context.Context) {
	go e.shiftWorker(ctx)
	tick := time.NewTicker(tickInterval)
	defer tick.Stop()
	lastSave := time.Now()
	lastHouse := time.Now()
	for {
		select {
		case <-ctx.Done():
			e.save(context.Background())
			return
		case <-tick.C:
		}
		if err := slowLog("Betrieb", func() error { return e.operations(ctx) }); err != nil && ctx.Err() == nil {
			log.Printf("Betrieb: %v", err)
		}
		// Halte abrechnen, bevor der Takt die Züge weiterschickt – am Endhalt geht die Ladung erst ans
		// Fahrzeug über (Güter über Zuglaufgrenzen), dann fährt der nächste Zuglauf mit ihr los.
		if err := slowLog("Abrechnung", func() error { return e.process(ctx) }); err != nil && ctx.Err() == nil {
			log.Printf("Abrechnung: %v", err)
		}
		if err := slowLog("Takt", func() error { return e.runSchedules(ctx) }); err != nil && ctx.Err() == nil {
			log.Printf("Takt: %v", err)
		}
		if time.Since(lastHouse) >= houseInterval {
			lastHouse = time.Now()
			t0 := time.Now()
			if err := refreshETCS(ctx, e.pool); err != nil && ctx.Err() == nil {
				log.Printf("ETCS: %v", err)
			}
			if err := e.autoRepair(ctx); err != nil && ctx.Err() == nil {
				log.Printf("Automatische Wartung: %v", err)
			}
			if err := e.runInfra(ctx); err != nil && ctx.Err() == nil {
				log.Printf("Infrastrukturkasse: %v", err)
			}
			if err := e.charters(ctx); err != nil && ctx.Err() == nil {
				log.Printf("Sonderzüge: %v", err)
			}
			if err := e.suspendSchedules(ctx); err != nil && ctx.Err() == nil {
				log.Printf("Ruhende Umläufe: %v", err)
			}
			if err := e.enforceConflicts(ctx); err != nil && ctx.Err() == nil {
				log.Printf("Trassenkonflikte: %v", err)
			}
			if err := store.PurgeAuth(ctx, e.pool); err != nil && ctx.Err() == nil {
				log.Printf("Abgelaufene Sitzungen löschen: %v", err)
			}
			// gefahrene Fahrten: nur noch statistisch gebraucht (siehe store.PurgeRuns)
			if n, err := store.PurgeRuns(ctx, e.pool, 2000); err != nil && ctx.Err() == nil {
				log.Printf("Alte Fahrten löschen: %v", err)
			} else if n > 0 {
				log.Printf("Alte Fahrten gelöscht: %d", n)
			}
			// alte Routinebuchungen je Stunde zusammenfassen (siehe store.CompactLedger). Laufend werden
			// jede Minute ein paar Dutzend Buchungen alt genug – gemeldet wird nur ein Rückstau.
			if n, err := store.CompactLedger(ctx, e.pool, 20000); err != nil && ctx.Err() == nil {
				log.Printf("Kontoauszug verdichten: %v", err)
			} else if n >= compactLogMin {
				log.Printf("Kontoauszug verdichtet: %d Buchungen", n)
			}
			if d := time.Since(t0); d > slowPhase {
				log.Printf("Langsam: Wartung/Infrastruktur/Aufräumen %v", d.Round(time.Millisecond))
			}
		}
		if time.Since(lastSave) >= saveInterval {
			if err := e.refresh(ctx, false); err != nil && ctx.Err() == nil {
				log.Printf("Fahrgastmodell aktualisieren: %v", err)
			}
			e.updateSatisfaction(ctx)
			e.updateDemandEvents(ctx)
			e.save(ctx)
			lastSave = time.Now()
		}
	}
}

func (e *economy) save(ctx context.Context) {
	if err := store.SaveTrafficState(ctx, e.pool, e.engine.Snapshot(gameNow())); err != nil {
		log.Printf("Fahrgastmodell sichern: %v", err)
	}
	if err := store.SaveFreightState(ctx, e.pool, e.cargo.Snapshot()); err != nil {
		log.Printf("Gütermodell sichern: %v", err)
	}
	// Statistik: Stundenwerte 30 Spieltage aufheben
	if err := store.PruneStats(ctx, e.pool, statHour(time.Now()), statKeepHours); err != nil {
		log.Printf("Statistik aufräumen: %v", err)
	}
	if err := store.PruneHaltStats(ctx, e.pool, statHour(time.Now()), haltKeepHours); err != nil {
		log.Printf("Fahrgastfluss aufräumen: %v", err)
	}
}

func gameNow() float64 { return game.GameTime(time.Now()) }

// refresh übernimmt neue Stationen (nach einem Import oder mit force) und liest die Zugläufe
// aller Spieler neu ein.
func (e *economy) refresh(ctx context.Context, force bool) error {
	g, err := e.cache.get(ctx)
	if err != nil {
		return err
	}
	through := throughLists(ctx, e, g) // vor der Sperre: rechnet womöglich Umlaufpläne
	e.mu.Lock()
	defer e.mu.Unlock()
	if force || g.Version != e.version {
		e.engine.SetStations(trafficStations(g))
		e.cargo.SetCustomers(gameNow(), freightCustomers(g))
		e.version = g.Version
		if err := syncBaseNames(ctx, e.pool, g); err != nil {
			log.Printf("Basen: Stationsnamen nachziehen: %v", err)
		}
	}
	return e.loadRoutes(ctx, g, through)
}

// routesChanged: Ein Zuglauf wurde gespeichert oder gelöscht.
func (e *economy) routesChanged(ctx context.Context) {
	g, err := e.cache.get(ctx)
	if err == nil {
		through := throughLists(ctx, e, g)
		e.mu.Lock()
		err = e.loadRoutes(ctx, g, through)
		e.mu.Unlock()
	}
	if err != nil {
		log.Printf("Fahrgastmodell: Zugläufe einlesen: %v", err)
	}
}

// loadRoutes gibt dem Fahrgastmodell die Zugläufe aller Spieler und die durchgehenden Verbindungen der
// Umläufe (through, siehe throughLists).
func (e *economy) loadRoutes(ctx context.Context, g *network.Graph, through [][]string) error {
	routes, err := store.ListRoutes(ctx, e.pool, 0)
	if err != nil {
		return err
	}
	suspended, err := store.SuspendedRoutes(ctx, e.pool) // nur in ruhenden Umläufen: keine Nachfrage
	if err != nil {
		return err
	}
	var lists [][]string
	for _, rec := range routes {
		if needsResolve(g, rec) {
			resolve(g, rec)
			if err := store.UpdateResolved(ctx, e.pool, rec); err != nil {
				return err
			}
		}
		if rec.Status != "ok" || len(rec.Route.Steps) == 0 || suspended[rec.ID] {
			continue
		}
		lists = append(lists, haltKeys(g, rec.Route))
	}
	e.engine.SetRoutes(gameNow(), append(lists, through...))
	return nil
}

// haltKeys: Stationsschlüssel aller Halte eines Zuglaufs ("" wo keine Station).
func haltKeys(g *network.Graph, r network.Route) []string {
	sts := g.HaltStations(r)
	keys := make([]string, len(sts))
	for i, s := range sts {
		if s != nil {
			keys[i] = s.Key
		}
	}
	return keys
}

func trafficStations(g *network.Graph) []traffic.Station {
	out := make([]traffic.Station, 0, len(g.Stations))
	linked := map[int][]string{} // Standseilbahn: Tal- und Bergstation bilden einen Umsteigeknoten
	for _, l := range g.FunicularLinks() {
		if a, b := g.Stations[l.A], g.Stations[l.B]; a != nil && b != nil {
			linked[a.ID] = append(linked[a.ID], b.Key)
			linked[b.ID] = append(linked[b.ID], a.Key)
		}
	}
	corridors := corridorsAt(g)
	for _, s := range g.Stations {
		if s.Freight() {
			continue // Güterkunden haben keine Fahrgäste
		}
		var venues []traffic.Venue
		for _, v := range s.Venues {
			venues = append(venues, traffic.Venue{Key: v.Key, Name: v.Name, Kind: v.Kind, Visitors: v.Visitors, PerWeek: v.PerWeek,
				Departs: v.Departs, Arrives: v.Arrives})
		}
		excursion, leisure := traffic.ExcursionStation(s.Name, s.Mode, s.Lon, s.Lat, s.Residents, s.Jobs, s.Leisure)
		out = append(out, traffic.Station{Key: s.Key, Name: s.Name, Mode: s.Mode, Lon: s.Lon, Lat: s.Lat,
			Class: s.Class, BusFeeders: s.BusFeeders, Residents: s.Residents, Jobs: s.Jobs, Leisure: leisure, Venues: venues,
			Linked: linked[s.ID], Excursion: excursion, LongDistance: s.LongDistance(), Hub: s.Hub(),
			Corridors: trafficCorridors(corridors[s.ID])})
	}
	return out
}

func freightCustomers(g *network.Graph) []freight.Customer {
	var out []freight.Customer
	for _, s := range g.Stations {
		if !s.Freight() || s.Isolated { // ohne Gleisverbindung nicht erreichbar
			continue
		}
		nets := usableNets(g, g.StationNets(s.ID))
		if len(nets) == 0 { // Feld- oder Werksbahn ohne Anschluss an ein richtiges Netz
			continue
		}
		out = append(out, freight.Customer{Key: s.Key, Name: s.Name, Category: s.FreightCat,
			Lon: s.Lon, Lat: s.Lat, AreaHa: s.FreightAreaHa, Nets: nets})
	}
	out = append(out, handoverGateways(g, corridorsAt(g))...) // Übergabebahnhöfe (Grenze)
	transfers := freightTransfers(g)
	for _, n := range freightNodes(g) { // Umschlagplätze (9b)
		c := nodeCustomer(g, n)
		if t := transfers[n.station.ID]; t != nil { // Umschlagplatz, an dem auch umgeladen wird
			c.Links = t.Links
			delete(transfers, n.station.ID)
		}
		out = append(out, c)
	}
	for _, t := range transfers { // Umladestellen zwischen zwei Spurweiten
		out = append(out, *t)
	}
	return out
}

type haltEvent struct {
	run   *store.PendingRun
	index int
	at    time.Time
}

// process rechnet alle Halte ab, deren Ankunftszeit erreicht ist.
func (e *economy) process(ctx context.Context) error {
	e.mu.Lock()
	defer e.mu.Unlock()
	runs, err := store.ListPendingRuns(ctx, e.pool)
	if err != nil {
		return err
	}
	now := time.Now()
	var events []haltEvent
	for _, r := range runs {
		for i := r.HaltsDone; i < len(r.HaltKeys) && i < len(r.HaltArr); i++ {
			at := r.DepartedAt.Add(time.Duration(r.HaltArr[i] / game.GameSpeed * float64(time.Second)))
			if at.After(now) {
				break
			}
			events = append(events, haltEvent{r, i, at})
		}
		if len(r.HaltArr) < len(r.HaltKeys) { // sollte nicht vorkommen – nicht ewig hängen bleiben
			r.HaltKeys = r.HaltKeys[:len(r.HaltArr)]
		}
	}
	sort.Slice(events, func(i, j int) bool { return events[i].at.Before(events[j].at) })
	g, _ := e.cache.get(ctx) // Güternetz des Zuges (für Umladestellen); ohne Netz: unbekannt
	charters, err := store.RunningCharterRuns(ctx, e.pool)
	if err != nil {
		return err
	}
	for _, ev := range events {
		r := ev.run
		// Sonderzug-Auftrag: geschlossene Gesellschaft – keine Fahrgäste; am Ziel die Pauschale
		charter := charters[r.ID]
		var res traffic.HaltResult
		if charter == nil {
			res = e.engine.Halt(traffic.HaltInput{
				Now: game.GameTime(ev.at), Halts: r.HaltKeys, Index: ev.index, Load: r.Load, Capacity: r.Capacity, Player: r.PlayerID,
				Historic: game.HistoricIDs(r.Composition), Ahead: r.PaxAhead,
			})
		} else if ev.index == charter.ToIndex {
			if err := inTx(ctx, e.pool, func(tx pgx.Tx) error { return settleCharter(ctx, tx, charter, r, ev.at) }); err != nil {
				log.Printf("Sonderzug %d abrechnen: %v", charter.ID, err)
			}
		}
		r.Load = res.Load
		revenue := game.Euro(res.Revenue)
		var cargo freight.HaltResult
		if len(r.CargoCap) > 0 || len(r.Cargo) > 0 {
			net := 0
			if g != nil {
				net = g.FreightNet(r.FirstPath, network.GaugeClass(r.Gauge))
			}
			// Im Umlauf sieht das Beladen auch die Halte der folgenden Zugläufe (nur Güter, nicht Fahrgäste)
			halts := r.HaltKeys
			if len(r.Ahead) > 0 {
				halts = append(slices.Clip(r.HaltKeys), r.Ahead...)
			}
			cargo = e.cargo.Halt(freight.HaltInput{
				Now: game.GameTime(ev.at), Halts: halts, Index: ev.index, Load: r.Cargo, Capacity: r.CargoCap, Net: net,
			})
			r.Cargo = cargo.Load
		}
		// Endhalt im Umlauf: was noch geladen ist, fährt im nächsten Zuglauf weiter
		handover := len(r.Ahead) > 0 && ev.index == len(r.HaltKeys)-1
		freightRevenue := game.Euro(cargo.Revenue)
		err := inTx(ctx, e.pool, func(tx pgx.Tx) error {
			if err := store.SaveRunProgress(ctx, tx, r.ID, ev.index+1, res.Load, revenue+freightRevenue, res.Boarded-res.ThroughIn,
				r.Cargo, cargo.Loaded); err != nil {
				return err
			}
			if handover {
				if err := store.SetVehicleCargo(ctx, tx, r.VehicleID, r.Cargo); err != nil {
					return err
				}
			}
			if err := store.BookFreight(ctx, tx, r.PlayerID, r.ID, freightRevenue, msg.New("lg.freight", "name", r.RouteName)); err != nil {
				return err
			}
			if err := store.BookFares(ctx, tx, r.PlayerID, r.ID, revenue, msg.New("lg.fares", "name", r.RouteName)); err != nil {
				return err
			}
			if err := store.AddScheduleStat(ctx, tx, store.ScheduleStat{ScheduleID: r.ScheduleID, PlayerID: r.PlayerID,
				Hour: statHour(ev.at), ScheduleFinance: store.ScheduleFinance{Passengers: res.Boarded - res.ThroughIn, Revenue: revenue + freightRevenue}}); err != nil {
				return err
			}
			return haltStats(ctx, tx, r, ev, res, revenue, freightRevenue, cargo.Loaded)
		})
		if err != nil {
			return err
		}
	}
	return nil
}

// round1 rundet Fahrgastzahlen für die Anzeige.
func round1(x float64) float64 { return math.Round(x*10) / 10 }

// statHour: Spielstunde eines Zeitpunkts (für die Statistik).
// statKeepHours: so lange (Spielstunden) bleibt die Statistik.
const statKeepHours = 30 * 24

// haltKeepHours: so lange (Spielstunden) bleibt der Fahrgastfluss je Halt.
const haltKeepHours = 7 * 24

func statHour(t time.Time) int64 { return int64(math.Floor(game.GameTime(t) / 3600)) }

// haltStats schreibt die Statistik eines Halts: Ein-, Aus- und Stehengebliebene (Zuglauf und
// Station), Auslastung bis zum nächsten Halt (Personen- und Platzkilometer, Stehende, Spitze),
// Einnahmen und beladene Güterwagen.
func haltStats(ctx context.Context, tx pgx.Tx, r *store.PendingRun, ev haltEvent, res traffic.HaltResult,
	fares, freightRev int64, wagons int) error {
	hour := statHour(ev.at)
	s := store.RouteStat{PlayerID: r.PlayerID, RouteID: r.RouteID, Hour: hour, RouteName: r.RouteName,
		Boarded: res.Boarded, Alighted: res.Alighted, LeftBehind: res.Left, Fares: fares, Freight: freightRev, Wagons: wagons}
	i := ev.index
	load := 0.0
	for _, g := range res.Load {
		load += g.N
	}
	seats, weight := r.Capacity, 1.0
	if t, err := game.NewTrain(r.Composition, ""); err == nil {
		seats, weight = t.Seats(), game.StandingWeight(t)
	}
	if i+1 < len(r.HaltD) && r.Capacity > 0 {
		km := math.Max(0, r.HaltD[i+1]-r.HaltD[i]) / 1000
		s.PKM, s.CKM = load*km, float64(r.Capacity)*km
		s.CrowdPKM = math.Max(0, load-float64(seats)) * km
		s.CrowdWPKM = s.CrowdPKM * weight
		s.Peak = load / float64(r.Capacity)
		if i+1 < len(r.HaltNames) {
			s.PeakAt = r.HaltNames[i] + " – " + r.HaltNames[i+1]
		}
	}
	if err := store.AddRouteStat(ctx, tx, s); err != nil {
		return err
	}
	if r.Capacity > 0 { // Fahrgastfluss je Halt (Güterzüge ohne Plätze nicht)
		h := store.HaltStat{PlayerID: r.PlayerID, ScheduleID: r.ScheduleID, RouteID: r.RouteID, Idx: i, Hour: hour,
			Boarded: res.Boarded - res.ThroughIn, Alighted: res.Alighted, LeftBehind: res.Left, Through: res.ThroughIn + res.ThroughOut,
			Load: load, Seats: seats, Capacity: r.Capacity}
		if i < len(r.HaltKeys) {
			h.Key = r.HaltKeys[i]
		}
		if i < len(r.HaltNames) {
			h.Name = r.HaltNames[i]
		}
		if i+1 >= len(r.HaltKeys) { // Endhalt: alle steigen aus bzw. fahren mit der Weiterfahrt weiter
			h.Load = 0
		}
		if err := store.AddHaltStat(ctx, tx, h); err != nil {
			return err
		}
	}
	if i < len(r.HaltKeys) {
		return store.AddStationStat(ctx, tx, r.PlayerID, r.HaltKeys[i], hour, res.Boarded-res.ThroughIn, res.Alighted, res.Left)
	}
	return nil
}

// syncBaseNames: Nach einem Import kann eine Station anders heißen (Namensregel im Importer,
// Änderung in OSM). Basen speichern den Namen beim Gründen – hier bekommen sie den aktuellen.
func syncBaseNames(ctx context.Context, pool *pgxpool.Pool, g *network.Graph) error {
	bases, err := store.AllBaseStops(ctx, pool)
	if err != nil {
		return err
	}
	for _, b := range bases {
		node, ok := g.FindStop(b.Stop)
		if !ok {
			continue
		}
		if st := g.StationAt(node); st != nil && st.Name != "" && st.Name != b.StationName {
			if err := store.RenameBaseStation(ctx, pool, b.ID, b.StationName, st.Name); err != nil {
				return err
			}
		}
	}
	return nil
}
