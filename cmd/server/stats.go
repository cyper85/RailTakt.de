package main

import (
	"fmt"
	"math"
	"net/http"
	"sort"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	"trainsimulator/internal/game"
	"trainsimulator/internal/store"
)

// Statistik eines Spielers: Verlauf (Stunden/Tage), Zugläufe, Stationen und Engpass-Hinweise.
// Die Rohdaten sammeln Abfahrt, Halt, Störung und Neuplanung in game.stat_route/stat_station.

type statRoute struct {
	store.RouteTotal
	Schedule    string  `json:"schedule,omitempty"` // Umlauf, in dem der Zuglauf fährt
	Load        float64 `json:"load"`               // mittlere Auslastung (Personen-/Platzkilometer)
	Crowd       float64 `json:"crowd"`              // Anteil Stehender an den Personenkilometern
	Result      int64   `json:"result"`             // Einnahmen − Trassengebühren (Cent)
	DelayPerRun float64 `json:"delay_per_run"`      // Spielsekunden
}

type statStation struct {
	store.StationTotal
	LeftShare float64 `json:"left_share"` // Zurückgelassene je Wartende
}

type statHint struct {
	Level   string  `json:"level"` // bad | warn | info
	Text    string  `json:"text"`
	RouteID int     `json:"route_id,omitempty"`
	Station string  `json:"station,omitempty"`
	Weight  float64 `json:"-"`
}

type statPoint struct {
	store.SeriesPoint
	Repair int64 `json:"repair"`
	Invest int64 `json:"invest"`
	Sales  int64 `json:"sales"`
}

