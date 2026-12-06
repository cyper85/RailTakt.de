package main

// Neuigkeiten (Release Notes, internal/release):
//
//	GET  /api/releases        alle Einträge (öffentlich, für die Seite „Neuigkeiten“)
//	POST /api/releases/seen   Spieler hat die Neuigkeiten gesehen (seen_release = aktuelle Version)
//
// Die Einträge seit dem letzten Besuch liefert GET /api/me (Feld release).

import (
	"net/http"

	"github.com/jackc/pgx/v5/pgxpool"

	"trainsimulator/internal/release"
	"trainsimulator/internal/store"
)

func registerReleaseAPI(mux *http.ServeMux, pool *pgxpool.Pool) {
	mux.HandleFunc("GET /api/releases", func(w http.ResponseWriter, r *http.Request) {
		writeJSON(w, http.StatusOK, map[string]any{"current": release.Current(), "notes": release.Notes})
	})
	mux.HandleFunc("POST /api/releases/seen", withPlayer(pool, func(w http.ResponseWriter, r *http.Request, p *store.Player) {
		if err := store.SetSeenRelease(r.Context(), pool, p.ID, release.Current()); err != nil {
			serverError(w, err)
			return
		}
		w.WriteHeader(http.StatusNoContent)
	}))
}
