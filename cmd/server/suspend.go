package main

// Ruhende Umläufe: Das Spiel deaktiviert Umläufe, ohne dass es den Spieler etwas kostet –
//
//   - Spieler länger als store.InactiveDays nicht im Spiel: Seine Umläufe sollen keine Strecken für
//     andere blockieren.
//   - Ein Zuglauf lässt sich im aktuellen Netz nicht fahren (nach einem OSM-Import, route.status = review).
//   - Ein Trassenkonflikt wurde trotz Frist und Konfliktzuschlag nicht gelöst (conflicts.go).
//
// Ein ruhender Umlauf startet keine Züge (fahrende beenden ihren Zuglauf), seine reservierten
// Takttrassen werden freigegeben und erstattet, und seine Zugläufe zählen nicht für die Nachfrage
// (store.SuspendedRoutes). Der Spieler weckt ihn mit „Wieder aktivieren“ (PATCH /api/schedules/{id});
// vorher wird geprüft, ob er wieder fahrbar ist (checkResume).

import (
	"context"
	"fmt"
	"log"
	"slices"
	"time"
	"trainsimulator/internal/msg"

	"github.com/jackc/pgx/v5/pgxpool"

	"trainsimulator/internal/store"
)

// suspendSchedules: fällige Umläufe ruhen lassen (läuft regelmäßig in der Wirtschaftsschleife).
func (e *economy) suspendSchedules(ctx context.Context) error {
	cands, err := store.SuspendCandidates(ctx, e.pool)
	if err != nil {
		return err
	}
	changed := false
	for _, c := range cands {
		ok, err := e.suspend(ctx, c)
		if err != nil {
			return err
		}
		changed = changed || ok
	}
	if changed {
		e.routesChanged(ctx) // Zugläufe ruhender Umläufe zählen nicht mehr für die Nachfrage
	}
	return nil
}

// suspend legt einen Umlauf ruhend: Takttrassen frei (erstattet), Protokoll, bei Netz und
// Trassenkonflikt eine Nachricht. false: war schon nicht mehr aktiv. Danach routesChanged aufrufen.
func (e *economy) suspend(ctx context.Context, c store.SuspendCandidate) (bool, error) {
	ok, err := store.SuspendSchedule(ctx, e.pool, c.ScheduleID, c.Reason, c.Note)
	if err != nil || !ok {
		return false, err
	}
	invalidatePlans(c.ScheduleID)
	bookMu.Lock()
	err = cancelReservations(ctx, e.pool, c.ScheduleID) // Takttrassen freigeben (erstattet)
	bookMu.Unlock()
	if err != nil {
		return true, err
	}
	text := msg.New("slog.suspendedIdle")
	var news, body *msg.Msg
	switch c.Reason {
	case store.SuspendNetwork:
		text = msg.New("slog.suspendedNetwork", "note", c.Note)
		news, body = msg.New("news.suspended", "name", c.Name), msg.New("news.suspendedBody", "note", c.Note)
	case store.SuspendConflict:
		text = msg.New("slog.suspendedConflict", "note", c.Note)
		news, body = msg.New("news.suspended", "name", c.Name), msg.New("news.suspendedConflictBody", "note", c.Note)
	}
	if news != nil {
		pid := c.PlayerID
		if _, err := store.AddNews(ctx, e.pool, store.News{GameTime: gameNow(), PlayerID: &pid, Kind: "suspended",
			Key:   fmt.Sprintf("suspended:%d:%d", c.ScheduleID, time.Now().Unix()),
			Title: news, Body: body}); err != nil {
			return true, err
		}
	}
	if err := store.LogSchedule(ctx, e.pool, c.ScheduleID, text, false); err != nil {
		return true, err
	}
	log.Printf("Umlauf %d (Spieler %d) ruht: %s %s", c.ScheduleID, c.PlayerID, c.Reason, c.Note)
	return true, nil
}

// checkResume: Lässt sich der ruhende Umlauf wieder fahren? Sonst eine Meldung für den Spieler.
func checkResume(ctx context.Context, pool *pgxpool.Pool, cache *graphCache, s *store.Schedule) error {
	_, routes, err := loadRoutes(ctx, pool, cache, s.PlayerID)
	if err != nil {
		return err
	}
	for _, r := range routes {
		if slices.Contains(s.Routes, r.ID) && r.Status != "ok" {
			return msg.New("err.routeNeedsFix", "name", r.Name, "problem", r.Problem)
		}
	}
	invalidatePlans(s.ID)
	if _, err := umlaufPlanFor(ctx, pool, cache, s); err != nil {
		return msg.New("err.scheduleInvalid", "reason", err)
	}
	return nil
}