func registerStatsAPI(mux *http.ServeMux, pool *pgxpool.Pool, cache *graphCache) {
	registerPassengerFlowAPI(mux, pool)
	mux.HandleFunc("GET /api/statistics", withPlayer(pool, func(w http.ResponseWriter, r *http.Request, p *store.Player) {
		ctx := r.Context()
		days := r.URL.Query().Get("range") == "days"
		now := statHour(time.Now())
		bucket, from, window := int64(1), now-47, now-23 // 48 Stunden, Tabellen über 24 Stunden
		if days {
			bucket = 24
			from = (now/24 - 29) * 24 // 30 Tage, Tabellen über 7 Tage
			window = now - 7*24 + 1
		}
		series, err := store.StatSeries(ctx, pool, p.ID, from, bucket)
		if err != nil {
			serverError(w, err)
			return
		}
		// Ausgaben aus dem Kontoauszug erst ab Beginn der Statistik – sonst stünden Kosten ohne die
		// zugehörigen Einnahmen da (Fahrgeld zählt die Statistik je Halt, nicht der Kontoauszug).
		costFrom := from
		if first, ok, err := store.FirstStatHour(ctx, pool, p.ID); err == nil && ok && first > costFrom {
			costFrom = first
		}
		costs, err := store.LedgerSeries(ctx, pool, p.ID, costFrom, bucket, game.Epoch.Format(time.RFC3339), game.GameSpeed)
		if err != nil {
			serverError(w, err)
			return
		}
		points := mergeSeries(series, costs, from/bucket, now/bucket)
		// Tagesprofil: wann es voll ist – über den ganzen Zeitraum, je Tagesstunde (Mittel je Tag)
		day, err := store.DayProfile(ctx, pool, p.ID, from)
		if err != nil {
			serverError(w, err)
			return
		}
		daySpan := float64(now-max(from, costFrom)+1) / 24

		g, err := cache.get(ctx)
		if err != nil {
			serverError(w, err)
			return
		}
		schedOf := map[int]string{}
		if list, err := store.ListSchedules(ctx, pool, p.ID); err == nil {
			for _, s := range list {
				for _, id := range s.Routes {
					schedOf[id] = s.Name
				}
			}
		}
		totals, err := store.RouteTotals(ctx, pool, p.ID, window)
		if err != nil {
			serverError(w, err)
			return
		}
		var routes []statRoute
		for _, t := range totals {
			sr := statRoute{RouteTotal: t, Schedule: schedOf[t.RouteID], Result: t.Fares + t.Freight - t.Fees}
			if t.CKM > 0 {
				sr.Load = t.PKM / t.CKM
			}
			if t.PKM > 0 {
				sr.Crowd = t.CrowdPKM / t.PKM
			}
			if t.Runs > 0 {
				sr.DelayPerRun = t.DelayS / float64(t.Runs)
			}
			routes = append(routes, sr)
		}
		sort.Slice(routes, func(i, j int) bool { return routes[i].Boarded > routes[j].Boarded })

		names := map[string]string{}
		for _, s := range g.Stations {
			names[s.Key] = s.Name
		}
		st, err := store.StationTotals(ctx, pool, p.ID, window)
		if err != nil {
			serverError(w, err)
			return
		}
		var stations []statStation
		for _, s := range st {
			s.Name = names[s.Key]
			if s.Name == "" {
				s.Name = s.Key
			}
			ss := statStation{StationTotal: s}
			if wanted := s.Boarded + s.LeftBehind; wanted > 0 {
				ss.LeftShare = s.LeftBehind / wanted
			}
			stations = append(stations, ss)
		}
		top := append([]statStation(nil), stations...)
		sort.Slice(top, func(i, j int) bool { return top[i].Boarded > top[j].Boarded })
		// Schlechteste: die meisten Zurückgelassenen (absolut, dann Anteil)
		bottom := []statStation{}
		for _, s := range stations {
			if s.LeftBehind >= 1 {
				bottom = append(bottom, s)
			}
		}
		sort.Slice(bottom, func(i, j int) bool {
			if bottom[i].LeftBehind != bottom[j].LeftBehind {
				return bottom[i].LeftBehind > bottom[j].LeftBehind
			}
			return bottom[i].LeftShare > bottom[j].LeftShare
		})
		// Kundenzufriedenheit (letzte 72 Spielstunden) – gesamt und je Station
		sat, err := playerSatisfaction(ctx, pool, p, time.Now(), true)
		if err != nil {
			serverError(w, err)
			return
		}
		_, recs, err := loadRoutes(ctx, pool, cache, p.ID)
		if err != nil {
			serverError(w, err)
			return
		}
		satTop, satBottom, err := stationSatisfaction(ctx, pool, g, recs, p, time.Now())
		if err != nil {
			serverError(w, err)
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{
			"range": map[bool]string{true: "days", false: "hours"}[days], "now": now / bucket, "bucket": bucket,
			"series": points, "routes": nonNilSlice(routes), "top_stations": firstN(top, 10), "bottom_stations": firstN(bottom, 10),
			"hints": statHints(routes, stations, days), "satisfaction": sat, "sat_top": satTop, "sat_bottom": satBottom,
			"day": day, "day_span": math.Max(daySpan, 1.0/24),
		})
	}))
}

// mergeSeries: lückenlose Reihe von first bis last, Zuglauf-Werte und Kontoauszug zusammen.
func mergeSeries(series []store.SeriesPoint, costs []store.CostPoint, first, last int64) []statPoint {
	byB := map[int64]*statPoint{}
	out := make([]statPoint, 0, last-first+1)
	for b := first; b <= last; b++ {
		out = append(out, statPoint{SeriesPoint: store.SeriesPoint{Bucket: b}})
	}
	for i := range out {
		byB[out[i].Bucket] = &out[i]
	}
	for _, s := range series {
		if p := byB[s.Bucket]; p != nil {
			p.SeriesPoint = s
		}
	}
	for _, c := range costs {
		if p := byB[c.Bucket]; p != nil {
			p.Repair, p.Invest, p.Sales = c.Repair, c.Invest, c.Sales
		}
	}
	return out
}

