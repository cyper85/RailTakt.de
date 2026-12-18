package main

import (
	"context"
	"fmt"
	"log"
	"math"
	"math/rand/v2"
	"net/http"
	"strings"
	"time"
	"trainsimulator/internal/msg"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"trainsimulator/internal/game"
	"trainsimulator/internal/geo"
	"trainsimulator/internal/network"
	"trainsimulator/internal/store"
)

// Sonderzug-Aufträge (Stufe D der historischen Züge, Abschnitt 6 der Doku): Ein Besteller (Verein,
// Firma, Hochzeit …) möchte einen historischen Zug von A nach B zu fester Zeit. A und B liegen auf einem
// eigenen Zuglauf, den einer der eigenen historischen Züge befahren kann – der Auftrag ist also machbar.
//
//   - Angebot als Nachricht, 1–2 Spieltage im Voraus; annehmen bis 6 Spielstunden vor der Abfahrt.
//   - Erfüllt wird er automatisch von der ersten Fahrt eines historischen Zuges, die in A im Zeitfenster
//     (10 min zu früh … 15 min zu spät) abfährt und danach B erreicht. Diese Fahrt ist geschlossen: Sie
//     nimmt keine Fahrgäste mit (Charterzug).
//   - Bei Ankunft in B: Pauschale; ist der Zug unterwegs liegen geblieben, nur die Hälfte.
//   - Fährt bis zum Ende des Zeitfensters kein passender Zug ab (oder kommt er nie an): Vertragsstrafe.

const (
	charterEarly      = 10 * 60.0   // s Spielzeit: so viel zu früh gilt noch
	charterLate       = 15 * 60.0   // … so viel zu spät
	charterLeadMin    = 24 * 3600.0 // Abfahrt frühestens so weit im Voraus …
	charterLeadMax    = 48 * 3600.0 // … spätestens
	charterAcceptGap  = 6 * 3600.0  // annehmen bis so lange vor der Abfahrt
	charterOfferEvery = time.Hour   // echte Zeit zwischen zwei Angeboten an denselben Spieler (≈ 4 Spielstunden)
	charterMaxOpen    = 2           // höchstens so viele offene bzw. angenommene Aufträge je Spieler
	charterGiveUp     = 24 * 3600.0 // läuft eine Auftragsfahrt so lange nach der Abfahrt noch: gescheitert
	charterBaseEUR    = 1200.0      // Pauschale: Grundbetrag …
	charterPerKmEUR   = 45.0        // … plus je km Luftlinie von A nach B
	charterPenalty    = 0.25        // Vertragsstrafe als Anteil der Pauschale
	charterLateShare  = 0.5         // Anteil der Pauschale, wenn der Zug unterwegs liegen geblieben ist
	charterMinKm      = 3.0         // kürzere Fahrten bestellt niemand
)

// charterClients: Besteller der Sonderzüge als Schlüssel (Text im Frontend, client.*); gespeichert in
// game.charter.title. Ältere Aufträge tragen dort noch den deutschen Namen.
var charterClients = []string{
	"client.railwayClub", "client.wedding", "client.companyOuting", "client.seniors", "client.bowlingClub",
	"client.schoolLeavers", "client.localHistory", "client.sportsJubilee", "client.tourGroup", "client.birthday",
}

// charterTitle: Besteller als Meldungsparameter (Schlüssel bzw. alter Klartext).
func charterTitle(title string) any {
	if strings.HasPrefix(title, "client.") {
		return msg.New(title)
	}
	return title
}

