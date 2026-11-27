package main

import (
	"context"
	"fmt"
	"hash/fnv"
	"math"
	"math/rand/v2"
	"net/http"
	"sort"
	"strings"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	"trainsimulator/internal/game"
	"trainsimulator/internal/geo"
	"trainsimulator/internal/network"
	"trainsimulator/internal/store"
	"trainsimulator/internal/traffic"
)

// Nachrichten (Fenster „Nachrichten“) und Zufallsereignisse – einmal je Spieltag erzeugt.

var weekdayNames = []string{"Montag", "Dienstag", "Mittwoch", "Donnerstag", "Freitag", "Samstag", "Sonntag"}

func dayName(day, today int) string {
	switch day {
	case today:
		return "Heute"
	case today + 1:
		return "Morgen"
	}
	return weekdayNames[((day%7)+7)%7]
}

func ptr[T any](v T) *T { return &v }

// dailyNews: Veranstaltungen an angebundenen Stationen (nächste 2 Tage), erreichte Freischaltungen,
// Wachstum des Unternehmens (Gebührenzuschlag).
func (e *economy) dailyNews(ctx context.Context, now time.Time) error {
	g, err := e.cache.get(ctx)
	if err != nil {
		return err
	}
	gt := game.GameTime(now)
	today := int(math.Floor(gt / 86400))
	players, err := store.ActiveStatPlayers(ctx, e.pool, statHour(now)-7*24)
	if err != nil {
		return err
	}
	for _, id := range players {
		p, err := store.GetPlayer(ctx, e.pool, id)
		if err != nil {
			continue
		}
		pid := p.ID
		// Veranstaltungen an Stationen, die eigene Zugläufe anfahren
		_, routes, err := loadRoutes(ctx, e.pool, e.cache, p.ID)
		if err != nil {
			return err
		}
		seen := map[int]bool{}
		for _, rec := range routes {
			for _, st := range g.HaltStations(rec.Route) {
				if st == nil || seen[st.ID] || len(st.Venues) == 0 {
					continue
				}
				seen[st.ID] = true
				if err := venueNews(ctx, e.pool, st, pid, gt, today); err != nil {
					return err
				}
			}
		}
		// Freischaltungen, die durch beförderte Fahrgäste erreicht sind
		prog, err := store.LoadProgress(ctx, e.pool, p.ID)
		if err == nil {
			for _, u := range game.Unlocks {
				if u.Passengers > 0 && prog.Passengers >= u.Passengers {
					if _, err := store.AddNews(ctx, e.pool, store.News{GameTime: gt, PlayerID: &pid, Kind: "unlock",
						Key: "unlock:" + u.ID, Title: "Freigeschaltet: " + u.Name, Body: u.Description}); err != nil {
						return err
					}
				}
			}
		}
		// Wachstum: Gebührenzuschlag in 0,1er-Stufen
		if f, err := playerFeeFactors(ctx, e.pool, p); err == nil && f.Size >= 1.1 {
			step := math.Floor(f.Size*10) / 10
			if _, err := store.AddNews(ctx, e.pool, store.News{GameTime: gt, PlayerID: &pid, Kind: "size",
				Key:   fmt.Sprintf("size:%.1f", step),
				Title: fmt.Sprintf("Dein Unternehmen wächst: Trassenpreise ×%s", strings.Replace(fmt.Sprintf("%.1f", step), ".", ",", 1)),
				Body: fmt.Sprintf("Mit %s Vermögen und %s Umsatz in 7 Spieltagen zahlst du einen Größenzuschlag auf Trassen- und Stationsentgelte (höchstens ×2).",
					euroText(f.Assets), euroText(f.Week))}); err != nil {
				return err
			}
		}
	}
	return nil
}

