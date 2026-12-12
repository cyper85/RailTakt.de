package main

import (
	"context"
	"sync"

	"github.com/jackc/pgx/v5/pgxpool"

	"trainsimulator/internal/game"
	"trainsimulator/internal/store"
)

// Spieler mit der Freischaltung ETCS – trainOf setzt damit game.Train.ETCS. Geladen beim Start, nach
// dem Kauf der Freischaltung und regelmäßig im Takt des Betriebs.
var etcsPlayers = struct {
	sync.RWMutex
	m map[int]bool
}{m: map[int]bool{}}

func refreshETCS(ctx context.Context, pool *pgxpool.Pool) error {
	ids, err := store.PlayersWith(ctx, pool, game.UnlockETCS)
	if err != nil {
		return err
	}
	m := make(map[int]bool, len(ids))
	for _, id := range ids {
		m[id] = true
	}
	etcsPlayers.Lock()
	etcsPlayers.m = m
	etcsPlayers.Unlock()
	return nil
}

func etcsAllowed(playerID int) bool {
	etcsPlayers.RLock()
	defer etcsPlayers.RUnlock()
	return etcsPlayers.m[playerID]
}