// charters: Angebote verfallen lassen, ausgefallene Aufträge abrechnen, neue anbieten.
func (e *economy) charters(ctx context.Context) error {
	now := gameNow()
	offered, err := store.ChartersByStatus(ctx, e.pool, "offered")
	if err != nil {
		return err
	}
	for _, c := range offered {
		if now > c.AcceptBy {
			if _, err := store.SetCharterStatus(ctx, e.pool, c.ID, "expired", "offered"); err != nil {
				return err
			}
		}
	}
	accepted, err := store.ChartersByStatus(ctx, e.pool, "accepted")
	if err != nil {
		return err
	}
	for _, c := range accepted {
		if now > c.DepartAt+charterLate {
			e.failCharter(ctx, c, msg.New("charter.whyNoTrain"))
		}
	}
	running, err := store.ChartersByStatus(ctx, e.pool, "running")
	if err != nil {
		return err
	}
	for _, c := range running {
		if c.RunID == nil {
			continue
		}
		status, done, err := store.RunState(ctx, e.pool, *c.RunID)
		if err != nil {
			return err
		}
		switch {
		case status == "failed": // abgeschleppt (Störung nicht behoben, Blockade)
			e.failCharter(ctx, c, msg.New("charter.whyTowed"))
		case status == "arrived" && done > c.ToIndex && now > c.DepartAt+3600, now > c.DepartAt+charterGiveUp:
			// angekommen, aber nicht abgerechnet (sollte nicht vorkommen) bzw. hängen geblieben
			e.failCharter(ctx, c, msg.New("charter.whyNotArrived"))
		}
	}
	return e.offerCharters(ctx, now)
}

func (e *economy) failCharter(ctx context.Context, c *store.Charter, why *msg.Msg) {
	err := inTx(ctx, e.pool, func(tx pgx.Tx) error {
		ok, err := store.FinishCharter(ctx, tx, c.ID, "failed", -c.Penalty)
		if err != nil || !ok {
			return err
		}
		if err := store.Book(ctx, tx, c.PlayerID, -c.Penalty, "charter", msg.New("lg.charterPenalty",
			"title", charterTitle(c.Title), "from", c.FromName, "to", c.ToName), c.RunID); err != nil {
			return err
		}
		_, err = store.AddNews(ctx, tx, store.News{GameTime: gameNow(), PlayerID: &c.PlayerID, Kind: "charter",
			Key: fmt.Sprintf("charter-%d-failed", c.ID), Title: msg.New("news.charterFailed", "title", charterTitle(c.Title)),
			Body: msg.New("news.charterFailedBody", "from", c.FromName, "to", c.ToName, "why", why, "penalty", msg.Eur(c.Penalty))})
		return err
	})
	if err != nil {
		log.Printf("Sonderzug %d: %v", c.ID, err)
	}
}

// offerCharters: neue Angebote an Spieler mit historischen Zügen.
func (e *economy) offerCharters(ctx context.Context, now float64) error {
	g, err := e.cache.get(ctx)
	if err != nil {
		return err
	}
	ids, err := store.ActiveStatPlayers(ctx, e.pool, satisfactionFrom(time.Now()))
	if err != nil {
		return err
	}
	rng := rand.New(rand.NewPCG(uint64(time.Now().UnixNano()), 7))
	for _, pid := range ids {
		last, err := store.LastCharterAt(ctx, e.pool, pid)
		if err != nil {
			return err
		}
		if time.Since(last) < charterOfferEvery {
			continue
		}
		open, err := store.PlayerCharters(ctx, e.pool, pid, math.Inf(1))
		if err != nil {
			return err
		}
		if len(open) >= charterMaxOpen {
			continue
		}
		c := e.charterOffer(ctx, g, pid, now, rng)
		if c == nil {
			continue
		}
		err = inTx(ctx, e.pool, func(tx pgx.Tx) error {
			if err := store.InsertCharter(ctx, tx, c); err != nil {
				return err
			}
			lon, lat := stationLonLat(g, c.FromKey)
			_, err := store.AddNews(ctx, tx, store.News{GameTime: now, PlayerID: &pid, Kind: "charter",
				Key: fmt.Sprintf("charter-%d", c.ID), Title: msg.New("news.charterOffer", "title", charterTitle(c.Title)),
				Body: msg.New("news.charterOfferBody", "from", c.FromName, "to", c.ToName, "time", msg.Clock(c.DepartAt),
					"fee", msg.Eur(c.Fee), "by", msg.Clock(c.AcceptBy)),
				Lon: lon, Lat: lat})
			return err
		})
		if err != nil {
			return err
		}
	}
	return nil
}

// stationLonLat: Lage einer Station (für die Nachricht), nil wenn unbekannt.
func stationLonLat(g *network.Graph, key string) (*float64, *float64) {
	for _, s := range g.Stations {
		if s.Key == key {
			lon, lat := s.Lon, s.Lat
			return &lon, &lat
		}
	}
	return nil, nil
}

