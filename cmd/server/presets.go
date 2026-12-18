package main

import (
	"net/http"
	"strconv"
	"strings"
	"trainsimulator/internal/msg"

	"github.com/jackc/pgx/v5/pgxpool"

	"trainsimulator/internal/game"
	"trainsimulator/internal/store"
)

// Zug-Editor an der Basis: Zusammenstellung prüfen und als persönliche Schnellauswahl speichern.
func registerPresetAPI(mux *http.ServeMux, pool *pgxpool.Pool, cache *graphCache) {
	// Prüft eine Zusammenstellung (Kupplung, Länge, Antrieb) – für den Editor, ohne zu kaufen.
	mux.HandleFunc("POST /api/trains/check", func(w http.ResponseWriter, r *http.Request) {
		var req struct {
			Units  []string `json:"units"`
			BaseID int      `json:"base_id"` // optional: auch prüfen, ob der Zug von dieser Basis losfahren kann
		}
		if !decode(w, r, &req) {
			return
		}
		t, err := game.NewTrain(req.Units, "")
		if err != nil {
			writeJSON(w, http.StatusOK, map[string]any{"error": msg.Of(err)})
			return
		}
		lang := ""
		if p, err := currentPlayer(r, pool); err == nil {
			lang = p.Lang
			if req.BaseID != 0 {
				if base, err := findBase(r.Context(), pool, p.ID, req.BaseID); err == nil {
					if g, err := cache.get(r.Context()); err == nil && t.Mode() == base.Mode {
						if err := checkBaseFit(g, base, t, p.Lang); err != nil {
							writeJSON(w, http.StatusOK, map[string]any{"error": msg.Of(err)})
							return
						}
					}
				}
			}
		}
		writeJSON(w, http.StatusOK, map[string]any{"mode": t.Mode(), "name": game.TrainName(t.IDs(), lang)})
	})

	mux.HandleFunc("GET /api/presets/mine", withPlayer(pool, func(w http.ResponseWriter, r *http.Request, p *store.Player) {
		list, err := store.ListPlayerPresets(r.Context(), pool, p.ID)
		if err != nil {
			serverError(w, err)
			return
		}
		writeJSON(w, http.StatusOK, list)
	}))

	mux.HandleFunc("POST /api/presets/mine", withPlayer(pool, func(w http.ResponseWriter, r *http.Request, p *store.Player) {
		var req struct {
			Name  string   `json:"name"`
			Units []string `json:"units"`
		}
		if !decode(w, r, &req) {
			return
		}
		name := strings.TrimSpace(req.Name)
		switch {
		case name == "":
			clientError(w, msg.New("err.nameMissing"))
			return
		case len([]rune(name)) > 60:
			clientError(w, msg.New("err.nameTooLong", "max", 60))
			return
		}
		t, err := game.NewTrain(req.Units, "")
		if err != nil {
			clientError(w, msg.Of(err))
			return
		}
		n, err := store.CountPlayerPresets(r.Context(), pool, p.ID)
		if err != nil {
			serverError(w, err)
			return
		}
		if n >= store.MaxPlayerPresets {
			clientError(w, msg.New("err.presetsFull"))
			return
		}
		preset := &store.PlayerPreset{Name: name, Mode: t.Mode(), Units: t.IDs()}
		if err := store.InsertPlayerPreset(r.Context(), pool, p.ID, preset); err != nil {
			serverError(w, err)
			return
		}
		writeJSON(w, http.StatusCreated, preset)
	}))

	mux.HandleFunc("DELETE /api/presets/mine/{id}", withPlayer(pool, func(w http.ResponseWriter, r *http.Request, p *store.Player) {
		id, err := strconv.Atoi(r.PathValue("id"))
		if err != nil {
			clientError(w, msg.New("err.badID"))
			return
		}
		found, err := store.DeletePlayerPreset(r.Context(), pool, p.ID, id)
		switch {
		case err != nil:
			serverError(w, err)
		case !found:
			http.NotFound(w, r)
		default:
			w.WriteHeader(http.StatusNoContent)
		}
	}))
}