func venueNews(ctx context.Context, db store.Querier, st *network.Station, playerID int, gt float64, today int) error {
	venues := make([]traffic.Venue, 0, len(st.Venues))
	for _, v := range st.Venues {
		venues = append(venues, traffic.Venue{Key: v.Key, Name: v.Name, Kind: v.Kind, Visitors: v.Visitors})
	}
	for _, ev := range traffic.UpcomingEvents(venues, gt, 2) {
		title := fmt.Sprintf("%s %d–%d Uhr: %s in %s", dayName(ev.Day, today), ev.From, ev.To, ev.Label, ev.Name)
		body := fmt.Sprintf("Bis zu %s Besucher kommen mit der Bahn – Halt %s. Anreise vorher, Abreise danach: Zusatzfahrten lohnen sich.",
			strings.ReplaceAll(fmt.Sprintf("%.0f", ev.Visitors), ",", "."), st.Name)
		if _, err := store.AddNews(ctx, db, store.News{GameTime: gt, PlayerID: &playerID, Kind: "event",
			Key: fmt.Sprintf("venue:%s:%d:%s", st.Key, ev.Day, ev.Name), Title: title, Body: body,
			Lon: ptr(st.Lon), Lat: ptr(st.Lat)}); err != nil {
			return err
		}
	}
	return nil
}

// ── Zufallsereignisse ────────────────────────────────────────────────────────

// randomEvents: je Spieltag (vorhersagbar ausgewürfelt) höchstens ein globales Ereignis
// (Gebühren oder Fahrzeugpreise), oft ein regionales (Nachfrage) und persönliche Prämien/Bußgelder.
func (e *economy) randomEvents(ctx context.Context, inf *store.Infra, now time.Time) error {
	hour := statHour(now)
	day := hour / 24
	h := fnv.New64a()
	fmt.Fprintf(h, "events:%d", day)
	rng := rand.New(rand.NewPCG(h.Sum64(), uint64(day)))
	gt := game.GameTime(now)
	news := func(n store.News) error {
		n.GameTime = gt
		_, err := store.AddNews(ctx, e.pool, n)
		return err
	}
	// 1. global: Gebühren oder Fahrzeugpreise (60 %)
	if rng.Float64() < 0.6 {
		switch rng.IntN(4) {
		case 0:
			inf.EventFee, inf.EventFeeUntil = 0.8, hour+48
			if err := news(store.News{Kind: "random", Key: fmt.Sprintf("rnd:fee:%d", day),
				Title: "Bundesmittel für die Schiene: Trassenpreise 2 Tage −20 %",
				Body:  "Ein Förderprogramm des Bundes übernimmt einen Teil der Trassen- und Stationsentgelte – zwei Spieltage lang."}); err != nil {
				return err
			}
		case 1:
			inf.EventFee, inf.EventFeeUntil = 1.15, hour+24
			if err := news(store.News{Kind: "random", Key: fmt.Sprintf("rnd:fee:%d", day),
				Title: "Bauarbeiten im Netz: Trassenpreise 1 Tag +15 %",
				Body:  "Für dringende Gleiserneuerungen erhebt der Netzbetreiber einen Baukostenzuschlag auf alle Entgelte."}); err != nil {
				return err
			}
		case 2:
			inf.EventPrice, inf.EventPriceUntil = 0.9, hour+72
			if err := news(store.News{Kind: "random", Key: fmt.Sprintf("rnd:price:%d", day),
				Title: "Herstellerrabatt: Fahrzeuge 3 Tage −10 %",
				Body:  "Die Fahrzeughersteller räumen ihre Lager – Neufahrzeuge und Umbauten sind drei Spieltage lang günstiger."}); err != nil {
				return err
			}
		default:
			inf.EventPrice, inf.EventPriceUntil = 1.15, hour+72
			if err := news(store.News{Kind: "random", Key: fmt.Sprintf("rnd:price:%d", day),
				Title: "Lieferengpässe: Fahrzeuge 3 Tage +15 %",
				Body:  "Knappe Bauteile verteuern Neufahrzeuge und Umbauten für drei Spieltage."}); err != nil {
				return err
			}
		}
	}
	// 2. regional: Stadtfest o. Ä. – mehr Fahrgäste an einer größeren, bedienten Station (50 %)
	if rng.Float64() < 0.5 {
		if err := e.demandEvent(ctx, rng, hour, news); err != nil {
			return err
		}
	}
	// 3. persönlich: Förderprämie für sehr zufriedene Kunden, Bußgeld bei vielen Störungen
	players, err := store.ActiveStatPlayers(ctx, e.pool, hour-24)
	if err != nil {
		return err
	}
	for _, id := range players {
		p, err := store.GetPlayer(ctx, e.pool, id)
		if err != nil {
			continue
		}
		sat, err := playerSatisfaction(ctx, e.pool, p, now)
		if err != nil {
			continue
		}
		week, _ := store.WeekRevenue(ctx, e.pool, p.ID, weekAgo(now))
		pid := p.ID
		s, _ := store.ServiceTotals(ctx, e.pool, p.ID, hour-24)
		switch {
		case !sat.NoData && sat.Score >= 80 && rng.Float64() < 0.3:
			amount := game.Cents(math.Min(float64(week)*0.02, 200000*100))
			amount = max(amount, 5000*100)
			if err := payEvent(ctx, e.pool, p.ID, amount, "Förderprämie für zufriedene Fahrgäste"); err != nil {
				return err
			}
			if err := news(store.News{PlayerID: &pid, Kind: "random", Key: fmt.Sprintf("rnd:bonus:%d", day),
				Title: fmt.Sprintf("Förderprämie: %s für guten Service", euroText(amount)),
				Body:  fmt.Sprintf("Der Verkehrsverbund belohnt deine Kundenzufriedenheit von %.0f mit einer Prämie.", sat.Score)}); err != nil {
				return err
			}
		case s.Breakdowns >= 3:
			amount := game.Cents(math.Max(float64(week)*0.01, 5000*100))
			if err := payEvent(ctx, e.pool, p.ID, -amount, "Bußgeld wegen häufiger Störungen"); err != nil {
				return err
			}
			if err := news(store.News{PlayerID: &pid, Kind: "random", Key: fmt.Sprintf("rnd:fine:%d", day),
				Title: fmt.Sprintf("Bußgeld: %s wegen häufiger Störungen", euroText(amount)),
				Body:  fmt.Sprintf("%d Störungen an einem Spieltag – die Aufsichtsbehörde mahnt bessere Wartung an.", s.Breakdowns)}); err != nil {
				return err
			}
		}
	}
	return nil
}

