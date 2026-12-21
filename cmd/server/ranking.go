package main

// Rangliste der Welt (docs/spielkonzept.md 11j): Spieler nach Fahrgästen der letzten sieben Spieltage,
// dazu Personenkilometer und beladene Güterwagen – kein Geld. Öffentlich (auch für Zuschauer), alle
// rankingCacheFor neu berechnet.

import (
	"net/http"
	"sync"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	"trainsimulator/internal/store"
)

const (
	rankingDays     = 7
	rankingTop      = 10
	rankingCacheFor = time.Minute
)

type rankEntry struct {
	Rank int `json:"rank"`
	store.RankRow
	Me bool `json:"me,omitempty"`
}

type rankingCache struct {
	mu   sync.Mutex
	at   time.Time
	rows []store.RankRow
}

func (c *rankingCache) get(r *http.Request, pool *pgxpool.Pool) ([]store.RankRow, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.rows != nil && time.Since(c.at) < rankingCacheFor {
		return c.rows, nil
	}
	rows, err := store.Ranking(r.Context(), pool, statHour(time.Now())-rankingDays*24+1)
	if err != nil {
		return nil, err
	}
	c.rows, c.at = rows, time.Now()
	return rows, nil
}

// rankingView: die ersten rankingTop, dazu der Betrachter, wenn er weiter hinten steht.
func rankingView(rows []store.RankRow, viewer int) []rankEntry {
	out := []rankEntry{}
	for i, r := range rows {
		me := viewer != 0 && r.PlayerID == viewer
		if i < rankingTop || me {
			out = append(out, rankEntry{Rank: i + 1, RankRow: r, Me: me})
		}
	}
	return out
}

func registerRankingAPI(mux *http.ServeMux, pool *pgxpool.Pool) {
	cache := &rankingCache{}
	mux.HandleFunc("GET /api/ranking", func(w http.ResponseWriter, r *http.Request) {
		rows, err := cache.get(r, pool)
		if err != nil {
			serverError(w, err)
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{
			"days": rankingDays, "players": len(rows), "rows": rankingView(rows, viewerID(r, pool)),
		})
	})
}
