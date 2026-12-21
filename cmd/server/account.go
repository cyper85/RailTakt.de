package main

import (
	"context"
	"log"
	"math"
	"net/http"
	"strings"
	"trainsimulator/internal/msg"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"trainsimulator/internal/store"
)

// playerLangs: angebotene Spielersprachen (docs/spielkonzept.md 11f, Frontend frontend/src/i18n).
var playerLangs = map[string]bool{"de": true, "en": true}

// Nutzerkonto: Übersicht, Sprache und Löschen.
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

	// Spielersprache wählen (gilt auf allen Geräten).
	mux.HandleFunc("PUT /api/account/lang", withPlayer(pool, func(w http.ResponseWriter, r *http.Request, p *store.Player) {
		var req struct {
			Lang string `json:"lang"`
		}
		if !decode(w, r, &req) {
			return
		}
		if !playerLangs[req.Lang] {
			clientError(w, msg.New("err.noSuchLang"))
			return
		}
		if err := store.SetPlayerLang(r.Context(), pool, p.ID, req.Lang); err != nil {
			serverError(w, err)
			return
		}
		w.WriteHeader(http.StatusNoContent)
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
			clientError(w, msg.New("err.confirmName"))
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
		if directory != nil { // Name wird frei, beim nächsten Anmelden wählt er wieder eine Welt
			if err := store.DeleteAccountOf(r.Context(), directory.pool, directory.world.ID, p.ID); err != nil {
				log.Printf("Kontenverzeichnis: Konto löschen: %v", err)
			}
		}
		auth.clearCookie(w, sessionCookie, "/")     // Sitzungen sind mit dem Spieler gelöscht
		go econ.routesChanged(context.Background()) // seine Zugläufe erzeugen keine Fahrgäste mehr
		w.WriteHeader(http.StatusNoContent)
	}))
}