// payEvent bucht eine Prämie (+) bzw. ein Bußgeld (−) auf das Spielerkonto.
func payEvent(ctx context.Context, db store.Querier, playerID int, amount game.Cents, text string) error {
	if _, err := db.Exec(ctx, `UPDATE game.player SET money = money + $2 WHERE id = $1`, playerID, amount); err != nil {
		return err
	}
	_, err := db.Exec(ctx, `INSERT INTO game.ledger (player_id, amount, kind, text) VALUES ($1, $2, 'event', $3)`, playerID, amount, text)
	return err
}

// demandEvent: Stadtfest, Konzert, Markt – an einer zufälligen bedienten Station der Klasse 1–4
// und den Stationen bis 1,5 km darum für einen Spieltag mehr Fahrgäste.
func (e *economy) demandEvent(ctx context.Context, rng *rand.Rand, hour int64, news func(store.News) error) error {
	g, err := e.cache.get(ctx)
	if err != nil {
		return err
	}
	rows, err := e.pool.Query(ctx, `SELECT station_key FROM game.infra_station_use WHERE last_hour >= $1 AND class <= 4 ORDER BY station_key`, hour-48)
	if err != nil {
		return err
	}
	var keys []string
	for rows.Next() {
		var k string
		if err := rows.Scan(&k); err == nil {
			keys = append(keys, k)
		}
	}
	rows.Close()
	if len(keys) == 0 {
		return nil
	}
	var center *network.Station
	key := keys[rng.IntN(len(keys))]
	for _, s := range g.Stations {
		if s.Key == key {
			center = s
		}
	}
	if center == nil {
		return nil
	}
	kinds := []struct{ title, body string }{
		{"Stadtfest in %s", "Das Stadtfest lockt Besucher aus der ganzen Region – heute fahren rund 50 %% mehr Menschen von und nach %s."},
		{"Weihnachtsmarkt in %s", "Der Markt in %s ist gut besucht: rund 50 %% mehr Fahrgäste für einen Tag."},
		{"Großkonzert in %s", "Ein Open-Air-Konzert füllt %s – heute rund 50 %% mehr Fahrgäste."},
		{"Messe- und Ausstellungstag in %s", "Fachbesucher strömen nach %s: rund 50 %% mehr Fahrgäste für einen Tag."},
	}
	k := kinds[rng.IntN(len(kinds))]
	var near []string
	for _, s := range g.Stations {
		if s.Freight() {
			continue
		}
		if geo.Distance(geo.Point{Lon: s.Lon, Lat: s.Lat}, geo.Point{Lon: center.Lon, Lat: center.Lat}) <= 1500 {
			near = append(near, s.Key)
		}
	}
	sort.Strings(near)
	for _, nk := range near {
		if err := store.AddDemandEvent(ctx, e.pool, nk, 1.5, hour+24); err != nil {
			return err
		}
	}
	return news(store.News{Kind: "random", Key: fmt.Sprintf("rnd:demand:%d", hour/24),
		Title: fmt.Sprintf(k.title, center.Name), Body: fmt.Sprintf(k.body, center.Name), Lon: ptr(center.Lon), Lat: ptr(center.Lat)})
}