// charterOffer: ein machbarer Auftrag für den Spieler – Strecke aus einem eigenen Zuglauf, den einer seiner
// historischen Züge befahren kann; nil, wenn es keinen gibt.
func (e *economy) charterOffer(ctx context.Context, g *network.Graph, pid int, now float64, rng *rand.Rand) *store.Charter {
	vehicles, err := store.ListVehicles(ctx, e.pool, pid)
	if err != nil {
		return nil
	}
	routes, err := store.ListRoutes(ctx, e.pool, pid)
	if err != nil {
		return nil
	}
	type cand struct {
		train game.Train
		rec   *store.RouteRecord
	}
	var cands []cand
	for _, v := range vehicles {
		train, err := trainOf(v)
		if err != nil || !train.Museum() { // Sonderzüge nur mit Museumszügen
			continue
		}
		for _, rec := range routes {
			if rec.Status != "ok" || rec.NetworkVersion != g.Version || len(rec.Route.Steps) == 0 {
				continue
			}
			if _, err := train.Check(g, rec.Route); err == nil {
				cands = append(cands, cand{train, rec})
			}
		}
	}
	if len(cands) == 0 {
		return nil
	}
	ca := cands[rng.IntN(len(cands))]
	halts := g.HaltStations(ca.rec.Route)
	var stations []*network.Station
	for _, s := range halts {
		if s != nil {
			stations = append(stations, s)
		}
	}
	if len(stations) < 2 {
		return nil
	}
	// meist die ganze Strecke, sonst ein Abschnitt
	a, b := stations[0], stations[len(stations)-1]
	if len(stations) > 2 && rng.Float64() < 0.4 {
		i := rng.IntN(len(stations) - 1)
		j := i + 1 + rng.IntN(len(stations)-1-i)
		a, b = stations[i], stations[j]
	}
	km := geo.Meters(a.Lon, a.Lat, b.Lon, b.Lat) / 1000
	if a.Key == b.Key || km < charterMinKm {
		return nil
	}
	lead := charterLeadMin + rng.Float64()*(charterLeadMax-charterLeadMin)
	day := math.Floor((now + lead) / 86400)
	depart := day*86400 + float64(9+rng.IntN(7))*3600 + float64(rng.IntN(6))*600 // 9:00–15:50
	if depart-charterAcceptGap < now+3600 {
		depart += 86400
	}
	fee := (charterBaseEUR + charterPerKmEUR*km) * (0.8 + 0.45*rng.Float64())
	feeCents := int64(math.Round(fee/50)*50) * 100
	return &store.Charter{PlayerID: pid, Title: charterClients[rng.IntN(len(charterClients))],
		FromKey: a.Key, ToKey: b.Key, FromName: a.Name, ToName: b.Name, Mode: ca.train.Mode(), Gauge: ca.train.Gauge,
		DepartAt: depart, AcceptBy: depart - charterAcceptGap, Fee: feeCents,
		Penalty: int64(math.Round(float64(feeCents)*charterPenalty/100)) * 100}
}

// matchCharter: Erfüllt diese gerade losgeschickte Fahrt einen angenommenen Auftrag? Dann wird sie zur
// geschlossenen Sonderfahrt. Aufruf in der Transaktion des Losschickens.
func matchCharter(ctx context.Context, tx pgx.Tx, run *store.Run, train game.Train, prof game.Profile) (*store.Charter, error) {
	if !train.Museum() {
		return nil, nil
	}
	list, err := store.PlayerCharters(ctx, tx, run.PlayerID, math.Inf(1))
	if err != nil {
		return nil, err
	}
	start := game.GameTime(run.DepartedAt)
	for _, c := range list {
		if c.Status != "accepted" {
			continue
		}
		for i, k := range run.HaltKeys {
			if k != c.FromKey || i >= len(prof.Halts) {
				continue
			}
			dep := start + prof.Halts[i].Dep
			if dep < c.DepartAt-charterEarly || dep > c.DepartAt+charterLate {
				continue
			}
			for j := i + 1; j < len(run.HaltKeys); j++ {
				if run.HaltKeys[j] == c.ToKey {
					ok, err := store.StartCharter(ctx, tx, c.ID, run.ID, j)
					if err != nil || !ok {
						return nil, err
					}
					return c, nil
				}
			}
		}
	}
	return nil, nil
}

