// econsim spielt einen gespeicherten Zuglauf mit echten Stationsdaten durch: Ein Zug fährt
// ihn im festen Takt (Hin- und, falls angegeben, Rückfahrt), und es wird ausgegeben, wie viele
// Fahrgäste er im eingeschwungenen Zustand mitnimmt und was er verdient.
// Analysewerkzeug zum Abstimmen des Fahrgastmodells – nicht Teil des Spiels.
//
//	docker compose run --rm go go run ./cmd/econsim -route 2 -back 0 -train t57 -every 20
package main

import (
	"context"
	"flag"
	"fmt"
	"log"
	"os"
	"strings"

	"github.com/jackc/pgx/v5/pgxpool"

	"trainsimulator/internal/game"
	"trainsimulator/internal/network"
	"trainsimulator/internal/store"
	"trainsimulator/internal/traffic"
)

func main() {
	routeID := flag.Int("route", 0, "Zuglauf (ID)")
	backID := flag.Int("back", 0, "Zuglauf für die Rückfahrt (ID, optional)")
	units := flag.String("train", "ferkeltaxi", "Fahrzeuge, durch Komma getrennt")
	every := flag.Float64("every", 60, "Takt in Spielminuten (je Richtung)")
	days := flag.Int("days", 3, "simulierte Spieltage (gemessen wird der letzte)")
	weekday := flag.Int("weekday", 2, "Wochentag des gemessenen Tages (0 = Montag … 5 = Samstag, 6 = Sonntag)")
	flag.Parse()

	ctx := context.Background()
	pool, err := pgxpool.New(ctx, os.Getenv("DATABASE_URL"))
	if err != nil {
		log.Fatal(err)
	}
	g, err := network.Load(ctx, pool)
	if err != nil {
		log.Fatal(err)
	}
	routes, err := store.ListRoutes(ctx, pool, 0)
	if err != nil {
		log.Fatal(err)
	}
	find := func(id int) *store.RouteRecord {
		for _, r := range routes {
			if r.ID == id {
				return r
			}
		}
		return nil
	}
	train, err := game.NewTrain(strings.Split(*units, ","), "")
	if err != nil {
		log.Fatal(err)
	}
	var legs []*store.RouteRecord
	for _, id := range []int{*routeID, *backID} {
		if id == 0 {
			continue
		}
		rec := find(id)
		if rec == nil || rec.NetworkVersion != g.Version {
			log.Fatalf("Zuglauf %d nicht gefunden oder nicht auf dem aktuellen Import", id)
		}
		legs = append(legs, rec)
	}
	if len(legs) == 0 {
		log.Fatal("-route fehlt")
	}

	var stations []traffic.Station
	for _, s := range g.Stations {
		excursion, leisure := traffic.ExcursionStation(s.Name, s.Mode, s.Lon, s.Lat, s.Residents, s.Jobs, s.Leisure)
		stations = append(stations, traffic.Station{Key: s.Key, Name: s.Name, Mode: s.Mode, Lon: s.Lon, Lat: s.Lat,
			Class: s.Class, BusFeeders: s.BusFeeders, Residents: s.Residents, Jobs: s.Jobs, Leisure: leisure,
			Excursion: excursion, LongDistance: s.LongDistance(), Hub: s.Hub()})
	}
	e := traffic.NewEngine()
	e.SetStations(stations)

	type leg struct {
		rec  *store.RouteRecord
		keys []string
		prof game.Profile
		fee  game.Fee
	}
	var ls []leg
	var lists [][]string
	for _, rec := range legs {
		revs, err := train.Check(g, rec.Route)
		if err != nil {
			log.Fatalf("%s: %v", rec.Name, err)
		}
		keys := make([]string, 0)
		for _, s := range g.HaltStations(rec.Route) {
			k := ""
			if s != nil {
				k = s.Key
			}
			keys = append(keys, k)
		}
		ls = append(ls, leg{rec, keys, game.Compute(g, rec.Route, train, revs), game.TrackFee(g, rec.Route, train)})
		lists = append(lists, keys)
	}
	e.SetRoutes(0, lists)

	var trips, pax, revenue, fees, peak, excursionists float64
	step := *every * 60
	historic := train.Historic()
	// Simulation so beginnen, dass der letzte (gemessene) Tag auf den gewünschten Wochentag fällt
	start := float64(((*weekday-(*days-1))%7+7)%7) * 86400
	for t := start; t < start+float64(*days)*86400; t += step {
		last := t >= start+float64(*days-1)*86400
		for _, l := range ls {
			var load []traffic.Group
			for i, h := range l.prof.Halts {
				r := e.Halt(traffic.HaltInput{Now: t + h.Arr, Halts: l.keys, Index: i, Load: load, Capacity: train.Capacity(),
					Historic: historic})
				load = r.Load
				onboard := 0.0
				for _, gr := range load {
					onboard += gr.N
				}
				if last {
					for _, gr := range load {
						if gr.IsExcursion() && gr.From == l.keys[i] {
							excursionists += gr.N
						}
					}
					pax += r.Boarded
					revenue += r.Revenue
					peak = max(peak, onboard)
				}
			}
			if last {
				trips++
				fees += float64(l.fee.Total+train.HistoricSurchargeOf(l.fee.Total)) / 100
			}
		}
	}
	fmt.Printf("Zug: %s (%d Plätze), Takt %.0f min, %d Halte, Fahrzeit %.0f min\n", train.Summary("de"), train.Capacity(),
		*every, len(ls[0].keys), ls[0].prof.Duration/60)
	fmt.Printf("je Fahrt (letzter Tag, %.0f Fahrten): %.1f Fahrgäste, %.2f € Fahrgeld, %.2f € Gebühr → %.2f € Gewinn; höchste Besetzung %.0f\n",
		trips, pax/trips, revenue/trips, fees/trips, (revenue-fees)/trips, peak)
	if historic {
		fmt.Printf("historischer Zug: Gebühr inkl. Betriebszuschlag; davon Ausflügler %.1f je Fahrt\n", excursionists/trips)
	}
	fmt.Printf("am Tag: %.0f € Gewinn\n", revenue-fees)
}
