package main

import (
	"context"
	"fmt"
	"log"
	"math"
	"sync"
	"time"

	"trainsimulator/internal/game"
	"trainsimulator/internal/network"
	"trainsimulator/internal/store"
)

// Infrastrukturkasse (game/infra.go): Gebühren hinein, Instandhaltung hinaus, Regelkreis auf die
// Gebühren, Zuschlag nach Unternehmensgröße, Entnahme des Landes.

// feeFactors: woraus sich der Faktor auf die Trassengebühr eines Spielers zusammensetzt.
type feeFactors struct {
	Level  float64 `json:"level"` // Regelkreis der Kasse
	Size   float64 `json:"size"`  // Unternehmensgröße
	Event  float64 `json:"event"` // Ereignis (Gebührensenkung/-erhöhung)
	Total  float64 `json:"total"`
	Assets int64   `json:"assets"` // Cent
	Week   int64   `json:"week"`   // Umsatz der letzten 7 Spieltage, Cent
}

// weekAgo: 7 Spieltage zurück (echte Zeit).
func weekAgo(now time.Time) time.Time {
	return now.Add(-time.Duration(7 * 86400 / game.GameSpeed * float64(time.Second)))
}

// activeFactor: Ereignis-Faktor, solange er gilt.
func activeFactor(f float64, until, hour int64) float64 {
	if until >= hour && f > 0 {
		return f
	}
	return 1
}

// weekRevenueTTL: so lange gilt ein gelesener Wochenumsatz. Die Summe über 7 Spieltage ändert sich in
// einer Minute kaum, wurde aber je Abfahrt neu gelesen (Dutzende Male je Takt, je ~40 ms).
const weekRevenueTTL = time.Minute

var weekRevenueCache = struct {
	sync.Mutex
	m map[int]cachedRevenue
}{m: map[int]cachedRevenue{}}

type cachedRevenue struct {
	cents int64
	at    time.Time
}

// weekRevenue: Umsatz der letzten 7 Spieltage (Cent), höchstens weekRevenueTTL alt.
func weekRevenue(ctx context.Context, db store.Querier, playerID int, now time.Time) (int64, error) {
	weekRevenueCache.Lock()
	c, ok := weekRevenueCache.m[playerID]
	weekRevenueCache.Unlock()
	if ok && now.Sub(c.at) < weekRevenueTTL && !now.Before(c.at) {
		return c.cents, nil
	}
	cents, err := store.WeekRevenue(ctx, db, playerID, weekAgo(now))
	if err != nil {
		return 0, err
	}
	weekRevenueCache.Lock()
	weekRevenueCache.m[playerID] = cachedRevenue{cents: cents, at: now}
	weekRevenueCache.Unlock()
	return cents, nil
}

func playerFeeFactors(ctx context.Context, db store.Querier, p *store.Player) (feeFactors, error) {
	now := time.Now()
	inf, err := store.GetInfra(ctx, db)
	if err != nil {
		return feeFactors{}, err
	}
	vehicles, err := store.ListVehicles(ctx, db, p.ID)
	if err != nil {
		return feeFactors{}, err
	}
	assets := p.Money
	for _, v := range vehicles {
		if t, err := trainOf(v); err == nil {
			assets += game.ResaleValue(t.IDs())
		}
	}
	week, err := weekRevenue(ctx, db, p.ID, now)
	if err != nil {
		return feeFactors{}, err
	}
	f := feeFactors{Level: inf.FeeLevel, Size: game.SizeFactor(float64(assets)/100, float64(week)/100),
		Event: activeFactor(inf.EventFee, inf.EventFeeUntil, statHour(now)), Assets: assets, Week: week}
	f.Total = f.Level * f.Size * f.Event
	return f, nil
}

// scaledFee: Grundgebühr × Faktor.
func scaledFee(f game.Fee, factor float64) game.Fee {
	f.Track = game.Cents(math.Round(float64(f.Track) * factor))
	f.Stations = game.Cents(math.Round(float64(f.Stations) * factor))
	f.Total = f.Track + f.Stations
	return f
}

