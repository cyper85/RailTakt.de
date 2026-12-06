package main

// Ruhende Umläufe: Das Spiel deaktiviert Umläufe, ohne dass es den Spieler etwas kostet –
//
//   - Spieler länger als store.InactiveDays nicht im Spiel: Seine Umläufe sollen keine Strecken für
//     andere blockieren.
//   - Ein Zuglauf lässt sich im aktuellen Netz nicht fahren (nach einem OSM-Import, route.status = review).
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
		ok, err := store.SuspendSchedule(ctx, e.pool, c.ScheduleID, c.Reason, c.Note)
		if err != nil {
			return err
		}
		if !ok {
			continue
		}
		changed = true
		invalidatePlans(c.ScheduleID)
		bookMu.Lock()
		err = cancelReservations(ctx, e.pool, c.ScheduleID) // Takttrassen freigeben (erstattet)
		bookMu.Unlock()
		if err != nil {
			return err
		}
		text := "Ruht: länger als 14 Tage nicht im Spiel – Takttrassen freigegeben, ohne Kosten"
		if c.Reason == store.SuspendNetwork {
			text = "Ruht: " + c.Note + " – Takttrassen freigegeben, ohne Kosten"
			pid := c.PlayerID
			if _, err := store.AddNews(ctx, e.pool, store.News{GameTime: gameNow(), PlayerID: &pid, Kind: "suspended",
				Key:   fmt.Sprintf("suspended:%d:%d", c.ScheduleID, time.Now().Unix()),
				Title: "Umlauf „" + c.Name + "“ ruht",
				Body: c.Note + ". Der Umlauf fährt nicht mehr, seine Takttrassen sind freigegeben (Gebühr erstattet). " +
					"Korrigiere den Zuglauf und aktiviere den Umlauf im Reiter Takt wieder."}); err != nil {
				return err
			}
		}
		if err := store.LogSchedule(ctx, e.pool, c.ScheduleID, text, false); err != nil {
			return err
		}
		log.Printf("Umlauf %d (Spieler %d) ruht: %s %s", c.ScheduleID, c.PlayerID, c.Reason, c.Note)
	}
	if changed {
		e.routesChanged(ctx) // Zugläufe ruhender Umläufe zählen nicht mehr für die Nachfrage
	}
	return nil
}

// checkResume: Lässt sich der ruhende Umlauf wieder fahren? Sonst eine Meldung für den Spieler.
func checkResume(ctx context.Context, pool *pgxpool.Pool, cache *graphCache, s *store.Schedule) error {
	_, routes, err := loadRoutes(ctx, pool, cache, s.PlayerID)
	if err != nil {
		return err
	}
	for _, r := range routes {
		if slices.Contains(s.Routes, r.ID) && r.Status != "ok" {
			return userErr("Zuglauf „%s“ passt noch nicht zum Netz: %s – bitte erst korrigieren.", r.Name, r.Problem)
		}
	}
	invalidatePlans(s.ID)
	if _, err := umlaufPlanFor(ctx, pool, cache, s); err != nil {
		return userErr("Umlauf passt so nicht: %v", err)
	}
	return nil
}