// statHints: Engpässe und Schwachstellen, nach Gewicht sortiert (höchstens 12).
func statHints(routes []statRoute, stations []statStation, days bool) []statHint {
	span := "in den letzten 24 Spielstunden"
	if days {
		span = "in den letzten 7 Spieltagen"
	}
	var out []statHint
	for _, r := range routes {
		name := r.RouteName
		if r.Schedule != "" && r.Schedule != r.RouteName {
			name += " (Umlauf „" + r.Schedule + "“)"
		}
		wanted := r.Boarded + r.LeftBehind
		switch {
		case r.Peak >= 0.95 && wanted > 0 && r.LeftBehind/wanted > 0.05:
			out = append(out, statHint{Level: "bad", RouteID: r.RouteID, Weight: r.LeftBehind,
				Text: fmt.Sprintf("%s ist voll: %.0f Fahrgäste zurückgelassen, Spitze %.0f %% zwischen %s – größerer Zug oder dichterer Takt",
					name, r.LeftBehind, r.Peak*100, r.PeakAt)})
		case r.Crowd > 0.3:
			out = append(out, statHint{Level: "warn", RouteID: r.RouteID, Weight: r.Crowd * 100,
				Text: fmt.Sprintf("%s: %.0f %% der Fahrgäste stehen (Spitze zwischen %s) – mehr Sitzplätze machen zufriedener",
					name, r.Crowd*100, r.PeakAt)})
		}
		if r.Breakdowns >= 2 {
			out = append(out, statHint{Level: "bad", RouteID: r.RouteID, Weight: float64(r.Breakdowns) * 50,
				Text: fmt.Sprintf("%s: %d Störungen %s – Züge warten lassen (Werkstatt) oder neuere Fahrzeuge", name, r.Breakdowns, span)})
		}
		if r.Runs >= 3 && r.DelayPerRun > 300 {
			out = append(out, statHint{Level: "warn", RouteID: r.RouteID, Weight: r.DelayPerRun / 6,
				Text: fmt.Sprintf("%s: im Mittel %.0f min Wartezeit je Fahrt – Strecke ausgelastet oder Takte stören sich", name, r.DelayPerRun/60)})
		}
		if r.Runs >= 4 && r.CKM > 0 && r.Load < 0.12 {
			out = append(out, statHint{Level: "info", RouteID: r.RouteID, Weight: 10,
				Text: fmt.Sprintf("%s ist schwach ausgelastet (%.0f %%) – kleinerer Zug oder seltener fahren", name, r.Load*100)})
		}
		if r.Runs >= 2 && r.Result < 0 {
			out = append(out, statHint{Level: "warn", RouteID: r.RouteID, Weight: float64(-r.Result) / 10000,
				Text: fmt.Sprintf("%s fährt Verlust: %s %s", name, euroText(r.Result), span)})
		}
	}
	for _, s := range stations {
		if s.LeftBehind >= 10 && s.LeftShare > 0.1 {
			out = append(out, statHint{Level: "bad", Station: s.Key, Weight: s.LeftBehind,
				Text: fmt.Sprintf("%s: %.0f Fahrgäste zurückgelassen (%.0f %% der Wartenden) – hier fehlen Plätze", s.Name, s.LeftBehind, s.LeftShare*100)})
		}
	}
	sort.SliceStable(out, func(i, j int) bool { return out[i].Weight > out[j].Weight })
	if len(out) > 12 {
		out = out[:12]
	}
	if out == nil {
		out = []statHint{}
	}
	return out
}

// euroText: ganze Euro mit Tausenderpunkten („1.250.000 €“, „-55 €“).
func euroText(cent int64) string {
	e := int64(math.Round(float64(cent) / 100))
	sign := ""
	if e < 0 {
		sign, e = "-", -e
	}
	s := fmt.Sprint(e)
	for i := len(s) - 3; i > 0; i -= 3 {
		s = s[:i] + "." + s[i:]
	}
	return sign + s + " €"
}

func firstN(s []statStation, n int) []statStation {
	if len(s) > n {
		s = s[:n]
	}
	if s == nil {
		return []statStation{}
	}
	return s
}