// priceFactor: Ereignis auf Fahrzeugpreise (1 = keins).
func priceFactor(ctx context.Context, db store.Querier) float64 {
	inf, err := store.GetInfra(ctx, db)
	if err != nil {
		return 1
	}
	return activeFactor(inf.EventPrice, inf.EventPriceUntil, statHour(time.Now()))
}

// bookRunInfra: eine Fahrt in der Kasse – Gebühr hinein, Verschleiß hinaus, Strecken und Stationen
// als genutzt merken.
func bookRunInfra(ctx context.Context, db store.Querier, g *network.Graph, r network.Route, train game.Train,
	playerID int, fee game.Cents, name string, now time.Time) error {
	hour := statHour(now)
	if err := store.InfraBook(ctx, db, hour, fee, "fees", &playerID, name); err != nil {
		return err
	}
	if err := store.InfraBook(ctx, db, hour, -game.Wear(g, r, train), "wear", &playerID, name); err != nil {
		return err
	}
	paths := make([]int, 0, len(r.Steps))
	for _, s := range r.Steps {
		paths = append(paths, s.Path)
	}
	if err := store.MarkPathUse(ctx, db, paths, hour); err != nil {
		return err
	}
	var keys []string
	var classes []int
	seen := map[string]bool{}
	for _, st := range g.HaltStations(r) {
		if st != nil && !seen[st.Key] {
			seen[st.Key] = true
			keys = append(keys, st.Key)
			classes = append(classes, st.Class)
		}
	}
	return store.MarkStationUse(ctx, db, keys, classes, hour)
}

// runInfra: Grundkosten je Spielstunde, einmal je Spieltag Regelkreis, Entnahme, Nachrichten und
// Ereignisse. Läuft im Takt des Servers; holt verpasste Stunden (höchstens 2 Tage) nach.
func (e *economy) runInfra(ctx context.Context) error {
	now := time.Now()
	hour := statHour(now)
	if err := store.EnsureInfra(ctx, e.pool, game.InfraStartEUR*100, hour); err != nil {
		return err
	}
	inf, err := store.GetInfra(ctx, e.pool)
	if err != nil {
		return err
	}
	if hour > inf.LastHour {
		g, err := e.cache.get(ctx)
		if err != nil {
			return err
		}
		hours := min(hour-inf.LastHour, 48)
		track, stations, err := upkeepPerHour(ctx, e.pool, g, hour)
		if err != nil {
			return err
		}
		if err := store.InfraBook(ctx, e.pool, hour, -int64(math.Round(track*float64(hours))), "track",
			nil, "Instandhaltung Strecken"); err != nil {
			return err
		}
		if err := store.InfraBook(ctx, e.pool, hour, -int64(math.Round(stations*float64(hours))), "stations",
			nil, "Instandhaltung Bahnhöfe"); err != nil {
			return err
		}
		inf.LastHour = hour
	}
	if day := hour / 24; day > inf.LastDay {
		if err := e.dailyInfra(ctx, &inf, now); err != nil {
			return err
		}
		inf.LastDay = day
	}
	return store.SaveInfraState(ctx, e.pool, inf)
}

// upkeepPerHour: Grundkosten (Cent) der genutzten Strecken und Stationen je Spielstunde.
func upkeepPerHour(ctx context.Context, db store.Querier, g *network.Graph, hour int64) (track, stations float64, err error) {
	paths, err := store.UsedPaths(ctx, db, hour-game.InfraUseHours)
	if err != nil {
		return 0, 0, err
	}
	for _, id := range paths {
		if p := g.Paths[id]; p != nil {
			track += game.PathUpkeepPerHour(p)
		}
	}
	classes, err := store.UsedStationClasses(ctx, db, hour-game.InfraUseHours)
	if err != nil {
		return 0, 0, err
	}
	for _, c := range classes {
		stations += game.StationUpkeepPerHour(c)
	}
	return track, stations, nil
}