// settleCharter: Die Auftragsfahrt hat ihr Ziel erreicht – Pauschale (bei einer Störung unterwegs die Hälfte).
func settleCharter(ctx context.Context, tx pgx.Tx, c *store.Charter, r *store.PendingRun, at time.Time) error {
	d := 0.0
	if c.ToIndex < len(r.HaltD) {
		d = r.HaltD[c.ToIndex]
	}
	broke, err := store.RunBrokeBefore(ctx, tx, r.ID, d)
	if err != nil {
		return err
	}
	status, paid, note := "done", c.Fee, msg.New("charter.onTime")
	if broke {
		status, paid, note = "late", int64(math.Round(float64(c.Fee)*charterLateShare/100))*100, msg.New("charter.withFault")
	}
	ok, err := store.FinishCharter(ctx, tx, c.ID, status, paid)
	if err != nil || !ok {
		return err
	}
	if err := store.Book(ctx, tx, c.PlayerID, paid, "charter", msg.New("lg.charter", "title", charterTitle(c.Title), "from", c.FromName, "to", c.ToName), &r.ID); err != nil {
		return err
	}
	if err := store.AddRouteStat(ctx, tx, store.RouteStat{PlayerID: c.PlayerID, RouteID: r.RouteID, Hour: statHour(at),
		RouteName: r.RouteName, Fares: paid}); err != nil {
		return err
	}
	if err := store.AddScheduleStat(ctx, tx, store.ScheduleStat{ScheduleID: r.ScheduleID, PlayerID: c.PlayerID, Hour: statHour(at),
		ScheduleFinance: store.ScheduleFinance{Revenue: paid}}); err != nil {
		return err
	}
	_, err = store.AddNews(ctx, tx, store.News{GameTime: game.GameTime(at), PlayerID: &c.PlayerID, Kind: "charter",
		Key: fmt.Sprintf("charter-%d-done", c.ID), Title: msg.New("news.charterDone", "title", charterTitle(c.Title)),
		Body: msg.New("news.charterDoneBody", "from", c.FromName, "to", c.ToName, "note", note, "paid", msg.Eur(paid))})
	return err
}

func registerCharterAPI(mux *http.ServeMux, pool *pgxpool.Pool) {
	// Aufträge des Spielers: offen, angenommen, laufend und die des letzten Spieltags.
	mux.HandleFunc("GET /api/charters", withPlayer(pool, func(w http.ResponseWriter, r *http.Request, p *store.Player) {
		list, err := store.PlayerCharters(r.Context(), pool, p.ID, gameNow()-86400)
		if err != nil {
			serverError(w, err)
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{"charters": list, "game_time": gameNow(),
			"window": map[string]float64{"early": charterEarly, "late": charterLate}})
	}))
	answer := func(status string) http.HandlerFunc {
		return withPlayer(pool, func(w http.ResponseWriter, r *http.Request, p *store.Player) {
			id := pathID(r)
			err := inTx(r.Context(), pool, func(tx pgx.Tx) error {
				list, err := store.PlayerCharters(r.Context(), tx, p.ID, math.Inf(1))
				if err != nil {
					return err
				}
				for _, c := range list {
					if c.ID != id {
						continue
					}
					if gameNow() > c.AcceptBy {
						return msg.New("err.charterExpired")
					}
					ok, err := store.SetCharterStatus(r.Context(), tx, id, status, "offered")
					if err == nil && !ok {
						return msg.New("err.charterClosed")
					}
					return err
				}
				return msg.New("err.charterNotFound")
			})
			if err != nil {
				writeErr(w, err)
				return
			}
			w.WriteHeader(http.StatusNoContent)
		})
	}
	mux.HandleFunc("POST /api/charters/{id}/accept", answer("accepted"))
	mux.HandleFunc("POST /api/charters/{id}/decline", answer("declined"))
}