// ── API ──────────────────────────────────────────────────────────────────────

func registerNewsAPI(mux *http.ServeMux, pool *pgxpool.Pool) {
	mux.HandleFunc("GET /api/news", func(w http.ResponseWriter, r *http.Request) {
		p, ok := requirePlayer(w, r, pool)
		if !ok {
			return
		}
		list, err := store.ListNews(r.Context(), pool, p.ID, 40)
		if err != nil {
			serverError(w, err)
			return
		}
		writeJSON(w, http.StatusOK, list)
	})
	mux.HandleFunc("GET /api/infra", func(w http.ResponseWriter, r *http.Request) {
		p, ok := requirePlayer(w, r, pool)
		if !ok {
			return
		}
		ctx := r.Context()
		now := time.Now()
		hour := statHour(now)
		inf, err := store.GetInfra(ctx, pool)
		if err != nil {
			serverError(w, err)
			return
		}
		upkeep, err := store.UpkeepSince(ctx, pool, hour-24)
		if err != nil {
			serverError(w, err)
			return
		}
		f, err := playerFeeFactors(ctx, pool, p)
		if err != nil {
			serverError(w, err)
			return
		}
		days := r.URL.Query().Get("range") == "days"
		bucket, from := int64(1), hour-47
		if days {
			bucket, from = 24, (hour/24-29)*24
		}
		series, err := store.InfraSeries(ctx, pool, p.ID, from, bucket)
		if err != nil {
			serverError(w, err)
			return
		}
		reserve := 0.0
		if upkeep > 0 {
			reserve = float64(inf.Balance) / float64(upkeep)
		}
		first, ok, err := store.InfraFirstHour(ctx, pool)
		if err != nil {
			serverError(w, err)
			return
		}
		warming := !ok || first > hour-24 // noch kein ganzer Spieltag gemessen
		writeJSON(w, http.StatusOK, map[string]any{
			"balance": inf.Balance, "fee_level": inf.FeeLevel, "upkeep_day": upkeep, "reserve_days": reserve, "warming": warming,
			"factors": f, "price_factor": activeFactor(inf.EventPrice, inf.EventPriceUntil, hour),
			"event_fee_until": inf.EventFeeUntil, "event_price_until": inf.EventPriceUntil,
			"series": series, "bucket": bucket, "first": from / bucket, "now": hour / bucket,
		})
	})
}