// dailyInfra: Regelkreis, Entnahme des Landes, Nachrichten und Zufallsereignisse (einmal je Spieltag).
func (e *economy) dailyInfra(ctx context.Context, inf *store.Infra, now time.Time) error {
	hour := statHour(now)
	upkeep, err := store.UpkeepSince(ctx, e.pool, hour-24)
	if err != nil {
		return err
	}
	fresh, err := store.GetInfra(ctx, e.pool) // Kassenstand nach den Buchungen
	if err != nil {
		return err
	}
	gt := game.GameTime(now)
	// Regelkreis und Entnahme erst, wenn die Kasse einen ganzen Spieltag Daten hat – sonst ist die
	// „Instandhaltung je Tag“ zu klein und die Reserve scheint riesig (Fehler beim ersten Start).
	first, ok, err := store.InfraFirstHour(ctx, e.pool)
	if err != nil {
		return err
	}
	if ok && first <= hour-24 && upkeep > 0 {
		// Entnahme des Landes bei übervoller Kasse – freundlich formuliert
		if grab := game.StateGrab(float64(fresh.Balance), float64(upkeep)); grab > 0 {
			if err := store.InfraBook(ctx, e.pool, hour, -grab, "state", nil, "Überschuss an das Land"); err != nil {
				return err
			}
			fresh.Balance -= grab
			title, body := stateGrabText(grab, int(hour/24))
			if _, err := store.AddNews(ctx, e.pool, store.News{GameTime: gt, Kind: "state",
				Key: fmt.Sprintf("state:%d", hour/24), Title: title, Body: body}); err != nil {
				return err
			}
		}
		reserve := float64(fresh.Balance) / float64(upkeep)
		next := game.NextFeeLevel(inf.FeeLevel, reserve)
		if next != inf.FeeLevel {
			title := fmt.Sprintf("Trassenpreise steigen um %.0f %%", (next/inf.FeeLevel-1)*100)
			body := fmt.Sprintf("Die Infrastrukturkasse reicht nur noch für %.0f Tage Instandhaltung. Der Netzbetreiber hebt die Trassen- und Stationsentgelte an (Faktor %.2f).", math.Max(0, reserve), next)
			if next < inf.FeeLevel {
				title = fmt.Sprintf("Trassenpreise sinken um %.0f %%", (1-next/inf.FeeLevel)*100)
				body = fmt.Sprintf("Die Infrastrukturkasse ist gut gefüllt (%.0f Tage Instandhaltung). Der Netzbetreiber senkt die Entgelte (Faktor %.2f).", reserve, next)
			}
			if _, err := store.AddNews(ctx, e.pool, store.News{GameTime: gt, Kind: "fee",
				Key: fmt.Sprintf("fee:%d", hour/24), Title: title, Body: body}); err != nil {
				return err
			}
			inf.FeeLevel = next
		}
	}
	if err := e.dailyNews(ctx, now); err != nil {
		log.Printf("Nachrichten: %v", err)
	}
	if err := e.randomEvents(ctx, inf, now); err != nil {
		log.Printf("Ereignisse: %v", err)
	}
	return nil
}

// stateGrabText: positiv formulierte Meldung zur Entnahme – wechselnde Projekte.
func stateGrabText(grab game.Cents, day int) (string, string) {
	projects := []string{
		"neue Radwege zwischen Dörfern und Bahnhöfen",
		"die Sanierung von Schulen und Kitas",
		"Freibäder und Sporthallen in den Landkreisen",
		"schnelles Internet im ländlichen Raum",
		"Lärmschutz und Grünanlagen in den Städten",
		"Theater, Museen und die Thüringer Schlösser",
	}
	p := projects[((day%len(projects))+len(projects))%len(projects)]
	return fmt.Sprintf("Erfolgreiches Jahr auf der Schiene: Freistaat investiert %s", euroText(grab)),
		fmt.Sprintf("Die gut gefüllte Infrastrukturkasse macht es möglich: Das Land nimmt %s aus den Überschüssen und investiert sie in %s. Die Kasse behält genug für die Instandhaltung – steigt der Bedarf, werden die Trassenpreise angepasst.", euroText(grab), p)
}

// updateDemandEvents: laufende Nachfrage-Ereignisse (Stadtfest u. Ä.) ans Fahrgastmodell.
func (e *economy) updateDemandEvents(ctx context.Context) {
	boost, err := store.ActiveDemandEvents(ctx, e.pool, statHour(time.Now()))
	if err != nil {
		log.Printf("Nachfrage-Ereignisse: %v", err)
		return
	}
	e.engine.SetBoost(boost)
}
