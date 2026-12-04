package main

import (
	"context"
	"math"
	"net/http"
	"strings"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"trainsimulator/internal/store"
)

// Nutzerkonto: Übersicht und Löschen. (Anmeldung über OAuth kommt später hierher.)
func registerAccountAPI(mux *http.ServeMux, pool *pgxpool.Pool, econ *economy) {
	mux.HandleFunc("GET /api/account", withPlayer(pool, func(w http.ResponseWriter, r *http.Request, p *store.Player) {
		stats, err := store.LoadAccountStats(r.Context(), pool, p.ID)
		if err != nil {
			serverError(w, err)
			return
		}
		stats.Passengers = math.Floor(stats.Passengers)
		linked, err := store.Identities(r.Context(), pool, p.ID)
		if err != nil {
			serverError(w, err)
			return
		}
		providers := []map[string]string{}
		for _, k := range auth.order {
			providers = append(providers, map[string]string{"key": k, "label": auth.providers[k].Label})
		}
		writeJSON(w, http.StatusOK, map[string]any{"player": p, "stats": stats, "linked": linked, "providers": providers})
	}))

	// Konto löschen – zur Sicherheit muss der Spielername mitgeschickt werden.
	mux.HandleFunc("DELETE /api/account", withPlayer(pool, func(w http.ResponseWriter, r *http.Request, p *store.Player) {
		var req struct {
			Confirm string `json:"confirm"`
		}
		if !decode(w, r, &req) {
			return
		}
		if strings.TrimSpace(req.Confirm) != p.Name {
			clientError(w, "Zur Bestätigung bitte genau deinen Spielernamen eingeben")
			return
		}
		// Buchungen und Betrieb anhalten, solange die Fahrten des Spielers verschwinden.
		bookMu.Lock()
		err := inTx(r.Context(), pool, func(tx pgx.Tx) error { return store.DeletePlayer(r.Context(), tx, p.ID) })
		bookMu.Unlock()
		if err != nil {
			serverError(w, err)
			return
		}
		auth.clearCookie(w, sessionCookie, "/")     // Sitzungen sind mit dem Spieler gelöscht
		go econ.routesChanged(context.Background()) // seine Zugläufe erzeugen keine Fahrgäste mehr
		w.WriteHeader(http.StatusNoContent)
	}))
}
