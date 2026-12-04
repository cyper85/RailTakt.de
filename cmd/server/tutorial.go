package main

import (
	"errors"
	"net/http"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"trainsimulator/internal/store"
)

// TutorialReward: Belohnung für das abgeschlossene Tutorial „Erste Schritte“ (Cent).
const TutorialReward = 2000 * 100

// registerTutorialAPI: Tutorial abschließen (mit Belohnung), überspringen, neu starten.
// Den Fortschritt liefert GET /api/me (Feld tutorial).
func registerTutorialAPI(mux *http.ServeMux, pool *pgxpool.Pool) {
	mux.HandleFunc("POST /api/tutorial", withPlayer(pool, func(w http.ResponseWriter, r *http.Request, p *store.Player) {
		var req struct {
			Action string `json:"action"` // done | skip | restart
		}
		if !decode(w, r, &req) {
			return
		}
		ctx := r.Context()
		rewarded := false
		err := inTx(ctx, pool, func(tx pgx.Tx) error {
			switch req.Action {
			case "skip":
				return store.SetTutorial(ctx, tx, p.ID, "skipped")
			case "restart":
				return store.SetTutorial(ctx, tx, p.ID, "")
			case "done":
			default:
				return userErr("Unbekannte Aktion")
			}
			t, err := store.LoadTutorial(ctx, tx, p.ID)
			if err != nil {
				return err
			}
			bases, err := store.ListBases(ctx, tx, p.ID)
			if err != nil {
				return err
			}
			// Gleiche Bedingungen wie die Schritte im Browser: Basis, Hin- und Rückfahrt gestartet,
			// mindestens eine Fahrt angekommen.
			if len(bases) == 0 || t.RunsStarted < 2 || t.RunsArrived < 1 {
				return userErr("Das Tutorial ist noch nicht fertig")
			}
			if !t.Rewarded {
				if err := store.RewardTutorial(ctx, tx, p.ID, TutorialReward, "Belohnung: Erste Schritte geschafft"); err != nil {
					return err
				}
				rewarded = true
			}
			return store.SetTutorial(ctx, tx, p.ID, "done")
		})
		if errors.Is(err, store.ErrRewarded) {
			err = store.SetTutorial(ctx, pool, p.ID, "done")
		}
		if err != nil {
			writeErr(w, err)
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{"rewarded": rewarded, "amount": TutorialReward})
	}))
}
