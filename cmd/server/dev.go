// Entwicklerfunktionen (nur mit DEV_MODE=1).

package main

import (
	"net/http"
	"trainsimulator/internal/msg"

	"github.com/jackc/pgx/v5/pgxpool"

	"trainsimulator/internal/store"
)

func registerDevAPI(mux *http.ServeMux, pool *pgxpool.Pool, cache *graphCache, econ *economy) {

	// Entwicklerfunktion: Wartezeiten aller laufenden Fahrten zurücknehmen und neu planen
	// (falls nach einer Störung etwas hängen geblieben ist).
	mux.HandleFunc("POST /api/dev/replan", func(w http.ResponseWriter, r *http.Request) {
		if !devMode {
			http.NotFound(w, r)
			return
		}
		if err := econ.relaxAndReplan(r.Context()); err != nil {
			serverError(w, err)
			return
		}
		w.WriteHeader(http.StatusNoContent)
	})

	// Entwicklerfunktion: Geld aufs Konto.
	mux.HandleFunc("POST /api/dev/grant", func(w http.ResponseWriter, r *http.Request) {
		if !devMode {
			http.NotFound(w, r)
			return
		}
		p, ok := requirePlayer(w, r, pool)
		if !ok {
			return
		}
		var req struct {
			Euro int64 `json:"euro"`
		}
		if !decode(w, r, &req) {
			return
		}
		if err := store.Book(r.Context(), pool, p.ID, max(req.Euro, 0)*100, "dev", msg.New("lg.dev"), nil); err != nil {
			serverError(w, err)
			return
		}
		w.WriteHeader(http.StatusNoContent)
	})
}
